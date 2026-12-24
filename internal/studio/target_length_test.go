package studio_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestTargetLengthPromptAndIdempotentReplay(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req studio.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		all, _ := json.Marshal(req.Messages)
		if !strings.Contains(string(all), "1500") || !strings.Contains(string(all), "参考") {
			t.Error("target length missing from model prompt")
		}
		agentReply(w, "旅人走到码头。", `{"state_changes":[],"plan_update":{"mode":"replace_document","markdown":"## 近期安排\n查看码头。"}}`)
	}))
	defer model.Close()
	root := t.TempDir()
	s := agentService(t, root, model.URL)
	if _, err := s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	story := s.Memory().StoryID
	post := func(target string) *httptest.ResponseRecorder {
		t.Helper()
		body := fmt.Sprintf(`{"action":"出门","request_id":"len-1","story_id":%q,"expected_turn_id":0,"target_chars":%s}`, story, target)
		rec := httptest.NewRecorder()
		studio.NewServer(s).Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/action", strings.NewReader(body)))
		return rec
	}
	if rec := post("0"); rec.Code != 400 {
		t.Fatalf("zero target: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("8001"); rec.Code != 400 {
		t.Fatalf("oversized target: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("1500"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"target_chars":1500`) {
		t.Fatalf("save target: %d %s", rec.Code, rec.Body.String())
	}
	s.Close()
	s = agentService(t, root, model.URL)
	defer s.Close()
	if rec := post("1500"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"target_chars":1500`) {
		t.Fatalf("replay target: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("3000"); rec.Code != 409 {
		t.Fatalf("changed target must conflict: %d %s", rec.Code, rec.Body.String())
	}
	if calls.Load() != 1 {
		t.Fatalf("unexpected model calls: %d", calls.Load())
	}
}
