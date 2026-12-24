package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/studio"
)

func loreReply(w http.ResponseWriter, id, name, args, body string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
		"finish_reason": "tool_calls", "message": map[string]any{
			"role": "assistant", "content": body,
			"tool_calls": []any{map[string]any{"id": id, "type": "function", "function": map[string]string{"name": name, "arguments": args}}},
		},
	}}})
}

func loadAgentLoreCard(t *testing.T, s *studio.Service) {
	t.Helper()
	card := `{"data":{"name":"旅人","first_mes":"窗外正在下雨。","character_book":{"name":"测试世界","entries":[{"name":"雾港","keys":["不触发的代号"],"content":"雾港的钟楼只在退潮时鸣响。"},{"name":"隐藏","enabled":false,"content":"disabled-secret"}]}}}`
	if _, err := s.LoadCard("synthetic.json", []byte(card)); err != nil {
		t.Fatal(err)
	}
}

func TestAgentLoreReadsKnownNameAndPersistsOnlyActualBody(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire studio.ChatCompletionRequest
		_ = json.NewDecoder(r.Body).Decode(&wire)
		n := calls.Add(1)
		if n == 3 {
			if strings.Contains(wire.Messages[0].Content, "只在退潮") || strings.Contains(wire.Messages[0].Content, "read-1") {
				t.Error("prior read trace or body was replayed into next context")
			}
			agentReply(w, "旅人继续等候。", `{"state_changes":[]}`)
		} else if n == 1 {
			names := map[string]bool{}
			for _, tool := range wire.Tools {
				names[tool.Function.Name] = true
			}
			if !names["read_lore_items"] || !names["list_lore_items"] {
				t.Error("missing native lore tools")
			}
			if !strings.Contains(wire.Messages[0].Content, "雾港") || strings.Contains(wire.Messages[0].Content, "只在退潮") || strings.Contains(wire.Messages[0].Content, "disabled-secret") {
				t.Error("catalog must identify entries without injecting unread bodies or disabled lore")
			}
			loreReply(w, "read-1", "read_lore_items", `{"names":["雾港"]}`, "")
		} else {
			last := wire.Messages[len(wire.Messages)-1]
			if last.Role != "tool" || last.ToolCallID != "read-1" || !strings.Contains(last.Content, "只在退潮") || !strings.Contains(last.Content, `"ok":true`) {
				t.Error("missing actual lore tool result")
			}
			agentReply(w, "旅人等着退潮后的钟声。", `{"state_changes":[],"plan_update":{"mode":"replace_document","markdown":"## 近期安排\n等候。"}}`)
		}
	}))
	defer model.Close()
	root := t.TempDir()
	s := agentService(t, root, model.URL)
	loadAgentLoreCard(t, s)
	req := request(s, "lore-read", "继续")
	turn, err := s.SendActionRequest(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || len(turn.MatchedLore) != 1 || turn.MatchedLore[0].Content != "雾港的钟楼只在退潮时鸣响。" || turn.ModelOutput != "旅人等着退潮后的钟声。" {
		t.Fatalf("incorrect body/read set: %+v", turn)
	}
	if !strings.Contains(turn.Trace.Calls[0].Tools[0].Result, "只在退潮") {
		t.Fatal("read result missing from trace")
	}
	s.Close()
	s = agentService(t, root, model.URL)
	replay, err := s.SendActionRequest(context.Background(), req)
	if err != nil || calls.Load() != 2 || len(replay.MatchedLore) != 1 {
		t.Fatalf("read result lost on recovery/retry: %v", err)
	}
	if _, err := s.SendActionRequest(context.Background(), request(s, "next-round", "继续")); err != nil {
		t.Fatal(err)
	}
}

func TestAgentLoreSearchFullAndRepairBadArguments(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire studio.ChatCompletionRequest
		_ = json.NewDecoder(r.Body).Decode(&wire)
		switch calls.Add(1) {
		case 1:
			loreReply(w, "bad", "read_lore_items", `{"names":["雾港"],"path":"other-project"}`, "")
		case 2:
			if !strings.Contains(wire.Messages[len(wire.Messages)-1].Content, `"ok":false`) {
				t.Error("bad arguments need a recoverable tool diagnostic")
			}
			loreReply(w, "find", "list_lore_items", `{"keywords":["退潮","钟楼"],"match":"all","detail":"full"}`, "")
		default:
			if !strings.Contains(wire.Messages[len(wire.Messages)-1].Content, "只在退潮") {
				t.Error("search did not inspect bodies")
			}
			agentReply(w, "旅人继续等候。", `{"state_changes":[],"plan_update":{"mode":"replace_document","markdown":"## 下一步\n等候。"}}`)
		}
	}))
	defer model.Close()
	s := agentService(t, t.TempDir(), model.URL)
	loadAgentLoreCard(t, s)
	turn, err := s.SendActionRequest(context.Background(), request(s, "search", "继续"))
	if err != nil || calls.Load() != 3 || len(turn.MatchedLore) != 1 {
		t.Fatalf("search/repair failed: %v", err)
	}
}

func TestAgentLoreRespectsSharedCallBudgetAndNoReadsAfterProse(t *testing.T) {
	for _, afterProse := range []bool{false, true} {
		t.Run(fmt.Sprint(afterProse), func(t *testing.T) {
			var calls atomic.Int32
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				body := ""
				if afterProse {
					body = "旅人已经离开。"
				}
				loreReply(w, fmt.Sprint(n), "read_lore_items", `{"names":["雾港"]}`, body)
			}))
			defer model.Close()
			s := agentService(t, t.TempDir(), model.URL)
			loadAgentLoreCard(t, s)
			off, limit := false, 2
			_ = s.ConfigureModelAndTurn(model.URL, "mock", "", false, &off, &limit)
			_, err := s.SendActionRequest(context.Background(), request(s, "no-commit", "继续"))
			if err == nil || s.Memory().TurnID != 0 {
				t.Fatal("invalid/incomplete read turn committed")
			}
			expected := int32(2)
			if afterProse {
				expected = 1
			}
			if calls.Load() != expected {
				t.Fatalf("budget/stage boundary ignored: %d", calls.Load())
			}
		})
	}
}

func TestAgentLoreStreamReportsReadBeforeCommit(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input studio.ChatCompletionRequest
		_ = json.NewDecoder(r.Body).Decode(&input)
		if !input.Stream {
			t.Error("SSE action did not use streaming model transport")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		streamFrame(w, map[string]any{"role": "assistant"}, nil)
		if calls.Add(1) == 1 {
			streamFrame(w, map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "read-stream", "type": "function", "function": map[string]any{"name": "read_lore_items", "arguments": `{"names":["雾港"]}`}}}}, nil)
			streamFrame(w, map[string]any{}, "tool_calls")
			fmt.Fprint(w, "data: [DONE]\n\n")
		} else {
			if !strings.Contains(input.Messages[len(input.Messages)-1].Content, "只在退潮") {
				t.Error("stream continuation did not receive body")
			}
			if len(input.Tools) != 3 {
				t.Error("lore-only response should keep reading tools available")
			}
			streamFrame(w, map[string]any{"content": "旅人等候钟声。"}, nil)
			streamTool(w, "submit-stream", `{"state_changes":[]}`)
		}
	}))
	defer model.Close()
	s := agentService(t, t.TempDir(), model.URL)
	loadAgentLoreCard(t, s)
	off := false
	_ = s.ConfigureModelAndTurn(model.URL, "mock", "", false, &off, nil)
	server := httptest.NewServer(studio.NewServer(s).Handler())
	defer server.Close()
	data, _ := json.Marshal(request(s, "stream-lore", "继续"))
	req, _ := http.NewRequest("POST", server.URL+"/api/action", bytes.NewReader(data))
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	wire, _ := io.ReadAll(resp.Body)
	text := string(wire)
	readAt := strings.Index(text, `"kind":"lore"`)
	commitAt := strings.Index(text, "event: committed")
	if readAt < 0 || commitAt < readAt || !strings.Contains(text, `"ok":true`) || strings.Contains(text, "event: failed") || calls.Load() != 2 {
		t.Fatalf("incorrect read/commit sequence: %s", text)
	}
	if len(s.GetSession().History) != 1 || len(s.GetSession().History[0].MatchedLore) != 1 {
		t.Fatal("streamed read set not committed")
	}
}

func TestAgentLoreCancellationAfterReadDoesNotPublishCandidate(t *testing.T) {
	started := make(chan struct{})
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			loreReply(w, "read-cancel", "read_lore_items", `{"names":["雾港"]}`, "")
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		<-r.Context().Done()
	}))
	defer model.Close()
	s := agentService(t, t.TempDir(), model.URL)
	loadAgentLoreCard(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	req := request(s, "cancel-read", "继续")
	go func() { _, err := s.SendActionRequest(ctx, req); done <- err }()
	<-started
	cancel()
	if err := <-done; err == nil {
		t.Fatal("cancelled read turn succeeded")
	}
	if len(s.GetSession().History) != 0 || s.Memory().TurnID != 0 || planFromMemory(t, s) != "" {
		t.Fatal("read candidate leaked after cancellation")
	}
}

func TestAgentLoreInjectsConstantOnEveryTurn(t *testing.T) {
	rule := strings.Repeat("旧宅只在午夜开门。", 500)
	const matchedRule = "渡船只能载两人。"
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire studio.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
			t.Error(err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		n := calls.Add(1)
		prompt := wire.Messages[0].Content
		if strings.Count(prompt, rule) != 1 || strings.Contains(prompt, "禁止注入这段正文。") {
			t.Errorf("call %d: expected the enabled constant entry exactly once", n)
		}
		if strings.Contains(prompt, matchedRule) != (n == 2) {
			t.Errorf("call %d: keyword entry was handled incorrectly", n)
		}
		agentReply(w, "旅人静静等候。", "{\"state_changes\":[],\"plan_update\":{\"mode\":\"replace_document\",\"markdown\":\"## 下一步\\n等候。\"}}")
	}))
	defer model.Close()
	s := agentService(t, t.TempDir(), model.URL)
	card := "{\"data\":{\"name\":\"旅人\",\"character_book\":{\"entries\":["
	card += "{\"name\":\"旧宅规则\",\"keys\":[\"旧宅\"],\"constant\":true,\"content\":\"" + rule + "\"},"
	card += "{\"name\":\"渡船规则\",\"keys\":[\"渡船\"],\"content\":\"" + matchedRule + "\"},"
	card += "{\"name\":\"停用规则\",\"constant\":true,\"enabled\":false,\"content\":\"禁止注入这段正文。\"}]}}}"
	if _, err := s.LoadCard("synthetic.json", []byte(card)); err != nil {
		t.Fatal(err)
	}
	for i, action := range []string{"继续等候", "去旧宅看看渡船"} {
		turn, err := s.SendActionRequest(context.Background(), request(s, fmt.Sprintf("constant-%d", i), action))
		if err != nil {
			t.Fatal(err)
		}
		if len(turn.MatchedLore) != i+1 || turn.MatchedLore[0].Source != "always_on" || turn.MatchedLore[0].Content != rule {
			t.Fatalf("turn %d: wrong recorded lore: %+v", i+1, turn.MatchedLore)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("expected two model calls, got %d", calls.Load())
	}
}

func TestAgentLoreRejectsOversizedTurnContextBeforeModelCall(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "should not call the model", http.StatusBadRequest)
	}))
	defer model.Close()
	s := agentService(t, t.TempDir(), model.URL)
	card := "{\"data\":{\"name\":\"旅人\",\"character_book\":{\"entries\":[{\"name\":\"超长规则\",\"constant\":true,\"content\":\"" +
		strings.Repeat("设", 100001) + "\"}]}}}"
	if _, err := s.LoadCard("synthetic.json", []byte(card)); err != nil {
		t.Fatal(err)
	}
	_, err := s.SendActionRequest(context.Background(), request(s, "context-overflow", "继续"))
	if err == nil || !strings.Contains(err.Error(), "回合上下文超过容量") || calls.Load() != 0 {
		t.Fatalf("expected an overall context rejection before the model call: %v (%d calls)", err, calls.Load())
	}
}
