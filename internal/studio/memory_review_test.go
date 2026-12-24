package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

type memoryRoundTripper func(*http.Request) (*http.Response, error)

func (f memoryRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func modelClient(fn func(ChatCompletionRequest) string) *LLMClient {
	return &LLMClient{HTTPClient: &http.Client{Transport: memoryRoundTripper(func(r *http.Request) (*http.Response, error) {
		var req ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, err
		}
		content := fn(req)
		message := map[string]any{"role": "assistant", "content": content}
		finish := "stop"
		if len(req.Tools) > 0 {
			var turn struct {
				Narrative string          `json:"narrative"`
				Changes   json.RawMessage `json:"state_changes"`
			}
			if err := json.Unmarshal([]byte(content), &turn); err != nil {
				return nil, err
			}
			args, _ := json.Marshal(map[string]any{"state_changes": turn.Changes, "plan_update": map[string]string{"mode": "replace_document", "markdown": "## 近期安排\n回应下一轮行动。"}})
			message["content"] = turn.Narrative
			message["tool_calls"] = []any{map[string]any{"id": "submit-test", "type": "function", "function": map[string]string{"name": "submit_interactive_turn", "arguments": string(args)}}}
			finish = "tool_calls"
		}
		encoded, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": message, "finish_reason": finish}}})
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(encoded)))}, nil
	})}}
}

func TestLargeAcceptedTurnCanBeSummarizedAndContinued(t *testing.T) {
	var calls int
	client := modelClient(func(req ChatCompletionRequest) string {
		calls++
		if strings.Contains(req.Messages[0].Content, "剧情摘要任务") {
			return "钥匙交给了柳寒衣，主角仍记得约定。"
		}
		changes := make([]storymemory.Change, 32)
		var narrative strings.Builder
		for i := range changes {
			key := fmt.Sprintf("物品%02d", i)
			value := "持有人" + fmt.Sprint(calls)
			changes[i] = storymemory.Change{Kind: "inventory", Key: key, Value: value}
			fmt.Fprintf(&narrative, "%s由%s保管。", key, value)
		}
		// Keep the 8000-rune narrative, 32 changes and heavily escaped JSON stress,
		// while using distinct fields and explicitly quoted values per new contract.
		narrative.WriteString(strings.Repeat("<", 8000-len([]rune(narrative.String()))))
		data, _ := json.Marshal(map[string]any{"narrative": narrative.String(), "state_changes": changes})
		return string(data)
	})
	s, err := NewPersistentService(LLMConfig{APIBase: "http://model.invalid", Model: "m", APIKey: "k"}, client, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.LoadCard("c.json", []byte(`{"data":{"name":"角色"}}`)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"first", "next"} {
		if _, err = s.SendActionRequest(context.Background(), ActionRequest{Action: strings.Repeat("a", 2000), RequestID: id, StoryID: s.Memory().StoryID}); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 3 || s.Memory().TurnID != 2 || s.Memory().Summary.CoveredTurn != 1 {
		t.Fatal("large accepted turn blocked continuation")
	}
}

func TestSessionHTTPResponseIsOneSnapshot(t *testing.T) {
	client := modelClient(func(ChatCompletionRequest) string { return `{"narrative":"完成","state_changes":[]}` })
	s, err := NewPersistentService(LLMConfig{APIBase: "http://model.invalid", Model: "m", APIKey: "k"}, client, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, _ = s.LoadCard("c.json", []byte(`{"data":{"name":"角色"}}`))
	handler := NewServer(s).Handler()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			if _, err := s.SendAction(context.Background(), "行动"); err != nil {
				t.Error(err)
				return
			}
			if err := s.RestartStory(); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	for i := 0; i < 1000; i++ {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/session", nil))
		var state struct {
			History []Turn       `json:"history"`
			Memory  MemoryStatus `json:"memory"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		if len(state.History) != state.Memory.TurnID {
			t.Errorf("mixed snapshot: history=%d turn=%d", len(state.History), state.Memory.TurnID)
			break
		}
	}
	wg.Wait()
}

func TestAllPersistentHTTPMutationsClassifyUnknownAndFull(t *testing.T) {
	for _, path := range []string{"/api/restart", "/api/card/upload"} {
		for _, cause := range []error{storymemory.ErrCommitUnknown, storymemory.ErrFull} {
			t.Run(path+cause.Error(), func(t *testing.T) {
				s := NewService(LLMConfig{}, nil)
				_, _ = s.LoadCard("c.json", []byte(`{"data":{"name":"角色"}}`))
				rec := httptest.NewRecorder()
				NewServer(s).writeMutationError(rec, cause, 400)
				want := 507
				if errors.Is(cause, storymemory.ErrCommitUnknown) {
					want = 503
				}
				if rec.Code != want || (want == 503 && !strings.Contains(rec.Body.String(), `"commit_unknown":true`)) {
					t.Fatalf("%s status %d: %s", path, rec.Code, rec.Body.String())
				}
			})
		}
	}
}

func TestClosedJournalDoesNotCallModel(t *testing.T) {
	calls := 0
	client := modelClient(func(ChatCompletionRequest) string { calls++; return `{"narrative":"完成","state_changes":[]}` })
	s, err := NewPersistentService(LLMConfig{APIBase: "http://model.invalid", Model: "m", APIKey: "k"}, client, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, _ = s.LoadCard("c.json", []byte(`{"data":{"name":"角色"}}`))
	id := s.Memory().StoryID
	s.journal.Close()
	if _, err = s.SendActionRequest(context.Background(), ActionRequest{Action: "继续", RequestID: "a", StoryID: id}); !errors.Is(err, storymemory.ErrClosed) {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("unwritable journal still triggered model")
	}
}
