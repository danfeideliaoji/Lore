package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestCharacterHTTPFullTextRetryAndRecovery(t *testing.T) {
	base := t.TempDir()
	root, legacy := filepath.Join(base, "projects"), filepath.Join(base, "stories")
	s := workspace(t, root, legacy)
	long := strings.Repeat("完整角色描述。", 100)
	raw, _ := json.Marshal(map[string]any{"name": "原角色", "description": long, "first_mes": "原始开场。", "character_book": map[string]any{"entries": []any{map[string]any{"content": "世界设定", "keys": []string{"钥匙"}}}}})
	if _, err := s.LoadCard("card.json", raw); err != nil {
		t.Fatal(err)
	}
	state := s.GetSession()
	identity := url.Values{"project_id": {state.Project.ID}, "story_id": {state.Memory.StoryID}}
	get := func() studio.CharacterDocument {
		t.Helper()
		rec := httptest.NewRecorder()
		studio.NewServer(s).Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/project/character?"+identity.Encode(), nil))
		if rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body.String())
		}
		var doc studio.CharacterDocument
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	put := func(doc studio.CharacterDocument) int {
		data, _ := json.Marshal(doc)
		rec := httptest.NewRecorder()
		studio.NewServer(s).Handler().ServeHTTP(rec, httptest.NewRequest("PUT", "/api/project/character", bytes.NewReader(data)))
		return rec.Code
	}
	doc := get()
	if doc.Fields.Description != long {
		t.Fatal("editor read truncated preview")
	}
	before := s.Memory()
	logPath := filepath.Join(root, state.Project.ID, "stories", "story.db")
	prefix := savedRecords(t, logPath)
	doc.Fields.Name = "新角色"
	doc.Fields.Description = long + "编辑尾标"
	doc.Fields.Personality = "冷静"
	doc.Fields.Scenario = "旧城"
	doc.Fields.SystemPrompt = "保持设定"
	if code := put(doc); code != 200 {
		t.Fatalf("save %d", code)
	}
	after := get()
	if after.Fields != doc.Fields || s.GetSession().Card.Name != "新角色" || s.GetSession().Card.FirstMessage != "原始开场。" || s.GetSession().Card.WorldBookEntries != 1 {
		t.Fatal("summary/opening/book mismatch")
	}
	if !reflect.DeepEqual(before, s.Memory()) {
		t.Fatal("character edit changed story facts")
	}
	if code := put(doc); code != 200 {
		t.Fatal("confirmed retry", code)
	}
	if get().Revision != after.Revision {
		t.Fatal("retry appended event")
	}
	stale := doc
	stale.Fields.Name = "旧版本覆盖"
	if code := put(stale); code != 409 {
		t.Fatal("stale version", code)
	}
	invalid := after
	invalid.Fields.Name = " "
	if code := put(invalid); code != 400 {
		t.Fatal("empty name", code)
	}
	log := savedRecords(t, logPath)
	if !bytes.HasPrefix(log, prefix) {
		t.Fatal("history rewritten")
	}
	s.Close()
	s = workspace(t, root, legacy)
	if get().Fields != doc.Fields {
		t.Fatal("restart lost edit")
	}
	if _, err := s.RestartStorySession(); err != nil {
		t.Fatal(err)
	}
	if s.GetSession().Card.Name != "新角色" {
		t.Fatal("story restart lost edit")
	}
	if code := put(after); code != 409 {
		t.Fatal("old story accepted", code)
	}
	if _, err := s.LoadCard("new.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	if s.GetSession().Card.Name != "柳寒衣" {
		t.Fatal("new card retained old edit")
	}
}

func TestCharacterSaveRejectsGenerationAndAdvancedTurn(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		memoryCompletion(w, `{"narrative":"你在城门前等待。","state_changes":[]}`)
	}))
	defer upstream.Close()
	defer unblock()
	base := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, err := studio.NewProjectService(studio.LLMConfig{APIBase: upstream.URL, Model: "mock", APIKey: "synthetic"}, nil, filepath.Join(base, "projects"), filepath.Join(base, "stories"), filepath.Join(base, "books"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	state := s.GetSession()
	doc, err := s.PrimaryCharacter(ctx, state.Project.ID, state.Memory.StoryID)
	if err != nil {
		t.Fatal(err)
	}
	doc.Fields.Description = "忙时不能改写"
	done := make(chan error, 1)
	go func() { _, err := s.SendActionRequest(ctx, request(s, "character-busy", "等待")); done <- err }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("model did not start")
	}
	if _, err = s.SavePrimaryCharacter(ctx, doc); !errors.Is(err, studio.ErrBusy) {
		t.Fatal("busy save", err)
	}
	unblock()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if _, err = s.SavePrimaryCharacter(ctx, doc); !errors.Is(err, studio.ErrSessionChanged) {
		t.Fatal("stale turn save", err)
	}
	if s.GetSession().Card.DescriptionPreview == doc.Fields.Description {
		t.Fatal("rejected edit published")
	}
}

func TestCharacterEditsReachNextModelRequest(t *testing.T) {
	seen := make(chan []studio.ChatMessage, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []studio.ChatMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			http.Error(w, "bad", 400)
			return
		}
		seen <- input.Messages
		http.Error(w, "synthetic stop", 400)
	}))
	defer upstream.Close()
	base := t.TempDir()
	s, err := studio.NewProjectService(studio.LLMConfig{APIBase: upstream.URL, Model: "mock", APIKey: "synthetic"}, nil, filepath.Join(base, "projects"), filepath.Join(base, "stories"), filepath.Join(base, "books"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	state := s.GetSession()
	doc, err := s.PrimaryCharacter(context.Background(), state.Project.ID, state.Memory.StoryID)
	if err != nil {
		t.Fatal(err)
	}
	doc.Fields.Description = "角色编辑正文标记"
	doc.Fields.Personality = "角色编辑性格标记"
	doc.Fields.Scenario = "角色编辑场景标记"
	doc.Fields.SystemPrompt = "角色编辑提示标记"
	if _, err = s.SavePrimaryCharacter(context.Background(), doc); err != nil {
		t.Fatal(err)
	}
	_, _ = s.SendActionRequest(context.Background(), request(s, "character-next-turn", "继续"))
	select {
	case messages := <-seen:
		for _, marker := range []string{doc.Fields.Description, doc.Fields.Personality, doc.Fields.Scenario, doc.Fields.SystemPrompt} {
			if !strings.Contains(messages[0].Content, marker) {
				t.Fatalf("model missing %s", marker)
			}
		}
	default:
		t.Fatal("model not called")
	}
}
