package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestDeleteCurrentProjectHTTPRecoversAndRetriesWithoutResurrection(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	root, legacy := filepath.Join(base, "projects"), filepath.Join(base, "stories")
	s := workspace(t, root, legacy)
	if _, err := s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	old, err := s.Project(ctx)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(root, old.ID, "stories", "story.db"))
	if err != nil {
		t.Fatal(err)
	}
	post := func(story, rev string) int {
		data, _ := json.Marshal(map[string]any{"project_id": old.ID, "story_id": story, "revision": rev, "expected_turn_id": 0})
		rec := httptest.NewRecorder()
		studio.NewServer(s).Handler().ServeHTTP(rec, httptest.NewRequest("DELETE", "/api/project", bytes.NewReader(data)))
		return rec.Code
	}
	for _, invalid := range []struct{ story, rev string }{{"old-story", old.Revision}, {old.Memory.StoryID, "stale"}} {
		if code := post(invalid.story, invalid.rev); code != 409 {
			t.Fatalf("stale delete: %d", code)
		}
		if s.GetSession().Project.ID != old.ID {
			t.Fatal("stale request changed project")
		}
	}
	if code := post(old.Memory.StoryID, old.Revision); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	current := s.GetSession()
	if current.Project.ID == old.ID || current.HasCard || current.Project.Title != "新作品" {
		t.Fatalf("bad replacement: %#v", current)
	}
	archived, err := os.ReadFile(filepath.Join(root, ".trash", old.ID, "stories", "story.db"))
	if err != nil || !bytes.Equal(original, archived) {
		t.Fatal("story changed or lost", err)
	}
	if code := post(old.Memory.StoryID, old.Revision); code != 200 {
		t.Fatalf("retry: %d", code)
	}
	if s.GetSession().Project.ID != current.Project.ID {
		t.Fatal("retry created another replacement")
	}
	s.Close()
	s = workspace(t, root, legacy)
	if s.GetSession().Project.ID != current.Project.ID || s.GetSession().HasCard {
		t.Fatal("deleted card returned after restart")
	}
	catalog, err := s.Projects(ctx)
	if err != nil || len(catalog.Items) != 1 {
		t.Fatal(catalog, err)
	}
}

func TestDeleteRejectsBusyAndOldTurnThenSelectsExistingWork(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		memoryCompletion(w, `{"narrative":"你站在门前，等待回应。","state_changes":[]}`)
	}))
	defer upstream.Close()
	defer unblock()
	base := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, err := studio.NewProjectService(studio.LLMConfig{APIBase: upstream.URL, Model: "mock", APIKey: "test"}, nil, filepath.Join(base, "projects"), filepath.Join(base, "stories"), filepath.Join(base, "worldbooks"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	old, err := s.Project(ctx)
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateProject(ctx, old.ID, "p_33333333333333333333333333333333", "另一个作品")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := s.SendActionRequest(ctx, request(s, "busy-delete", "继续等待")); done <- err }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("model request did not start")
	}
	post := func(turn int) int {
		data, _ := json.Marshal(map[string]any{"project_id": old.ID, "story_id": old.Memory.StoryID, "revision": old.Revision, "expected_turn_id": turn})
		rec := httptest.NewRecorder()
		studio.NewServer(s).Handler().ServeHTTP(rec, httptest.NewRequest("DELETE", "/api/project", bytes.NewReader(data)))
		return rec.Code
	}
	if code := post(0); code != 409 {
		t.Fatalf("busy delete: %d", code)
	}
	unblock()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if code := post(0); code != 409 {
		t.Fatalf("stale turn delete: %d", code)
	}
	if code := post(1); code != 200 {
		t.Fatalf("confirmed turn delete: %d", code)
	}
	if s.GetSession().Project.ID != other.ID {
		t.Fatal("existing replacement not selected")
	}
}
