package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLLMStreamHTTPCompatibility(t *testing.T) {
	for _, mode := range []string{"json", "unsupported", "wrong-type"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				var input ChatCompletionRequest
				_ = json.NewDecoder(r.Body).Decode(&input)
				if !input.Stream || r.Header.Get("Authorization") != "Bearer synthetic" {
					t.Error("missing stream/auth")
				}
				if mode == "unsupported" {
					http.Error(w, "stream unsupported", 400)
					return
				}
				if mode == "json" {
					w.Header().Set("Content-Type", "application/json")
				}
				fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"正文","reasoning_content":"公开内容"},"finish_reason":"stop"}]}`)
			}))
			defer server.Close()
			seen := false
			msg, err := NewLLMClient().callToolStream(context.Background(), LLMConfig{APIBase: server.URL, Model: "mock", APIKey: "synthetic"}, nil, func(d ModelDelta) error { seen = seen || d.Kind == "non_streaming"; return nil })
			if calls != 1 {
				t.Fatal("silently retried")
			}
			if mode == "json" {
				if err != nil || !seen || msg.ReasoningContent != "公开内容" {
					t.Fatal(msg, err)
				}
			} else if err == nil {
				t.Fatal("accepted unsupported stream")
			}
		})
	}
}

func TestLLMStreamToolPreviewBudgetKeepsFullArguments(t *testing.T) {
	args := strings.Repeat("x", 70000)
	var preview int
	var truncated int
	o := &turnObserver{sink: func(e streamEvent) error {
		if e.Type == "tool_args_delta" {
			preview += len(e.Data.(map[string]any)["delta"].(string))
		}
		if e.Type == "preview_truncated" {
			truncated++
		}
		return nil
	}}
	wire := frame(map[string]any{"role": "assistant", "content": "正文", "tool_calls": []any{map[string]any{"index": 0, "id": "x", "type": "function", "function": map[string]any{"name": "submit_interactive_turn", "arguments": args}}}}, nil) + frame(map[string]any{}, "tool_calls") + "data: [DONE]\n\n"
	msg, err := decodeModelStream(context.Background(), strings.NewReader(wire), o.delta)
	if err != nil {
		t.Fatal(err)
	}
	if preview != 65536 || truncated != 1 || msg.ToolCalls[0].Function.Arguments != args {
		t.Fatal("tool display/protocol boundary")
	}
	draft := agentDraft{}
	if draft.submit(msg.ToolCalls[0].Function.Arguments).Ready {
		t.Fatal("oversize submission accepted")
	}
}

type byteReader struct{ r io.Reader }

func (r byteReader) Read(p []byte) (int, error) { return r.r.Read(p[:1]) }
func frame(delta any, finish any) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
	return "data: " + string(b) + "\r\n\r\n"
}
func TestLLMStreamFragments(t *testing.T) {
	wire := ": comment\r\n\r\n" + frame(map[string]any{"role": "assistant", "content": "柳", "reasoning_content": "公开内容"}, nil)
	wire += frame(map[string]any{"content": "寒衣", "tool_calls": []any{map[string]any{"index": 0, "function": map[string]any{"arguments": "{\"state_"}}}}, nil)
	wire += frame(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "late", "type": "function", "function": map[string]any{"name": "submit_interactive_", "arguments": "changes\":"}}}}, nil)
	wire += frame(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "function": map[string]any{"name": "turn", "arguments": "[]}"}}}}, nil)
	wire += frame(map[string]any{}, "tool_calls") + "data: {\"choices\":[],\ndata: \"usage\":{}}\n\ndata: [DONE]\n\n"
	var text, thought, args string
	msg, err := decodeModelStream(context.Background(), byteReader{strings.NewReader(wire)}, func(d ModelDelta) error {
		switch d.Kind {
		case "text":
			text += d.Delta
		case "thinking":
			thought += d.Delta
		case "tool_args":
			args += d.Delta
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "柳寒衣" || text != msg.Content || thought != msg.ReasoningContent || len(msg.ToolCalls) != 1 || msg.ToolCalls[0].ID != "late" || msg.ToolCalls[0].Function.Name != "submit_interactive_turn" || args != `{"state_changes":[]}` {
		t.Fatalf("assembly: %+v args=%s", msg, args)
	}
}
func TestLLMStreamRejectsIncompleteAndCapacity(t *testing.T) {
	begin := frame(map[string]any{"role": "assistant", "content": "正文"}, nil)
	for name, wire := range map[string]string{
		"EOF": begin, "no-done": begin + frame(map[string]any{}, "stop"), "no-finish": begin + "data: [DONE]\n\n",
		"length": begin + frame(map[string]any{}, "length"), "invalid-json": "data: {bad}\n\n",
		"multi-choice": "data: {\"choices\":[{\"index\":0},{\"index\":1}]}\n\n",
		"multi-tool":   begin + frame(map[string]any{"tool_calls": []any{map[string]any{"index": 1}}}, nil),
		"empty-flood":  strings.Repeat(":\n\n", 400000), "large": begin + frame(map[string]any{"reasoning_content": strings.Repeat("x", 1024*1024)}, nil),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeModelStream(context.Background(), strings.NewReader(wire), func(ModelDelta) error { return nil }); err == nil {
				t.Fatal("accepted invalid stream")
			}
		})
	}
	_, err := decodeModelStream(context.Background(), strings.NewReader(begin), func(ModelDelta) error { return fmt.Errorf("sink closed") })
	if err == nil || !strings.Contains(err.Error(), "sink closed") {
		t.Fatal(err)
	}
}
func TestLLMStreamPreviewDoesNotTruncateProtocol(t *testing.T) {
	counts := map[string]int{}
	var preview string
	observer := &turnObserver{sink: func(e streamEvent) error {
		counts[e.Type]++
		if e.Type == "thinking_delta" {
			preview += e.Data.(map[string]any)["delta"].(string)
		}
		return nil
	}}
	thinking := strings.Repeat("思", 30000)
	wire := frame(map[string]any{"role": "assistant", "reasoning_content": thinking, "content": "正文"}, nil) + frame(map[string]any{}, "stop") + "data: [DONE]\n\n"
	msg, err := decodeModelStream(context.Background(), strings.NewReader(wire), observer.delta)
	if err != nil {
		t.Fatal(err)
	}
	if msg.ReasoningContent != thinking || len(preview) > 65536 || counts["preview_truncated"] != 1 {
		t.Fatal("preview altered protocol or did not truncate")
	}
}

func TestLLMStreamManySmallDeltasKeepFullMessage(t *testing.T) {
	chunk, err := json.Marshal(map[string]any{
		"id":                 "chatcmpl-" + strings.Repeat("a", 96),
		"object":             "chat.completion.chunk",
		"created":            1794100000,
		"model":              "deepseek-flash",
		"system_fingerprint": strings.Repeat("b", 48),
		"choices": []any{map[string]any{
			"index": 0, "delta": map[string]any{"reasoning_content": "思"}, "finish_reason": nil,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	const fragments = 3440
	var wire strings.Builder
	wire.WriteString(frame(map[string]any{"role": "assistant"}, nil))
	wire.WriteString(strings.Repeat("data: "+string(chunk)+"\n\n", fragments))
	wire.WriteString(frame(map[string]any{"content": "柳寒衣留在岸上等候。", "tool_calls": []any{map[string]any{
		"index": 0, "id": "turn", "type": "function", "function": map[string]any{
			"name": "submit_interactive_turn", "arguments": `{"state_changes":[]}`,
		},
	}}}, nil))
	wire.WriteString(frame(map[string]any{}, "tool_calls") + "data: [DONE]\n\n")
	if wire.Len() <= 1024*1024 {
		t.Fatal("regression fixture must exceed the previous wire limit")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, wire.String())
	}))
	defer server.Close()
	thinkingFragments := 0
	msg, err := NewLLMClient().callToolStream(context.Background(), LLMConfig{APIBase: server.URL, Model: "mock", APIKey: "synthetic"}, nil, func(delta ModelDelta) error {
		if delta.Kind == "thinking" {
			thinkingFragments++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if thinkingFragments != fragments || msg.ReasoningContent != strings.Repeat("思", fragments) || msg.Content != "柳寒衣留在岸上等候。" || len(msg.ToolCalls) != 1 || msg.ToolCalls[0].Function.Arguments != `{"state_changes":[]}` {
		t.Fatal("fragmented response was lost, truncated or duplicated")
	}
}

func TestLLMStreamIndependentCapacityBudgets(t *testing.T) {
	begin := frame(map[string]any{"role": "assistant"}, nil)
	end := frame(map[string]any{}, "stop") + "data: [DONE]\n\n"
	const messageLimit = 1024 * 1024
	for _, size := range []int{messageLimit, messageLimit + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			chunk := frame(map[string]any{"reasoning_content": strings.Repeat("x", messageLimit/4)}, nil)
			wire := begin + strings.Repeat(chunk, 4)
			if size > messageLimit {
				wire += frame(map[string]any{"content": "x"}, nil)
			}
			msg, err := decodeModelStream(context.Background(), strings.NewReader(wire+end), func(ModelDelta) error { return nil })
			if size == messageLimit {
				if err != nil || len(msg.ReasoningContent) != messageLimit {
					t.Fatal("exactly bounded message was rejected", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "容量") {
				t.Fatal("oversize assembled message was accepted", err)
			}
		})
	}
	for name, wire := range map[string]string{
		"wire":  strings.Repeat(":\n\n", 8*1024*1024/3+1) + begin + end,
		"frame": strings.Repeat("data: "+strings.Repeat(" ", 1024)+"\n", 1100) + "data: {\"choices\":[]}\n\n" + begin + end,
		"tool-metadata": begin + frame(map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "id": "turn", "type": "function", "function": map[string]any{"name": strings.Repeat("x", messageLimit/2)},
		}}}, nil) + frame(map[string]any{"reasoning_content": strings.Repeat("x", messageLimit/2)}, nil) + end,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeModelStream(context.Background(), strings.NewReader(wire), func(ModelDelta) error { return nil }); err == nil || !strings.Contains(err.Error(), "容量") {
				t.Fatal("stream capacity budget was not enforced", err)
			}
		})
	}
}

func TestLLMStreamRepeatedToolMetadataKeepsExactMessageBudget(t *testing.T) {
	const id, toolType, name, arguments = "turn", "function", "submit_interactive_turn", `{"state_changes":[]}`
	thinking := strings.Repeat("x", 1024*1024-len(id)-len(toolType)-len(name)-len(arguments))
	wire := frame(map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
		"index": 0, "id": id, "type": toolType, "function": map[string]any{"name": name},
	}}}, nil)
	wire += frame(map[string]any{"reasoning_content": thinking[:len(thinking)/2]}, nil)
	wire += frame(map[string]any{"reasoning_content": thinking[len(thinking)/2:]}, nil)
	wire += frame(map[string]any{"tool_calls": []any{map[string]any{
		"index": 0, "id": id, "type": toolType, "function": map[string]any{"arguments": arguments},
	}}}, "tool_calls") + "data: [DONE]\n\n"
	msg, err := decodeModelStream(context.Background(), strings.NewReader(wire), func(ModelDelta) error { return nil })
	if err != nil {
		t.Fatal("repeated identity consumed the assembled message budget", err)
	}
	if msg.ReasoningContent != thinking || len(msg.ToolCalls) != 1 || msg.ToolCalls[0].Function.Arguments != arguments {
		t.Fatal("bounded tool message was altered")
	}
}
