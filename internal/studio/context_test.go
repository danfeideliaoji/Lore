package studio_test

import (
	"strings"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestAssembleContext(t *testing.T) {
	t.Parallel()

	char := sillytavern.Character{
		Name:        "青云剑仙",
		Personality: "高冷淡漠",
		Scenario:    "青云山颠",
		Description: strings.Repeat("长篇设定说明。", 300), // ~2100 runes
	}

	ultraLongFirstMsg := strings.Repeat("天地初开，混沌未分，古籍记载有大道三千……", 500) // ~10,000 runes

	matchedLore := []studio.MatchedLore{
		{
			Name:        "九天神雷",
			MatchedKeys: []string{"神雷"},
			Content:     "至刚至阳之雷霆，可破万法。",
			RuneLength:  14,
		},
	}

	history := []studio.Turn{
		{
			ID:          1,
			PlayerInput: "请问师尊，何为剑意？",
			ModelOutput: "剑意者，心之所向也。",
		},
	}

	action := "弟子愿受神雷洗礼，证道长生！"

	messages, budget := studio.AssembleContext(char, ultraLongFirstMsg, matchedLore, 1, history, action)

	// Verify messages structure
	if len(messages) < 4 {
		t.Fatalf("expected at least 4 messages (system, firstMsg, history user/asst, action), got %d", len(messages))
	}

	if messages[0].Role != "system" {
		t.Errorf("messages[0] must be system, got %s", messages[0].Role)
	}
	if !strings.Contains(messages[0].Content, "青云剑仙") {
		t.Errorf("system prompt missing character name")
	}
	if !strings.Contains(messages[0].Content, "九天神雷") {
		t.Errorf("system prompt missing matched lore")
	}

	// Verify truncation of ultra long first message
	if !budget.FirstMessageTruncated {
		t.Errorf("ultra long first message must be marked as truncated")
	}
	if budget.FirstMessageTotalRunes <= studio.DefaultMaxFirstMsgRunes {
		t.Errorf("total runes should be > limit, got %d", budget.FirstMessageTotalRunes)
	}
	if budget.FirstMessageRunes > studio.DefaultMaxFirstMsgRunes+50 {
		t.Errorf("budgeted first message runes should be bounded around limit, got %d", budget.FirstMessageRunes)
	}

	// Verify budget lore counts
	if budget.LoreEntriesMatched != 2 {
		t.Errorf("expected 2 lore entries matched, got %d", budget.LoreEntriesMatched)
	}
	if budget.LoreEntriesUsed != 1 {
		t.Errorf("expected 1 lore entry used, got %d", budget.LoreEntriesUsed)
	}
	if budget.LoreOmittedCount != 1 {
		t.Errorf("expected 1 lore entry omitted, got %d", budget.LoreOmittedCount)
	}

	// Verify action content in final message
	lastMsg := messages[len(messages)-1]
	if lastMsg.Role != "user" || !strings.Contains(lastMsg.Content, action) {
		t.Errorf("last message must be user action")
	}
}
