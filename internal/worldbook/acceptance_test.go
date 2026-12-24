package worldbook_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"
	"task-platform/internal/sillytavern"
	"task-platform/internal/studio"
	"task-platform/internal/worldbook"
)

// Opt-in real-card acceptance keeps user content outside source control and
// performs every edit inside t.TempDir rather than the delivered library.
func TestLocalCardAcceptance(t *testing.T) {
	path := os.Getenv("TASK_PLATFORM_WORLDBOOK_CARD")
	if path == "" {
		t.Skip("set TASK_PLATFORM_WORLDBOOK_CARD for local real-card acceptance")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	originalDigest := sha256.Sum256(data)
	parsed, err := sillytavern.ParseCharacterCard(filepath.Base(path), data)
	if err != nil || parsed.WorldBook == nil {
		t.Fatalf("real card parsing: %v", err)
	}
	store, err := worldbook.NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	imported, err := store.ImportCard(context.Background(), filepath.Base(path), data)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(context.Background(), imported.BookID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*parsed.WorldBook, loaded) {
		t.Fatal("real-card roundtrip changed fields or body")
	}
	files, err := os.ReadDir(filepath.Join(imported.Directory, "entries"))
	if err != nil || len(files) != len(loaded.Entries) {
		t.Fatalf("file count: %v", err)
	}
	archive, err := os.ReadFile(filepath.Join(imported.Directory, "source.json"))
	if err != nil || !bytes.Equal(archive, parsed.WorldBook.RawBook) {
		t.Fatal("raw archive is not identical")
	}
	if len(files) == 0 {
		t.Fatal("acceptance requires a nonempty world book")
	}
	p := filepath.Join(imported.Directory, "entries", files[0].Name())
	document, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	end := bytes.Index(document[4:], []byte("\n---\n"))
	if end < 0 {
		t.Fatal("missing file header")
	}
	end += 4
	var header map[string]any
	if err := yaml.Unmarshal(document[4:end], &header); err != nil {
		t.Fatal(err)
	}
	keyword := "local-acceptance-unique-key-938f"
	header["keys"] = []string{keyword}
	header["secondary_keys"] = []string{}
	header["enabled"] = true
	metadata, err := yaml.Marshal(header)
	if err != nil {
		t.Fatal(err)
	}
	edited := append([]byte("---\n"), metadata...)
	edited = append(edited, []byte("---\n手工编辑验收正文\n")...)
	if err := os.WriteFile(p, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := store.ImportCard(context.Background(), filepath.Base(path), data)
	if err != nil || !again.Reused {
		t.Fatalf("reimport: %v", err)
	}
	loaded, err = store.Load(context.Background(), imported.BookID)
	if err != nil {
		t.Fatal(err)
	}
	matched, _ := studio.MatchWorldBookEntries(keyword, loaded.Entries, 5, 2000)
	if len(matched) != 1 || matched[0].Content != "手工编辑验收正文\n" {
		t.Fatal("edited real-card content did not reach retrieval")
	}
	edited = bytes.Replace(edited, []byte("enabled: true"), []byte("enabled: false"), 1)
	if err := os.WriteFile(p, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.Load(context.Background(), imported.BookID)
	if err != nil {
		t.Fatal(err)
	}
	matched, _ = studio.MatchWorldBookEntries(keyword, loaded.Entries, 5, 2000)
	if len(matched) != 0 {
		t.Fatal("disabled edited entry was still retrieved")
	}
	after, err := os.ReadFile(path)
	if err != nil || sha256.Sum256(after) != originalDigest {
		t.Fatal("original card was modified")
	}
	t.Logf("entries=%d; all fields/body/archive preserved; edited retrieval, disable and non-overwrite reimport passed; original card unchanged", len(files))
}
