package storymemory

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDirectorNoteBoundedAndSnapshotIsolated(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	startTestStory(t, s)
	turn := Turn{ID: 1, RequestID: "director", PlayerInput: "行动", ModelOutput: "回应", Director: &DirectorNote{Intent: "询问", Goal: "回应", Threads: []string{"后山"}, Checked: true}}
	bad := turn
	note := *turn.Director
	note.Goal = strings.Repeat("字", 241)
	bad.Director = &note
	if err = s.Commit(s.Snapshot().Revision, bad); err == nil {
		t.Fatal("unbounded director saved")
	}
	if err = s.Commit(s.Snapshot().Revision, turn); err != nil {
		t.Fatal(err)
	}
	copy := s.Snapshot()
	copy.Turns[0].Director.Threads[0] = "改动"
	if s.Snapshot().Turns[0].Director.Threads[0] != "后山" {
		t.Fatal("director aliases snapshot")
	}
	legacy := turn
	legacy.Director = nil
	data, _ := json.Marshal(legacy)
	if strings.Contains(string(data), `"director":`) {
		t.Fatal("legacy serialization changed")
	}
}
