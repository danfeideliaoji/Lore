package studio_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/studio"
)

func agentReply(w http.ResponseWriter, narrative, arguments string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
		"finish_reason": "tool_calls", "message": map[string]any{
			"role": "assistant", "content": narrative,
			"tool_calls": []any{map[string]any{"id": fmt.Sprintf("submit-%x", sha256.Sum256([]byte(arguments))), "type": "function", "function": map[string]string{"name": "submit_interactive_turn", "arguments": arguments}}},
		},
	}}})
}

func agentService(t *testing.T, root, url string) *studio.Service {
	t.Helper()
	s, err := studio.NewPersistentService(studio.LLMConfig{APIBase: url, Model: "mock", APIKey: "synthetic"}, nil, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func planFromMemory(t *testing.T, s *studio.Service) string {
	t.Helper()
	data, _ := json.Marshal(s.Memory())
	var memory struct {
		Plan string `json:"plan"`
	}
	if err := json.Unmarshal(data, &memory); err != nil {
		t.Fatal(err)
	}
	return memory.Plan
}

func TestAgentDefaultOneCallAndDurablePlan(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire map[string]json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&wire)
		if len(wire["tools"]) == 0 || len(wire["response_format"]) != 0 {
			t.Error("agent must use native tools without JSON prose mode")
		}
		if calls.Add(1) == 1 {
			agentReply(w, "柳寒衣收下铜钥匙。", `{"state_changes":[{"kind":"inventory","key":"铜钥匙","value":"柳寒衣"}],"plan_update":{"mode":"replace_document","markdown":"## 近期安排\n调查城门。"}}`)
		} else {
			if !strings.Contains(string(wire["messages"]), "调查城门") {
				t.Error("missing reusable plan")
			}
			agentReply(w, "柳寒衣指向城门。", `{"state_changes":[]}`)
		}
	}))
	defer model.Close()
	root := t.TempDir()
	s := agentService(t, root, model.URL)
	if _, err := s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	req := request(s, "agent-1", "交出铜钥匙")
	turn, err := s.SendActionRequest(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || turn.Director != nil || s.Memory().State.Inventory["铜钥匙"] != "柳寒衣" {
		t.Fatalf("unexpected turn: %+v calls=%d", turn, calls.Load())
	}
	if planFromMemory(t, s) != "## 近期安排\n调查城门。" {
		t.Fatal("plan not committed")
	}
	s.Close()
	s = agentService(t, root, model.URL)
	if _, err = s.SendActionRequest(context.Background(), req); err != nil || calls.Load() != 1 {
		t.Fatalf("confirmed retry called model: %v", err)
	}
	if _, err = s.SendActionRequest(context.Background(), request(s, "agent-2", "继续")); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || planFromMemory(t, s) == "" {
		t.Fatal("plan not reused")
	}
	if err = s.RestartStory(); err != nil || planFromMemory(t, s) != "" {
		t.Fatalf("restart kept plan: %v", err)
	}
}

func TestAgentRepairsOnlyRejectedModuleWithoutRewritingProse(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data := map[string]json.RawMessage{}
		_ = json.NewDecoder(r.Body).Decode(&data)
		if calls.Add(1) == 1 {
			agentReply(w, "柳寒衣收下铜钥匙。", `{"state_changes":[{"kind":"inventory","key":"铜钥匙","value":"陌生人"}],"plan_update":{"mode":"replace_document","markdown":"## 近期安排\n调查城门。"}}`)
		} else {
			if !strings.Contains(string(data["messages"]), "retry_modules") || !strings.Contains(string(data["messages"]), "tool_call_id") {
				t.Error("missing native tool receipt")
			}
			agentReply(w, "", `{"state_changes":[{"kind":"inventory","key":"铜钥匙","value":"柳寒衣"}]}`)
		}
	}))
	defer model.Close()
	s := agentService(t, t.TempDir(), model.URL)
	_, _ = s.LoadCard("c.json", []byte(memoryCard))
	turn, err := s.SendActionRequest(context.Background(), request(s, "repair", "交钥匙"))
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || turn.ModelOutput != "柳寒衣收下铜钥匙。" || planFromMemory(t, s) == "" {
		t.Fatalf("lost accepted module/prose: %+v calls=%d", turn, calls.Load())
	}
}

func TestAgentRetryRequestsProseUntilItHasBeenWritten(t *testing.T) {
	const prose = "柳寒衣收下铜钥匙。"
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req studio.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("invalid model request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		last := req.Messages[len(req.Messages)-1]
		switch calls.Add(1) {
		case 1:
			agentReply(w, "", `{"state_changes":[]}`)
		case 2:
			completion(w, " ")
		case 3:
			if last.Role != "user" || !strings.Contains(last.Content, "Write the player-visible story first") || strings.Contains(last.Content, "already retained") {
				t.Errorf("retry with empty prose should ask the model to write first, got %+v", last)
			}
			completion(w, prose)
		case 4:
			if last.Role != "user" || !strings.Contains(last.Content, "do not repeat it") {
				t.Errorf("retry with existing prose should ask only for submission, got %+v", last)
			}
			agentReply(w, "", `{"state_changes":[{"kind":"inventory","key":"铜钥匙","value":"柳寒衣"}],"plan_update":{"mode":"replace_document","markdown":"## 近期安排\n调查城门。"}}`)
		default:
			t.Error("unexpected extra model call")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer model.Close()
	s := agentService(t, t.TempDir(), model.URL)
	if _, err := s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	turn, err := s.SendActionRequest(context.Background(), request(s, "prose-repair", "交出铜钥匙"))
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 4 || turn.ModelOutput != prose || s.Memory().State.Inventory["铜钥匙"] != "柳寒衣" {
		t.Fatalf("expected one committed story with the key transferred, calls=%d turn=%+v", calls.Load(), turn)
	}
}

func TestActionPerspectiveSwitchesWithinOneDurableStory(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req studio.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		system := req.Messages[0].Content
		switch calls.Add(1) {
		case 1:
			if strings.Contains(system, "【本轮角色视角】") {
				t.Error("old callers should start in world mode")
			}
			agentReply(w, "你走到码头，独自看见一封信。", `{"state_changes":[{"kind":"location","value":"码头"}],"plan_update":{"mode":"replace_document","markdown":"## 近期安排\n查信。"}}`)
		case 2:
			if !strings.Contains(system, "【本轮角色视角】") || !strings.Contains(system, `"沈砚"`) || !strings.Contains(system, "码头") {
				t.Error("roleplay should target 沈砚 and retain world state")
			}
			agentReply(w, "沈砚问：你刚才看见了什么？", `{"state_changes":[]}`)
		case 3:
			wire, _ := json.Marshal(req.Messages)
			if strings.Contains(system, "【本轮角色视角】") || !strings.Contains(string(wire), "沈砚问") {
				t.Error("return to world mode should preserve the roleplay history")
			}
			agentReply(w, "渡口值守人走过来。", `{"state_changes":[]}`)
		default:
			t.Error("confirmed retries and invalid role names must not call the model")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer model.Close()

	root := t.TempDir()
	s := agentService(t, root, model.URL)
	if _, err := s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	storyID := s.Memory().StoryID
	post := func(id, action, role string, expectedTurn, wantStatus int) map[string]any {
		t.Helper()
		body := map[string]any{"action": action, "request_id": id, "story_id": storyID, "expected_turn_id": expectedTurn}
		if role != "" {
			body["roleplay_as"] = role
		}
		input, _ := json.Marshal(body)
		res := httptest.NewRecorder()
		studio.NewServer(s).Handler().ServeHTTP(res, httptest.NewRequest("POST", "/api/action", strings.NewReader(string(input))))
		if res.Code != wantStatus {
			t.Fatalf("action %s status=%d, want %d: %s", id, res.Code, wantStatus, res.Body.String())
		}
		var output struct {
			Turn map[string]any `json:"turn"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &output); err != nil {
			t.Fatal(err)
		}
		return output.Turn
	}
	post("world-1", "走到码头", "", 0, http.StatusOK)
	post("invalid", "说话", "沈\n砚", 1, http.StatusBadRequest)
	if got := post("role-2", "你看见什么了？", " 沈砚 ", 1, http.StatusOK); got["roleplay_as"] != "沈砚" {
		t.Fatalf("roleplay turn did not retain its selected character: %v", got)
	}
	s.Close()
	s = agentService(t, root, model.URL)
	if got := post("role-2", "你看见什么了？", "沈砚", 1, http.StatusOK); got["roleplay_as"] != "沈砚" {
		t.Fatalf("replay after restart lost the role: %v", got)
	}
	post("role-2", "你看见什么了？", "关叔", 1, http.StatusConflict)
	post("world-3", "继续调查", "", 2, http.StatusOK)
	if s.Memory().StoryID != storyID || s.Memory().TurnID != 3 || s.Memory().State.Location != "码头" {
		t.Fatalf("perspective switching changed the story or state: %+v", s.Memory())
	}
}
