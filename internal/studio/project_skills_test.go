package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestProjectSkillFullTextSelectionRecoveryAndConfirmedRetry(t *testing.T) {
	ctx := context.Background()
	content := "## 文风说明\n" + strings.Repeat("完整文风说明", 3000) + "全文尾部标记"
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire studio.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
			t.Error(err)
		}
		prompt := wire.Messages[0].Content
		if calls.Add(1) == 1 {
			if !strings.Contains(prompt, content) || !strings.Contains(prompt, "适用于设定核查") || !strings.Contains(prompt, "【本轮启用的 Skill】") || !strings.Contains(prompt, "每一项均用于指导本轮文风") {
				t.Error("enabled skill was missing or truncated behind the project context limit")
			}
		} else if strings.Contains(prompt, "全文尾部标记") {
			t.Error("disabled or another project's skill leaked into a new action")
		}
		if strings.Contains(prompt, "禁用技能私有正文") {
			t.Error("disabled skill entered the prompt")
		}
		agentReply(w, "柳寒衣在岸上等候。", `{"state_changes":[]}`)
	}))
	defer model.Close()
	base := t.TempDir()
	planning := false
	open := func() *studio.Service {
		s, err := studio.NewProjectService(studio.LLMConfig{APIBase: model.URL, Model: "mock", APIKey: "synthetic", PlanningEnabled: &planning}, nil, filepath.Join(base, "projects"), filepath.Join(base, "legacy"), filepath.Join(base, "worldbooks"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	s := open()
	if _, err := s.LoadCard("synthetic.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Project(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before := s.Memory()
	fields := doc.Fields
	fields.Outline = strings.Repeat("大纲背景", 3000)
	fields.Skills = []project.Skill{
		{ID: "lore", Name: "主动检索", Description: "适用于设定核查", Content: content, Enabled: true},
		{ID: "disabled", Name: "已关闭", Content: "禁用技能私有正文", Enabled: false},
	}
	if _, err = s.SaveProject(ctx, doc.ID, doc.Revision, fields); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, s.Memory()) {
		t.Fatal("saving project skills changed story facts")
	}
	s.Close()
	s = open()
	req := request(s, "skill-action", "继续观察")
	turn, err := s.SendActionRequest(ctx, req)
	if err != nil || calls.Load() != 1 || turn.Execution.ModelCalls != 1 {
		t.Fatal("full text injection must not add a model call", err)
	}
	if !strings.Contains(turn.Trace.Calls[0].Request, "全文尾部标记") {
		t.Fatal("actual request trace omitted the skill")
	}
	doc, err = s.Project(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fields = doc.Fields
	fields.Skills[0].Enabled = false
	if _, err = s.SaveProject(ctx, doc.ID, doc.Revision, fields); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SendActionRequest(ctx, req); err != nil || calls.Load() != 1 {
		t.Fatal("confirmed retry called the model after a skill edit", err)
	}
	if _, err = s.SendActionRequest(ctx, request(s, "disabled-action", "继续等候")); err != nil {
		t.Fatal(err)
	}
	otherID := "p_22222222222222222222222222222222"
	if _, err = s.CreateProject(ctx, doc.ID, otherID, "另一作品"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.OpenProject(ctx, doc.ID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.LoadCard("synthetic.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SendActionRequest(ctx, request(s, "other-action", "继续等候")); err != nil || calls.Load() != 3 {
		t.Fatal("another project did not stay isolated", err)
	}
}

func TestProjectSkillHTTPPreservesOmittedFieldsAndClearsExplicitEmpty(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	s := workspace(t, filepath.Join(base, "projects"), filepath.Join(base, "stories"))
	doc, err := s.Project(ctx)
	if err != nil {
		t.Fatal(err)
	}
	save := func(fields project.Fields) studio.ProjectSnapshot {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"project_id": doc.ID, "revision": doc.Revision, "fields": fields})
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest("PUT", "/api/project", bytes.NewReader(body))
		studio.NewServer(s).Handler().ServeHTTP(recorder, req)
		if recorder.Code != http.StatusOK {
			t.Fatalf("save HTTP %d: %s", recorder.Code, recorder.Body.String())
		}
		var saved studio.ProjectSnapshot
		if err := json.Unmarshal(recorder.Body.Bytes(), &saved); err != nil {
			t.Fatal(err)
		}
		return saved
	}
	fields := doc.Fields
	fields.Skills = []project.Skill{{ID: "lore", Name: "主动检索", Content: "查阅世界书正文。", Enabled: true}}
	doc = save(fields)
	fields = doc.Fields
	fields.Skills = nil
	fields.Description = "旧调用修改简介"
	doc = save(fields)
	if len(doc.Skills) != 1 || !doc.Skills[0].Enabled {
		t.Fatal("an omitted field erased skills through HTTP")
	}
	// json.Marshal omits an empty omitempty slice, so send an explicit array.
	body, _ := json.Marshal(map[string]any{"project_id": doc.ID, "revision": doc.Revision, "fields": map[string]any{"title": doc.Title, "description": doc.Description, "outline": doc.Outline, "characters": doc.Characters, "chapters": doc.Chapters, "skills": []any{}}})
	recorder := httptest.NewRecorder()
	studio.NewServer(s).Handler().ServeHTTP(recorder, httptest.NewRequest("PUT", "/api/project", bytes.NewReader(body)))
	after, err := s.Project(ctx)
	if recorder.Code != http.StatusOK || err != nil || len(after.Skills) != 0 {
		t.Fatal("explicit empty skills were not cleared through HTTP", err)
	}
}
