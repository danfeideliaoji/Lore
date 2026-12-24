package worldbook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestEditorPaginationVersionAndArchivePreservation(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	imported, err := s.ImportJSON(ctx, "book.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := s.Catalog(ctx)
	if err != nil || len(catalog) != 1 || catalog[0].EntryCount != 3 {
		t.Fatalf("catalog: %+v %v", catalog, err)
	}
	page, err := s.ListEntries(ctx, imported.BookID, "同名", 0, 1)
	if err != nil || page.Total != 2 || len(page.Entries) != 1 {
		t.Fatalf("page: %+v %v", page, err)
	}
	before, err := s.ReadEntry(ctx, imported.BookID, 0)
	if err != nil {
		t.Fatal(err)
	}
	archive, _ := os.ReadFile(filepath.Join(imported.Directory, "source.json"))
	fields := before.EntryFields
	fields.Name = "新标题"
	fields.Content = "前端修改正文\n"
	fields.Keys = []string{"新触发词"}
	saved, err := s.UpdateEntry(ctx, imported.BookID, 0, before.Revision, fields)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Revision == before.Revision || saved.Content != fields.Content {
		t.Fatal("update not published")
	}
	if _, err = s.UpdateEntry(ctx, imported.BookID, 0, before.Revision, fields); err != nil {
		t.Fatalf("lost-response retry: %v", err)
	}
	other := before.EntryFields
	other.Content = "另一个页面修改"
	if _, err = s.UpdateEntry(ctx, imported.BookID, 0, before.Revision, other); !errors.Is(err, ErrEditConflict) {
		t.Fatalf("stale version: %v", err)
	}
	loaded, err := s.Load(ctx, imported.BookID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Entries[0].UID == nil || *loaded.Entries[0].UID != 7 || !bytes.Contains(loaded.Entries[0].RawEntry, []byte(`"script":"never execute"`)) {
		t.Fatal("source identity/extension changed")
	}
	after, _ := os.ReadFile(filepath.Join(imported.Directory, "source.json"))
	if !bytes.Equal(archive, after) {
		t.Fatal("archive overwritten")
	}
	backups, _ := os.ReadDir(filepath.Join(imported.Directory, ".entry-backups"))
	if len(backups) != 1 {
		t.Fatalf("backup count: %d", len(backups))
	}
	backup, _ := os.ReadFile(filepath.Join(imported.Directory, ".entry-backups", backups[0].Name()))
	if revisionOf(backup) != before.Revision {
		t.Fatal("backup does not match old bytes")
	}
	if _, err = s.ImportJSON(ctx, "book.json", []byte(sampleBook)); err != nil {
		t.Fatal(err)
	}
	reread, _ := s.ReadEntry(ctx, imported.BookID, 0)
	if reread.Content != fields.Content {
		t.Fatal("reimport erased edit")
	}
}

func TestEditorSerializesWritersAndProtectsBackupCapacity(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	r, err := s.ImportJSON(ctx, "book.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	before, _ := s.ReadEntry(ctx, r.BookID, 0)
	var group sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		group.Add(1)
		go func(i int) {
			defer group.Done()
			fields := before.EntryFields
			fields.Content = fmt.Sprint(i)
			_, err := s.UpdateEntry(ctx, r.BookID, 0, before.Revision, fields)
			results <- err
		}(i)
	}
	group.Wait()
	close(results)
	success, rejected := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, ErrEditConflict) || errors.Is(err, ErrEditBusy) {
			rejected++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || rejected != 1 {
		t.Fatalf("concurrent saves: %d %d", success, rejected)
	}
	backups := filepath.Join(r.Directory, ".entry-backups")
	files, _ := os.ReadDir(backups)
	file, err := os.OpenFile(filepath.Join(backups, files[0].Name()), os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err = file.Truncate(MaxEditBackupBytes); err != nil {
		t.Fatal(err)
	}
	file.Close()
	current, _ := s.ReadEntry(ctx, r.BookID, 0)
	fields := current.EntryFields
	fields.Content = "容量耗尽后的草稿"
	if _, err = s.UpdateEntry(ctx, r.BookID, 0, current.Revision, fields); !errors.Is(err, ErrEditCapacity) {
		t.Fatalf("capacity: %v", err)
	}
	after, _ := s.ReadEntry(ctx, r.BookID, 0)
	if after.Revision != current.Revision {
		t.Fatal("capacity rejection rewrote entry")
	}
}

func TestEditorRejectsExternalEditCancellationAndOversize(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	r, err := s.ImportJSON(ctx, "book.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	original, _ := s.ReadEntry(ctx, r.BookID, 0)
	path := filepath.Join(r.Directory, "entries", "同名_000001.md")
	data, _ := os.ReadFile(path)
	data = bytes.Replace(data, []byte("青云宗"), []byte("外部修改"), 1)
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	fields := original.EntryFields
	fields.Content = "前端旧草稿"
	if _, err = s.UpdateEntry(ctx, r.BookID, 0, original.Revision, fields); !errors.Is(err, ErrEditConflict) {
		t.Fatal(err)
	}
	current, _ := s.ReadEntry(ctx, r.BookID, 0)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = s.UpdateEntry(cancelled, r.BookID, 0, current.Revision, fields); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	fields.Content = string(bytes.Repeat([]byte("x"), MaxEntryBytes+1))
	if _, err = s.UpdateEntry(ctx, r.BookID, 0, current.Revision, fields); err == nil {
		t.Fatal("accepted oversize edit")
	}
	raw, _ := os.ReadFile(path)
	if !bytes.Equal(raw, data) {
		t.Fatal("failed save mutated entry")
	}
	if _, err = s.ReadEntry(ctx, r.BookID, -1); !errors.Is(err, ErrEntryNotFound) {
		t.Fatal(err)
	}
}

func TestEditorUnknownReplaceIsReconciledByReadback(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	r, err := s.ImportJSON(ctx, "book.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	original, _ := s.ReadEntry(ctx, r.BookID, 0)
	fields := original.EntryFields
	fields.Content = "已经写入的新正文"
	s.replaceFile = func(source, target string) error {
		if err := replaceEntryFile(source, target); err != nil {
			return err
		}
		return errors.New("injected unknown result")
	}
	if _, err = s.UpdateEntry(ctx, r.BookID, 0, original.Revision, fields); !errors.Is(err, ErrEditUnknown) {
		t.Fatalf("unknown: %v", err)
	}
	current, err := s.ReadEntry(ctx, r.BookID, 0)
	if err != nil || current.Content != fields.Content {
		t.Fatalf("readback: %v", err)
	}
	if _, err = s.UpdateEntry(ctx, r.BookID, 0, original.Revision, fields); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestConstantLorePreservesLegacyMarkdownAndCanBeOverridden(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	book, err := s.ImportJSON(ctx, "book.json", []byte(`{"entries":[{"name":"规则","constant":true,"content":"每轮使用。"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join(book.Directory, "entries", "*.md"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("entry path: %v %v", paths, err)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil || !bytes.Contains(data, []byte("constant: true\n")) {
		t.Fatalf("source constant missing from Markdown: %v", err)
	}
	data = bytes.Replace(data, []byte("constant: true\n"), nil, 1)
	if err := os.WriteFile(paths[0], data, 0o600); err != nil {
		t.Fatal(err)
	}
	current, err := s.ReadEntry(ctx, book.BookID, 0)
	if err != nil || current.Constant == nil || !*current.Constant {
		t.Fatalf("legacy Markdown should inherit the imported setting: %+v %v", current, err)
	}

	fields := current.EntryFields
	fields.Constant = nil
	fields.Content = "修改正文。"
	current, err = s.UpdateEntry(ctx, book.BookID, 0, current.Revision, fields)
	if err != nil || current.Constant == nil || !*current.Constant {
		t.Fatalf("omitted constant should preserve the setting: %+v %v", current, err)
	}
	off := false
	fields.Constant = &off
	if _, err := s.UpdateEntry(ctx, book.BookID, 0, current.Revision, fields); err != nil {
		t.Fatal(err)
	}
	on := true
	added := EntryFields{Name: "新增规则", Content: "每轮使用新增规则。", Constant: &on}
	created, err := s.CreateEntry(ctx, book.BookID, "constant-entry", added)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := s.CreateEntry(ctx, book.BookID, "constant-entry", added)
	if err != nil || replayed.Revision != created.Revision {
		t.Fatalf("creation retry: %+v %v", replayed, err)
	}
	loaded, err := s.Load(ctx, book.BookID)
	if err != nil {
		t.Fatal(err)
	}
	original, fresh := loaded.Entries[0], loaded.Entries[1]
	if original.Constant == nil || *original.Constant || fresh.Constant == nil || !*fresh.Constant {
		t.Fatalf("unexpected saved settings: %+v", loaded.Entries)
	}
}
