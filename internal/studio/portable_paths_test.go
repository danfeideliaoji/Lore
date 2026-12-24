package studio

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

func TestProjectWorksAfterRelocation(t *testing.T) {
	ctx := context.Background()
	parent := t.TempDir()
	base := filepath.Join(parent, "old")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	open := func() *Service {
		t.Helper()
		s, err := NewProjectService(LLMConfig{}, nil, filepath.Join(base, "projects"), filepath.Join(base, "stories"), filepath.Join(base, "worldbooks"))
		check(err)
		t.Cleanup(func() { s.Close() })
		return s
	}
	s := open()
	_, err := s.LoadCard(filepath.Join(base, "downloads", "card.json"), []byte(`{"data":{"name":"旅人","character_book":{"name":"旧书","entries":[{"keys":["桥"],"content":"木桥"}]}}}`))
	check(err)
	id := s.projectID
	story := s.Memory().StoryID
	embedded := s.journal.Snapshot().Session
	if embedded.FileName != "card.json" || embedded.WorldBookRoot != "worldbooks" {
		t.Errorf("nonportable source: %q, %q", embedded.FileName, embedded.WorldBookRoot)
	}
	public, err := worldbook.NewStore(filepath.Join(base, "worldbooks"))
	check(err)
	book, err := public.ImportJSON(ctx, "book.json", []byte(`{"name":"新书","entries":[{"keys":["桥"],"content":"石桥"}]}`))
	check(err)
	_, err = s.BindProjectBook(ctx, id, book.BookID)
	check(err)
	entry, err := s.WorldBookEntry(ctx, story, "current", "", 0)
	check(err)
	entry.Content = "搬家前的私有编辑"
	_, err = s.SaveWorldBookEntry(ctx, story, "current", "", 0, entry.Revision, entry.EntryFields)
	check(err)
	check(s.Close())
	moved := filepath.Join(parent, "新位置 #1", "projects")
	check(os.MkdirAll(moved, 0700))
	check(os.Rename(filepath.Join(base, "projects", id), filepath.Join(moved, id)))
	base = filepath.Dir(moved)
	s = open()
	if s.projectID != id || s.Memory().StoryID != story {
		t.Fatal("identity changed")
	}
	entry, err = s.WorldBookEntry(ctx, story, "current", "", 0)
	check(err)
	if entry.Content != "搬家前的私有编辑" || s.journal.Snapshot().Session.WorldBookRoot != "worldbooks" {
		t.Fatal("lost local book binding")
	}
	entry.Content = "搬家后的私有编辑"
	_, err = s.SaveWorldBookEntry(ctx, story, "current", "", 0, entry.Revision, entry.EntryFields)
	check(err)
	check(s.RestartStory())
	check(s.Close())
	snap, err := storymemory.ReadSnapshot(filepath.Join(moved, id, "stories"))
	check(err)
	if snap.Session.WorldBookRoot != "worldbooks" || snap.Session.FileName != "card.json" {
		t.Fatal("restart persisted machine paths")
	}
	s = open()
	entry, err = s.WorldBookEntry(ctx, s.Memory().StoryID, "current", "", 0)
	check(err)
	if entry.Content != "搬家后的私有编辑" {
		t.Fatal("lost edit")
	}
}
