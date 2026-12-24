package studio_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestPersistentHTTPContractAndRecovery(t *testing.T) {
	var calls atomic.Int32
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		memoryCompletion(w, `{"narrative":"柳寒衣收下钥匙","state_changes":[{"kind":"inventory","key":"钥匙","value":"柳寒衣"}]}`)
	}))
	defer llm.Close()
	root := t.TempDir()
	s := persistent(t, root, llm.URL)
	_, _ = s.LoadCard("c.json", []byte(memoryCard))
	handler := studio.NewServer(s).Handler()
	send := func(path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		return rec
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/memory", nil))
	var memory studio.MemoryStatus
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &memory) != nil || memory.StoryID == "" {
		t.Fatalf("memory route: %d %s", rec.Code, rec.Body.String())
	}
	req := request(s, "same", "交钥匙")
	data, _ := json.Marshal(req)
	for i := 0; i < 2; i++ {
		if rec = send("/api/action", string(data)); rec.Code != 200 {
			t.Fatalf("send/retry %d: %s", rec.Code, rec.Body.String())
		}
	}
	if calls.Load() != 1 {
		t.Fatal("duplicate model call")
	}
	stale := req
	stale.RequestID = "new"
	data, _ = json.Marshal(stale)
	if rec = send("/api/action", string(data)); rec.Code != 409 {
		t.Fatalf("stale turn: %d", rec.Code)
	}
	for _, body := range []string{`{"action":"缺少幂等标识"}`, `{"action":"x","request_id":"a","story_id":"x","unknown":1}`, `{} {}`, `{"action":"` + strings.Repeat("长", 2001) + `","request_id":"a","story_id":"x"}`} {
		if rec = send("/api/action", body); rec.Code != 400 {
			t.Fatalf("invalid body status %d: %s", rec.Code, body)
		}
	}
	if rec = send("/api/action", strings.Repeat(" ", 20000)); rec.Code != 413 {
		t.Fatalf("body limit: %d", rec.Code)
	}
	s.Close()
	s = persistent(t, root, llm.URL)
	handler = studio.NewServer(s).Handler()
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/session", nil))
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte("收下钥匙")) || bytes.Contains(rec.Body.Bytes(), []byte("secret-not-in-journal")) {
		t.Fatal("session recovery/exposed key")
	}
	if rec = send("/api/restart", `{}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	data, _ = json.Marshal(req)
	if rec = send("/api/action", string(data)); rec.Code != 409 {
		t.Fatalf("stale story: %d", rec.Code)
	}
}
