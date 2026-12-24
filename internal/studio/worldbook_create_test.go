package studio_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/studio"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

func TestWorldBookCreationHTTPIsIdempotentAndUsedAfterRestart(t *testing.T) {
	var system string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req studio.ChatCompletionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		system = req.Messages[0].Content
		memoryCompletion(w, `{"narrative":"回应","state_changes":[]}`)
	}))
	defer model.Close()
	root := filepath.Join(t.TempDir(), "stories")
	svc := persistent(t, root, model.URL)
	if _, err := svc.LoadCard("card.json", []byte(editableCard)); err != nil {
		t.Fatal(err)
	}
	story := svc.Memory().StoryID
	handler := studio.NewServer(svc).Handler()
	payload := map[string]any{"story_id": story, "scope": "current", "book_id": "", "request_id": "frontend-create", "name": "北门守卫", "keys": []string{"守卫"}, "secondary_keys": nil, "enabled": true, "content": "守卫知道北门暗道。"}
	post := func() *httptest.ResponseRecorder {
		data, _ := json.Marshal(payload)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/worldbook/entries", strings.NewReader(string(data))))
		return rec
	}
	first := post()
	if first.Code != 200 {
		t.Fatalf("create: %d %s", first.Code, first.Body.String())
	}
	var created worldbook.Entry
	_ = json.Unmarshal(first.Body.Bytes(), &created)
	if created.Index != 2 || created.RequestID != "frontend-create" {
		t.Fatalf("identity: %+v", created)
	}
	if retry := post(); retry.Code != 200 || retry.Body.String() != first.Body.String() {
		t.Fatalf("retry: %d %s", retry.Code, retry.Body.String())
	}
	lookup := httptest.NewRecorder()
	handler.ServeHTTP(lookup, httptest.NewRequest("GET", "/api/worldbook/entry-requests/frontend-create?story_id="+story, nil))
	if lookup.Code != 200 {
		t.Fatalf("readback: %d %s", lookup.Code, lookup.Body.String())
	}
	payload["content"] = "同 ID 不同内容"
	if conflict := post(); conflict.Code != 409 {
		t.Fatalf("conflict: %d", conflict.Code)
	}
	svc.Close()
	svc = persistent(t, root, model.URL)
	defer svc.Close()
	entry, err := svc.WorldBookEntry(context.Background(), story, "current", "", 2)
	if err != nil || entry.Content != "守卫知道北门暗道。" || svc.Memory().TurnID != 0 {
		t.Fatalf("restart: %+v %v", entry, err)
	}
	if _, err = svc.SendActionRequest(context.Background(), request(svc, "lore-create-turn", "我询问守卫")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(system, entry.Content) {
		t.Fatal("new lore did not reach model")
	}
	if err = svc.RestartStory(); err != nil {
		t.Fatal(err)
	}
	handler = studio.NewServer(svc).Handler()
	if stale := post(); stale.Code != 409 {
		t.Fatalf("old story write: %d", stale.Code)
	}
}
