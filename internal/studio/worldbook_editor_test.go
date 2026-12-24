package studio_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/studio"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

const editableCard = `{"data":{"name":"柳寒衣","character_book":{"name":"世界书","entries":[{"name":"钥匙归属","keys":["钥匙"],"enabled":true,"content":"初始设定","uid":1},{"name":"后山","keys":["后山"],"content":"旧屋在后山"}]}}}`

func TestWorldBookWriteHTTPRequiresCompleteFields(t *testing.T) {
	svc := persistent(t, filepath.Join(t.TempDir(), "stories"), "")
	if _, err := svc.LoadCard("card.json", []byte(editableCard)); err != nil {
		t.Fatal(err)
	}
	storyID := svc.Memory().StoryID
	entry, err := svc.WorldBookEntry(context.Background(), storyID, "current", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	handler := studio.NewServer(svc).Handler()
	for _, endpoint := range []struct {
		name, method, path string
	}{
		{"保存", "PUT", "/api/worldbook/entries/0"},
		{"新增", "POST", "/api/worldbook/entries"},
	} {
		t.Run(endpoint.name, func(t *testing.T) {
			for _, test := range []struct {
				name, field, value, suffix, message string
				status                              int
			}{
				{"missing-name", "name", "", "", endpoint.name + "需提供完整条目字段", 400},
				{"missing-content", "content", "", "", endpoint.name + "需提供完整条目字段", 400},
				{"missing-keys", "keys", "", "", endpoint.name + "需提供完整条目字段", 400},
				{"missing-secondary-keys", "secondary_keys", "", "", endpoint.name + "需提供完整条目字段", 400},
				{"missing-enabled", "enabled", "", "", endpoint.name + "需提供完整条目字段", 400},
				{"null-name", "name", "null", "", worldbook.ErrInvalidEdit.Error(), 400},
				{"null-content", "content", "null", "", worldbook.ErrInvalidEdit.Error(), 400},
				{"unknown-field", "unknown", "true", "", "", 400},
				{"trailing-json", "", "", " {}", worldbook.ErrInvalidEdit.Error(), 400},
				{"nullable-optionals", "", "", "", "", 200},
			} {
				t.Run(test.name, func(t *testing.T) {
					fields := map[string]json.RawMessage{
						"story_id":       json.RawMessage(`"` + storyID + `"`),
						"name":           json.RawMessage(`"完整条目"`),
						"content":        json.RawMessage(`"完整正文"`),
						"keys":           json.RawMessage(`null`),
						"secondary_keys": json.RawMessage(`null`),
						"enabled":        json.RawMessage(`null`),
					}
					if endpoint.method == "PUT" {
						fields["revision"] = json.RawMessage(`"` + entry.Revision + `"`)
					} else {
						fields["request_id"] = json.RawMessage(`"complete-fields"`)
					}
					if test.field != "" {
						delete(fields, test.field)
						if test.value != "" {
							fields[test.field] = json.RawMessage(test.value)
						}
					}
					body, err := json.Marshal(fields)
					if err != nil {
						t.Fatal(err)
					}
					rec := httptest.NewRecorder()
					handler.ServeHTTP(rec, httptest.NewRequest(endpoint.method, endpoint.path, strings.NewReader(string(body)+test.suffix)))
					if rec.Code != test.status || !strings.Contains(rec.Body.String(), test.message) {
						t.Fatalf("response = %d %s, want %d containing %q", rec.Code, rec.Body.String(), test.status, test.message)
					}
					if rec.Code == 200 {
						var saved worldbook.Entry
						if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil || saved.Keys != nil || saved.SecondaryKeys != nil || saved.Enabled != nil {
							t.Fatalf("nullable fields changed: %+v, %v", saved, err)
						}
					}
				})
			}
		})
	}
}

func TestLegacyEmbeddedBookUpgradePreservesCompletedStory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "stories")
	journal, err := storymemory.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := sillytavern.ParseCharacterCard("card.json", []byte(editableCard))
	if err != nil {
		t.Fatal(err)
	}
	if err = journal.Start(0, storymemory.Session{StoryID: "legacy-story", FileName: "card.json", Card: parsed}); err != nil {
		t.Fatal(err)
	}
	if err = journal.Commit(1, storymemory.Turn{ID: 1, RequestID: "old", PlayerInput: "交钥匙", ModelOutput: "收下钥匙", StateChanges: []storymemory.Change{{Kind: "inventory", Key: "钥匙", Value: "柳寒衣"}}}); err != nil {
		t.Fatal(err)
	}
	journal.Close()
	svc := persistent(t, root, "")
	m := svc.Memory()
	if m.StoryID != "legacy-story" || m.TurnID != 1 || m.State.Inventory["钥匙"] != "柳寒衣" {
		t.Fatal("upgrade restarted story")
	}
	ctx := context.Background()
	catalog, err := svc.WorldBooks(ctx, m.StoryID)
	if err != nil || len(catalog.Books) != 1 || !catalog.Books[0].Current {
		t.Fatalf("catalog: %+v %v", catalog, err)
	}
	page, err := svc.WorldBookEntries(ctx, m.StoryID, "current", "", "", 0, 30)
	if err != nil || page.EntryCount != 2 {
		t.Fatalf("legacy binding: %+v %v", page, err)
	}
	svc.Close()
	svc = persistent(t, root, "")
	if svc.Memory().StoryID != "legacy-story" || svc.Memory().TurnID != 1 {
		t.Fatal("second recovery reset story")
	}
}

func TestLegacyUpgradeReusesEditedLibraryDespiteJournalJSONNormalization(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "stories")
	booksRoot := filepath.Join(base, "books")
	card := []byte(`{"data":{"name":"角色","character_book": {"name": "旧书", "entries": [{"name": "条目", "keys": ["门派"], "content": "<旧设定>"}]}}}`)
	books, _ := worldbook.NewStore(booksRoot)
	imported, err := books.ImportCard(context.Background(), "card.json", card)
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := books.ReadEntry(context.Background(), imported.BookID, 0)
	fields := entry.EntryFields
	fields.Content = "已经人工修改过的设定"
	if _, err = books.UpdateEntry(context.Background(), imported.BookID, 0, entry.Revision, fields); err != nil {
		t.Fatal(err)
	}
	parsed, _ := sillytavern.ParseCharacterCard("card.json", card)
	journal, err := storymemory.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = journal.Start(0, storymemory.Session{StoryID: "old", FileName: "card.json", Card: parsed}); err != nil {
		t.Fatal(err)
	}
	journal.Close()
	svc, err := studio.NewPersistentServiceWithWorldBooks(studio.LLMConfig{}, nil, root, booksRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	catalog, err := svc.WorldBooks(context.Background(), "old")
	if err != nil || len(catalog.Books) != 1 || catalog.Books[0].BookID != imported.BookID {
		t.Fatalf("duplicated old library: %+v %v", catalog, err)
	}
	entry, err = svc.WorldBookEntry(context.Background(), "old", "current", "", 0)
	if err != nil || entry.Content != fields.Content {
		t.Fatal("legacy upgrade ignored edited source")
	}
}

func TestWorldBookEditorHTTPChangesReachNextModelAndSurviveRestart(t *testing.T) {
	var system string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req studio.ChatCompletionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		system = req.Messages[0].Content
		memoryCompletion(w, `{"narrative":"回应","state_changes":[]}`)
	}))
	defer model.Close()
	root := filepath.Join(t.TempDir(), "stories")
	svc := persistent(t, root, model.URL)
	if _, err := svc.LoadCard("card.json", []byte(editableCard)); err != nil {
		t.Fatal(err)
	}
	handler := studio.NewServer(svc).Handler()
	story := svc.Memory().StoryID
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest("GET", path, nil))
		return r
	}
	rec := get("/api/worldbook?story_id=" + story + "&limit=1")
	var page worldbook.EntryPage
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &page) != nil || page.EntryCount != 2 || len(page.Entries) != 1 {
		t.Fatalf("page %d %s", rec.Code, rec.Body.String())
	}
	rec = get("/api/worldbook/entries/0?story_id=" + story)
	var entry worldbook.Entry
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &entry) != nil {
		t.Fatal(rec.Body.String())
	}
	payload := map[string]any{"story_id": story, "revision": entry.Revision, "name": entry.Name, "keys": []string{"钥匙"}, "secondary_keys": entry.SecondaryKeys, "enabled": true, "content": "网页更新后的设定"}
	save := func(body map[string]any) *httptest.ResponseRecorder {
		data, _ := json.Marshal(body)
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest("PUT", "/api/worldbook/entries/0", strings.NewReader(string(data))))
		return r
	}
	if rec = save(payload); rec.Code != 200 {
		t.Fatalf("save %d %s", rec.Code, rec.Body.String())
	}
	fresh, _ := svc.WorldBookEntry(context.Background(), story, "current", "", 0)
	missing := map[string]any{"story_id": story, "revision": fresh.Revision, "name": "只修改标题"}
	if rec = save(missing); rec.Code != 400 {
		t.Fatalf("missing full-replacement fields: %d", rec.Code)
	}
	if rec = get("/api/worldbook?story_id=" + story + "&scope=library&book_id=../../escape"); rec.Code != 400 {
		t.Fatalf("invalid book ID: %d", rec.Code)
	}
	if _, err := svc.SendActionRequest(context.Background(), request(svc, "one", "我问钥匙")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(system, "网页更新后的设定") || strings.Contains(system, "初始设定") {
		t.Fatal("old lore reached model")
	}
	payload["content"] = "其他页面草稿"
	if rec = save(payload); rec.Code != 409 {
		t.Fatalf("stale version %d", rec.Code)
	}
	rec = get("/api/worldbook/entries/0?story_id=" + story)
	_ = json.Unmarshal(rec.Body.Bytes(), &entry)
	payload["revision"] = entry.Revision
	payload["content"] = entry.Content
	payload["enabled"] = false
	if rec = save(payload); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	if _, err := svc.SendActionRequest(context.Background(), request(svc, "two", "我继续问钥匙")); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(system, "网页更新后的设定") {
		t.Fatal("disabled entry recalled")
	}
	svc.Close()
	svc = persistent(t, root, model.URL)
	handler = studio.NewServer(svc).Handler()
	rec = get("/api/worldbook/entries/0?story_id=" + story)
	_ = json.Unmarshal(rec.Body.Bytes(), &entry)
	if rec.Code != 200 || entry.Enabled == nil || *entry.Enabled || entry.Content != "网页更新后的设定" || svc.Memory().TurnID != 2 {
		t.Fatal("restart lost edit/story")
	}
	if err := svc.RestartStory(); err != nil {
		t.Fatal(err)
	}
	if rec = save(payload); rec.Code != 409 {
		t.Fatalf("old story edit: %d", rec.Code)
	}
}
