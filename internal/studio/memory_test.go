package studio_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/studio"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

const memoryCard = `{"data":{"name":"柳寒衣","first_mes":"我们约好明日去后山。","description":"一位剑客"}}`

func completion(w http.ResponseWriter, content string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": content}, "finish_reason": "stop"}}})
}

func persistent(t *testing.T, root, url string) *studio.Service {
	t.Helper()
	return persistentClient(t, root, url, studio.NewLLMClient())
}
func persistentClient(t *testing.T, root, url string, client *studio.LLMClient) *studio.Service {
	t.Helper()
	s, err := studio.NewPersistentService(studio.LLMConfig{APIBase: url, Model: "mock", APIKey: "secret-not-in-journal"}, client, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func memoryCompletion(w http.ResponseWriter, raw string) {
	var turn struct {
		Narrative string          `json:"narrative"`
		Changes   json.RawMessage `json:"state_changes"`
	}
	if err := json.Unmarshal([]byte(raw), &turn); err != nil {
		completion(w, raw)
		return
	}
	var args map[string]json.RawMessage
	_ = json.Unmarshal([]byte(raw), &args)
	delete(args, "narrative")
	args["plan_update"] = json.RawMessage(`{"mode":"replace_document","markdown":"## 近期安排\n回应下一轮行动。"}`)
	encoded, _ := json.Marshal(args)
	agentReply(w, turn.Narrative, string(encoded))
}

func request(s *studio.Service, id, action string) studio.ActionRequest {
	m := s.Memory()
	turn := m.TurnID
	return studio.ActionRequest{Action: action, RequestID: id, StoryID: m.StoryID, ExpectedTurnID: &turn}
}

func TestPersistentRecoveryStateAndDuplicate(t *testing.T) {
	var calls atomic.Int32
	var mu sync.Mutex
	var inputs []string
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req studio.ChatCompletionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		text := ""
		for _, m := range req.Messages {
			text += m.Content
		}
		mu.Lock()
		inputs = append(inputs, text)
		mu.Unlock()
		if calls.Add(1) == 1 {
			memoryCompletion(w, `{"narrative":"柳寒衣收下钥匙，主角得知密道入口在后山。","state_changes":[{"kind":"inventory","key":"钥匙","value":"柳寒衣"}]}`)
		} else {
			memoryCompletion(w, `{"narrative":"柳寒衣确认仍保管钥匙。","state_changes":[]}`)
		}
	}))
	defer llm.Close()
	root := t.TempDir()
	s := persistent(t, root, llm.URL)
	if _, err := s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	req := request(s, "a1", "把钥匙交给柳寒衣")
	turn, err := s.SendActionRequest(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if turn.StateChanges[0].SourceTurn != 1 {
		t.Fatal("missing provenance")
	}
	s.Close()
	s = persistent(t, root, llm.URL)
	if s.Memory().StoryID != req.StoryID || s.Memory().State.Inventory["钥匙"] != "柳寒衣" || len(s.Memory().State.Knowledge["柳寒衣"]) != 0 {
		t.Fatal("recovery/knowledge isolation failed")
	}
	duplicate, err := s.SendActionRequest(context.Background(), req)
	if err != nil || duplicate.ID != 1 || calls.Load() != 1 {
		t.Fatalf("retry generated twice: %v", err)
	}
	conflict := req
	conflict.Action = "不同的行动"
	if _, err = s.SendActionRequest(context.Background(), conflict); !errors.Is(err, storymemory.ErrConflict) {
		t.Fatal(err)
	}
	if _, err = s.SendActionRequest(context.Background(), request(s, "a2", "问钥匙在哪里")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	text := inputs[1]
	mu.Unlock()
	if !strings.Contains(text, "钥匙") || !strings.Contains(text, "当前状态") || !strings.Contains(text, "主角") {
		t.Fatal("restored state missing in context")
	}
	data := savedRecords(t, filepath.Join(root, "story.db"))
	if strings.Contains(string(data), "secret-not-in-journal") {
		t.Fatal("saved API key")
	}
	if err = s.RestartStory(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SendActionRequest(context.Background(), req); !errors.Is(err, studio.ErrSessionChanged) {
		t.Fatalf("stale story: %v", err)
	}
	if s.Memory().TurnID != 0 || len(s.Memory().State.Inventory) != 0 {
		t.Fatal("restart kept old memory")
	}
}

func TestPersistentSummaryPreservesEarlyPromise(t *testing.T) {
	var generation, summaries atomic.Int32
	var last string
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req studio.ChatCompletionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		text := ""
		for _, m := range req.Messages {
			text += m.Content
		}
		if strings.Contains(req.Messages[0].Content, "剧情摘要任务") {
			summaries.Add(1)
			if !strings.Contains(text, "承诺归还玉佩") {
				t.Error("summary lost its source promise")
			}
			completion(w, "主角承诺归还玉佩，尚未兑现。")
			return
		}
		last = text
		n := generation.Add(1)
		narrative := strings.Repeat("风", 700)
		if n == 1 {
			narrative = "承诺归还玉佩。" + narrative
		}
		data, _ := json.Marshal(map[string]any{"narrative": narrative, "state_changes": []any{}})
		memoryCompletion(w, string(data))
	}))
	defer llm.Close()
	root := t.TempDir()
	s := persistent(t, root, llm.URL)
	_, _ = s.LoadCard("card.json", []byte(memoryCard))
	for _, id := range []string{"1", "2", "3", "4", "5"} {
		if _, err := s.SendActionRequest(context.Background(), request(s, id, "继续故事")); err != nil {
			t.Fatal(err)
		}
	}
	if summaries.Load() == 0 || s.Memory().Summary.CoveredTurn == 0 || !strings.Contains(last, "承诺归还玉佩") {
		t.Fatal("missing early memory")
	}
	s.Close()
	s = persistent(t, root, llm.URL)
	if s.Memory().TurnID != 5 || !strings.Contains(s.Memory().Summary.Text, "玉佩") {
		t.Fatal("summary did not survive restart")
	}
	data := savedRecords(t, filepath.Join(root, "story.db"))
	turnEvents := 0
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var record struct {
			Event struct {
				Kind string `json:"kind"`
			} `json:"event"`
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		if record.Event.Kind == "turn" {
			turnEvents++
		}
	}
	if turnEvents != 5 {
		t.Fatal("compaction deleted raw turns")
	}
}

func TestPersistentInvalidOutputAndSummaryFailureDoNotCommit(t *testing.T) {
	for _, output := range []string{"普通文本", `{"narrative":"完成","state_changes":[{"kind":"unknown","value":"x"}]}`, `{"narrative":"完成","state_changes":null}`, `{"narrative":"完成","state_changes":[],"extra":true}`} {
		t.Run(output, func(t *testing.T) {
			llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { memoryCompletion(w, output) }))
			defer llm.Close()
			s := persistent(t, t.TempDir(), llm.URL)
			_, _ = s.LoadCard("card.json", []byte(memoryCard))
			if _, err := s.SendActionRequest(context.Background(), request(s, "a", "行动")); err == nil {
				t.Fatal("accepted invalid output")
			}
			if s.Memory().TurnID != 0 {
				t.Fatal("invalid turn saved")
			}
		})
	}
	t.Run("summary failure", func(t *testing.T) {
		var generations atomic.Int32
		llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req studio.ChatCompletionRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if strings.Contains(req.Messages[0].Content, "剧情摘要任务") {
				w.WriteHeader(503)
				return
			}
			generations.Add(1)
			memoryCompletion(w, `{"narrative":"`+strings.Repeat("长", 2100)+`","state_changes":[]}`)
		}))
		defer llm.Close()
		root := t.TempDir()
		s := persistent(t, root, llm.URL)
		_, _ = s.LoadCard("c.json", []byte(memoryCard))
		if _, err := s.SendActionRequest(context.Background(), request(s, "1", "行动")); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SendActionRequest(context.Background(), request(s, "2", "继续")); err == nil {
			t.Fatal("summary failure ignored")
		}
		if s.Memory().TurnID != 1 || generations.Load() != 1 {
			t.Fatal("committed past uncovered history")
		}
		s.Close()
		s = persistent(t, root, llm.URL)
		if s.Memory().TurnID != 1 {
			t.Fatal("failed summary lost story")
		}
	})
}

func TestPersistentBusyLateAndCancelledResults(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		memoryCompletion(w, `{"narrative":"迟到回复","state_changes":[]}`)
	}))
	defer llm.Close()
	s := persistent(t, t.TempDir(), llm.URL)
	_, _ = s.LoadCard("c.json", []byte(memoryCard))
	req := request(s, "a", "行动")
	result := make(chan error, 1)
	go func() { _, err := s.SendActionRequest(context.Background(), req); result <- err }()
	<-entered
	if _, err := s.SendActionRequest(context.Background(), request(s, "b", "其他行动")); !errors.Is(err, studio.ErrBusy) {
		t.Fatalf("busy: %v", err)
	}
	if err := s.RestartStory(); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-result; !errors.Is(err, studio.ErrSessionChanged) {
		t.Fatalf("late: %v", err)
	}
	if s.Memory().TurnID != 0 {
		t.Fatal("late reply polluted new story")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.SendActionRequest(ctx, request(s, "c", "行动")); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
}

func TestPersistentWorldBookBindingRecovery(t *testing.T) {
	books, err := worldbook.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	imported, err := books.ImportJSON(context.Background(), "book.json", []byte(`{"name":"设定","entries":[{"keys":["后山"],"content":"后山有密道"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	s := persistent(t, root, "")
	_, _ = s.LoadCard("c.json", []byte(memoryCard))
	if err = s.LoadWorldBook(context.Background(), books, imported.BookID); err != nil {
		t.Fatal(err)
	}
	id := s.Memory().StoryID
	s.Close()
	s = persistent(t, root, "")
	has, card, _, _, _ := s.GetSessionState()
	if !has || card.WorldBookName != "设定" || s.Memory().StoryID != id {
		t.Fatal("binding was not restored")
	}
}
