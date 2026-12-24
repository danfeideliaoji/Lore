package studio_test

import (
	"testing"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestMatchWorldBookEntries(t *testing.T) {
	t.Parallel()

	trueVal := true
	falseVal := false

	entries := []sillytavern.BookEntry{
		{
			Name:    "青云剑法",
			Keys:    []string{"剑法", "青云"},
			Content: "青云宗基础入门剑法，威力不俗。",
			Enabled: &trueVal,
		},
		{
			Name:    "九转金丹",
			Keys:    []string{"金丹", "丹药"},
			Content: "传说中可洗髓伐骨的神奇丹药。",
			Enabled: &trueVal,
		},
		{
			Name:    "魔宗秘法",
			Keys:    []string{"魔功", "魔宗"},
			Content: "已被禁绝的魔道残卷。",
			Enabled: &falseVal, // Disabled, should be skipped even if matched
		},
		{
			Name:          "后山禁地",
			SecondaryKeys: []string{"禁地", "后山"},
			Content:       "宗门封印凶兽之处，危机重重。",
			Enabled:       nil, // default enabled
		},
	}

	t.Run("basic match and disabled check", func(t *testing.T) {
		input := "我想去后山禁地，修炼青云剑法，不知道有没有魔功残卷？"
		matched, omitted := studio.MatchWorldBookEntries(input, entries, 5, 2000)

		if omitted != 0 {
			t.Errorf("expected 0 omitted, got %d", omitted)
		}
		if len(matched) != 2 {
			t.Fatalf("expected 2 matched entries, got %d", len(matched))
		}

		names := map[string]bool{}
		for _, m := range matched {
			names[m.Name] = true
		}
		if !names["青云剑法"] || !names["后山禁地"] {
			t.Errorf("expected 青云剑法 and 后山禁地, got %v", names)
		}
		if names["魔宗秘法"] {
			t.Errorf("disabled entry 魔宗秘法 must not be matched")
		}
	})

	t.Run("bounded max entries and budget", func(t *testing.T) {
		input := "青云 剑法 金丹 禁地"
		// Set maxEntries to 1
		matched, omitted := studio.MatchWorldBookEntries(input, entries, 1, 2000)
		if len(matched) != 1 {
			t.Fatalf("expected 1 matched, got %d", len(matched))
		}
		if omitted != 2 {
			t.Errorf("expected 2 omitted, got %d", omitted)
		}
	})

	t.Run("empty input", func(t *testing.T) {
		matched, omitted := studio.MatchWorldBookEntries("", entries, 5, 2000)
		if len(matched) != 0 || omitted != 0 {
			t.Errorf("expected empty result for empty input")
		}
	})
}
