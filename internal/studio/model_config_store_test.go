package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLocalModelConfigRestoresPreservesAndClearsKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".model-config.json")
	initial := LLMConfig{APIBase: "https://initial.invalid/v1", Model: "initial", APIKey: "env-key", ThinkingMode: "enabled"}
	s := NewService(initial, nil)
	defer s.Close()
	if err := s.EnableModelConfigPersistence(path); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.ConfigureModelAndTurnContext(canceled, "https://new.invalid", "new", "key", false, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled save", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("startup wrote defaults")
	}
	enabled, calls := false, 2
	if err := s.ConfigureModelAndTurn("https://saved.invalid/v1", "saved", "synthetic-local-secret", false, &enabled, &calls); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && bytes.Contains(data, []byte("synthetic-local-secret")) {
		t.Fatal("Windows key stored in plaintext")
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(path)
		if info.Mode().Perm() != 0600 {
			t.Fatal("unsafe config permissions")
		}
	}
	response, _ := json.Marshal(s.GetSession())
	if bytes.Contains(response, []byte("synthetic-local-secret")) {
		t.Fatal("key leaked in response")
	}
	restored := NewService(initial, nil)
	defer restored.Close()
	if err = restored.EnableModelConfigPersistence(path); err != nil {
		t.Fatal(err)
	}
	if restored.llmConfig.APIKey != "synthetic-local-secret" || restored.GetConfig().Model != "saved" || restored.GetConfig().planningEnabled() || restored.GetConfig().maxTurnCalls() != 2 {
		t.Fatal("settings did not restore")
	}
	if err = restored.ConfigureModelAndTurn("https://saved.invalid/v1", "next", "", false, nil, nil); err != nil {
		t.Fatal(err)
	}
	if restored.llmConfig.APIKey != "synthetic-local-secret" {
		t.Fatal("empty input erased key")
	}
	if err = restored.ConfigureModelAndTurn("https://saved.invalid/v1", "next", "", true, nil, nil); err != nil {
		t.Fatal(err)
	}
	cleared := NewService(initial, nil)
	defer cleared.Close()
	if err = cleared.EnableModelConfigPersistence(path); err != nil {
		t.Fatal(err)
	}
	if cleared.llmConfig.APIKey != "" || cleared.GetSession().IsConfigured {
		t.Fatal("clear key resurrected environment secret")
	}
}

func TestLocalModelConfigFailureDoesNotPublishOrOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".model-config.json")
	s := NewService(LLMConfig{APIBase: "https://old.invalid", Model: "old"}, nil)
	defer s.Close()
	if err := s.EnableModelConfigPersistence(path); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfigureModelAndTurn("https://old.invalid", "old", "synthetic", false, nil, nil); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(path)
	s.modelConfig.replace = func(string, string) error { return errors.New("injected replace failure") }
	if err := s.ConfigureModelAndTurn("https://new.invalid", "new", "new-key", false, nil, nil); !errors.Is(err, ErrModelConfigUnknown) {
		t.Fatal("save failure", err)
	}
	if s.GetConfig().Model != "old" || s.llmConfig.APIKey != "synthetic" {
		t.Fatal("failed save published candidate")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(original, after) {
		t.Fatal("failed replace changed file")
	}
	if err := s.ConfigureModelAndTurn("https://new.invalid", "new", "new-key", false, nil, nil); !errors.Is(err, ErrModelConfigUnknown) {
		t.Fatal("unknown save did not freeze settings")
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"secret":"broken"}`), 0600); err != nil {
		t.Fatal(err)
	}
	broken := NewService(LLMConfig{}, nil)
	defer broken.Close()
	if err := broken.EnableModelConfigPersistence(path); err == nil {
		t.Fatal("broken settings silently accepted")
	}
	if got, _ := os.ReadFile(path); string(got) != `{"version":1,"secret":"broken"}` {
		t.Fatal("broken file overwritten")
	}
}

func TestLocalModelConfigHTTPUnknownDoesNotPoisonStoryOrLeakKey(t *testing.T) {
	s := NewService(LLMConfig{APIBase: "https://old.invalid", Model: "old", APIKey: "old-test-key"}, nil)
	defer s.Close()
	if err := s.EnableModelConfigPersistence(filepath.Join(t.TempDir(), ".model-config.json")); err != nil {
		t.Fatal(err)
	}
	s.modelConfig.replace = func(string, string) error { return errors.New("injected failure") }
	rec := httptest.NewRecorder()
	NewServer(s).Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/config", strings.NewReader(`{"api_base":"https://new.invalid","model":"new","api_key":"new-test-key"}`)))
	if rec.Code != 503 {
		t.Fatal(rec.Code)
	}
	var response map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["config_save_unknown"] != true || response["commit_unknown"] != nil {
		t.Fatal("wrong recovery domain")
	}
	if strings.Contains(rec.Body.String(), "new-test-key") || strings.Contains(rec.Body.String(), "old-test-key") {
		t.Fatal("key leaked in error")
	}
	if s.GetConfig().Model != "old" || s.GetSession().Memory.RecoveryRequired {
		t.Fatal("failed settings save changed active model or story")
	}
}

func TestLocalModelConfigPrecommitFailureCanRetry(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "settings")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s := NewService(LLMConfig{Model: "old", APIKey: "original-test-key"}, nil)
	defer s.Close()
	if err := s.EnableModelConfigPersistence(filepath.Join(dir, ".model-config.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	NewServer(s).Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/config", strings.NewReader(`{"api_base":"https://new.invalid","model":"new","api_key":"candidate-test-key"}`)))
	if rec.Code != 500 || s.GetConfig().Model != "old" || s.llmConfig.APIKey != "original-test-key" || s.modelConfig.poisoned {
		t.Fatal("known failure changed settings or blocked retry", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "candidate-test-key") {
		t.Fatal("error leaked key")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfigureModelAndTurn("https://new.invalid", "new", "candidate-test-key", false, nil, nil); err != nil {
		t.Fatal("retry failed", err)
	}
}
