package studio_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/studio"
)

func workspace(t *testing.T, root, legacy string) *studio.Service {
	t.Helper()
	s, err := studio.NewProjectService(studio.LLMConfig{}, nil, root, legacy, filepath.Join(filepath.Dir(legacy), "worldbooks"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestWorkspaceLeavesJSONLAlone(t *testing.T) {
	base := t.TempDir()
	legacy := filepath.Join(base, "stories")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(legacy, "story.jsonl")
	original := []byte("old save\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	svc := workspace(t, filepath.Join(base, "projects"), legacy)
	if svc.GetSession().HasCard {
		t.Fatal("unexpected old card")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("changed old save", err)
	}
}

func TestWorkspaceRejectsCardUploadFromOldStory(t *testing.T) {
	base := t.TempDir()
	s := workspace(t, filepath.Join(base, "projects"), filepath.Join(base, "stories"))
	_, _ = s.LoadCard("a.json", []byte(memoryCard))
	before := s.GetSession()
	if err := s.RestartStory(); err != nil {
		t.Fatal(err)
	}
	current := s.GetSession()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("project_id", before.Project.ID)
	_ = form.WriteField("story_id", before.Memory.StoryID)
	_ = form.WriteField("expected_turn_id", "0")
	file, _ := form.CreateFormFile("card", "late.json")
	_, _ = file.Write([]byte(`{"name":"迟到换卡"}`))
	form.Close()
	req := httptest.NewRequest("POST", "/api/card/upload", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	studio.NewServer(s).Handler().ServeHTTP(rec, req)
	if rec.Code != 409 || s.Memory().StoryID != current.Memory.StoryID || s.GetSession().Card.Name != "柳寒衣" {
		t.Fatalf("stale upload replaced story: %d", rec.Code)
	}
}

func TestWorkspaceMigratesAndIsolatesDocumentsAndStory(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	legacy := filepath.Join(base, "stories")
	root := filepath.Join(base, "projects")
	journal, err := storymemory.Open(legacy)
	if err != nil {
		t.Fatal(err)
	}
	parsedService := studio.NewService(studio.LLMConfig{}, nil)
	_, _ = parsedService.LoadCard("c.json", []byte(memoryCard))
	// Create a genuine old save through the existing public service.
	journal.Close()
	old := persistent(t, legacy, "http://unused")
	_, _ = old.LoadCard("c.json", []byte(memoryCard))
	old.Close()
	journal, err = storymemory.Open(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err = journal.Commit(journal.Snapshot().Revision, studio.Turn{ID: 1, RequestID: "old", PlayerInput: "前进", ModelOutput: "来到后山", StateChanges: []storymemory.Change{{Kind: "location", Value: "后山"}}}); err != nil {
		t.Fatal(err)
	}
	previous := journal.Snapshot()
	journal.Close()
	bytesBefore, _ := os.ReadFile(filepath.Join(legacy, "story.db"))
	s := workspace(t, root, legacy)
	a, err := s.Project(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.Memory().StoryID != previous.Session.StoryID || s.Memory().State.Location != "后山" || s.Memory().TurnID != 1 {
		t.Fatal("old story lost")
	}
	bytesAfter, _ := os.ReadFile(filepath.Join(legacy, "story.db"))
	if string(bytesBefore) != string(bytesAfter) {
		t.Fatal("migration changed original")
	}
	fields := a.Fields
	fields.Outline = "寻找玉佩"
	fields.Characters = []project.Character{{Name: "小雨", Description: "守门人"}}
	fields.Chapters = []project.Chapter{{ID: "ch1", Title: "第一章", Content: "手写章节，主角还未实际进城"}}
	if _, err = s.SaveProject(ctx, a.ID, a.Revision, fields); err != nil {
		t.Fatal(err)
	}
	bID := "p_33333333333333333333333333333333"
	if _, err = s.CreateProject(ctx, a.ID, bID, "作品乙"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.OpenProject(ctx, a.ID, bID); err != nil {
		t.Fatal(err)
	}
	b, _ := s.Project(ctx)
	if b.Outline != "" || len(b.Chapters) != 0 || s.GetSession().HasCard {
		t.Fatal("project leaked")
	}
	_, _ = s.LoadCard("new.json", []byte(`{"name":"另一角色"}`))
	bStory := s.Memory().StoryID
	if _, err = s.OpenProject(ctx, bID, a.ID); err != nil {
		t.Fatal(err)
	}
	a, _ = s.Project(ctx)
	if a.Outline != "寻找玉佩" || a.PrimaryCharacter.Name != "柳寒衣" || s.Memory().State.Location != "后山" {
		t.Fatal("switch lost content")
	}
	if err = s.RestartStory(); err != nil {
		t.Fatal(err)
	}
	aAfter, _ := s.Project(ctx)
	if !reflect.DeepEqual(aAfter.Chapters, a.Chapters) || aAfter.Outline != a.Outline || s.Memory().TurnID != 0 {
		t.Fatal("restart deleted project assets")
	}
	s.Close()
	s = workspace(t, root, legacy)
	if s.GetSession().Project.ID != a.ID {
		t.Fatal("selection lost on restart")
	}
	if _, err = s.OpenProject(ctx, a.ID, bID); err != nil {
		t.Fatal(err)
	}
	if s.Memory().StoryID != bStory {
		t.Fatal("other story not restored")
	}
}
