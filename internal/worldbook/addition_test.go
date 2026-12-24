package worldbook

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestAddedEntryPersistsEditsWithoutChangingArchiveOrSourceEntries(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	book, err := s.ImportJSON(ctx, "book.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	archive, _ := os.ReadFile(filepath.Join(book.Directory, "source.json"))
	before, _ := s.ReadEntry(ctx, book.BookID, 0)
	fields := EntryFields{Name: "山门守卫", Keys: []string{"守卫"}, Content: "守卫知道后山的暗道。"}
	created, err := s.CreateEntry(ctx, book.BookID, "create-one", fields)
	if err != nil {
		t.Fatal(err)
	}
	if created.Index != 3 || created.RequestID != "create-one" {
		t.Fatalf("created: %+v", created)
	}
	fresh, _ := s.ReadEntry(ctx, book.BookID, 0)
	if fresh.Revision != before.Revision {
		t.Fatal("source entry changed")
	}
	after, _ := os.ReadFile(filepath.Join(book.Directory, "source.json"))
	if !bytes.Equal(archive, after) {
		t.Fatal("source archive changed")
	}
	reopened, _ := NewStore(s.Root())
	loaded, err := reopened.Load(ctx, book.BookID)
	if err != nil || len(loaded.Entries) != 4 || loaded.Entries[3].Content != fields.Content {
		t.Fatalf("reopen: %+v %v", loaded, err)
	}
	page, err := s.ListEntries(ctx, book.BookID, "暗道", 0, 30)
	if err != nil || page.Total != 1 || page.Entries[0].Index != 3 {
		t.Fatalf("search: %+v %v", page, err)
	}
	catalog, err := s.Catalog(ctx)
	if err != nil || catalog[0].EntryCount != 4 {
		t.Fatalf("catalog: %+v %v", catalog, err)
	}
	edited := fields
	edited.Content = "守卫改在北门值守。"
	saved, err := s.UpdateEntry(ctx, book.BookID, created.Index, created.Revision, edited)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := s.CreateEntry(ctx, book.BookID, "create-one", fields)
	if err != nil || duplicate.Revision != saved.Revision || duplicate.Content != edited.Content {
		t.Fatalf("retry overwrote edit: %+v %v", duplicate, err)
	}
	if _, err = s.CreateEntry(ctx, book.BookID, "create-one", edited); !errors.Is(err, ErrEditConflict) {
		t.Fatalf("conflicting identity: %v", err)
	}
	if _, err = s.UpdateEntry(ctx, book.BookID, created.Index, created.Revision, fields); !errors.Is(err, ErrEditConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	if _, err = s.ImportJSON(ctx, "book.json", []byte(sampleBook)); err != nil {
		t.Fatal(err)
	}
	loaded, err = s.Load(ctx, book.BookID)
	if err != nil || len(loaded.Entries) != 4 {
		t.Fatalf("reimport: %v", err)
	}
}

func TestAddedEntryConcurrentRequestsDoNotDuplicateAndFullBackupsRejectWrites(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	book, err := s.ImportJSON(ctx, "book.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	fields := EntryFields{Name: "并发新增", Content: "一条设定"}
	var group sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		group.Add(1)
		go func() {
			defer group.Done()
			_, err := s.CreateEntry(ctx, book.BookID, "same-create", fields)
			results <- err
		}()
	}
	group.Wait()
	close(results)
	for err := range results {
		if err != nil && !errors.Is(err, ErrEditBusy) {
			t.Fatal(err)
		}
	}
	if _, err = s.CreateEntry(ctx, book.BookID, "same-create", fields); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Load(ctx, book.BookID)
	if err != nil || len(loaded.Entries) != 4 {
		t.Fatalf("concurrent duplicate: %v", err)
	}
	before, _ := os.ReadFile(filepath.Join(book.Directory, "book.json"))
	backup, err := os.Create(filepath.Join(book.Directory, ".entry-backups", "full.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	if err = backup.Truncate(MaxEditBackupBytes); err != nil {
		t.Fatal(err)
	}
	backup.Close()
	if _, err = s.CreateEntry(ctx, book.BookID, "full-create", fields); !errors.Is(err, ErrEditCapacity) {
		t.Fatalf("backup capacity: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(book.Directory, "book.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("rejected creation changed manifest")
	}
}

func TestAddedEntryUnknownWriteIsFoundAndNotDuplicated(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	book, err := s.ImportJSON(ctx, "book.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	fields := EntryFields{Name: "新线索", Content: "只添加一次。"}
	s.replaceFile = func(source, target string) error {
		if err := replaceEntryFile(source, target); err != nil {
			return err
		}
		return errors.New("lost confirmation")
	}
	if _, err = s.CreateEntry(ctx, book.BookID, "lost-one", fields); !errors.Is(err, ErrEditUnknown) {
		t.Fatalf("unknown: %v", err)
	}
	found, err := s.FindCreatedEntry(ctx, book.BookID, "lost-one")
	if err != nil || found.Content != fields.Content {
		t.Fatalf("readback: %+v %v", found, err)
	}
	if _, err = s.CreateEntry(ctx, book.BookID, "lost-one", fields); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Load(ctx, book.BookID)
	if err != nil || len(loaded.Entries) != 4 {
		t.Fatalf("duplicate entry: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = s.CreateEntry(cancelled, book.BookID, "cancelled", fields); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAddedEntriesCloneAndOriginalEntryEditsRemainIndependent(t *testing.T) {
	s := newTestStore(t)
	target := newTestStore(t)
	ctx := context.Background()
	book, err := s.ImportJSON(ctx, "book.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	created, err := s.CreateEntry(ctx, book.BookID, "copy-one", EntryFields{Name: "新增人物", Content: "原始新增内容"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CloneTo(ctx, target, book.BookID); err != nil {
		t.Fatal(err)
	}
	copy, err := target.ReadEntry(ctx, book.BookID, created.Index)
	if err != nil || copy.Content != created.Content {
		t.Fatalf("clone: %+v %v", copy, err)
	}
	fields := copy.EntryFields
	fields.Content = "副本独立修改"
	if _, err = target.UpdateEntry(ctx, book.BookID, copy.Index, copy.Revision, fields); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CloneTo(ctx, target, book.BookID); err != nil {
		t.Fatal(err)
	}
	copy, _ = target.ReadEntry(ctx, book.BookID, created.Index)
	if copy.Content != fields.Content {
		t.Fatal("clone retry replaced independent edit")
	}
	original, _ := s.ReadEntry(ctx, book.BookID, 0)
	original.Content = "修改已有条目"
	if _, err = s.UpdateEntry(ctx, book.BookID, 0, original.Revision, original.EntryFields); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Load(ctx, book.BookID)
	if err != nil || loaded.Entries[0].Content != original.Content || len(loaded.Entries) != 4 {
		t.Fatalf("mixed edits: %v", err)
	}
}
