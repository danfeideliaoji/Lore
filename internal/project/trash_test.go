package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestArchivePreservesDirectoryRejectsStaleAndDoesNotResurrect(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := s.Create(ctx, testID, "作品甲")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Create(ctx, "p_22222222222222222222222222222222", "作品乙")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Select(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.Archive(ctx, a.ID, a.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("selected archive: %v", err)
	}
	if err = s.Select(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	dir, _ := s.Dir(a.ID)
	if err = os.WriteFile(filepath.Join(dir, "story-fixture.txt"), []byte("不可丢失的故事"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.Archive(ctx, a.ID, "stale"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale archive: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err = s.Archive(canceled, a.ID, a.Revision); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, ".trash"), []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.Archive(ctx, a.ID, a.Revision); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid recycle location: %v", err)
	}
	if _, err = os.Stat(dir); err != nil {
		t.Fatal("failed archive removed source", err)
	}
	if err = os.Remove(filepath.Join(root, ".trash")); err != nil {
		t.Fatal(err)
	}
	if err = s.Archive(ctx, a.ID, a.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("source still present", err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".trash", a.ID, "story-fixture.txt"))
	if err != nil || string(data) != "不可丢失的故事" {
		t.Fatal("archive lost data", err)
	}
	if yes, err := s.IsArchived(ctx, a.ID, a.Revision); err != nil || !yes {
		t.Fatal(yes, err)
	}
	items, err := s.List(ctx)
	if err != nil || len(items) != 1 || items[0].ID != b.ID {
		t.Fatal(items, err)
	}
	if _, err = s.Create(ctx, a.ID, "作品甲"); !errors.Is(err, ErrConflict) {
		t.Fatalf("deleted identity resurrected: %v", err)
	}
	s.Close()
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if selected, err := s.Selected(ctx); err != nil || selected != b.ID {
		t.Fatal(selected, err)
	}
	if err = s.Archive(ctx, "../outside", a.Revision); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}
