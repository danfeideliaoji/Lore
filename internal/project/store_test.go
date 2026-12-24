package project

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

const testID = "p_11111111111111111111111111111111"

func TestProjectCreationRevisionRecoveryAndIsolation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a, err := s.Create(ctx, testID, "作品甲")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Create(ctx, testID, "作品乙"); !errors.Is(err, ErrConflict) {
		t.Fatal("creation key conflict", err)
	}
	f := a.Fields
	f.Outline = "主角寻找失落玉佩"
	f.Characters = []Character{{Name: "小雨", Description: "守门人"}}
	f.Chapters = []Chapter{{ID: "chapter-1", Title: "第一章", Content: "手写正文"}}
	saved, err := s.Save(ctx, a.ID, a.Revision, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Save(ctx, a.ID, a.Revision, Fields{Title: "过期覆盖"}); !errors.Is(err, ErrConflict) {
		t.Fatal("stale overwrite", err)
	}
	if again, err := s.Save(ctx, a.ID, a.Revision, f); err != nil || again.Revision != saved.Revision {
		t.Fatal("lost response retry", err)
	}
	b, err := s.Create(ctx, "p_22222222222222222222222222222222", "作品乙")
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Chapters) != 0 || b.Outline != "" {
		t.Fatal("project content leaked")
	}
	if err = s.Select(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = Open(root); err == nil {
		t.Fatal("second writer accepted")
	}
	s.Close()
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	selected, err := s.Selected(ctx)
	if err != nil || selected != a.ID {
		t.Fatal("selection lost", err)
	}
	got, err := s.Get(ctx, a.ID)
	if err != nil || got.Chapters[0].Content != "手写正文" || got.Characters[0].Name != "小雨" {
		t.Fatal("content recovery", err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatal("catalog", err)
	}
}

func TestProjectAtomicFailureFreezesUntilRecovery(t *testing.T) {
	for _, published := range []bool{false, true} {
		t.Run(map[bool]string{false: "before_replace", true: "after_replace"}[published], func(t *testing.T) {
			ctx := context.Background()
			root := t.TempDir()
			s, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			doc, err := s.Create(ctx, testID, "原名")
			if err != nil {
				t.Fatal(err)
			}
			f := doc.Fields
			f.Title = "新名"
			s.replace = func(from, to string) error {
				if published {
					if err := replaceFile(from, to); err != nil {
						return err
					}
				}
				return io.ErrUnexpectedEOF
			}
			if _, err = s.Save(ctx, testID, doc.Revision, f); !errors.Is(err, ErrUnknown) {
				t.Fatal("failure not unknown", err)
			}
			if err = s.CheckWritable(ctx); !errors.Is(err, ErrUnknown) {
				t.Fatal("writer not frozen")
			}
			s.Close()
			s, err = Open(root)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			recovered, err := s.Get(ctx, testID)
			if err != nil {
				t.Fatal(err)
			}
			expected := "原名"
			if published {
				expected = "新名"
			}
			if recovered.Title != expected {
				t.Fatal("atomic outcome not recovered")
			}
		})
	}
}

func TestProjectRejectsCapacityPathAndCancellation(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, err = s.Create(ctx, "../outside", "作品"); err == nil {
		t.Fatal("unsafe identity")
	}
	d, err := s.Create(ctx, testID, "作品")
	if err != nil {
		t.Fatal(err)
	}
	f := d.Fields
	f.Outline = strings.Repeat("字", 20001)
	if _, err = s.Save(ctx, d.ID, d.Revision, f); err == nil {
		t.Fatal("unbounded outline")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = s.Save(cancelCtx, d.ID, d.Revision, Fields{Title: "取消"}); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation", err)
	}
	got, _ := s.Get(ctx, d.ID)
	if got.Title != "作品" {
		t.Fatal("failed write mutated document")
	}
}
