package studio

import (
	"context"
	"encoding/json"
	"unicode/utf8"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

type traceKey struct{}
type traceCallKey struct{}
type traceCallIdentity struct {
	kind  string
	index int
}

// Accessed only by the action goroutine, never by the stream writer.
type traceRecorder struct {
	trace storymemory.TurnTrace
	used  map[string]int
}

func traceFrom(ctx context.Context) *traceRecorder {
	r, _ := ctx.Value(traceKey{}).(*traceRecorder)
	return r
}
func traceCallContext(ctx context.Context, kind string, index int) context.Context {
	return context.WithValue(ctx, traceCallKey{}, traceCallIdentity{kind, index})
}
func (r *traceRecorder) take(channel, value string, limit int) (string, bool) {
	available := limit - r.used[channel]
	if len(value) <= available {
		r.used[channel] += len(value)
		return value, false
	}
	value = value[:available]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	r.used[channel] += len(value)
	return value, true
}
func recordTraceRequest(ctx context.Context, data []byte) {
	r := traceFrom(ctx)
	if r == nil {
		return
	}
	id, _ := ctx.Value(traceCallKey{}).(traceCallIdentity)
	request, truncated := r.take("request", string(data), 256*1024)
	r.trace.Calls = append(r.trace.Calls, storymemory.TraceCall{Kind: id.kind, Index: id.index, Request: request, RequestTruncated: truncated, Outcome: "已请求"})
}
func recordTraceResponse(ctx context.Context, msg ChatMessage) {
	r := traceFrom(ctx)
	if r == nil || len(r.trace.Calls) == 0 {
		return
	}
	call := &r.trace.Calls[len(r.trace.Calls)-1]
	call.Thinking, call.ThinkingTruncated = r.take("thinking", msg.ReasoningContent, 64*1024)
	call.Response, call.ResponseTruncated = r.take("response", msg.Content, 32*1024)
	call.Outcome = "已响应"
	if call.Kind == "summary" {
		return
	}
	for _, tool := range msg.ToolCalls {
		if len(call.Tools) == 1 {
			break
		}
		args, truncated := r.take("arguments", tool.Function.Arguments, 64*1024)
		call.Tools = append(call.Tools, storymemory.TraceTool{ID: tool.ID, Name: tool.Function.Name, Arguments: args, ArgumentsTruncated: truncated})
	}
}
func recordTraceOutcome(ctx context.Context, outcome string) {
	if r := traceFrom(ctx); r != nil && len(r.trace.Calls) > 0 {
		r.trace.Calls[len(r.trace.Calls)-1].Outcome = outcome
	}
}
func recordTraceReceipt(ctx context.Context, id string, receipt agentReceipt) {
	r := traceFrom(ctx)
	if r == nil || len(r.trace.Calls) == 0 {
		return
	}
	call := &r.trace.Calls[len(r.trace.Calls)-1]
	for i := range call.Tools {
		if call.Tools[i].ID == id {
			data, _ := json.Marshal(receipt)
			call.Tools[i].Result, call.Tools[i].ResultTruncated = r.take("result", string(data), 16*1024)
		}
	}
	if receipt.Ready {
		call.Outcome = "校验通过"
	} else {
		call.Outcome = "需要补交"
	}
}
func recordTraceLoreResult(ctx context.Context, id string, result loreToolResult) {
	r := traceFrom(ctx)
	if r == nil || len(r.trace.Calls) == 0 {
		return
	}
	call := &r.trace.Calls[len(r.trace.Calls)-1]
	for i := range call.Tools {
		if call.Tools[i].ID == id {
			data, _ := json.Marshal(result)
			call.Tools[i].Result, call.Tools[i].ResultTruncated = r.take("result", string(data), 16*1024)
		}
	}
	if result.OK {
		call.Outcome = "世界书查阅完成"
	} else {
		call.Outcome = "世界书查阅需纠正"
	}
}
func copyTurnTrace(source *storymemory.TurnTrace) *storymemory.TurnTrace {
	if source == nil {
		return nil
	}
	trace := *source
	trace.Calls = append([]storymemory.TraceCall(nil), source.Calls...)
	for i := range trace.Calls {
		trace.Calls[i].Tools = append([]storymemory.TraceTool(nil), source.Calls[i].Tools...)
	}
	return &trace
}
