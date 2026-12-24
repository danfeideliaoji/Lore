package studio

import (
	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

// LLMConfig holds configuration for OpenAI-compatible chat completion.
type LLMConfig struct {
	APIBase         string `json:"api_base"`
	Model           string `json:"model"`
	APIKey          string `json:"-"` // Never expose API key in JSON
	ThinkingMode    string `json:"thinking_mode,omitempty"`
	PlanningEnabled *bool  `json:"planning_enabled,omitempty"`
	MaxTurnCalls    int    `json:"max_turn_calls,omitempty"`
}

// IsConfigured reports whether LLM has the minimum required configuration.
func (c LLMConfig) IsConfigured() bool {
	return c.APIBase != "" && c.Model != "" && c.APIKey != ""
}

// MatchedLore represents a WorldBook entry matched during context assembly.
type MatchedLore = storymemory.MatchedLore

// ContextBudget records the context token/rune breakdown and truncation state.
type ContextBudget = storymemory.ContextBudget

// Turn represents one step in the conversation.
type Turn = storymemory.Turn

// CardSummary provides safe metadata about the currently loaded card.
type CardSummary struct {
	FileName           string                `json:"file_name"`
	Name               string                `json:"name"`
	Spec               string                `json:"spec"`
	SpecVersion        string                `json:"spec_version"`
	DescriptionPreview string                `json:"description_preview"`
	DescriptionRunes   int                   `json:"description_runes"`
	FirstMessage       string                `json:"first_message"`
	FirstMessageRunes  int                   `json:"first_message_runes"`
	FirstMessageBytes  int                   `json:"first_message_bytes"`
	Openings           []OpeningPreset       `json:"openings"`
	OpeningID          string                `json:"opening_id"`
	OpeningNotice      string                `json:"opening_notice,omitempty"`
	WorldBookName      string                `json:"world_book_name"`
	WorldBookEntries   int                   `json:"world_book_entries"`
	Warnings           []sillytavern.Warning `json:"warnings"`
	UnsupportedScripts []string              `json:"unsupported_scripts"`
}

// ChatMessage represents a single message in the OpenAI chat completion format.
type ChatMessage struct {
	ReasoningContent string     `json:"reasoning_content,omitempty"`
	Role             string     `json:"role"`
	Content          string     `json:"content"`
	ToolCalls        []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string     `json:"tool_call_id,omitempty"`
}
