package worldbook

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

func TestImportUsesNameWithoutLosingEntryIdentity(t *testing.T) {
	s := newTestStore(t)
	r, err := s.ImportJSON(context.Background(), "sample.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(r.Directory, "entries"))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, file := range files {
		names = append(names, file.Name())
	}
	if !reflect.DeepEqual(names, []string{"同名_000001.md", "同名_000002.md", "未命名_000003.md"}) {
		t.Fatalf("expected name-based filenames, got %v", names)
	}
	book, err := s.Load(context.Background(), r.BookID)
	if err != nil {
		t.Fatal(err)
	}
	original, _, _ := sillytavern.ParseWorldBookJSON([]byte(sampleBook))
	if !reflect.DeepEqual(original, book) {
		t.Fatal("filename change affected source/body/order")
	}
}

func TestLegacyFilesRemainReadable(t *testing.T) {
	s := newTestStore(t)
	r, err := s.ImportJSON(context.Background(), "sample.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(r.Directory, "entries")
	files, _ := os.ReadDir(dir)
	for i, file := range files {
		// Fixture's first two files are 同名 and its third is 未命名.
		target := filepath.Join(dir, fmtLegacyFile(i))
		if filepath.Join(dir, file.Name()) != target {
			if err := os.Rename(filepath.Join(dir, file.Name()), target); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.Load(context.Background(), r.BookID); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "000001.md")
	data, _ := os.ReadFile(p)
	if err := os.WriteFile(p, bytes.Replace(data, []byte("name: 同名"), []byte("name: 修改名称"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	book, err := s.Load(context.Background(), r.BookID)
	if err != nil || book.Entries[0].Name != "修改名称" {
		t.Fatalf("editable title invalidated old filename: %v", err)
	}
}

func fmtLegacyFile(index int) string {
	return entryFile(index)
}

func TestFilenameSanitizationPreservesOriginalName(t *testing.T) {
	for _, title := range []string{"../CON.txt:*?\\bad\nname", strings.Repeat("长名称😀", 100), "...", "CON.txt", "同名"} {
		name := namedEntryFile(0, title)
		if filepath.Base(name) != name || strings.ContainsAny(name, `<>:"/\|?*`+"\n\r") || len(name) > 150 || !strings.HasSuffix(name, "_000001.md") {
			t.Fatalf("unsafe filename %q", name)
		}
	}
	if namedEntryFile(0, "") != "未命名_000001.md" {
		t.Fatal("missing unnamed fallback")
	}
	for _, title := range []string{"CON.txt", "AUX", "COM1.port", "LPT9", "COM¹.port"} {
		if !strings.HasPrefix(namedEntryFile(0, title), "_") {
			t.Fatalf("Windows device name not escaped: %q", title)
		}
	}
	s := newTestStore(t)
	original := sillytavern.WorldBook{Entries: []sillytavern.BookEntry{{Name: "../CON.txt:*?\\bad\nname", Content: "正文"}}}
	// Import through public parser and store APIs to verify only filenames change.
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.ImportJSON(context.Background(), "names.json", data)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Load(context.Background(), r.BookID)
	if err != nil || loaded.Entries[0].Name != original.Entries[0].Name {
		t.Fatalf("original name changed: %v", err)
	}
}

func TestLoadRejectsInvalidFilenameIndices(t *testing.T) {
	for _, target := range []string{"duplicate_000001.md", "outside_000004.md", "zero_000000.md", "invalid_+00002.md", "no-number.md", "00002.md", "_000002.md"} {
		t.Run(target, func(t *testing.T) {
			s := newTestStore(t)
			r, err := s.ImportJSON(context.Background(), "sample.json", []byte(sampleBook))
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(r.Directory, "entries")
			if err := os.Rename(filepath.Join(dir, namedEntryFile(1, "同名")), filepath.Join(dir, target)); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Load(context.Background(), r.BookID); err == nil {
				t.Fatal("invalid filename index accepted")
			}
		})
	}
}
