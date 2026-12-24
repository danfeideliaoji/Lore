package studio

import (
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

// Narrative extraction follows Denova's character_card_sanitize.go. This is
// plain-text conversion, not a sanitizer for executing or rendering card HTML.
var (
	openingGameText      = regexp.MustCompile(`(?is)<gametxt\b[^>]*>(.*?)</gametxt>`)
	openingComments      = regexp.MustCompile(`(?s)<!--.*?-->`)
	openingScripts       = regexp.MustCompile(`(?is)<(?:script|style)\b[^>]*>.*?</(?:script|style)>`)
	openingRuntime       = regexp.MustCompile(`(?is)<(?:UpdateVariable|JSONPatch|variables?|state|statusbar|initvar)\b[^>]*>.*?</(?:UpdateVariable|JSONPatch|variables?|state|statusbar|initvar)>`)
	openingRuntimeSingle = regexp.MustCompile(`(?is)<(?:UpdateVariable|JSONPatch|StatusPlaceHolderImpl)\b[^>]*\/?>`)
	openingTemplates     = regexp.MustCompile(`(?s)<%.*?%>`)
	openingCode          = regexp.MustCompile("(?is)```(?:json|javascript|js|typescript|ts|html|css)?\\s*.*?```")
	openingTags          = regexp.MustCompile(`(?s)<[^>]+>`)
	openingPage          = regexp.MustCompile(`(?is)<(?:!doctype|html\b|script\b|style\b|customized\b)`)
	openingTitle         = regexp.MustCompile(`^\s*(?:[【\[《].{1,80}[】\]》]|#{1,3}\s*.{1,80})\s*$`)
)

type OpeningPreset struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

func narrativeOpening(value string) string {
	value = html.UnescapeString(strings.ReplaceAll(value, "\r\n", "\n"))
	value = openingComments.ReplaceAllString(value, "")
	if matches := openingGameText.FindAllStringSubmatch(value, -1); len(matches) > 0 {
		parts := make([]string, 0, len(matches))
		for _, m := range matches {
			parts = append(parts, m[1])
		}
		value = strings.Join(parts, "\n")
	} else if openingPage.MatchString(value) {
		return ""
	}
	for _, pattern := range []*regexp.Regexp{openingScripts, openingRuntime, openingRuntimeSingle, openingTemplates, openingCode} {
		value = pattern.ReplaceAllString(value, "")
	}
	value = openingTags.ReplaceAllString(value, "\n")
	lines := strings.Split(value, "\n")
	compact := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" && (len(compact) == 0 || compact[len(compact)-1] == "") {
			continue
		}
		compact = append(compact, line)
	}
	value = strings.TrimSpace(strings.Join(compact, "\n"))
	if openingTitle.MatchString(value) {
		return ""
	}
	if runes := []rune(value); len(runes) > 4000 {
		value = string(runes[:4000])
	}
	return value
}

func cardOpenings(char sillytavern.Character) []OpeningPreset {
	presets := make([]OpeningPreset, 0, 1+len(char.AlternateGreetings))
	if text := narrativeOpening(char.FirstMessage); text != "" {
		presets = append(presets, OpeningPreset{"main", "主开场白", text})
	}
	for i, greeting := range char.AlternateGreetings {
		if text := narrativeOpening(greeting); text != "" {
			presets = append(presets, OpeningPreset{fmt.Sprintf("alt-%d", i+1), fmt.Sprintf("备用开场白 %d", i+1), text})
		}
	}
	return presets
}

func openingCharacter(char sillytavern.Character, id string) sillytavern.Character {
	presets := cardOpenings(char)
	char.FirstMessage = ""
	for _, preset := range presets {
		if id == "" || preset.ID == id {
			char.FirstMessage = preset.Content
			break
		}
	}
	return char
}

func (s *Service) openingCharacterLocked() sillytavern.Character {
	return openingCharacter(s.parseRes.Character, s.openingID)
}

func (s *Service) selectedOpeningIDLocked() string {
	if s.openingID != "" {
		return s.openingID
	}
	if presets := cardOpenings(s.parseRes.Character); len(presets) > 0 {
		return presets[0].ID
	}
	return ""
}

func (s *Service) openingNoticeLocked() string {
	char := s.parseRes.Character
	if len(cardOpenings(char)) == 0 {
		return "此卡没有可用的叙事开场；网页、脚本或菜单开场已跳过，可以直接输入行动。"
	}
	for _, original := range append([]string{char.FirstMessage}, char.AlternateGreetings...) {
		if strings.TrimSpace(original) != narrativeOpening(original) {
			return "已提取叙事开场；网页、脚本、变量和状态栏代码不会执行。"
		}
	}
	return ""
}
