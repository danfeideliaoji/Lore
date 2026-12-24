package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

func TestContextRoundTrip(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	calls := 0
	var prompt string
	client := modelClient(func(req ChatCompletionRequest) string {
		calls++
		raw, _ := json.Marshal(req.Messages)
		prompt = string(raw)
		return `{"narrative":"旅人望向远处的桥。","state_changes":[]}`
	})
	open := func() *Service {
		s, err := NewProjectService(LLMConfig{APIBase: "http://model.invalid", Model: "mock", APIKey: "secret-test-only"}, client, filepath.Join(base, "projects"), filepath.Join(base, "legacy"), filepath.Join(base, "books"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	s := open()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.LoadCard("old.json", []byte(`{"name":"上一个故事"}`))
	check(err)
	_, err = s.LoadCard("card.json", []byte(`{"data":{"name":"旅人","first_mes":"入城。","character_book":{"name":"旧城","entries":[{"name":"桥","keys":["桥"],"content":"木桥"}]}}}`))
	check(err)
	original := s.projectID
	doc, err := s.Project(ctx)
	check(err)
	doc.Description = "故事设定甲"
	doc, err = s.SaveProject(ctx, original, doc.Revision, doc.Fields)
	check(err)
	book := s.worldBookStore
	if book == nil {
		t.Fatal("missing test worldbook")
	}
	entry, err := book.ReadEntry(ctx, s.worldBookID, 0)
	check(err)
	entry.Content = "青石拱桥"
	_, err = book.UpdateEntry(ctx, s.worldBookID, 0, entry.Revision, entry.EntryFields)
	check(err)
	_, err = book.CreateEntry(ctx, s.worldBookID, "add-1", worldbook.EntryFields{Name: "码头", Content: "古渡口"})
	check(err)
	oldStory := s.Memory().StoryID
	_, err = s.SendActionRequest(ctx, ActionRequest{StoryID: oldStory, RequestID: "t1", Action: "到桥边"})
	check(err)
	j := s.journal
	check(j.Summarize(j.Snapshot().Revision, 1, "旅人在桥边等候。"))
	check(j.UpdateStateSchema(ctx, j.Snapshot().Revision, storymemory.StateSchema{Fields: []storymemory.StateField{{Scope: "world", Name: "天气", Type: "string"}}}))
	check(j.SetStateField(ctx, j.Snapshot().Revision, storymemory.Change{Kind: "world_field", Key: "天气", Value: `"小雨"`}))
	before := s.Memory()
	if before.Plan == "" || j.Snapshot().Turns[0].Trace == nil {
		t.Fatal("expected plan and trace")
	}
	handler := NewServer(s).Handler()
	request := func(method, path string, body []byte, want int) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewReader(body)))
		if rec.Code != want {
			t.Fatalf("want %d, got %d: %.200s", want, rec.Code, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	path := "/api/project/context?project_id=" + original
	get := path + "&story_id=" + url.QueryEscape(oldStory) + "&revision=" + doc.Revision
	request("GET", get+"&turn=0", nil, 409)
	file := request("GET", get+"&turn=1", nil, 200)
	for _, secret := range []string{"上一个故事", "secret-test-only", "world_book_root", `"trace":`, oldStory} {
		if bytes.Contains(file, []byte(secret)) {
			t.Fatalf("leaked %s", secret)
		}
	}
	id := "p_" + strings.Repeat("b", 32)
	post := path + "&id=" + id
	request("POST", post, []byte("bad"), 400)
	request("POST", post, bytes.Replace(file, []byte("青石拱桥"), []byte("改过"), 1), 400)
	var f contextFile
	check(json.Unmarshal(file, &f))
	f.Data = bytes.Replace(f.Data, []byte(`"story_id":""`), []byte(`"story_id":"","world_book_root":"outside"`), 1)
	f.Digest = contextDigest(f.Data)
	forged, err := json.Marshal(f)
	check(err)
	request("POST", post, forged, 400)
	check(json.Unmarshal(file, &f))
	f.Data = bytes.Replace(f.Data, []byte(`"kind":"turn"`), []byte(`"kind":"start"`), 1)
	f.Digest = contextDigest(f.Data)
	forged, err = json.Marshal(f)
	check(err)
	request("POST", post, forged, 400)
	s.busy = true
	request("POST", post, file, 409)
	request("GET", get+"&turn=1", nil, 409)
	s.busy = false
	catalog, err := s.Projects(ctx)
	check(err)
	if len(catalog.Items) != 1 || catalog.CurrentID != original {
		t.Fatal("failed import published a project")
	}
	request("POST", post, file, 201)
	request("POST", post, file, 409)
	if s.projectID != original || calls != 1 {
		t.Fatal("import changed selection or called model")
	}
	copyDoc, err := s.OpenProject(ctx, original, id)
	check(err)
	if !reflect.DeepEqual(copyDoc.Fields, doc.Fields) {
		t.Fatal("project changed")
	}
	check(s.Close())
	// The imported copy and original must both survive a move before resuming.
	moved := t.TempDir()
	check(os.Rename(filepath.Join(base, "projects"), filepath.Join(moved, "projects")))
	base = moved
	s = open()
	after := s.Memory()
	if after.StoryID == oldStory || after.StoryID == "" {
		t.Fatal("story identity reused")
	}
	originalMemory := before
	before.StoryID = after.StoryID
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("memory mismatch: %+v vs %+v", before, after)
	}
	if s.journal.Snapshot().Session.WorldBookRoot != "worldbooks" {
		t.Fatal("import persisted a machine-specific path")
	}
	if s.worldBookStore.Root() == book.Root() {
		t.Fatal("shared book root")
	}
	restored, err := s.worldBookStore.Load(ctx, s.worldBookID)
	check(err)
	if len(restored.Entries) != 2 || restored.Entries[0].Content != "青石拱桥" || restored.Entries[1].Content != "古渡口" {
		t.Fatal("book edits lost")
	}
	_, err = s.SendActionRequest(ctx, ActionRequest{StoryID: after.StoryID, RequestID: "t2", Action: "过桥"})
	check(err)
	for _, expected := range []string{"故事设定甲", "旅人在桥边等候", "小雨", "青石拱桥", "回应下一轮行动"} {
		if !strings.Contains(prompt, expected) {
			t.Errorf("missing from next prompt: %s", expected)
		}
	}
	if s.Memory().TurnID != 2 || calls != 2 {
		t.Fatal("continuation failed")
	}
	_, err = s.OpenProject(ctx, id, original)
	check(err)
	if !reflect.DeepEqual(s.Memory(), originalMemory) {
		t.Fatal("source modified")
	}
}
