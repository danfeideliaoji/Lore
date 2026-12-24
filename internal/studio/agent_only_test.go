package studio_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestAgentOnlyRejectsRemovedModeWithoutChangingConfig(t *testing.T) {
	s := studio.NewService(studio.LLMConfig{APIBase: "http://old", Model: "m", APIKey: "secret"}, nil)
	h := studio.NewServer(s).Handler()
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("POST", "/api/config", strings.NewReader(`{"api_base":"http://new","model":"m","turn_mode":"director","clear_api_key":true}`)))
	if r.Code != 400 || s.GetConfig().APIBase != "http://old" || !s.GetSession().IsConfigured {
		t.Fatalf("removed mode changed configuration: HTTP %d", r.Code)
	}
}

func TestAgentOnlySettingsHaveNoModeSelector(t *testing.T) {
	s := studio.NewService(studio.LLMConfig{}, nil)
	h := studio.NewServer(s).Handler()
	for _, path := range []string{"/", "/api/session"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest("GET", path, nil))
		for _, removed := range []string{`id="turnMode"`, `"turn_mode"`, `"strict_json_schema"`} {
			if strings.Contains(r.Body.String(), removed) {
				t.Errorf("%s still exposes removed setting %s", path, removed)
			}
		}
	}
}
