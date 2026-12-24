package storymemory

import (
	"context"
	"errors"
	"unicode/utf8"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

var ErrInvalidCharacter = errors.New("主角色名称不能为空且最多 512 字符，设定正文必须为有效文字")

// CharacterFields is the editable subset; source metadata and openings remain intact.
type CharacterFields struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	Personality  string `json:"personality"`
	Scenario     string `json:"scenario"`
	SystemPrompt string `json:"system_prompt"`
}

func CharacterFieldsOf(c sillytavern.Character) CharacterFields {
	return CharacterFields{c.Name, c.Description, c.Personality, c.Scenario, c.SystemPrompt}
}
func (f CharacterFields) apply(c sillytavern.Character) sillytavern.Character {
	c.Name = f.Name
	c.Description = f.Description
	c.Personality = f.Personality
	c.Scenario = f.Scenario
	c.SystemPrompt = f.SystemPrompt
	return c
}
func (f CharacterFields) valid() bool {
	if !validText(f.Name, 512) {
		return false
	}
	for _, text := range []string{f.Description, f.Personality, f.Scenario, f.SystemPrompt} {
		if !utf8.ValidString(text) {
			return false
		}
	}
	return true
}

func (s *Store) UpdateCharacter(ctx context.Context, expected uint64, fields CharacterFields) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(ctx); err != nil {
		return err
	}
	if !fields.valid() {
		return ErrInvalidCharacter
	}
	if s.snapshot.Session != nil && CharacterFieldsOf(s.snapshot.Session.Card.Character) == fields {
		return nil
	}
	return s.append(ctx, expected, event{Kind: "character", Character: &fields})
}
