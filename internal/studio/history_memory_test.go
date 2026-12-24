package studio_test

import (
	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"github.com/danfeideliaoji/Lore/internal/studio"
	"strings"
	"testing"
)

func TestHistoryBudgetKeepsLatestCompleteTurn(t *testing.T) {
	history := []studio.Turn{{ID: 1, PlayerInput: "旧问题", ModelOutput: strings.Repeat("旧", 1500)}, {ID: 2, PlayerInput: "最新问题", ModelOutput: strings.Repeat("新", 1500)}}
	messages, _ := studio.AssembleContext(sillytavern.Character{Name: "角色"}, "", nil, 0, history, "下一步")
	text := ""
	for _, msg := range messages {
		text += msg.Content
	}
	if !strings.Contains(text, "最新问题") || strings.Contains(text, "旧问题") {
		t.Fatal("context budget discarded latest turn")
	}
}
