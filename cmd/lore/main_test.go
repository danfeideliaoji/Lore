package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danfeideliaoji/Lore/internal/studio"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

func TestOpenServiceRestoresBeforeEnvironmentPreload(t *testing.T) {
	root := t.TempDir()
	card := filepath.Join(t.TempDir(), "card.json")
	if err := os.WriteFile(card, []byte(`{"data":{"name":"原故事人物"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, recovered, err := openWorkspaceForTest(studio.LLMConfig{}, root, card, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if recovered {
		t.Fatal("reported new library as recovered")
	}
	id := s.Memory().StoryID
	s.Close()
	// Invalid preload and worldbook settings must not overwrite or block recovery.
	s, recovered, err = openWorkspaceForTest(studio.LLMConfig{}, root, "does-not-exist.json", "missing-books", "invalid-book")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	has, cardSummary, _, _, _ := s.GetSessionState()
	if !recovered || !has || cardSummary.Name != "原故事人物" || s.Memory().StoryID != id {
		t.Fatal("environment replaced story")
	}
}

func TestFailedInitialWorldBookDoesNotPublishHalfStory(t *testing.T) {
	root := t.TempDir()
	card := filepath.Join(t.TempDir(), "card.json")
	booksRoot := filepath.Join(filepath.Dir(root), "worldbooks")
	if err := os.WriteFile(card, []byte(`{"data":{"name":"角色"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	books, _ := worldbook.NewStore(booksRoot)
	imported, err := books.ImportJSON(context.Background(), "book.json", []byte(`{"name":"应绑定的世界书","entries":[{"keys":["山"],"content":"后山有密道"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if s, _, err := openWorkspaceForTest(studio.LLMConfig{}, root, card, booksRoot, "missing-book"); err == nil {
		s.Close()
		t.Fatal("accepted invalid binding")
	}
	s, recovered, err := openWorkspaceForTest(studio.LLMConfig{}, root, card, "", imported.BookID)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, summary, _, _, _ := s.GetSessionState()
	if recovered || summary.WorldBookName != "应绑定的世界书" {
		t.Fatal("failed setup left a half-initialized story")
	}
}

func TestOpenServiceFailureReleasesWriterLock(t *testing.T) {
	root := t.TempDir()
	if s, _, err := openWorkspaceForTest(studio.LLMConfig{}, root, "missing-card.json", "", ""); err == nil {
		s.Close()
		t.Fatal("invalid preload accepted")
	}
	s, _, err := openWorkspaceForTest(studio.LLMConfig{}, root, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}

func openWorkspaceForTest(cfg studio.LLMConfig, root, card, books, book string) (*studio.Service, bool, error) {
	return openWorkspace(cfg, filepath.Join(root, "projects"), root, card, books, book)
}

func TestApplicationPaths(t *testing.T) {
	base := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for exe, want := range map[string]string{
		filepath.Join(base, "Lore.exe"):                               base,
		filepath.Join(base, "bin", "Lore.exe"):                        base,
		filepath.Join(base, "go-build123", "b001", "exe", "Lore.exe"): cwd,
	} {
		root, err := applicationRoot(exe)
		if err != nil || root != want {
			t.Errorf("root(%q) = %q, %v; want %q", exe, root, err, want)
		}
	}
	if appPath(base, "") != "" || appPath(base, cwd) != cwd || appPath(base, "data/stories") != filepath.Join(base, "data", "stories") {
		t.Fatal("environment path resolution")
	}
}

func TestBrowserStartup(t *testing.T) {
	for _, mode := range []string{"default", "disabled", "no handler", "port busy"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("LORE_STORY_ROOT", filepath.Join(dir, "stories"))
			t.Setenv("LORE_PROJECT_ROOT", filepath.Join(dir, "projects"))
			t.Setenv("LORE_WORLD_BOOK_ROOT", filepath.Join(dir, "worldbooks"))
			t.Setenv("LORE_CARD_PATH", "")
			t.Setenv("LORE_OPEN_BROWSER", "")
			t.Setenv("PORT", "0")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			switch mode {
			case "port busy":
				ln, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer ln.Close()
				_, port, _ := net.SplitHostPort(ln.Addr().String())
				t.Setenv("PORT", port)
			case "disabled":
				t.Setenv("LORE_OPEN_BROWSER", "false")
				time.AfterFunc(250*time.Millisecond, cancel)
			}
			calls := 0
			err := run(ctx, func(url string) error {
				calls++
				defer cancel()
				if !strings.HasPrefix(url, "http://127.0.0.1:") || !strings.HasSuffix(url, "/") {
					t.Fatalf("unexpected URL %s", url)
				}
				client := &http.Client{Timeout: 2 * time.Second}
				resp, err := client.Get(url)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("home returned %d", resp.StatusCode)
				}
				if mode == "no handler" {
					return errors.New("browser unavailable")
				}
				return nil
			})
			if mode == "port busy" {
				var op *net.OpError
				if !errors.As(err, &op) || op.Op != "listen" || calls != 0 {
					t.Fatalf("bind failed: calls=%d err=%v", calls, err)
				}
				return
			}
			want := 1
			if mode == "disabled" {
				want = 0
			}
			if err != nil || calls != want {
				t.Fatalf("calls=%d want=%d err=%v", calls, want, err)
			}
		})
	}
}
