package studio

import (
	"context"
	"errors"
	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectContextManualChaptersAndPrivateWorldBook(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	source, _ := worldbook.NewStore(filepath.Join(base, "worldbooks"))
	book, err := source.ImportJSON(ctx, "b.json", []byte(`{"entries":[{"name":"门","keys":["门"],"content":"人工设定"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var system string
	client := modelClient(func(req ChatCompletionRequest) string {
		system = req.Messages[0].Content
		return `{"narrative":"看向后山，等待回应。","state_changes":[]}`
	})
	s, err := NewProjectService(LLMConfig{APIBase: "http://model.invalid", Model: "mock", APIKey: "synthetic"}, client, filepath.Join(base, "projects"), filepath.Join(base, "stories"), source.Root())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, _ = s.LoadCard("c.json", []byte(`{"name":"主角"}`))
	doc, _ := s.Project(ctx)
	f := doc.Fields
	f.Outline = "寻找失落玉佩"
	f.Characters = []project.Character{{Name: "小雨", Description: "守门人"}}
	f.Chapters = []project.Chapter{{ID: "c1", Title: "章节", Content: "手写秘密正文不应当作事实"}}
	if _, err = s.SaveProject(ctx, doc.ID, doc.Revision, f); err != nil {
		t.Fatal(err)
	}
	story := s.Memory().StoryID
	if _, err = s.BindProjectBook(ctx, doc.ID, book.BookID); err != nil {
		t.Fatal(err)
	}
	if s.Memory().StoryID != story {
		t.Fatal("setting binding reset story")
	}
	entry, _ := s.WorldBookEntry(ctx, story, "current", "", 0)
	entry.Content = "仅当前作品修改"
	if _, err = s.SaveWorldBookEntry(ctx, story, "current", "", 0, entry.Revision, entry.EntryFields); err != nil {
		t.Fatal(err)
	}
	original, _ := source.ReadEntry(ctx, book.BookID, 0)
	if original.Content != "人工设定" {
		t.Fatal("public source changed")
	}
	if _, err = s.SendAction(ctx, "问门的位置"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(system, "寻找失落玉佩") || !strings.Contains(system, "小雨") || !strings.Contains(system, "仅当前作品修改") || strings.Contains(system, "手写秘密正文") {
		t.Fatal("incorrect project exposure")
	}
	if s.Memory().State.Location != "" {
		t.Fatal("handwritten assets changed confirmed state")
	}
}

func TestProjectSwitchAndEditingBlockedDuringGeneration(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	client := modelClient(func(ChatCompletionRequest) string {
		close(entered)
		<-release
		return `{"narrative":"等待","state_changes":[]}`
	})
	base := t.TempDir()
	s, err := NewProjectService(LLMConfig{APIBase: "http://model.invalid", Model: "mock", APIKey: "synthetic"}, client, filepath.Join(base, "projects"), filepath.Join(base, "stories"), filepath.Join(base, "books"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, _ = s.LoadCard("c.json", []byte(`{"name":"主角"}`))
	doc, _ := s.Project(context.Background())
	b := "p_44444444444444444444444444444444"
	_, _ = s.CreateProject(context.Background(), doc.ID, b, "乙")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := s.SendAction(ctx, "继续"); done <- err }()
	<-entered
	if _, err = s.OpenProject(context.Background(), doc.ID, b); !errors.Is(err, ErrBusy) {
		t.Fatal("switched during generation", err)
	}
	if _, err = s.SaveProject(context.Background(), doc.ID, doc.Revision, doc.Fields); !errors.Is(err, ErrBusy) {
		t.Fatal("edited during generation", err)
	}
	cancel()
	close(release)
	if err = <-done; err == nil || s.Memory().TurnID != 0 {
		t.Fatal("canceled generation committed", err)
	}
}
