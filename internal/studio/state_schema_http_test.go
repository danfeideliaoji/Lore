package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestStateSchemaHTTPVersionRetryAndRestart(t *testing.T) {
	base := t.TempDir()
	root, legacy := filepath.Join(base, "projects"), filepath.Join(base, "stories")
	s := workspace(t, root, legacy)
	if _, err := s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	state := s.GetSession()
	identity := url.Values{"project_id": {state.Project.ID}, "story_id": {state.Memory.StoryID}}
	get := func() studio.StateSchemaDocument {
		t.Helper()
		r := httptest.NewRecorder()
		studio.NewServer(s).Handler().ServeHTTP(r, httptest.NewRequest("GET", "/api/story/state-schema?"+identity.Encode(), nil))
		if r.Code != 200 {
			t.Fatalf("get: %d %s", r.Code, r.Body)
		}
		var doc studio.StateSchemaDocument
		if err := json.Unmarshal(r.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	put := func(doc studio.StateSchemaDocument) int {
		data, _ := json.Marshal(doc)
		r := httptest.NewRecorder()
		studio.NewServer(s).Handler().ServeHTTP(r, httptest.NewRequest("PUT", "/api/story/state-schema", bytes.NewReader(data)))
		return r.Code
	}
	doc := get()
	doc.Schema.Fields = []storymemory.StateField{{Scope: "actor", Name: "体力", Type: "number"}}
	if code := put(doc); code != 200 {
		t.Fatalf("save: %d", code)
	}
	saved := get()
	if code := put(doc); code != 200 || get().Revision != saved.Revision {
		t.Fatal("retry was not idempotent")
	}
	stale := doc
	stale.Schema.Fields = []storymemory.StateField{{Scope: "world", Name: "天气", Type: "string"}}
	if code := put(stale); code != 409 {
		t.Fatalf("stale: %d", code)
	}
	s.Close()
	s = workspace(t, root, legacy)
	defer s.Close()
	if got := get(); len(got.Schema.Fields) != 1 || got.Schema.Fields[0].Name != "体力" {
		t.Fatalf("restart: %+v", got)
	}
}

func TestStateSchemaModelTurnAndRecovery(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		data, _ := json.Marshal(payload)
		if !strings.Contains(string(data), "体力") {
			t.Error("schema missing from model context")
		}
		if !strings.Contains(string(data), "75") {
			t.Error("manual initial value missing from model context")
		}
		agentReply(w, "柳寒衣体力降到了八十。", `{"state_changes":[{"kind":"actor_field","actor":"柳寒衣","key":"体力","value":"80","evidence":"体力降到了八十"}]}`)
	}))
	defer model.Close()
	base := t.TempDir()
	root, legacy := filepath.Join(base, "projects"), filepath.Join(base, "stories")
	s := workspace(t, root, legacy)
	off := false
	if err := s.ConfigureModelAndTurn(model.URL, "mock", "synthetic", false, &off, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	state := s.GetSession()
	doc, err := s.StateSchemaDocument(context.Background(), state.Project.ID, state.Memory.StoryID)
	if err != nil {
		t.Fatal(err)
	}
	doc.Schema.Fields = []storymemory.StateField{{Scope: "actor", Name: "体力", Type: "number"}}
	if _, err = s.SaveStateSchema(context.Background(), doc); err != nil {
		t.Fatal(err)
	}
	valueDoc, err := s.StateValueDocument(context.Background(), state.Project.ID, state.Memory.StoryID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveStateValue(context.Background(), valueDoc, storymemory.Change{Kind: "actor_field", Actor: "柳寒衣", Key: "体力", Value: "75"}); err != nil {
		t.Fatal(err)
	}
	req := request(s, "typed-turn", "继续走")
	if _, err = s.SendActionRequest(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if string(s.Memory().State.ActorFields["柳寒衣"]["体力"]) != "80" {
		t.Fatal("missing committed field")
	}
	s.Close()
	s = workspace(t, root, legacy)
	defer s.Close()
	if string(s.Memory().State.ActorFields["柳寒衣"]["体力"]) != "80" {
		t.Fatal("field missing after restart")
	}
	if _, err = s.SendActionRequest(context.Background(), req); err != nil {
		t.Fatalf("confirmed retry: %v", err)
	}
}

func TestManualStateValueHTTPConflictAndRestart(t *testing.T) {
	base := t.TempDir()
	root, legacy := filepath.Join(base, "projects"), filepath.Join(base, "stories")
	s := workspace(t, root, legacy)
	if _, err := s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	session := s.GetSession()
	schema, err := s.StateSchemaDocument(ctx, session.Project.ID, session.Memory.StoryID)
	if err != nil {
		t.Fatal(err)
	}
	schema.Schema.Fields = []storymemory.StateField{{Scope: "actor", Name: "体力", Type: "number"}}
	if _, err = s.SaveStateSchema(ctx, schema); err != nil {
		t.Fatal(err)
	}
	doc, err := s.StateValueDocument(ctx, session.Project.ID, session.Memory.StoryID)
	if err != nil {
		t.Fatal(err)
	}
	change := storymemory.Change{Kind: "actor_field", Actor: "柳寒衣", Key: "体力", Value: "80"}
	updated, err := s.SaveStateValue(ctx, doc, change)
	if err != nil {
		t.Fatal(err)
	}
	if string(updated.State.ActorFields["柳寒衣"]["体力"]) != "80" {
		t.Fatal("missing value")
	}
	change.Value = "70"
	if _, err = s.SaveStateValue(ctx, doc, change); err == nil {
		t.Fatal("stale version accepted")
	}
	s.Close()
	s = workspace(t, root, legacy)
	defer s.Close()
	if string(s.Memory().State.ActorFields["柳寒衣"]["体力"]) != "80" {
		t.Fatal("value missing after restart")
	}
}
