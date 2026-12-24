package studio

import (
	"context"
	"encoding/json"
	"fmt"
)

type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type CompletionTool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

type ToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

func submissionTool() CompletionTool {
	return CompletionTool{Type: "function", Function: ToolFunction{
		Name:        "submit_interactive_turn",
		Description: "After writing all prose, submit state_changes and optional plan_update. On ready=false retry only retry_modules; accepted modules and prose are retained. End immediately on ready=true.",
		Parameters: map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"state_changes": map[string]any{"type": "array", "maxItems": 32, "items": map[string]any{
					"type": "object", "additionalProperties": false, "required": []string{"kind", "value"},
					"properties": map[string]any{
						"kind": map[string]any{"type": "string", "enum": []string{"location", "inventory", "relation", "goal", "world_field", "actor_field"}},
						"key":  map[string]any{"type": "string"}, "value": map[string]any{"type": "string"}, "actor": map[string]any{"type": "string"},
						"evidence": map[string]any{"type": "string", "minLength": 1, "maxLength": 240, "description": "Exact consecutive quotation from the retained prose establishing this change. Use canonical state keys even if prose uses a pronoun or short name. Provenance quotation, not a semantic verdict."},
					},
				}},
				"plan_update": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"mode"},
					"properties": map[string]any{
						"mode":     map[string]any{"type": "string", "enum": []string{"replace_document", "replace_sections"}},
						"markdown": map[string]any{"type": "string"},
						"sections": map[string]any{"type": "array", "minItems": 1, "maxItems": 32, "items": map[string]any{
							"type": "object", "additionalProperties": false, "required": []string{"heading", "markdown"},
							"properties": map[string]any{"heading": map[string]any{"type": "string"}, "markdown": map[string]any{"type": "string"}},
						}},
					},
				},
			},
		},
	}}
}

func (c *LLMClient) callToolCompletion(ctx context.Context, cfg LLMConfig, messages []ChatMessage, tools ...CompletionTool) (ChatMessage, error) {
	parallel := false
	if len(tools) == 0 {
		tools = turnTools(false)
	}
	wire, err := c.requestCompletion(ctx, cfg, ChatCompletionRequest{Model: cfg.Model, Messages: messages, Temperature: 0.7, MaxTokens: 4096,
		Tools: tools, ToolChoice: "auto", ParallelToolCalls: &parallel})
	if err != nil {
		return ChatMessage{}, err
	}
	return decodeToolMessage(wire)
}

func decodeToolMessage(wire []byte) (ChatMessage, error) {
	var response struct {
		Choices []struct {
			Message      ChatMessage `json:"message"`
			FinishReason string      `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(wire, &response); err != nil {
		return ChatMessage{}, fmt.Errorf("读取模型工具响应: %w", err)
	}
	if len(response.Choices) != 1 {
		return ChatMessage{}, fmt.Errorf("模型需返回唯一候选")
	}
	choice := response.Choices[0]
	if choice.FinishReason != "stop" && choice.FinishReason != "tool_calls" {
		return ChatMessage{}, fmt.Errorf("模型输出未完整完成（%s），本轮未保存", choice.FinishReason)
	}
	if choice.Message.Role != "assistant" {
		return ChatMessage{}, fmt.Errorf("模型工具响应角色无效")
	}
	return choice.Message, nil
}
