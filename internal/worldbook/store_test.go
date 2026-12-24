package worldbook

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

const sampleBook = `{"name":"../修仙世界","unknown":{"rule":"preserved"},"entries":[{"uid":7,"name":"同名","keys":["宗门"],"secondary_keys":["山门"],"enabled":true,"content":"  青云宗\n---\n原始正文\n","extension":{"script":"never execute"}},{"uid":7,"name":"同名","enabled":false,"content":"禁用正文"},{"content":""}]}`

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestImportLoadPreservesEveryEntryAndArchive(t *testing.T) {
	s := newTestStore(t)
	r, err := s.ImportJSON(context.Background(), "../sample.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	if r.EntryCount != 3 || r.Reused {
		t.Fatalf("unexpected import: %+v", r)
	}
	original, _, _ := sillytavern.ParseWorldBookJSON([]byte(sampleBook))
	loaded, err := s.Load(context.Background(), r.BookID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(original, loaded) {
		t.Fatal("loaded book differs from parsed source")
	}
	archive, err := os.ReadFile(filepath.Join(r.Directory, "source.json"))
	if err != nil || !bytes.Equal(archive, original.RawBook) {
		t.Fatal("archive changed")
	}
	files, _ := os.ReadDir(filepath.Join(r.Directory, "entries"))
	if len(files) != 3 {
		t.Fatalf("lost entries: %d", len(files))
	}
}

func TestEditedMarkdownIsCurrentAndReimportDoesNotOverwrite(t *testing.T) {
	s := newTestStore(t)
	r, err := s.ImportJSON(context.Background(), "sample.json", []byte(sampleBook))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(r.Directory, "entries", "同名_000001.md")
	data, _ := os.ReadFile(p)
	data = bytes.Replace(data, []byte("青云宗"), []byte("手工修改后的青云宗"), 1)
	data = bytes.Replace(data, []byte("enabled: true"), []byte("enabled: false"), 1)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := s.ImportJSON(context.Background(), "same.json", []byte(sampleBook))
	if err != nil || !again.Reused || again.BookID != r.BookID {
		t.Fatalf("reimport: %+v %v", again, err)
	}
	loaded, err := s.Load(context.Background(), r.BookID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(loaded.Entries[0].Content, "手工修改") || loaded.Entries[0].Enabled == nil || *loaded.Entries[0].Enabled {
		t.Fatal("edit was overwritten")
	}
	if !bytes.Equal(loaded.RawBook, []byte(sampleBook)) {
		t.Fatal("archive was edited")
	}
}

func TestCardAndNativeDictionaryImports(t *testing.T) {
	s := newTestStore(t)
	card := `{"data":{"name":"角色","character_book":` + sampleBook + `}}`
	r, err := s.ImportCard(context.Background(), "card.json", []byte(card))
	if err != nil || r.EntryCount != 3 {
		t.Fatalf("card: %+v %v", r, err)
	}
	dictionary := `{"name":"独立书","entries":{"2":{"key":["甲"],"content":"甲"},"1":{"key":["乙"],"disable":true,"content":"乙"}}}`
	r, err = s.ImportJSON(context.Background(), "native.json", []byte(dictionary))
	if err != nil {
		t.Fatal(err)
	}
	book, err := s.Load(context.Background(), r.BookID)
	if err != nil || book.Entries[0].Content != "乙" || *book.Entries[0].Enabled {
		t.Fatalf("dictionary order/status: %v", err)
	}
	if _, err := s.ImportCard(context.Background(), "no-book.json", []byte(`{"name":"角色"}`)); !errors.Is(err, ErrNoWorldBook) {
		t.Fatalf("no book: %v", err)
	}
}

func TestImportFailureCancellationAndConcurrentReuse(t *testing.T) {
	s := newTestStore(t)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.ImportJSON(cancelled, "sample.json", []byte(sampleBook)); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := s.ImportJSON(context.Background(), "bad.json", []byte("bad")); err == nil {
		t.Fatal("invalid input accepted")
	}
	var wg sync.WaitGroup
	results := make(chan ImportResult, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := s.ImportJSON(context.Background(), "sample.json", []byte(sampleBook))
			results <- r
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	created := 0
	for r := range results {
		if !r.Reused {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("created %d books", created)
	}
	files, _ := os.ReadDir(s.root)
	if len(files) != 1 {
		t.Fatalf("partial imports remain: %d", len(files))
	}
}

func TestLoadRejectsTraversalCorruptionAndMissingEntries(t *testing.T) {
	for _, mutation := range []string{"archive", "identity", "frontmatter", "missing", "extra"} {
		t.Run(mutation, func(t *testing.T) {
			s := newTestStore(t)
			r, err := s.ImportJSON(context.Background(), "sample.json", []byte(sampleBook))
			if err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(r.Directory, "entries", "同名_000001.md")
			data, _ := os.ReadFile(p)
			switch mutation {
			case "archive":
				err = os.WriteFile(filepath.Join(r.Directory, "source.json"), []byte(`{"entries":[]}`), 0o600)
			case "identity":
				err = os.WriteFile(p, bytes.Replace(data, []byte("source_index: 0"), []byte("source_index: 9"), 1), 0o600)
			case "frontmatter":
				err = os.WriteFile(p, []byte("not a managed Markdown"), 0o600)
			case "missing":
				err = os.Remove(p)
			case "extra":
				err = os.WriteFile(filepath.Join(r.Directory, "entries", "extra.md"), data, 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Load(context.Background(), r.BookID); err == nil {
				t.Fatal("damaged book accepted")
			}
			if _, err := s.ImportJSON(context.Background(), "sample.json", []byte(sampleBook)); err == nil {
				t.Fatal("reimport hid damage")
			}
		})
	}
	s := newTestStore(t)
	for _, id := range []string{"../escape", "", "wb_../escape", strings.Repeat("a", 64)} {
		if _, err := s.Load(context.Background(), id); err == nil {
			t.Fatalf("invalid ID accepted: %s", id)
		}
	}
}

func TestSameArchiveWithDifferentParserMeaningCannotSilentlyReuse(t *testing.T) {
	s := newTestStore(t)
	raw := `{"entries":{"0":{"content":"standalone entry"}}}`
	card := []byte(`{"name":"card","character_book":` + raw + `}`)
	first, err := s.ImportCard(context.Background(), "card.json", card)
	if err != nil {
		t.Fatal(err)
	}
	if first.EntryCount != 0 {
		t.Fatal("fixture must exercise embedded dictionary tolerance")
	}
	if _, err := s.ImportJSON(context.Background(), "standalone.json", []byte(raw)); err == nil {
		t.Fatal("silently reused a book with different parsed entries")
	}
	book, err := s.Load(context.Background(), first.BookID)
	if err != nil || len(book.Entries) != 0 {
		t.Fatal("conflicting import changed the original book")
	}
}
