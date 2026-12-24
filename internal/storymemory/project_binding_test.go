package storymemory

import (
	"context"
	"strings"
	"testing"
)

func TestProjectBookBindingPreservesFactsAndRecovers(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	startTestStory(t, s)
	if err = s.Commit(s.Snapshot().Revision, Turn{ID: 1, RequestID: "a", PlayerInput: "走", ModelOutput: "到后山", StateChanges: []Change{{Kind: "location", Value: "后山"}}}); err != nil {
		t.Fatal(err)
	}
	binding := Binding{Root: t.TempDir(), BookID: "wb_" + strings.Repeat("a", 64)}
	if err = s.SetWorldBook(context.Background(), s.Snapshot().Revision, binding); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	snap := s.Snapshot()
	if snap.State.Location != "后山" || len(snap.Turns) != 1 || snap.Session.StoryID != "story-1" || snap.Session.WorldBookID != binding.BookID {
		t.Fatal("binding replaced story")
	}
}
