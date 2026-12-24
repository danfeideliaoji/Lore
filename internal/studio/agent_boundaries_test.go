package studio_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestAgentRejectsUnsafeResponsesWithoutPublishingPlan(t *testing.T) {
	for _, scenario := range []string{"no_tool", "bad_state", "bad_plan", "unknown_tool", "two_tools", "truncated", "rewrite", "provenance", "repeated_field", "unsupported_api"} {
		t.Run(scenario, func(t *testing.T) {
			var calls atomic.Int32
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				args := `{"state_changes":[],"plan_update":{"mode":"replace_document","markdown":"## 近期安排\n不应保存的候选计划"}}`
				switch scenario {
				case "no_tool":
					completion(w, "等待。")
					return
				case "bad_state":
					args = strings.Replace(args, `"state_changes":[]`, `"state_changes":[{"kind":"location","value":"不存在于正文的地方"}]`, 1)
				case "bad_plan":
					args = strings.Replace(args, "replace_document", "unknown", 1)
				case "provenance":
					args = strings.Replace(args, `"state_changes":[]`, `"state_changes":[{"kind":"location","value":"桥头","source_turn":0}]`, 1)
				case "repeated_field":
					args = strings.Replace(args, `"state_changes":[]`, `"state_changes":[{"kind":"location","value":"桥头"},{"kind":"location","value":"桥头"}]`, 1)
				case "unsupported_api":
					http.Error(w, "tools unsupported", 400)
					return
				case "rewrite":
					if n == 1 {
						args = `{"state_changes":[]}`
					}
				}
				if scenario == "unknown_tool" || scenario == "two_tools" || scenario == "truncated" {
					call := map[string]any{"id": "s1", "type": "function", "function": map[string]string{"name": "submit_interactive_turn", "arguments": args}}
					finish := "tool_calls"
					tools := []any{call}
					if scenario == "unknown_tool" {
						call["function"].(map[string]string)["name"] = "execute_shell"
					}
					if scenario == "two_tools" {
						tools = append(tools, call)
					}
					if scenario == "truncated" {
						finish = "length"
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": finish, "message": map[string]any{"role": "assistant", "content": "旅人在桥头等待。", "tool_calls": tools}}}})
					return
				}
				body := "旅人在桥头等待。"
				if n > 1 && scenario != "rewrite" {
					body = ""
				}
				agentReply(w, body, args)
			}))
			defer model.Close()
			s := agentService(t, t.TempDir(), model.URL)
			_, _ = s.LoadCard("c.json", []byte(memoryCard))
			if _, err := s.SendActionRequest(context.Background(), request(s, "bad", "等待")); err == nil {
				t.Fatal("accepted invalid turn")
			}
			if s.Memory().TurnID != 0 || s.Memory().State.Location != "" || planFromMemory(t, s) != "" {
				t.Fatal("published candidate state or plan")
			}
			if scenario == "unsupported_api" && calls.Load() != 1 {
				t.Fatal("silently retried/fell back")
			}
		})
	}
}

func TestAgentPlanningDisabledAndExactCallLimit(t *testing.T) {
	for _, submit := range []bool{true, false} {
		t.Run(map[bool]string{true: "one_call", false: "limit"}[submit], func(t *testing.T) {
			var calls atomic.Int32
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var req studio.ChatCompletionRequest
				_ = json.NewDecoder(r.Body).Decode(&req)
				if !strings.Contains(req.Messages[0].Content, "disabled. Do not submit plan_update") {
					t.Error("planning disable not applied")
				}
				if submit {
					agentReply(w, "柳寒衣等待回应。", `{"state_changes":[]}`)
				} else {
					completion(w, "柳寒衣等待回应。")
				}
			}))
			defer model.Close()
			s := agentService(t, t.TempDir(), model.URL)
			off, limit := false, 2
			if err := s.ConfigureModelAndTurn(model.URL, "mock", "", false, &off, &limit); err != nil {
				t.Fatal(err)
			}
			_, _ = s.LoadCard("c.json", []byte(memoryCard))
			turn, err := s.SendActionRequest(context.Background(), request(s, "a", "等候"))
			if submit {
				if err != nil || calls.Load() != 1 || turn.Execution.ModelCalls != 1 {
					t.Fatalf("single call failed: %v", err)
				}
			} else if err == nil || calls.Load() != 2 || s.Memory().TurnID != 0 {
				t.Fatalf("call limit not enforced: %v calls=%d", err, calls.Load())
			}
		})
	}
}

func TestAgentCancellationAndResetFenceLateResult(t *testing.T) {
	for _, reset := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "restart"}[reset], func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(started)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
				agentReply(w, "旅人等待。", `{"state_changes":[],"plan_update":{"mode":"replace_document","markdown":"## 线索\n不能写入新故事"}}`)
			}))
			defer model.Close()
			s := agentService(t, t.TempDir(), model.URL)
			_, _ = s.LoadCard("c.json", []byte(memoryCard))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			req := request(s, "late", "等候")
			go func() { _, err := s.SendActionRequest(ctx, req); done <- err }()
			<-started
			if reset {
				if err := s.RestartStory(); err != nil {
					t.Fatal(err)
				}
			} else {
				cancel()
			}
			close(release)
			if err := <-done; err == nil {
				t.Fatal("late result accepted")
			}
			if s.Memory().TurnID != 0 || planFromMemory(t, s) != "" {
				t.Fatal("cancelled candidate committed")
			}
		})
	}
}

func TestAgentConfigValidationIsAtomicAndPreservesKey(t *testing.T) {
	s := studio.NewService(studio.LLMConfig{APIBase: "http://old", Model: "m", APIKey: "secret"}, nil)
	handler := studio.NewServer(s).Handler()
	for _, body := range []string{
		`{"api_base":"http://new","model":"m","turn_mode":"unknown","clear_api_key":true}`,
		`{"api_base":"http://new","model":"m","max_turn_calls":0}`,
		`{"api_base":"http://new","model":"m","max_turn_calls":13}`,
	} {
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest("POST", "/api/config", strings.NewReader(body)))
		if r.Code != 400 || s.GetConfig().APIBase != "http://old" || !s.GetSession().IsConfigured {
			t.Fatalf("invalid settings partially applied: %d", r.Code)
		}
	}
	r := httptest.NewRecorder()
	handler.ServeHTTP(r, httptest.NewRequest("POST", "/api/config", strings.NewReader(`{"api_base":"http://new","model":"m","planning_enabled":false,"max_turn_calls":2}`)))
	cfg := s.GetSession().LLM
	if r.Code != 200 || *cfg.PlanningEnabled || cfg.MaxTurnCalls != 2 || !s.GetSession().IsConfigured {
		t.Fatalf("settings not exposed: %+v", cfg)
	}
	*cfg.PlanningEnabled = true
	if *s.GetConfig().PlanningEnabled {
		t.Fatal("config snapshot aliases internal pointer")
	}
}

func TestAgentStaleRequestDoesNotGenerate(t *testing.T) {
	s := agentService(t, t.TempDir(), "http://unused.invalid")
	_, _ = s.LoadCard("c.json", []byte(memoryCard))
	req := request(s, "a", "等待")
	if err := s.RestartStory(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendActionRequest(context.Background(), req); !errors.Is(err, studio.ErrSessionChanged) {
		t.Fatal(err)
	}
	req = request(s, "b", "等待")
	old := 1
	req.ExpectedTurnID = &old
	if _, err := s.SendActionRequest(context.Background(), req); !errors.Is(err, storymemory.ErrConflict) {
		t.Fatal(err)
	}
}

func TestAgentRepairsMissingProseThroughToolReceipt(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			agentReply(w, "", `{"state_changes":[]}`)
			return
		}
		var req studio.ChatCompletionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		last := req.Messages[len(req.Messages)-1]
		if last.Role != "tool" || !strings.Contains(last.Content, "narrative") {
			t.Error("missing prose did not receive a tool diagnostic")
		}
		agentReply(w, "旅人在桥头等待。", `{"state_changes":[],"plan_update":{"mode":"replace_document","markdown":"## 近期安排\n等待回应。"}}`)
	}))
	defer model.Close()
	s := agentService(t, t.TempDir(), model.URL)
	_, _ = s.LoadCard("c.json", []byte(memoryCard))
	if _, err := s.SendActionRequest(context.Background(), request(s, "missing-prose", "等待")); err != nil || calls.Load() != 2 {
		t.Fatalf("bounded repair failed: %v calls=%d", err, calls.Load())
	}
}

func TestAgentConfigIngressCopiesPlanningFlag(t *testing.T) {
	planning := false
	cfg := studio.LLMConfig{PlanningEnabled: &planning}
	s := studio.NewService(cfg, nil)
	planning = true
	if *s.GetConfig().PlanningEnabled {
		t.Fatal("constructor retained caller's planning flag")
	}
	planning = false
	s.UpdateConfig(cfg)
	planning = true
	if *s.GetConfig().PlanningEnabled {
		t.Fatal("UpdateConfig retained caller's planning flag")
	}
}
