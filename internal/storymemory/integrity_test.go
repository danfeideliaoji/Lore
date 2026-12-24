package storymemory

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestJournalRejectsVersionSequenceAndDomainTampering(t *testing.T) {
	for _, name := range []string{"version", "sequence", "previous", "domain", "unknown-field"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			s, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			startTestStory(t, s)
			data := firstRecord(t, s)
			var r record
			if err = json.Unmarshal(data, &r); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "version":
				r.Version = 99
			case "sequence":
				r.Sequence = 4
			case "previous":
				r.Previous = "wrong"
			case "domain":
				r.Event.Session.Card.Character.Name = ""
			}
			r.Hash = digest(r.signedRecord)
			data, _ = json.Marshal(r)
			if name == "unknown-field" {
				data = append(data[:len(data)-1], []byte(`,"extra":true}`)...)
			}
			if _, err = s.db.Exec("UPDATE story_events SET record=? WHERE sequence=1", data); err != nil {
				t.Fatal(err)
			}
			s.Close()
			for i := 0; i < 2; i++ {
				if s, err = Open(root); err == nil {
					s.Close()
					t.Fatal("invalid record accepted")
				} else if strings.Contains(err.Error(), "already in use") {
					t.Fatal("failed recovery retained lock")
				}
			}
		})
	}
}

func TestStateChangesAtomicCapacityDeletionAndProvenance(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	startTestStory(t, s)
	rev := s.Snapshot().Revision
	if err = s.Commit(rev, Turn{ID: 1, RequestID: "bad", PlayerInput: "a", ModelOutput: "b", StateChanges: []Change{{Kind: "inventory", Key: "钥匙", Value: "主角"}, {Kind: "unknown", Value: "invalid"}}}); err == nil {
		t.Fatal("invalid change accepted")
	}
	if s.Snapshot().Revision != rev || len(s.Snapshot().State.Inventory) != 0 {
		t.Fatal("partial state applied")
	}
	turn := Turn{ID: 1, RequestID: "good", PlayerInput: "a", ModelOutput: "b", MatchedLore: []MatchedLore{{MatchedKeys: []string{"key"}}}, StateChanges: []Change{{Kind: "inventory", Key: "钥匙", Value: "主角"}}}
	if err = s.Commit(rev, turn); err != nil {
		t.Fatal(err)
	}
	turn.StateChanges[0].Value = "external"
	snap := s.Snapshot()
	snap.Turns[0].MatchedLore[0].MatchedKeys[0] = "external"
	if s.Snapshot().State.Inventory["钥匙"] != "主角" || s.Snapshot().Turns[0].MatchedLore[0].MatchedKeys[0] != "key" {
		t.Fatal("aliased stored data")
	}
	state := s.Snapshot().State
	next, err := ApplyChanges(state, []Change{{Kind: "inventory", Key: "钥匙", Value: "", SourceTurn: 2}})
	if err != nil || len(next.Inventory) != 0 || len(next.SourceTurns) != 0 || state.Inventory["钥匙"] != "主角" {
		t.Fatal("deletion/provenance mutated source")
	}
	for i := 0; i < 128; i++ {
		state.Inventory[fmt.Sprint(i)] = "x"
	}
	if _, err = ApplyChanges(state, []Change{{Kind: "goal", Key: "too-many", Value: "x"}}); err == nil {
		t.Fatal("unbounded state accepted")
	}
}

func TestJournalConcurrentVersionConflictAndLimits(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	startTestStory(t, s)
	rev := s.Snapshot().Revision
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results <- s.Commit(rev, Turn{ID: 1, RequestID: fmt.Sprint(i), PlayerInput: "a", ModelOutput: "b"})
		}(i)
	}
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, ErrConflict) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 || len(s.Snapshot().Turns) != 1 {
		t.Fatal("both concurrent writers committed")
	}
	if err = s.Summarize(s.Snapshot().Revision, 1, "summary"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err = s.Summarize(s.Snapshot().Revision, 1, "summary"); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed: %v", err)
	}
}
