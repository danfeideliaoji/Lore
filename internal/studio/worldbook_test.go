package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danfeideliaoji/Lore/internal/studio"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

func importedBook(t *testing.T, root string) (*worldbook.Store, worldbook.ImportResult) {
	t.Helper()
	s, err := worldbook.NewStore(root)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.ImportJSON(context.Background(), "book.json", []byte(`{"entries":[{"name":"宗门","keys":["宗门"],"enabled":true,"content":"源设定"},{"name":"禁用","keys":["宗门"],"enabled":false,"content":"禁用设定"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return s, r
}

func TestFileWorldBookEditsReachModelAndRestartKeepsBinding(t *testing.T) {
	requests := make(chan studio.ChatCompletionRequest, 4)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req studio.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		requests <- req
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"模型回复"}}]}`))
	}))
	defer model.Close()
	svc := studio.NewService(studio.LLMConfig{APIBase: model.URL, Model: "test", APIKey: "test"}, nil)
	store, book := importedBook(t, filepath.Join(t.TempDir(), "books"))
	if err := svc.LoadWorldBook(context.Background(), store, book.BookID); !errors.Is(err, studio.ErrNoCardLoaded) {
		t.Fatalf("binding without card: %v", err)
	}
	if _, err := svc.LoadCard("card.json", []byte(`{"name":"角色"}`)); err != nil {
		t.Fatal(err)
	}
	if err := svc.LoadWorldBook(context.Background(), store, book.BookID); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(book.Directory, "entries", "宗门_000001.md")
	data, _ := os.ReadFile(p)
	if err := os.WriteFile(p, bytes.Replace(data, []byte("源设定"), []byte("手工更新设定"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if i == 1 {
			if err := svc.RestartStory(); err != nil {
				t.Fatal(err)
			}
		}
		turn, err := svc.SendAction(context.Background(), "去宗门")
		if err != nil || len(turn.MatchedLore) != 1 {
			t.Fatalf("turn: %+v %v", turn, err)
		}
		req := <-requests
		if !strings.Contains(req.Messages[0].Content, "手工更新设定") || strings.Contains(req.Messages[0].Content, "禁用设定") {
			t.Fatal("model did not receive current enabled Markdown")
		}
	}
	data = bytes.Replace(data, []byte("enabled: true"), []byte("enabled: false"), 1)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	turn, err := svc.SendAction(context.Background(), "去宗门")
	if err != nil || len(turn.MatchedLore) != 0 {
		t.Fatalf("edited disable ignored: %+v %v", turn, err)
	}
	<-requests
	if _, err := svc.LoadCard("other.json", []byte(`{"name":"另一个角色"}`)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SendAction(context.Background(), "去宗门"); err != nil {
		t.Fatalf("changing card did not clear binding: %v", err)
	}
	<-requests
}

func TestChangingWorldBookRejectsLateModelResult(t *testing.T) {
	for _, scenario := range []string{"bind", "switch-book", "switch-card", "restart"} {
		t.Run(scenario, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(entered)
				<-release
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"旧回复"}}]}`))
			}))
			defer model.Close()
			defer unblock()
			svc := studio.NewService(studio.LLMConfig{APIBase: model.URL, Model: "test", APIKey: "test"}, nil)
			if _, err := svc.LoadCard("card.json", []byte(`{"name":"角色"}`)); err != nil {
				t.Fatal(err)
			}
			store, book := importedBook(t, filepath.Join(t.TempDir(), "books"))
			if scenario != "bind" {
				if err := svc.LoadWorldBook(context.Background(), store, book.BookID); err != nil {
					t.Fatal(err)
				}
			}
			other, err := store.ImportJSON(context.Background(), "other.json", []byte(`{"name":"另一本","entries":[]}`))
			if err != nil {
				t.Fatal(err)
			}
			server := studio.NewServer(svc)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			req := httptest.NewRequest(http.MethodPost, "/api/action", strings.NewReader(`{"action":"去宗门"}`)).WithContext(ctx)
			response := httptest.NewRecorder()
			done := make(chan struct{})
			go func() { server.Handler().ServeHTTP(response, req); close(done) }()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("model request did not arrive")
			}
			switch scenario {
			case "bind":
				err = svc.LoadWorldBook(context.Background(), store, book.BookID)
			case "switch-book":
				err = svc.LoadWorldBook(context.Background(), store, other.BookID)
			case "switch-card":
				_, err = svc.LoadCard("other-card.json", []byte(`{"name":"新角色"}`))
			case "restart":
				err = svc.RestartStory()
			}
			unblock()
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("action response did not finish")
			}
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), studio.ErrSessionChanged.Error()) {
				t.Fatalf("late result HTTP response: %d %s", response.Code, response.Body.String())
			}
			_, _, history, _, _ := svc.GetSessionState()
			if len(history) != 0 {
				t.Fatal("old result entered changed session")
			}
		})
	}
}
