package worldbook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

func TestMarkdownBodyAndLineEndings(t *testing.T) {
	entry := sillytavern.BookEntry{Name: "title: \"quoted\"\nsecond", Keys: []string{}, Content: "\n---\n```yaml\nkeys: [not metadata]\n```\n \n"}
	id := "wb_" + strings.Repeat("a", 64)
	encoded, err := encodeEntry(id, 0, entry)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeEntry(encoded, id, 0, entry)
	if err != nil || !reflect.DeepEqual(entry, decoded) {
		t.Fatalf("roundtrip: %v %#v", err, decoded)
	}
	bodyAt := len(encoded) - len(entry.Content)
	crlf := append(bytes.ReplaceAll(encoded[:bodyAt], []byte("\n"), []byte("\r\n")), encoded[bodyAt:]...)
	decoded, err = decodeEntry(crlf, id, 0, entry)
	if err != nil || decoded.Content != entry.Content {
		t.Fatalf("CRLF header: %v", err)
	}
	for _, bad := range [][]byte{
		bytes.Replace(encoded, []byte("source_index: 0\n"), nil, 1),
		bytes.Replace(encoded, []byte("source_index: 0"), []byte("source_index: null"), 1),
		bytes.Replace(encoded, []byte("uid: null\n"), nil, 1),
		bytes.Replace(encoded, []byte("version: 1"), []byte("version: 9"), 1),
		bytes.Replace(encoded, []byte("enabled: null"), []byte("enabled: invalid"), 1),
		bytes.Replace(encoded, []byte("enabled: null"), []byte("enabled: null\nunknown: field"), 1),
		bytes.Replace(encoded, []byte("enabled: null"), []byte("enabled: null\nenabled: true"), 1),
		append(encoded, byte(0xff)),
	} {
		if _, err := decodeEntry(bad, id, 0, entry); err == nil {
			t.Fatal("invalid metadata accepted")
		}
	}
}

func TestEmptyBookLimitsAndCanceledLoad(t *testing.T) {
	s := newTestStore(t)
	r, err := s.ImportJSON(context.Background(), "empty.json", []byte(`{"entries":[]}`))
	if err != nil || r.EntryCount != 0 {
		t.Fatalf("empty book: %+v %v", r, err)
	}
	if _, err := s.Load(context.Background(), r.BookID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Load(ctx, r.BookID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled load: %v", err)
	}
	large := []byte(`{"entries":[` + strings.Repeat(`{},`, MaxEntries) + `{}]}`)
	if _, err := s.ImportJSON(context.Background(), "too-many.json", large); err == nil {
		t.Fatal("entry limit ignored")
	}
	if _, err := encodeEntry(r.BookID, 0, sillytavern.BookEntry{Content: strings.Repeat("x", sillytavern.MaxWorldBookJSONBytes+1)}); err == nil {
		t.Fatal("body limit ignored")
	}
	files, _ := os.ReadDir(s.root)
	if len(files) != 1 {
		t.Fatal("failed import left a partial book")
	}
}

func TestManagedEntryCannotFollowSymlink(t *testing.T) {
	s := newTestStore(t)
	r, err := s.ImportJSON(context.Background(), "book.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(r.Directory, "entries", "同名_000001.md")
	target := filepath.Join(t.TempDir(), "external.md")
	data, _ := os.ReadFile(p)
	if err := os.WriteFile(target, data, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(r.Directory, "entries", "link-test")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(context.Background(), r.BookID); err == nil {
		t.Fatal("followed a managed symlink")
	}
}

func TestWarningArchiveAndEmbeddedParserTolerance(t *testing.T) {
	s := newTestStore(t)
	// Embedded malformed entries remain warning-bearing source records. Loading
	// must not silently impose standalone-export semantics on the archive.
	card := []byte(`{"name":"card","character_book":{"entries":[null,{"kind":"memory","content":"text"}]}}`)
	r, err := s.ImportCard(context.Background(), "card.json", card)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Warnings) == 0 || r.EntryCount != 2 {
		t.Fatalf("warnings/count lost: %+v", r)
	}
	loaded, err := s.Load(context.Background(), r.BookID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Entries) != 2 || loaded.Entries[1].Content != "text" {
		t.Fatal("embedded semantics changed")
	}
	data, _ := os.ReadFile(filepath.Join(r.Directory, "book.json"))
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil || !reflect.DeepEqual(m.Warnings, r.Warnings) {
		t.Fatal("warnings were not archived")
	}
}

type cancelOnCheckContext struct {
	context.Context
	checks atomic.Int32
	cancel context.CancelFunc
}

func (c *cancelOnCheckContext) Err() error {
	if c.checks.Add(1) == 4 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestMidImportCancellationLeavesNoPublishedOrStagedFiles(t *testing.T) {
	s := newTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	controlled := &cancelOnCheckContext{Context: ctx, cancel: cancel}
	if _, err := s.ImportJSON(controlled, "sample.json", []byte(sampleBook)); !errors.Is(err, context.Canceled) {
		t.Fatalf("mid-import cancel: %v", err)
	}
	files, err := os.ReadDir(s.root)
	if err != nil || len(files) != 0 {
		t.Fatalf("partial files survived: %d %v", len(files), err)
	}
}

func TestEditedBookTotalSizeIsBounded(t *testing.T) {
	s := newTestStore(t)
	r, err := s.ImportJSON(context.Background(), "book.json", []byte(`{"entries":[{},{},{},{}]}`))
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(strings.Repeat("x", sillytavern.MaxWorldBookJSONBytes))
	for i := 0; i < 4; i++ {
		p := filepath.Join(r.Directory, "entries", namedEntryFile(i, ""))
		header, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, append(header, body...), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Load(context.Background(), r.BookID); err == nil {
		t.Fatal("unbounded aggregate Markdown accepted")
	}
}
