package studio

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTraceLimitsPreserveUTF8AndOriginalProtocol(t *testing.T) {
	r := &traceRecorder{used: map[string]int{}}
	ctx := context.WithValue(context.Background(), traceKey{}, r)
	ctx = traceCallContext(ctx, "turn", 1)
	request := []byte(strings.Repeat("请", 100000))
	recordTraceRequest(ctx, request)
	thinking := strings.Repeat("思", 30000) + "完整尾部"
	msg := ChatMessage{Content: "正文", ReasoningContent: thinking}
	recordTraceResponse(ctx, msg)
	call := r.trace.Calls[0]
	if !call.RequestTruncated || !call.ThinkingTruncated || len(call.Request) > 256*1024 || len(call.Thinking) > 64*1024 || !utf8.ValidString(call.Request) || !utf8.ValidString(call.Thinking) {
		t.Fatal("trace text is not bounded valid UTF-8")
	}
	if msg.ReasoningContent != thinking || string(request) != strings.Repeat("请", 100000) {
		t.Fatal("diagnostics truncated protocol payload")
	}
	ctx = traceCallContext(ctx, "turn", 2)
	recordTraceRequest(ctx, []byte("second request"))
	recordTraceResponse(ctx, ChatMessage{ReasoningContent: "第二段"})
	if len(r.trace.Calls[0].Thinking)+len(r.trace.Calls[1].Thinking) > 64*1024 || !r.trace.Calls[1].ThinkingTruncated {
		t.Fatal("trace limits reset between responses")
	}
}
