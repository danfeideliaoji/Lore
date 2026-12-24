package storymemory

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

func TestCharacterUpdatePreservesStoryAndSourceAndRestores(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	parsed, err := sillytavern.ParseCharacterCard("card.json", []byte(`{"name":"原角色","description":"原描述","first_mes":"原开场","extensions":{"custom":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Start(0, Session{StoryID: "story", Card: parsed, OpeningID: "main"}); err != nil {
		t.Fatal(err)
	}
	if err = s.Commit(1, Turn{ID: 1, RequestID: "request", PlayerInput: "等待", ModelOutput: "原剧情。"}); err != nil {
		t.Fatal(err)
	}
	before := s.Snapshot()
	oldBytes := eventBytes(t, s)
	fields := CharacterFields{Name: "新角色", Description: "完整的新描述。", Personality: "冷静", Scenario: "城门前", SystemPrompt: "补充设定"}
	if err = s.UpdateCharacter(context.Background(), before.Revision, fields); err != nil {
		t.Fatal(err)
	}
	after := s.Snapshot()
	if after.Session.StoryID != before.Session.StoryID || len(after.Turns) != 1 || after.Turns[0].ModelOutput != "原剧情。" || after.Session.Card.Character.FirstMessage != "原开场" || after.Session.OpeningID != "main" {
		t.Fatal("story or opening changed")
	}
	if !bytes.Equal(after.Session.Card.RawCard, parsed.RawCard) || string(after.Session.Card.Character.Extensions) != string(parsed.Character.Extensions) {
		t.Fatal("source or unknown fields lost")
	}
	if CharacterFieldsOf(after.Session.Card.Character) != fields {
		t.Fatal("settings not applied")
	}
	if err = s.UpdateCharacter(context.Background(), before.Revision, fields); err != nil {
		t.Fatal("confirmed retry", err)
	}
	if s.Snapshot().Revision != after.Revision {
		t.Fatal("retry appended duplicate")
	}
	if err = s.UpdateCharacter(context.Background(), before.Revision, CharacterFields{Name: "过期覆盖"}); !errors.Is(err, ErrConflict) {
		t.Fatal("stale update", err)
	}
	all := eventBytes(t, s)
	if !bytes.HasPrefix(all, oldBytes) {
		t.Fatal("old log bytes changed")
	}
	s.Close()
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if CharacterFieldsOf(s.Snapshot().Session.Card.Character) != fields {
		t.Fatal("settings not restored")
	}
	if err = s.UpdateCharacter(context.Background(), s.Snapshot().Revision, CharacterFields{Name: " "}); err == nil {
		t.Fatal("empty name accepted")
	}
}

func eventBytes(t *testing.T, s *Store) []byte {
	t.Helper()
	rows, err := s.db.Query("SELECT record FROM story_events ORDER BY sequence")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var b bytes.Buffer
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			t.Fatal(err)
		}
		b.Write(data)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if b.Len() == 0 {
		t.Fatal("no events")
	}
	return b.Bytes()
}
