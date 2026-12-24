package storymemory

import (
	"context"
	"testing"
)

func TestStateSchemaJournalAndTypedChanges(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	startTestStory(t, s)
	schema := StateSchema{Fields: []StateField{{Scope: "actor", Name: "体力", Type: "number"}, {Scope: "world", Name: "天气", Type: "string"}}}
	if err := s.UpdateStateSchema(context.Background(), s.Snapshot().Revision, schema); err != nil {
		t.Fatal(err)
	}
	turn := Turn{ID: 1, RequestID: "typed", PlayerInput: "出门", ModelOutput: "柳寒衣体力为 80，天正下雨。", StateChanges: []Change{{Kind: "actor_field", Actor: "柳寒衣", Key: "体力", Value: `80`, SourceTurn: 1}, {Kind: "world_field", Key: "天气", Value: `"雨"`, SourceTurn: 1}}}
	if err := s.Commit(s.Snapshot().Revision, turn); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateStateSchema(context.Background(), s.Snapshot().Revision, StateSchema{}); err == nil {
		t.Fatal("schema change lost existing values")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	snap := s.Snapshot()
	if snap.State.Schema == nil || string(snap.State.ActorFields["柳寒衣"]["体力"]) != `80` || string(snap.State.WorldFields["天气"]) != `"雨"` {
		t.Fatalf("recovery: %+v", snap.State)
	}
	bad := Turn{ID: 2, RequestID: "bad", PlayerInput: "走", ModelOutput: "体力为坏值。", StateChanges: []Change{{Kind: "actor_field", Actor: "柳寒衣", Key: "体力", Value: `"坏值"`, SourceTurn: 2}}}
	if err := s.Commit(snap.Revision, bad); err == nil {
		t.Fatal("accepted invalid typed value")
	}
}
