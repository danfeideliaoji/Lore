package studio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

func summaryRecoveryClient(fn func(ChatCompletionRequest) (string, string)) *LLMClient {
	return &LLMClient{HTTPClient: &http.Client{Transport: memoryRoundTripper(func(r *http.Request) (*http.Response, error) {
		var req ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, err
		}
		body, finish := fn(req)
		message := map[string]any{"role": "assistant", "content": body}
		if len(req.Tools) > 0 {
			message["tool_calls"] = []any{map[string]any{"id": "submit-summary-test", "type": "function", "function": map[string]string{"name": "submit_interactive_turn", "arguments": `{"state_changes":[]}`}}}
			finish = "tool_calls"
		}
		wire, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": message, "finish_reason": finish}}})
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(wire)))}, nil
	})}}
}

func TestSummaryRecoveryDedicatedOutputBudgetAndPreservesSettings(t *testing.T) {
	calls := 0
	client := summaryRecoveryClient(func(req ChatCompletionRequest) (string, string) {
		calls++
		if req.MaxTokens != 4096 {
			t.Errorf("summary budget=%d, want4096", req.MaxTokens)
		}
		if req.Model != "saved-model" || req.Thinking == nil || req.Thinking.Type != "enabled" {
			t.Error("summary changed user model/thinking settings")
		}
		return "林舟承诺归还检修灯。", "stop"
	})
	s := NewService(LLMConfig{}, client)
	snap := storymemory.Snapshot{Turns: []Turn{{ID: 1, PlayerInput: "借灯", ModelOutput: "林舟承诺归还检修灯。"}}}
	text, err := s.summarizeHistory(context.Background(), LLMConfig{APIBase: "http://model.invalid", Model: "saved-model", APIKey: "synthetic", ThinkingMode: "enabled"}, snap, 1)
	if err != nil || calls != 1 || text == "" {
		t.Fatal(text, err)
	}
}

func TestSummaryRecoveryTruncationCarriesAllCommittedTextAndCanRetryLater(t *testing.T) {
	summaries, generations := 0, 0
	var finalPrompt string
	client := summaryRecoveryClient(func(req ChatCompletionRequest) (string, string) {
		if strings.Contains(req.Messages[0].Content, "剧情摘要任务") {
			summaries++
			if summaries == 1 {
				return "TRUNCATED_SUMMARY_MUST_NOT_BECOME_MEMORY", "length"
			}
			text := req.Messages[len(req.Messages)-1].Content
			if !strings.Contains(text, "EARLY_PROMISE") || !strings.Contains(text, "FIRST_TURN_END") {
				t.Error("retry summary did not use complete old source")
			}
			return "林舟尚未归还检修灯。", "stop"
		}
		generations++
		finalPrompt = req.Messages[0].Content
		if generations == 1 {
			return "EARLY_PROMISE：林舟承诺归还检修灯。" + strings.Repeat("风", 2100) + "FIRST_TURN_END", "stop"
		}
		if generations == 2 {
			if !strings.Contains(finalPrompt, "EARLY_PROMISE") || !strings.Contains(finalPrompt, "FIRST_TURN_END") || strings.Contains(finalPrompt, "TRUNCATED_SUMMARY_MUST_NOT_BECOME_MEMORY") {
				t.Error("truncated summary replaced or dropped complete committed source")
			}
			return "林舟继续等待。", "stop"
		}
		if !strings.Contains(finalPrompt, "林舟尚未归还检修灯。") || strings.Contains(finalPrompt, "FIRST_TURN_END") {
			t.Error("successful later summary replayed already-covered raw turns")
		}
		return "林舟继续等待。", "stop"
	})
	root := t.TempDir()
	cfg := LLMConfig{APIBase: "http://model.invalid", Model: "saved-model", APIKey: "synthetic", PlanningEnabled: boolPointer(false)}
	s, err := NewPersistentService(cfg, client, root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	off := false
	if err = s.ConfigureModelAndTurn(cfg.APIBase, cfg.Model, "", false, &off, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = s.LoadCard("test.json", []byte(`{"data":{"name":"沈砚"}}`)); err != nil {
		t.Fatal(err)
	}
	request := func(id string) ActionRequest {
		return ActionRequest{Action: "继续", RequestID: id, StoryID: s.Memory().StoryID}
	}
	if _, err = s.SendActionRequest(context.Background(), request("first")); err != nil {
		t.Fatal(err)
	}
	secondRequest := request("second")
	second, err := s.SendActionRequest(context.Background(), secondRequest)
	if err != nil {
		t.Fatalf("truncation blocked bounded full-source continuation: %v", err)
	}
	if summaries != 1 || generations != 2 || s.Memory().Summary.CoveredTurn != 0 || len(s.GetSession().History) != 2 {
		t.Fatal("fallback invented checkpoint or calls")
	}
	budgetWire, _ := json.Marshal(second.Budget)
	if !strings.Contains(string(budgetWire), "pending_history_runes") {
		t.Fatal("fallback source budget was not recorded")
	}
	if second.Trace == nil || len(second.Trace.Calls) != 2 || !strings.Contains(second.Trace.Calls[0].Outcome, "原文") || !strings.Contains(second.Trace.Calls[0].Response, "TRUNCATED_SUMMARY") {
		t.Fatal("fallback diagnostics lost actual truncated response")
	}
	s.Close()
	s, err = NewPersistentService(cfg, client, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SendActionRequest(context.Background(), secondRequest); err != nil || summaries != 1 || generations != 2 {
		t.Fatal("confirmed fallback retry generated again", err)
	}
	if _, err = s.SendActionRequest(context.Background(), request("third")); err != nil {
		t.Fatal(err)
	}
	if summaries != 2 || s.Memory().Summary.CoveredTurn != 1 {
		t.Fatal("future action could not retry summary safely")
	}
}

func TestSummaryRecoveryOversizeCompleteSummaryUsesFullSource(t *testing.T) {
	generations := 0
	client := summaryRecoveryClient(func(req ChatCompletionRequest) (string, string) {
		if len(req.Tools) == 0 {
			return strings.Repeat("摘", 1601), "stop"
		}
		generations++
		if generations == 1 {
			return "OLD_RAW" + strings.Repeat("文", 2100), "stop"
		}
		if !strings.Contains(req.Messages[0].Content, "OLD_RAW") {
			t.Error("oversize summary discarded source")
		}
		return "继续等待。", "stop"
	})
	s, err := NewPersistentService(LLMConfig{APIBase: "http://model.invalid", Model: "m", APIKey: "k", PlanningEnabled: boolPointer(false)}, client, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, _ = s.LoadCard("c.json", []byte(`{"data":{"name":"角色"}}`))
	for _, id := range []string{"1", "2"} {
		if _, err = s.SendActionRequest(context.Background(), ActionRequest{Action: "继续", RequestID: id, StoryID: s.Memory().StoryID}); err != nil {
			t.Fatal(err)
		}
	}
	if s.Memory().Summary.CoveredTurn != 0 {
		t.Fatal("oversize summary moved checkpoint")
	}
}

func boolPointer(value bool) *bool { return &value }

func TestSummaryRecoveryStillBoundsUncompactedSource(t *testing.T) {
	calls := 0
	s := NewService(LLMConfig{}, summaryRecoveryClient(func(req ChatCompletionRequest) (string, string) { calls++; return "x", "length" }))
	snap := storymemory.Snapshot{Turns: []Turn{{ID: 1, ModelOutput: strings.Repeat("旧", 20001)}}}
	if _, err := s.summarizeHistory(context.Background(), LLMConfig{}, snap, 1); err == nil || calls != 0 {
		t.Fatal("oversize source reached model or was silently omitted")
	}
}

func TestSummaryRecoveryCancellationDoesNotFallThroughToGeneration(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	generations := 0
	client := summaryRecoveryClient(func(req ChatCompletionRequest) (string, string) {
		if len(req.Tools) == 0 {
			cancel()
			return "truncated", "length"
		}
		generations++
		return strings.Repeat("原", 2100), "stop"
	})
	s, err := NewPersistentService(LLMConfig{APIBase: "http://model.invalid", Model: "m", APIKey: "k", PlanningEnabled: boolPointer(false)}, client, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, _ = s.LoadCard("c.json", []byte(`{"data":{"name":"角色"}}`))
	req := func(id string) ActionRequest {
		return ActionRequest{Action: "继续", RequestID: id, StoryID: s.Memory().StoryID}
	}
	if _, err = s.SendActionRequest(context.Background(), req("first")); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SendActionRequest(ctx, req("cancelled")); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled fallback returned %v", err)
	}
	if generations != 1 || s.Memory().TurnID != 1 || s.Memory().Summary.CoveredTurn != 0 {
		t.Fatal("cancelled summary fallback called model or changed memory")
	}
}

func TestSummaryRecoveryEscapedRawContextStillCannotExceedStageBudget(t *testing.T) {
	generations, summaries := 0, 0
	client := summaryRecoveryClient(func(req ChatCompletionRequest) (string, string) {
		if len(req.Tools) == 0 {
			summaries++
			return "truncated", "length"
		}
		generations++
		return strings.Repeat("<", 8000), "stop"
	})
	s, err := NewPersistentService(LLMConfig{APIBase: "http://model.invalid", Model: "m", APIKey: "k", PlanningEnabled: boolPointer(false)}, client, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, _ = s.LoadCard("c.json", []byte(`{"data":{"name":"角色"}}`))
	req := func(id string) ActionRequest {
		return ActionRequest{Action: "继续", RequestID: id, StoryID: s.Memory().StoryID}
	}
	for _, id := range []string{"first", "second"} {
		if _, err = s.SendActionRequest(context.Background(), req(id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.SendActionRequest(context.Background(), req("overflow")); err == nil || !strings.Contains(err.Error(), "上下文超过容量") {
		t.Fatalf("oversized raw context was dropped or sent: %v", err)
	}
	if generations != 2 || summaries != 2 || s.Memory().TurnID != 2 {
		t.Fatal("oversized fallback reached turn model or committed")
	}
}
