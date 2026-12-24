package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/studio"
)

const webOpeningCard = `{"data":{"name":"开场测试","first_mes":"<!doctype html><html><body>职业菜单</body></html>","alternate_greetings":["<customized>职业</customized>","<gametxt>海风吹过码头。</gametxt><JSONPatch>[]</JSONPatch>","<gametxt>雪落在北境。</gametxt><% state.hp=10 %>"]}}`

func TestOpeningSelectionHTTPAndRecovery(t *testing.T) {
	base := t.TempDir()
	root, legacy := filepath.Join(base, "projects"), filepath.Join(base, "stories")
	svc := workspace(t, root, legacy)
	if _, err := svc.LoadCard("card.json", []byte(webOpeningCard)); err != nil {
		t.Fatal(err)
	}
	before := svc.GetSession()
	if before.Card.FirstMessage != "海风吹过码头。" || before.Card.OpeningID != "alt-2" || len(before.Card.Openings) != 2 {
		t.Fatalf("bad opening: %#v", before.Card)
	}
	post := func(story, id string) int {
		raw, _ := json.Marshal(map[string]any{"project_id": before.Project.ID, "story_id": story, "opening_id": id})
		rec := httptest.NewRecorder()
		studio.NewServer(svc).Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/restart", bytes.NewReader(raw)))
		return rec.Code
	}
	if code := post(before.Memory.StoryID, "alt-1"); code != 400 {
		t.Fatalf("invalid opening returned %d", code)
	}
	if svc.Memory().StoryID != before.Memory.StoryID {
		t.Fatal("invalid selection changed story")
	}
	if code := post(before.Memory.StoryID, "alt-3"); code != 200 {
		t.Fatalf("selection returned %d", code)
	}
	after := svc.GetSession()
	if after.Memory.StoryID == before.Memory.StoryID || after.Memory.TurnID != 0 || after.Card.FirstMessage != "雪落在北境。" {
		t.Fatalf("bad restart: %#v", after)
	}
	if code := post(before.Memory.StoryID, "alt-2"); code != 409 {
		t.Fatalf("stale selection returned %d", code)
	}
	if svc.GetSession().Card.OpeningID != "alt-3" {
		t.Fatal("stale selection replaced choice")
	}
	svc.Close()
	svc = workspace(t, root, legacy)
	recovered := svc.GetSession()
	if recovered.Card.OpeningID != "alt-3" || recovered.Card.FirstMessage != "雪落在北境。" {
		t.Fatal("selection not recovered")
	}
	if _, err := svc.RestartStorySession(); err != nil {
		t.Fatal(err)
	}
	if svc.GetSession().Card.OpeningID != "alt-3" {
		t.Fatal("ordinary restart lost selection")
	}
	ctx := context.Background()
	other, err := svc.CreateProject(ctx, before.Project.ID, "p_44444444444444444444444444444444", "另一作品")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.OpenProject(ctx, before.Project.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.LoadCard("other.json", []byte(`{"name":"另一角色","first_mes":"另一开场。"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.OpenProject(ctx, other.ID, before.Project.ID); err != nil {
		t.Fatal(err)
	}
	if svc.GetSession().Card.OpeningID != "alt-3" || svc.GetSession().Card.FirstMessage != "雪落在北境。" {
		t.Fatal("project switch lost selection")
	}
	log := savedRecords(t, filepath.Join(root, before.Project.ID, "stories", "story.db"))
	if !bytes.Contains(log, []byte("<!doctype html>")) && !bytes.Contains(log, []byte(`\u003c!doctype html\u003e`)) {
		t.Fatal("original card was lost")
	}
	if _, err := svc.LoadCard("new.json", []byte(`{"name":"新卡","first_mes":"新的开场。"}`)); err != nil {
		t.Fatal(err)
	}
	if svc.GetSession().Card.OpeningID != "main" {
		t.Fatal("new card retained old choice")
	}
}

func TestOpeningModelContextUsesCleanSelectedNarrative(t *testing.T) {
	received := make(chan []studio.ChatMessage, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []studio.ChatMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			http.Error(w, "bad input", 400)
			return
		}
		received <- input.Messages
		http.Error(w, "no completion", 400)
	}))
	defer upstream.Close()
	// The service sends the request even though this mock deliberately returns no completion.
	svc := persistent(t, t.TempDir(), upstream.URL)
	if _, err := svc.LoadCard("card.json", []byte(webOpeningCard)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RestartProjectOpening("", svc.Memory().StoryID, "alt-3"); err != nil {
		t.Fatal(err)
	}
	_, _ = svc.SendActionRequest(context.Background(), request(svc, "opening-context", "继续"))
	var messages []studio.ChatMessage
	select {
	case messages = <-received:
	default:
		t.Fatal("model request missing")
	}
	found := false
	for _, message := range messages {
		if message.Role == "assistant" && message.Content == "雪落在北境。" {
			found = true
		}
		for _, bad := range []string{"<!doctype", "职业菜单", "JSONPatch", "state.hp", "海风吹过码头"} {
			if strings.Contains(message.Content, bad) {
				t.Fatalf("opening source leaked: %s", bad)
			}
		}
	}
	if !found {
		t.Fatalf("selected opening missing: %#v", messages)
	}
}
