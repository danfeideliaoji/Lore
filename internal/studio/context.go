package studio

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

// Default context budgeting limits (in Unicode runes).
const (
	DefaultMaxCharSettingRunes = 2500
	DefaultMaxFirstMsgRunes    = 1500
	DefaultMaxLoreRunes        = 2000
	DefaultMaxLoreNameRunes    = 120
	DefaultMaxHistoryTurns     = 6
	DefaultMaxHistoryRunes     = 2000
)

const storyRoleInstruction = "【系统角色与互动游戏指令】\n你正在扮演以下角色并主持互动文字故事。请根据当前情境对玩家行动做出自然、生动的叙事反馈与对话，推动剧情发展并留有后续互动余地。\n\n"

func worldLoreLine(lore MatchedLore) string {
	label := truncateRunes(lore.Name, DefaultMaxLoreNameRunes)
	if lore.Source == alwaysOnLoreSource {
		label = "常驻 · " + label
	}
	return fmt.Sprintf("• [%s] %s\n", label, lore.Content)
}

// AssembleContext constructs an array of ChatMessages for the OpenAI chat completion API,
// enforcing explicit context budgets on character settings, worldbook lore, first message,
// and dialogue history. It returns the message slice and a detailed ContextBudget report.
func AssembleContext(
	char sillytavern.Character,
	firstMessage string,
	matchedLore []MatchedLore,
	loreOmitted int,
	history []Turn,
	playerAction string,
) ([]ChatMessage, ContextBudget) {
	budget := ContextBudget{
		LoreEntriesMatched: len(matchedLore) + loreOmitted,
		LoreEntriesUsed:    len(matchedLore),
		LoreOmittedCount:   loreOmitted,
	}

	// 1. Build System Message (Character persona + Scenario + Matched Lore)
	var sb strings.Builder
	sb.WriteString(storyRoleInstruction)

	// Character details
	var charSb strings.Builder
	charSb.WriteString(fmt.Sprintf("角色名称：%s\n", char.Name))
	if char.Personality != "" {
		charSb.WriteString(fmt.Sprintf("角色性格：%s\n", char.Personality))
	}
	if char.Scenario != "" {
		charSb.WriteString(fmt.Sprintf("当前场景：%s\n", char.Scenario))
	}
	if char.Description != "" {
		charSb.WriteString(fmt.Sprintf("角色描述与设定：%s\n", char.Description))
	}
	if char.SystemPrompt != "" {
		charSb.WriteString(fmt.Sprintf("补充提示：%s\n", char.SystemPrompt))
	}

	charText := charSb.String()
	totalCharRunes := utf8.RuneCountInString(charText)
	if totalCharRunes > DefaultMaxCharSettingRunes {
		// Truncate character settings cleanly
		runes := []rune(charText)
		charText = string(runes[:DefaultMaxCharSettingRunes]) + "\n[... 角色详细设定已按上下文预算截断 ...]\n"
		budget.CharacterTruncated = true
	}
	budget.CharacterRunes = utf8.RuneCountInString(charText)
	sb.WriteString("【角色设定】\n")
	sb.WriteString(charText)
	sb.WriteString("\n")

	// Matched World Lore
	if len(matchedLore) > 0 {
		sb.WriteString("【本轮世界设定/知识】\n")
		var loreSb strings.Builder
		for _, lore := range matchedLore {
			loreSb.WriteString(worldLoreLine(lore))
		}
		loreText := loreSb.String()
		budget.LoreRunes = utf8.RuneCountInString(loreText)
		sb.WriteString(loreText)
		sb.WriteString("\n")
	}

	systemPromptContent := sb.String()
	budget.SystemPromptRunes = utf8.RuneCountInString(systemPromptContent)

	messages := []ChatMessage{
		{
			Role:    "system",
			Content: systemPromptContent,
		},
	}

	// 2. Initial Greeting / FirstMessage as the baseline assistant turn
	if firstMessage != "" {
		budget.FirstMessageTotalRunes = utf8.RuneCountInString(firstMessage)
		firstMsgContent := firstMessage
		if budget.FirstMessageTotalRunes > DefaultMaxFirstMsgRunes {
			runes := []rune(firstMessage)
			firstMsgContent = string(runes[:DefaultMaxFirstMsgRunes]) + "\n\n[... 开场设定较长，前置部分已纳入故事背景 ...]"
			budget.FirstMessageTruncated = true
		}
		budget.FirstMessageRunes = utf8.RuneCountInString(firstMsgContent)
		messages = append(messages, ChatMessage{
			Role:    "assistant",
			Content: firstMsgContent,
		})
	}

	// 3. Dialogue History (bounded by turn count and rune length)
	historyTurns := history[recentHistoryStart(history):]

	var histRunesTotal int
	var histMsgs []ChatMessage
	for _, turn := range historyTurns {
		userR := utf8.RuneCountInString(turn.PlayerInput)
		asstR := utf8.RuneCountInString(turn.ModelOutput)
		histMsgs = append(histMsgs,
			ChatMessage{Role: "user", Content: turn.PlayerInput},
			ChatMessage{Role: "assistant", Content: turn.ModelOutput},
		)
		histRunesTotal += userR + asstR
	}

	budget.HistoryTurns = len(histMsgs) / 2
	budget.HistoryRunes = histRunesTotal
	messages = append(messages, histMsgs...)

	// 4. Current Player Action
	actionContent := strings.TrimSpace(playerAction)
	budget.ActionRunes = utf8.RuneCountInString(actionContent)
	messages = append(messages, ChatMessage{
		Role:    "user",
		Content: actionContent,
	})

	budget.TotalRunes = budget.SystemPromptRunes + budget.FirstMessageRunes + budget.HistoryRunes + budget.ActionRunes

	return messages, budget
}

// Select a contiguous suffix of complete turns. Never prefer an older turn to a
// newer one, and never split a user/assistant pair to fit the rune budget.
func recentHistoryStart(history []Turn) int {
	start, total := len(history), 0
	for start > 0 && len(history)-start < DefaultMaxHistoryTurns {
		turn := history[start-1]
		size := utf8.RuneCountInString(turn.PlayerInput) + utf8.RuneCountInString(turn.ModelOutput)
		if total+size > DefaultMaxHistoryRunes {
			break
		}
		total += size
		start--
	}
	return start
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) > max {
		return string(r[:max])
	}
	return s
}
