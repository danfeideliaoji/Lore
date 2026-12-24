package storymemory

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSQLiteIgnoresOldFileAndChecksRecordSize(t *testing.T) {
	root := filepath.Join(t.TempDir(), "作品 #1 & 100%")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(root, "story.jsonl")
	if err := os.WriteFile(old, []byte("old save"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Snapshot().Revision != 0 {
		t.Fatal("read JSONL")
	}
	startTestStory(t, s)
	original, err := os.ReadFile(old)
	if err != nil || string(original) != "old save" {
		t.Fatal("changed JSONL", err)
	}
	var sync int
	if err = s.db.QueryRow("PRAGMA synchronous").Scan(&sync); err != nil || sync != 2 {
		t.Fatal("synchronous setting", sync, err)
	}
	// Escaped text expands to over 16 MiB on the wire.
	large := *s.Snapshot().Session
	large.Card.Character.Description = strings.Repeat("<", 3<<20)
	if err = s.Start(1, large); !errors.Is(err, ErrFull) || s.Snapshot().Revision != 1 {
		t.Fatal("oversized event", err)
	}
}

func TestSQLiteRejectsMissingTailOrUnknownSchema(t *testing.T) {
	for _, stmt := range []string{"DELETE FROM story_events WHERE sequence=1", "PRAGMA user_version=99"} {
		t.Run(stmt, func(t *testing.T) {
			root := t.TempDir()
			s, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			startTestStory(t, s)
			if _, err = s.db.Exec(stmt); err != nil {
				t.Fatal(err)
			}
			if err = s.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err = ReadSnapshot(root); err == nil {
				t.Fatal("read-only validation succeeded")
			}
			if reopened, err := Open(root); err == nil {
				reopened.Close()
				t.Fatal("invalid database opened")
			}
		})
	}
}
