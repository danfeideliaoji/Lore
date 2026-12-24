package project

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func testSkill() Skill {
	return Skill{ID: "skill-lore", Name: "世界书主动检索", Description: "需要确认设定时使用", Content: "先检索世界书，再依据已读正文写作。", Enabled: true}
}

func TestProjectSkillLongFieldsAreAccepted(t *testing.T) {
	skill := Skill{ID: "a", Name: strings.Repeat("名", 100), Description: strings.Repeat("介", 300), Content: strings.Repeat("文", 20000), Enabled: true}
	if err := validate(Fields{Title: "测试", Skills: []Skill{skill}}); err != nil {
		t.Fatal("long skill rejected", err)
	}
}

func TestProjectSkillsPersistAndPreserveLegacySaves(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	doc, err := store.Create(ctx, testID, "技能作品")
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Skills) != 0 {
		t.Fatal("old document must begin with no skills")
	}
	unchanged, err := store.Save(ctx, doc.ID, doc.Revision, doc.Fields)
	if err != nil || unchanged.Revision != doc.Revision {
		t.Fatal("legacy no-op save changed the document", err)
	}
	fields := doc.Fields
	fields.Skills = []Skill{testSkill()}
	saved, err := store.Save(ctx, doc.ID, doc.Revision, fields)
	if err != nil {
		t.Fatal(err)
	}
	legacy := saved.Fields
	legacy.Skills = nil
	legacy.Outline = "旧调用方修改的大纲"
	saved, err = store.Save(ctx, doc.ID, saved.Revision, legacy)
	if err != nil || !reflect.DeepEqual(saved.Skills, fields.Skills) {
		t.Fatal("legacy save erased selected skills", err)
	}
	store.Close()
	store, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	restored, err := store.Get(ctx, doc.ID)
	if err != nil || !reflect.DeepEqual(restored.Skills, fields.Skills) || restored.Outline != legacy.Outline {
		t.Fatal("skill settings were not restored", err)
	}
	cleared := restored.Fields
	cleared.Skills = []Skill{}
	empty, err := store.Save(ctx, doc.ID, restored.Revision, cleared)
	if err != nil || len(empty.Skills) != 0 {
		t.Fatal("explicit empty list did not clear skills", err)
	}
	retry, err := store.Save(ctx, doc.ID, restored.Revision, cleared)
	if err != nil || retry.Revision != empty.Revision {
		t.Fatal("lost clear response was not idempotent", err)
	}
}

func TestProjectSkillValidation(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Skill)
	}{
		{"missing_id", func(s *Skill) { s.ID = "" }},
		{"long_id", func(s *Skill) { s.ID = strings.Repeat("字", 81) }},
		{"blank_name", func(s *Skill) { s.Name = " \n" }},
		{"blank_content", func(s *Skill) { s.Content = "\n " }},
		{"invalid_utf8", func(s *Skill) { s.Content = string([]byte{0xff}) }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			skill := testSkill()
			test.edit(&skill)
			if err := validate(Fields{Title: "测试", Skills: []Skill{skill}}); !errors.Is(err, ErrInvalid) {
				t.Fatalf("invalid skill accepted: %v", err)
			}
		})
	}
	duplicate := []Skill{testSkill(), testSkill()}
	if err := validate(Fields{Title: "测试", Skills: duplicate}); !errors.Is(err, ErrInvalid) {
		t.Fatal("duplicate skill IDs accepted", err)
	}
	tooMany := make([]Skill, 17)
	for i := range tooMany {
		tooMany[i] = testSkill()
		tooMany[i].ID = strings.Repeat("x", i+1)
	}
	if err := validate(Fields{Title: "测试", Skills: tooMany}); !errors.Is(err, ErrInvalid) {
		t.Fatal("unbounded skill count accepted", err)
	}
}

func TestEnabledProjectSkillsAcceptLongCombinedText(t *testing.T) {
	skills := []Skill{
		{ID: "a", Name: "甲", Description: "乙", Content: strings.Repeat("字", 7998), Enabled: true},
		{ID: "b", Name: "丙", Description: "丁", Content: strings.Repeat("字", 7998), Enabled: true},
	}
	if err := validate(Fields{Title: "测试", Skills: skills}); err != nil {
		t.Fatal("exact Unicode budget rejected", err)
	}
	skills[1].Content += "字"
	if err := validate(Fields{Title: "测试", Skills: skills}); err != nil {
		t.Fatal("long enabled text rejected", err)
	}
	skills[1].Enabled = false
	if err := validate(Fields{Title: "测试", Skills: skills}); err != nil {
		t.Fatal("disabled skill consumed the enabled budget", err)
	}
}
