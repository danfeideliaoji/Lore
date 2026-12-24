package studio_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/danfeideliaoji/Lore/internal/studio"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestActionStreamFirstDeltaPrecedesCommit(t *testing.T) {
	gate := make(chan struct{})
	defer close(gate)
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"柳寒衣接过\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-gate:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"钥匙。\",\"tool_calls\":[{\"index\":0,\"id\":\"call-1\",\"type\":\"function\",\"function\":{\"name\":\"submit_interactive_turn\",\"arguments\":\"{\\\"state_changes\\\":[]}\"}}]}}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer llm.Close()
	s := persistent(t, t.TempDir(), llm.URL)
	planning := false
	if err := s.ConfigureModelAndTurn(llm.URL, "mock", "", false, &planning, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadCard("c.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(studio.NewServer(s).Handler())
	defer server.Close()
	body, _ := json.Marshal(request(s, "stream-first", "交出钥匙"))
	req, _ := http.NewRequest("POST", server.URL+"/api/action", bytes.NewReader(body))
	req.Header.Set("Accept", "text/event-stream")
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("first delta/header must arrive before model finishes: %v", err)
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	first := false
	for scanner.Scan() {
		if strings.HasPrefix(scanner.Text(), "event: text_delta") {
			first = true
			break
		}
	}
	if !first {
		t.Fatalf("no first text delta: %v", scanner.Err())
	}
	busyReq, _ := http.NewRequest("POST", server.URL+"/api/action", bytes.NewReader(body))
	busyReq.Header.Set("Accept", "text/event-stream")
	busyResp, err := client.Do(busyReq)
	if err != nil {
		t.Fatal(err)
	}
	busyResp.Body.Close()
	if busyResp.StatusCode != 409 || !strings.HasPrefix(busyResp.Header.Get("Content-Type"), "application/json") {
		t.Fatal("busy must fail before SSE admission")
	}
	if got := s.GetSession(); len(got.History) != 0 || got.Memory.TurnID != 0 {
		t.Fatal("preview committed early")
	}
	gate <- struct{}{}
	committed := 0
	for scanner.Scan() {
		if scanner.Text() == "event: committed" {
			committed++
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if committed != 1 || len(s.GetSession().History) != 1 {
		t.Fatalf("committed=%d history=%d", committed, len(s.GetSession().History))
	}
}

func streamFrame(w http.ResponseWriter, delta any, finish any) {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
	fmt.Fprintf(w, "data: %s\n\n", b)
	w.(http.Flusher).Flush()
}
func streamTool(w http.ResponseWriter, id, args string) {
	streamFrame(w, map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": id, "type": "function", "function": map[string]any{"name": "submit_interactive_turn", "arguments": args}}}}, nil)
	streamFrame(w, map[string]any{}, "tool_calls")
	fmt.Fprint(w, "data: [DONE]\n\n")
}
func TestDeepSeekStreamRepairAndReplay(t *testing.T) {
	var calls atomic.Int32
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input studio.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			return
		}
		if !input.Stream {
			t.Error("stream not requested")
		}
		n := calls.Add(1)
		if n == 2 {
			var found bool
			for _, m := range input.Messages {
				if m.Role == "assistant" && len(m.ToolCalls) > 0 {
					found = m.ReasoningContent == "synthetic-reasoning-private"
				}
			}
			if !found {
				http.Error(w, "reasoning_content required", 400)
				return
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			streamFrame(w, map[string]any{"role": "assistant", "content": "柳寒衣接过钥匙。", "reasoning_content": "synthetic-reasoning-private"}, nil)
			streamTool(w, "first", `{"state_changes":[]}`)
		} else {
			streamFrame(w, map[string]any{"role": "assistant", "reasoning_content": "补交计划"}, nil)
			streamTool(w, "second", `{"plan_update":{"mode":"replace_document","markdown":"## 安排\n调查旧屋。"}}`)
		}
	}))
	defer llm.Close()
	root := t.TempDir()
	s := persistent(t, root, llm.URL)
	_, _ = s.LoadCard("c.json", []byte(memoryCard))
	server := httptest.NewServer(studio.NewServer(s).Handler())
	defer server.Close()
	body, _ := json.Marshal(request(s, "repair", "交钥匙"))
	send := func() string {
		req, _ := http.NewRequest("POST", server.URL+"/api/action", bytes.NewReader(body))
		req.Header.Set("Accept", "text/event-stream")
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	wire := send()
	for _, part := range []string{"event: thinking_delta", "event: tool_args_delta", "\"ready\":false", "\"ready\":true", "event: committed"} {
		if !strings.Contains(wire, part) {
			t.Fatalf("missing %s: %s", part, wire)
		}
	}
	if calls.Load() != 2 || len(s.GetSession().History) != 1 {
		t.Fatalf("calls=%d", calls.Load())
	}
	if again := send(); !strings.Contains(again, `"replayed":true`) || calls.Load() != 2 {
		t.Fatal("replay generated again")
	}
	journal := savedRecords(t, filepath.Join(root, "story.db"))
	if !bytes.Contains(journal, []byte("synthetic-reasoning-private")) {
		t.Fatal("public reasoning missing from committed diagnostics")
	}
	trace := s.GetSession().History[0].Trace
	if trace == nil || len(trace.Calls) != 2 || trace.Calls[0].Thinking != "synthetic-reasoning-private" || trace.Calls[1].Thinking != "补交计划" || trace.Calls[0].Outcome != "需要补交" || trace.Calls[1].Outcome != "校验通过" {
		t.Fatal("missing per-response repair trace")
	}
}
func TestActionStreamFailureAndDisconnect(t *testing.T) {
	for _, mode := range []string{"length", "invalid-tool", "budget", "disconnect"} {
		t.Run(mode, func(t *testing.T) {
			cancelled := make(chan struct{})
			llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				streamFrame(w, map[string]any{"role": "assistant", "content": "失败候选"}, nil)
				switch mode {
				case "disconnect":
					<-r.Context().Done()
					close(cancelled)
				case "length":
					streamFrame(w, map[string]any{}, "length")
				case "invalid-tool":
					streamFrame(w, map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "x", "type": "function", "function": map[string]any{"name": "unknown", "arguments": "{}"}}}}, nil)
					streamFrame(w, map[string]any{}, "tool_calls")
					fmt.Fprint(w, "data: [DONE]\n\n")
				case "budget":
					streamFrame(w, map[string]any{}, "stop")
					fmt.Fprint(w, "data: [DONE]\n\n")
				}
			}))
			defer llm.Close()
			s := persistent(t, t.TempDir(), llm.URL)
			_, _ = s.LoadCard("c.json", []byte(memoryCard))
			one := 1
			_ = s.ConfigureModelAndTurn(llm.URL, "mock", "", false, nil, &one)
			server := httptest.NewServer(studio.NewServer(s).Handler())
			defer server.Close()
			body, _ := json.Marshal(request(s, "failure", "行动"))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "POST", server.URL+"/api/action", bytes.NewReader(body))
			req.Header.Set("Accept", "text/event-stream")
			resp, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if mode == "disconnect" {
				scanner := bufio.NewScanner(resp.Body)
				for scanner.Scan() {
					if scanner.Text() == "event: text_delta" {
						break
					}
				}
				cancel()
				resp.Body.Close()
				select {
				case <-cancelled:
				case <-time.After(time.Second):
					t.Fatal("upstream not cancelled")
				}
			} else {
				b, _ := io.ReadAll(resp.Body)
				if !bytes.Contains(b, []byte("event: failed")) || bytes.Contains(b, []byte("event: committed")) {
					t.Fatal(string(b))
				}
			}
			if len(s.GetSession().History) != 0 || s.GetSession().Memory.Plan != "" {
				t.Fatal("failed preview published")
			}
		})
	}
}

func TestActionStreamLimitsLorePreviewWithoutDroppingConstantEntries(t *testing.T) {
	entries := make([]map[string]any, 6)
	for i := range entries {
		entries[i] = map[string]any{"name": fmt.Sprintf("设定%d", i+1), "content": fmt.Sprintf("常驻正文%d。", i+1), "constant": true}
	}
	card, err := json.Marshal(map[string]any{"data": map[string]any{
		"name": "角色", "character_book": map[string]any{"entries": entries},
	}})
	if err != nil {
		t.Fatal(err)
	}
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input studio.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		for _, entry := range entries {
			if !strings.Contains(input.Messages[0].Content, entry["content"].(string)) {
				t.Errorf("model did not receive %q", entry["name"])
			}
		}
		w.Header().Set("Content-Type", "application/json")
		agentReply(w, "角色等候。", "{\"state_changes\":[]}")
	}))
	defer llm.Close()
	s := persistent(t, t.TempDir(), llm.URL)
	planning := false
	if err := s.ConfigureModelAndTurn(llm.URL, "mock", "", false, &planning, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadCard("c.json", card); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(request(s, "six-lore", "继续"))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(studio.NewServer(s).Handler())
	defer server.Close()
	req, err := http.NewRequest(http.MethodPost, server.URL+"/api/action", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	wire, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(wire))
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data: ")
		if !ok {
			continue
		}
		var event struct {
			Type string
			Data json.RawMessage
		}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			t.Fatal(err)
		}
		if event.Type != "context_ready" {
			continue
		}
		var preview struct {
			Names   []string
			Matched int
			Used    int
		}
		if err := json.Unmarshal(event.Data, &preview); err != nil {
			t.Fatal(err)
		}
		if len(preview.Names) != 5 || preview.Matched != 6 || preview.Used != 6 {
			t.Fatalf("expected five display names and all six entries in stats: %+v", preview)
		}
		history := s.GetSession().History
		if len(history) != 1 || len(history[0].MatchedLore) != 6 {
			t.Fatalf("expected a committed turn retaining six lore entries, history length %d, stream %s", len(history), wire)
		}
		return
	}
	t.Fatalf("missing context_ready event: HTTP %d, %v, %s", response.StatusCode, scanner.Err(), wire)
}
