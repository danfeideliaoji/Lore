package storymemory

import (
	"context"
	"fmt"
)

// SetStateField records a user-authored value without rewriting a turn. An
// exact retry is acknowledged when the requested value is already current.
func (s *Store) SetStateField(ctx context.Context, expected uint64, change Change) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(ctx); err != nil {
		return err
	}
	if s.snapshot.Session == nil || change.SourceTurn != 0 || (change.Kind != "world_field" && change.Kind != "actor_field") {
		return fmt.Errorf("invalid manual state edit")
	}
	if _, err := ApplyChanges(s.snapshot.State, []Change{change}); err != nil {
		return err
	}
	var current string
	if change.Kind == "world_field" {
		current = string(s.snapshot.State.WorldFields[change.Key])
	} else {
		current = string(s.snapshot.State.ActorFields[change.Actor][change.Key])
	}
	if current == change.Value {
		return nil
	}
	return s.append(ctx, expected, event{Kind: "state_edit", StateEdit: &change})
}
