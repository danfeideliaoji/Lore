package studio

import (
	"strings"
	"unicode/utf8"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

const alwaysOnLoreSource = "always_on"

func alwaysOnWorldBookLore(entries []sillytavern.BookEntry) []MatchedLore {
	var matched []MatchedLore
	for _, entry := range entries {
		if entry.Constant == nil || !*entry.Constant || (entry.Enabled != nil && !*entry.Enabled) {
			continue
		}
		lore := loreMatch(entry, nil)
		lore.Source = alwaysOnLoreSource
		matched = append(matched, lore)
	}
	return matched
}

func loreMatch(entry sillytavern.BookEntry, keys []string) MatchedLore {
	name := entry.Name
	if name == "" {
		name = "未命名条目"
	}
	return MatchedLore{
		Name: name, MatchedKeys: keys, Content: entry.Content,
		ByteLength: len(entry.Content), RuneLength: utf8.RuneCountInString(entry.Content),
	}
}

// MatchWorldBookEntries scans enabled, non-constant entries against the player action and recent context.
// It returns a bounded slice of matched entries, preserving explainability of which keys hit,
// and enforces maxEntries and maxLoreRunes limits.
func MatchWorldBookEntries(
	text string,
	entries []sillytavern.BookEntry,
	maxEntries int,
	maxLoreRunes int,
) (matched []MatchedLore, omittedCount int) {
	if text == "" || len(entries) == 0 || maxEntries <= 0 || maxLoreRunes <= 0 {
		return nil, 0
	}

	lowerText := strings.ToLower(text)
	var candidates []MatchedLore

	for _, entry := range entries {
		if (entry.Enabled != nil && !*entry.Enabled) || (entry.Constant != nil && *entry.Constant) {
			continue
		}

		var hitKeys []string
		// Check primary keys
		for _, k := range entry.Keys {
			trimmed := strings.TrimSpace(k)
			if trimmed != "" && strings.Contains(lowerText, strings.ToLower(trimmed)) {
				hitKeys = append(hitKeys, trimmed)
			}
		}

		// Check secondary keys
		for _, k := range entry.SecondaryKeys {
			trimmed := strings.TrimSpace(k)
			if trimmed != "" && strings.Contains(lowerText, strings.ToLower(trimmed)) {
				hitKeys = append(hitKeys, trimmed)
			}
		}

		if len(hitKeys) > 0 {
			candidates = append(candidates, loreMatch(entry, hitKeys))
		}
	}

	// Apply bounded context budget: maxEntries and maxLoreRunes
	totalRunes := 0
	for _, cand := range candidates {
		if len(matched) >= maxEntries {
			omittedCount++
			continue
		}
		if totalRunes+cand.RuneLength > maxLoreRunes && len(matched) > 0 {
			// Exceeds total lore budget
			omittedCount++
			continue
		}
		matched = append(matched, cand)
		totalRunes += cand.RuneLength
	}

	return matched, omittedCount
}
