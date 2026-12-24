package storymemory

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestBindingPreservesStoryAndReplays(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	startTestStory(t, s)
	if err = s.Commit(s.Snapshot().Revision, Turn{ID: 1, RequestID: "a", PlayerInput: "a", ModelOutput: "b", StateChanges: []Change{{Kind: "inventory", Key: "钥匙", Value: "柳寒衣"}}}); err != nil {
		t.Fatal(err)
	}
	book := Binding{Root: "local-books", BookID: "wb_" + strings.Repeat("a", 64)}
	if err = s.BindWorldBook(context.Background(), s.Snapshot().Revision, book); err != nil {
		t.Fatal(err)
	}
	if err = s.BindWorldBook(context.Background(), s.Snapshot().Revision, Binding{Root: "other", BookID: book.BookID}); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	snap := s.Snapshot()
	if snap.Session.StoryID != "story-1" || len(snap.Turns) != 1 || snap.State.Inventory["钥匙"] != "柳寒衣" || snap.Session.WorldBookRoot != book.Root || snap.Session.WorldBookID != book.BookID {
		t.Fatal("binding discarded story")
	}
}
