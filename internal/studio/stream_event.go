package studio

import (
	"context"
	"fmt"
	"unicode/utf8"
)

type streamEvent struct {
	Type        string `json:"type"`
	StoryID     string `json:"story_id"`
	RequestID   string `json:"request_id"`
	ExecutionID string `json:"execution_id"`
	Seq         int    `json:"seq"`
	ModelCall   int    `json:"model_call"`
	Data        any    `json:"data"`
}

// Owned by the generating goroutine. The HTTP writer assigns identity/sequence.
type turnObserver struct {
	sink      func(streamEvent) error
	call      int
	used      map[string]int
	truncated map[string]bool
}
type observerKey struct{}

func observerFrom(ctx context.Context) *turnObserver {
	o, _ := ctx.Value(observerKey{}).(*turnObserver)
	return o
}
func (o *turnObserver) event(kind string, data any) error {
	if o == nil {
		return nil
	}
	return o.sink(streamEvent{Type: kind, ModelCall: o.call, Data: data})
}
func (o *turnObserver) phase(name, message string) error {
	return o.event("phase", map[string]any{"name": name, "message": message})
}
func (o *turnObserver) delta(d ModelDelta) error {
	if d.Kind == "non_streaming" {
		return o.phase("generating", "该接口未流式输出，已收到完整响应")
	}
	data := map[string]any{"call_id": d.CallID, "tool_index": d.ToolIndex, "name": d.Name}
	if d.Kind == "tool_start" {
		return o.event("tool_call", data)
	}
	kind := map[string]string{"text": "text_delta", "thinking": "thinking_delta", "tool_args": "tool_args_delta"}[d.Kind]
	if kind == "" {
		return fmt.Errorf("未知模型增量")
	}
	limit := 64 * 1024
	if d.Kind == "text" {
		limit = 8000 * 4
	}
	if o.used == nil {
		o.used = map[string]int{}
		o.truncated = map[string]bool{}
	}
	if o.truncated[d.Kind] {
		return nil
	}
	available := limit - o.used[d.Kind]
	clipped := len(d.Delta) > available
	if clipped {
		d.Delta = d.Delta[:available]
		for !utf8.ValidString(d.Delta) {
			d.Delta = d.Delta[:len(d.Delta)-1]
		}
	}
	o.used[d.Kind] += len(d.Delta)
	// Small pieces keep JSON escaping well below the 64 KiB event boundary.
	for len(d.Delta) > 0 {
		n := len(d.Delta)
		if n > 4096 {
			n = 4096
			for !utf8.ValidString(d.Delta[:n]) {
				n--
			}
		}
		part := map[string]any{"delta": d.Delta[:n], "call_id": d.CallID, "tool_index": d.ToolIndex}
		if err := o.event(kind, part); err != nil {
			return err
		}
		d.Delta = d.Delta[n:]
	}
	if clipped {
		o.truncated[d.Kind] = true
		return o.event("preview_truncated", map[string]any{"channel": d.Kind, "message": "预览达到容量，后续内容不再显示；完整协议仍受模型响应总量限制。"})
	}
	return nil
}
func (o *turnObserver) receipt(id string, r agentReceipt) error {
	return o.event("tool_result", struct {
		CallID    string `json:"call_id"`
		ToolIndex int    `json:"tool_index"`
		agentReceipt
	}{id, 0, r})
}
func (o *turnObserver) loreResult(id string, result loreToolResult) error {
	names := make([]string, 0, len(result.Items))
	for _, item := range result.Items {
		names = append(names, item.Name)
	}
	// Full bodies remain in the native response and committed read set.
	// Only a small status is pushed so a result fits one SSE event.
	return o.event("tool_result", map[string]any{"call_id": id, "tool_index": 0, "kind": "lore", "ok": result.OK, "names": names, "count": len(result.Items), "error": result.Error})
}
