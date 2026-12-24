package studio_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestAgentRateLimitSharesCallBudget(t *testing.T) {
	for _, c := range []struct {
		name                 string
		status, limit, calls int
		recover, ok          bool
	}{
		{"one_retry", 429, 2, 2, true, true}, {"second_429", 429, 5, 2, false, false},
		{"no_budget", 429, 1, 1, true, false}, {"other_error", 502, 5, 1, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var calls atomic.Int32
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if n == 1 || !c.recover {
					w.Header().Set("Retry-After", "0")
					http.Error(w, "limited", c.status)
					return
				}
				agentReply(w, "旅人在桥头等待。", `{"state_changes":[],"plan_update":{"mode":"replace_document","markdown":"## 近期安排\n等待回应。"}}`)
			}))
			defer model.Close()
			s := agentService(t, t.TempDir(), model.URL)
			if err := s.ConfigureModelAndTurn(model.URL, "mock", "", false, nil, &c.limit); err != nil {
				t.Fatal(err)
			}
			_, _ = s.LoadCard("c.json", []byte(memoryCard))
			turn, err := s.SendActionRequest(context.Background(), request(s, "rate", "等待"))
			if (err == nil) != c.ok || int(calls.Load()) != c.calls {
				t.Fatalf("calls=%d err=%v", calls.Load(), err)
			}
			if c.ok && turn.Execution.ModelCalls != c.calls {
				t.Fatal("retry omitted from saved call count")
			}
			if !c.ok && (s.Memory().TurnID != 0 || s.Memory().Plan != "") {
				t.Fatal("failed request published draft")
			}
		})
	}
}
