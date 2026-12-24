package studio_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestService_EndToEnd(t *testing.T) {
	t.Parallel()

	// 1. Create Mock LLM Server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req studio.ChatCompletionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)

		resp := studio.ChatCompletionResponse{}
		resp.Choices = append(resp.Choices, struct {
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		}{
			Message: struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			}{
				Role:    "assistant",
				Content: "剑光如虹，破空而去。",
			},
			FinishReason: "stop",
		})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	cfg := studio.LLMConfig{
		APIBase: server.URL,
		Model:   "mock-model",
		APIKey:  "mock-key",
	}

	svc := studio.NewService(cfg, studio.NewLLMClient())

	// 2. Prepare Minimal Test Card JSON
	testCardJSON := `{
		"spec": "chara_card_v3",
		"spec_version": "3.0",
		"data": {
			"name": "试炼导师",
			"description": "青云宗试炼阁导师。",
			"first_mes": "欢迎来到青云试炼阁，出招吧！",
			"character_book": {
				"name": "试炼手册",
				"entries": [
					{
						"comment": "基础剑招",
						"keys": ["拔剑", "出招"],
						"content": "基础拔剑式，讲究快准狠。",
						"enabled": true
					}
				]
			},
			"extensions": {
				"regex_scripts": [{"script": "test"}],
				"tavern_helper": {"active": true}
			}
		}
	}`

	// 3. Test Card Loading
	summary, err := svc.LoadCard("test_card.json", []byte(testCardJSON))
	if err != nil {
		t.Fatalf("LoadCard failed: %v", err)
	}

	if summary.Name != "试炼导师" {
		t.Errorf("expected name 试炼导师, got %s", summary.Name)
	}
	if summary.WorldBookEntries != 1 {
		t.Errorf("expected 1 world book entry, got %d", summary.WorldBookEntries)
	}
	if len(summary.UnsupportedScripts) != 2 {
		t.Errorf("expected 2 unsupported scripts detected, got %v", summary.UnsupportedScripts)
	}

	// 4. Test Sending Player Action
	turn, err := svc.SendAction(context.Background(), "我运转灵力，拔剑向前刺去！")
	if err != nil {
		t.Fatalf("SendAction failed: %v", err)
	}

	if turn.ID != 1 {
		t.Errorf("expected turn ID 1, got %d", turn.ID)
	}
	if turn.ModelOutput != "剑光如虹，破空而去。" {
		t.Errorf("unexpected model output: %s", turn.ModelOutput)
	}
	if len(turn.MatchedLore) != 1 || turn.MatchedLore[0].Name != "基础剑招" {
		t.Errorf("expected matched lore '基础剑招', got %v", turn.MatchedLore)
	}

	// 5. Test State and Restart
	hasCard, curSummary, history, isCfg, _ := svc.GetSessionState()
	if !hasCard || curSummary == nil || len(history) != 1 || !isCfg {
		t.Errorf("unexpected session state: hasCard=%v, len(history)=%d, isCfg=%v", hasCard, len(history), isCfg)
	}

	if err := svc.RestartStory(); err != nil {
		t.Fatalf("RestartStory failed: %v", err)
	}

	hasCard, _, historyAfterRestart, _, _ := svc.GetSessionState()
	if !hasCard || len(historyAfterRestart) != 0 {
		t.Errorf("after restart, history should be empty, got %d", len(historyAfterRestart))
	}
}

func TestService_ConcurrentActions(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := studio.ChatCompletionResponse{}
		resp.Choices = append(resp.Choices, struct {
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		}{
			Message: struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			}{
				Role:    "assistant",
				Content: "收到行动并推进故事。",
			},
			FinishReason: "stop",
		})
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	svc := studio.NewService(studio.LLMConfig{
		APIBase: server.URL,
		Model:   "m",
		APIKey:  "k",
	}, studio.NewLLMClient())

	_, _ = svc.LoadCard("c.json", []byte(`{"data":{"name":"小师妹","first_mes":"你好呀"}}`))

	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, _ = svc.SendAction(context.Background(), "行动")
			_, _, _, _, _ = svc.GetSessionState()
		}(i)
	}
	wg.Wait()
}
