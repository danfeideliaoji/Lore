package storymemory

import (
	"context"
	"errors"
	"testing"
)

func TestManualStateEditPersistsAndChecksVersion(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	startTestStory(t, s)
	schema := StateSchema{Fields: []StateField{{Scope: "actor", Name: "体力", Type: "number"}}}
	if err := s.UpdateStateSchema(context.Background(), s.Snapshot().Revision, schema); err != nil {
		t.Fatal(err)
	}
	rev := s.Snapshot().Revision
	change := Change{Kind: "actor_field", Actor: "柳寒衣", Key: "体力", Value: `80`}
	if err := s.SetStateField(context.Background(), rev, change); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStateField(context.Background(), rev, change); err != nil {
		t.Fatalf("exact retry: %v", err)
	}
	if s.Snapshot().Revision != rev+1 {
		t.Fatal("retry appended event")
	}
	change.Value = `70`
	if err := s.SetStateField(context.Background(), rev, change); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale write: %v", err)
	}
	change.Value = `"bad"`
	if err := s.SetStateField(context.Background(), s.Snapshot().Revision, change); err == nil {
		t.Fatal("invalid value accepted")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := string(s.Snapshot().State.ActorFields["柳寒衣"]["体力"]); got != "80" {
		t.Fatalf("recovered %q", got)
	}
}
