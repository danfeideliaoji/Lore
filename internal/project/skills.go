package project

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	MaxSkills = 16
)

// Skill is a user-authored instruction attached to one creative project.
type Skill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
	Enabled     bool   `json:"enabled"`
}

func validateSkills(skills []Skill) error {
	if len(skills) > MaxSkills {
		return fmt.Errorf("%w，每部作品最多保存 %d 个 Skill", ErrInvalid, MaxSkills)
	}
	ids := make(map[string]bool, len(skills))
	for _, skill := range skills {
		if !textOK(skill.ID, 80, true) || ids[skill.ID] {
			return fmt.Errorf("%w，Skill 标识必须唯一且为 1–80 个字符", ErrInvalid)
		}
		ids[skill.ID] = true
		if !utf8.ValidString(skill.Name) || strings.TrimSpace(skill.Name) == "" {
			return fmt.Errorf("%w，Skill 名称不能为空", ErrInvalid)
		}
		if !utf8.ValidString(skill.Description) {
			return fmt.Errorf("%w，Skill 风格介绍不是有效 UTF-8", ErrInvalid)
		}
		if !utf8.ValidString(skill.Content) || strings.TrimSpace(skill.Content) == "" {
			return fmt.Errorf("%w，Skill 正文不能为空", ErrInvalid)
		}
	}
	return nil
}
