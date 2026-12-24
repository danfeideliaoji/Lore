package studio_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTurnTraceMatchesRequestAndSurvivesRestartWithoutEnteringContext(t *testing.T) {
	var calls atomic.Int32
	var sent string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if calls.Add(1) == 1 {
			sent = string(data)
		} else if strings.Contains(string(data), "private-reasoning-marker") {
			t.Error("prior trace entered story context")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "tool_calls", "message": map[string]any{
			"role": "assistant", "content": "柳寒衣收下铜钥匙。", "reasoning_content": "private-reasoning-marker：只验证接口返回字段。",
			"tool_calls": []any{map[string]any{"id": "trace-submit", "type": "function", "function": map[string]string{"name": "submit_interactive_turn", "arguments": `{"state_changes":[],"plan_update":{"mode":"replace_document","markdown":"## 近期安排\n继续观察。"}}`}}},
		}}}})
	}))
	defer model.Close()
	root := t.TempDir()
	s := agentService(t, root, model.URL)
	if _, err := s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	req := request(s, "trace-one", "交出铜钥匙")
	turn, err := s.SendActionRequest(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if turn.Trace == nil || len(turn.Trace.Calls) != 1 {
		t.Fatal("missing call trace")
	}
	call := turn.Trace.Calls[0]
	if call.Request != sent || !strings.Contains(call.Thinking, "private-reasoning-marker") || len(call.Tools) != 1 || !strings.Contains(call.Tools[0].Result, `"ready":true`) {
		t.Fatal("trace differs from actual request/response")
	}
	wire, _ := json.Marshal(turn.Trace)
	if strings.Contains(string(wire), "Bearer") || strings.Contains(string(wire), "synthetic") || strings.Contains(string(wire), model.URL) {
		t.Fatal("trace exposed transport credentials")
	}
	turn.Trace.Calls[0].Tools[0].Result = "external-mutation"
	if strings.Contains(s.GetSession().History[0].Trace.Calls[0].Tools[0].Result, "external-mutation") {
		t.Fatal("trace aliased returned result")
	}
	s.Close()
	s = agentService(t, root, model.URL)
	replay, err := s.SendActionRequest(context.Background(), req)
	if err != nil || calls.Load() != 1 || replay.Trace == nil || replay.Trace.Calls[0].Request != sent {
		t.Fatal("trace replay/recovery failed", err)
	}
	if _, err := s.SendActionRequest(context.Background(), request(s, "trace-two", "继续")); err != nil {
		t.Fatal(err)
	}
}
