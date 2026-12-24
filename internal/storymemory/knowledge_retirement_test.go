package storymemory

import (
	"context"
	"testing"
)

func TestClearKnowledgePersistsWithoutChangingOtherStateOrTurns(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	startTestStory(t, s)
	turn := Turn{ID: 1, RequestID: "known", PlayerInput: "查看", ModelOutput: "甲见到灯。", StateChanges: []Change{{Kind: "knowledge", Actor: "甲", Key: "灯", Value: "已看到"}, {Kind: "location", Value: "茶棚"}}}
	if err = s.Commit(s.Snapshot().Revision, turn); err != nil {
		t.Fatal(err)
	}
	if err = s.ClearKnowledge(context.Background(), s.Snapshot().Revision); err != nil {
		t.Fatal(err)
	}
	before := s.Snapshot()
	if len(before.State.Knowledge) != 0 || before.State.Location != "茶棚" || len(before.Turns) != 1 || len(before.State.SourceTurns) != 1 {
		t.Fatalf("unexpected cleared state: %+v", before)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	after := s.Snapshot()
	if len(after.State.Knowledge) != 0 || after.State.Location != "茶棚" || len(after.Turns) != 1 || len(after.State.SourceTurns) != 1 {
		t.Fatalf("replay lost data: %+v", after)
	}
}
