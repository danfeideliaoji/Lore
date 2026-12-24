package studio

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"strings"
	"unicode/utf8"
)

// Deltas are display observations. Only the fully assembled message is executed.
type ModelDelta struct {
	Kind                string
	ToolIndex           int
	CallID, Name, Delta string
}
type ModelDeltaSink func(ModelDelta) error

const (
	maxModelStreamWireBytes  = 8 * 1024 * 1024
	maxModelStreamFrameBytes = 1024 * 1024
	maxModelMessageBytes     = 1024 * 1024
)

func (c *LLMClient) callToolStream(ctx context.Context, cfg LLMConfig, messages []ChatMessage, sink ModelDeltaSink, tools ...CompletionTool) (ChatMessage, error) {
	parallel := false
	if len(tools) == 0 {
		tools = turnTools(false)
	}
	resp, err := c.openCompletion(ctx, cfg, ChatCompletionRequest{Model: cfg.Model, Messages: messages, Temperature: 0.7, MaxTokens: 4096, Stream: true, Tools: tools, ToolChoice: "auto", ParallelToolCalls: &parallel})
	if err != nil {
		return ChatMessage{}, err
	}
	defer resp.Body.Close()
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if media == "application/json" {
		wire, err := readModelBody(resp.Body)
		if err != nil {
			return ChatMessage{}, err
		}
		msg, err := decodeToolMessage(wire)
		if err != nil {
			return ChatMessage{}, err
		}
		if err = sink(ModelDelta{Kind: "non_streaming"}); err != nil {
			return ChatMessage{}, err
		}
		for _, d := range []ModelDelta{{Kind: "thinking", Delta: msg.ReasoningContent}, {Kind: "text", Delta: msg.Content}} {
			if d.Delta != "" {
				if err = sink(d); err != nil {
					return ChatMessage{}, err
				}
			}
		}
		for i, t := range msg.ToolCalls {
			for _, d := range []ModelDelta{{Kind: "tool_start", ToolIndex: i, CallID: t.ID, Name: t.Function.Name}, {Kind: "tool_args", ToolIndex: i, CallID: t.ID, Delta: t.Function.Arguments}} {
				if err = sink(d); err != nil {
					return ChatMessage{}, err
				}
			}
		}
		return msg, nil
	}
	if media != "text/event-stream" {
		return ChatMessage{}, fmt.Errorf("模型未返回 SSE 或 JSON 响应")
	}
	return decodeModelStream(ctx, resp.Body, sink)
}

func decodeModelStream(ctx context.Context, input io.Reader, sink ModelDeltaSink) (ChatMessage, error) {
	limited := &io.LimitedReader{R: input, N: maxModelStreamWireBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 4096), maxModelStreamFrameBytes+1)
	var msg ChatMessage
	var content, reasoning, args strings.Builder
	var tool *ToolCall
	finish := ""
	done := false
	data := []string{}
	frameBytes, messageBytes := 0, 0
	dispatch := func() error {
		if len(data) == 0 {
			return nil
		}
		payload := strings.Join(data, "\n")
		data = nil
		if payload == "[DONE]" {
			done = true
			return nil
		}
		if !utf8.ValidString(payload) {
			return fmt.Errorf("模型流包含无效 UTF-8")
		}
		var frame struct {
			Choices []struct {
				Index int `json:"index"`
				Delta struct {
					Role      string `json:"role"`
					Content   string `json:"content"`
					Reasoning string `json:"reasoning_content"`
					Tools     []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				Finish *string `json:"finish_reason"`
			} `json:"choices"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal([]byte(payload), &frame); err != nil {
			return fmt.Errorf("模型 SSE JSON 无效: %w", err)
		}
		if len(frame.Error) > 0 && string(frame.Error) != "null" {
			return fmt.Errorf("模型返回流内错误")
		}
		if len(frame.Choices) == 0 {
			return nil
		} // usage-only frame
		if len(frame.Choices) != 1 || frame.Choices[0].Index != 0 {
			return fmt.Errorf("模型需返回唯一候选")
		}
		ch := frame.Choices[0]
		d := ch.Delta
		if finish != "" {
			return fmt.Errorf("模型完成后仍返回候选")
		}
		if d.Role != "" {
			if d.Role != "assistant" {
				return fmt.Errorf("模型工具响应角色无效")
			}
			msg.Role = d.Role
		}
		messageBytes += len(d.Content) + len(d.Reasoning)
		if messageBytes > maxModelMessageBytes {
			return fmt.Errorf("模型组装内容超过容量，本轮未保存")
		}
		content.WriteString(d.Content)
		reasoning.WriteString(d.Reasoning)
		for _, v := range []ModelDelta{{Kind: "text", Delta: d.Content}, {Kind: "thinking", Delta: d.Reasoning}} {
			if v.Delta != "" {
				if err := sink(v); err != nil {
					return err
				}
			}
		}
		for _, t := range d.Tools {
			if t.Index != 0 {
				return fmt.Errorf("每次响应只能提交一次回合")
			}
			fresh := tool == nil
			if fresh {
				tool = &ToolCall{}
			}
			if t.ID != "" {
				if tool.ID != "" && tool.ID != t.ID {
					return fmt.Errorf("工具调用标识冲突")
				}
				messageBytes += len(t.ID) - len(tool.ID)
				tool.ID = t.ID
			}
			if t.Type != "" {
				if tool.Type != "" && tool.Type != t.Type {
					return fmt.Errorf("工具类型冲突")
				}
				messageBytes += len(t.Type) - len(tool.Type)
				tool.Type = t.Type
			}
			messageBytes += len(t.Function.Name) + len(t.Function.Arguments)
			if messageBytes > maxModelMessageBytes {
				return fmt.Errorf("模型组装内容超过容量，本轮未保存")
			}
			tool.Function.Name += t.Function.Name
			args.WriteString(t.Function.Arguments)
			if fresh || t.ID != "" || t.Function.Name != "" {
				if err := sink(ModelDelta{Kind: "tool_start", ToolIndex: 0, CallID: tool.ID, Name: tool.Function.Name}); err != nil {
					return err
				}
			}
			if t.Function.Arguments != "" {
				if err := sink(ModelDelta{Kind: "tool_args", ToolIndex: 0, CallID: tool.ID, Delta: t.Function.Arguments}); err != nil {
					return err
				}
			}
		}
		if ch.Finish != nil {
			finish = *ch.Finish
			if finish != "stop" && finish != "tool_calls" {
				return fmt.Errorf("模型输出未完整完成（%s），本轮未保存", finish)
			}
		}
		return nil
	}
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return ChatMessage{}, err
		}
		if limited.N == 0 {
			return ChatMessage{}, fmt.Errorf("模型响应超过容量，本轮未保存")
		}
		line := scanner.Text()
		frameBytes += len(line) + 1
		if frameBytes > maxModelStreamFrameBytes {
			return ChatMessage{}, fmt.Errorf("模型流事件超过容量，本轮未保存")
		}
		if line == "" {
			frameBytes = 0
			if err := dispatch(); err != nil {
				return ChatMessage{}, err
			}
			if done {
				break
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if err := scanner.Err(); err != nil {
		return ChatMessage{}, fmt.Errorf("读取模型流: %w", err)
	}
	if limited.N == 0 {
		return ChatMessage{}, fmt.Errorf("模型响应超过容量，本轮未保存")
	}
	if !done || finish == "" {
		return ChatMessage{}, fmt.Errorf("模型流提前结束，本轮未保存")
	}
	if msg.Role != "assistant" {
		return ChatMessage{}, fmt.Errorf("模型工具响应角色无效")
	}
	msg.Content = content.String()
	msg.ReasoningContent = reasoning.String()
	if tool != nil {
		tool.Function.Arguments = args.String()
		msg.ToolCalls = []ToolCall{*tool}
	}
	return msg, nil
}
