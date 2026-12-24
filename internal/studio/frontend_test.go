package studio_test

import (
	"github.com/danfeideliaoji/Lore/internal/studio"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFrontendAssetsAndModelKeyUpdate(t *testing.T) {
	svc := studio.NewService(studio.LLMConfig{APIBase: "http://model", Model: "m", APIKey: "keep-secret"}, nil)
	handler := studio.NewServer(svc).Handler()
	home := httptest.NewRecorder()
	handler.ServeHTTP(home, httptest.NewRequest("GET", "/", nil))
	if home.Code != 200 || !strings.Contains(home.Body.String(), "<title>Lore</title>") || !strings.Contains(home.Body.String(), "<span>Lore</span>") {
		t.Fatal("missing Lore title")
	}
	for _, path := range []string{"/assets/storage-key.mjs", "/assets/app.js", "/assets/app.css", "/assets/story-client.mjs", "/assets/workbench.mjs", "/assets/opening-picker.mjs", "/assets/editor-state.mjs"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || rec.Body.Len() == 0 {
			t.Errorf("asset %s: %d", path, rec.Code)
		}
		if strings.HasSuffix(path, ".mjs") && !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
			t.Errorf("module MIME: %s", rec.Header().Get("Content-Type"))
		}
	}
	for _, body := range []string{`{"api_base":"http://new","model":"new"}`, `{"api_base":"http://new","model":"new","api_key":""}`} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/config", strings.NewReader(body)))
		_, _, _, configured, _ := svc.GetSessionState()
		if rec.Code != 200 || !configured {
			t.Fatal("blank/omitted key erased configured key")
		}
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/config", strings.NewReader(`{"api_base":"http://new","model":"new","clear_api_key":true}`)))
	_, _, _, configured, _ := svc.GetSessionState()
	if rec.Code != 200 || configured {
		t.Fatal("explicit clear did not remove key")
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/config", strings.NewReader(`{} {}`)))
	if rec.Code != 400 {
		t.Fatal("accepted multiple JSON config objects")
	}
}
