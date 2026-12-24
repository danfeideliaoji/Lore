package storymemory

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

func TestBranchPathsAndReplay(t *testing.T) {
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	s, err := Open(root)
	check(err)
	defer func() { s.Close() }()
	startTestStory(t, s)
	rev := func() uint64 { return s.Snapshot().Revision }
	change := func(c BranchChange) { t.Helper(); check(s.ChangeBranch(ctx, rev(), c)) }
	commit := func(n int, place string) {
		plan := "探索" + place
		check(s.Commit(rev(), Turn{ID: n, RequestID: place, PlayerInput: place, ModelOutput: place, Plan: &plan, Execution: &TurnExecution{Mode: "agent", ModelCalls: 1}, StateChanges: []Change{{Kind: "location", Value: place}}}))
	}
	commit(1, "山脚")
	check(s.Summarize(rev(), 1, "出发"))
	commit(2, "岔路")
	check(s.UpdateCharacter(ctx, rev(), CharacterFields{Name: "后来的人物"}))
	commit(3, "山顶")
	check(s.Summarize(rev(), 3, "到山顶"))
	main := s.Snapshot()
	change(BranchChange{Op: "fork", ID: "river", Name: "水路", Turn: 2})
	snap := s.Snapshot()
	if snap.State.Location != "岔路" || snap.Summary.Text != "出发" || snap.Plan != "探索岔路" || snap.Session.Card.Character.Name != "柳寒衣" || len(snap.Turns) != 2 {
		t.Fatalf("future leaked: %+v", snap)
	}
	commit(3, "码头")
	check(s.Summarize(rev(), 3, "到码头"))
	river := s.Snapshot()
	change(BranchChange{Op: "fork", ID: "boat", Name: "小船", Turn: 3})
	if s.Snapshot().Summary.Text != "到码头" {
		t.Fatal("latest checkpoint lost")
	}
	commit(4, "船舱")
	change(BranchChange{Op: "fork", ID: "village", Name: "回村", Turn: 0})
	if snap = s.Snapshot(); len(snap.Turns) != 0 || snap.Summary.Text != "" || snap.Plan != "" || snap.State.Location != "" {
		t.Fatal("opening not restored")
	}
	_, lines := s.Branches()
	if lines[2].ParentID != "river" || lines[3].ParentID != "story-1" {
		t.Fatal(lines)
	}
	for _, bad := range []BranchChange{{Op: "delete", ID: "river"}, {Op: "delete", ID: "story-1"}, {Op: "delete", ID: "village"}, {Op: "switch", ID: "none"}, {Op: "fork", ID: "past", Name: "超出", Turn: 1}, {Op: "rename", ID: "village", Name: "水路"}} {
		r := rev()
		if !errors.Is(s.ChangeBranch(ctx, r, bad), ErrBranch) || r != rev() {
			t.Fatal(bad)
		}
	}
	change(BranchChange{Op: "switch", ID: "story-1"})
	assertSame := func(want Snapshot) {
		t.Helper()
		got := s.Snapshot()
		want.Revision = got.Revision
		if !reflect.DeepEqual(want, got) {
			t.Fatalf("different path: %+v", got)
		}
	}
	assertSame(main)
	change(BranchChange{Op: "rename", ID: "river", Name: "过江"})
	change(BranchChange{Op: "delete", ID: "boat"})
	change(BranchChange{Op: "switch", ID: "river"})
	check(s.Close())
	s, err = Open(root)
	check(err)
	assertSame(river)
	_, lines = s.Branches()
	if len(lines) != 3 || lines[1].Name != "过江" {
		t.Fatal(lines)
	}
	portable, err := s.ExportStory(ctx)
	check(err)
	dest, err := Open(t.TempDir())
	check(err)
	defer dest.Close()
	check(dest.RestoreStory(ctx, portable, "river", "", ""))
	got := dest.Snapshot()
	river.Revision = got.Revision
	if !reflect.DeepEqual(got, river) {
		t.Fatalf("export mixed branches: %+v", got)
	}
	change(BranchChange{Op: "switch", ID: "story-1"})
	assertSame(main)
	startTestStory(t, s)
	if _, lines = s.Branches(); len(lines) != 1 || lines[0].TurnCount != 0 {
		t.Fatal(lines)
	}
}

func TestBranchBeforeLegacyCleanup(t *testing.T) {
	ctx := context.Background()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	startTestStory(t, s)
	for i, name := range []string{"旧屋", "花园"} {
		turn := Turn{ID: i + 1, RequestID: name, PlayerInput: name, ModelOutput: name, StateChanges: []Change{{Kind: "knowledge", Actor: "甲", Key: "灯", Value: name}, {Kind: "location", Value: name}}}
		if err = s.Commit(s.Snapshot().Revision, turn); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.ClearKnowledge(ctx, s.Snapshot().Revision); err != nil {
		t.Fatal(err)
	}
	c := BranchChange{Op: "fork", ID: "early", Name: "回头", Turn: 1}
	rev := s.Snapshot().Revision
	if err = s.ChangeBranch(ctx, rev, c); err != nil {
		t.Fatal(err)
	}
	if err = s.ChangeBranch(ctx, rev, c); !errors.Is(err, ErrConflict) {
		t.Fatal("stale change", err)
	}
	if got := s.Snapshot().State; len(got.Knowledge) != 0 || got.Location != "旧屋" {
		t.Fatal("retired knowledge restored", got)
	}
	p, err := s.ExportStory(ctx)
	if err != nil || len(p.Events) != 2 || p.Events[1].Kind != "clear_knowledge" {
		t.Fatal("cleanup missing from export", err)
	}
}

func TestBranchCommitUnknown(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	startTestStory(t, s)
	rev, before := s.Branches()
	s.commit = func(tx *sql.Tx) error {
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return errors.New("lost confirmation")
	}
	err = s.ChangeBranch(context.Background(), rev, BranchChange{Op: "fork", ID: "new", Name: "另一条线"})
	if !errors.Is(err, ErrCommitUnknown) {
		t.Fatal(err)
	}
	if r, lines := s.Branches(); r != rev || !reflect.DeepEqual(before, lines) {
		t.Fatal("published unconfirmed fork")
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if r, lines := reopened.Branches(); r != rev+1 || len(lines) != 2 || reopened.Snapshot().Session.StoryID != "new" {
		t.Fatal("committed fork not recovered")
	}
}
