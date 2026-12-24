// Package storymemory stores one active local story in an append-only SQLite event log.
package storymemory

import (
	"encoding/json"
	"errors"
	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

const (
	MaxRecordBytes    = 16 * 1024 * 1024
	MaxActionRunes    = 2000
	MaxNarrativeRunes = 8000
	MaxSummaryRunes   = 1600
	MaxStateBytes     = 12000
	MaxPlanBytes      = 16 * 1024
)

var (
	ErrConflict      = errors.New("故事版本或行动请求发生冲突")
	ErrCommitUnknown = errors.New("存档写入结果未知；请关闭并重新打开存档进行恢复")
	ErrClosed        = errors.New("故事存档已关闭")
	ErrFull          = errors.New("故事存档已达到容量上限")
)

type MatchedLore struct {
	Name        string   `json:"name"`
	MatchedKeys []string `json:"matched_keys"`
	Content     string   `json:"content"`
	ByteLength  int      `json:"byte_length"`
	RuneLength  int      `json:"rune_length"`
	EntryID     string   `json:"entry_id,omitempty"`
	Source      string   `json:"source,omitempty"`
	Offset      int      `json:"offset,omitempty"`
	TotalRunes  int      `json:"total_runes,omitempty"`
}

type ContextBudget struct {
	SystemPromptRunes      int  `json:"system_prompt_runes"`
	CharacterRunes         int  `json:"character_runes"`
	CharacterTruncated     bool `json:"character_truncated"`
	FirstMessageRunes      int  `json:"first_message_runes"`
	FirstMessageTotalRunes int  `json:"first_message_total_runes"`
	FirstMessageTruncated  bool `json:"first_message_truncated"`
	LoreRunes              int  `json:"lore_runes"`
	LoreEntriesMatched     int  `json:"lore_entries_matched"`
	LoreEntriesUsed        int  `json:"lore_entries_used"`
	LoreOmittedCount       int  `json:"lore_omitted_count"`
	HistoryTurns           int  `json:"history_turns"`
	HistoryRunes           int  `json:"history_runes"`
	StateRunes             int  `json:"state_runes,omitempty"`
	SummaryRunes           int  `json:"summary_runes,omitempty"`
	DirectorPlanRunes      int  `json:"director_plan_runes,omitempty"`
	DirectorCheckRunes     int  `json:"director_check_runes,omitempty"`
	ActionRunes            int  `json:"action_runes"`
	TotalRunes             int  `json:"total_runes"`
	AgentLoreRunes         int  `json:"agent_lore_runes,omitempty"`
	AgentLoreEntries       int  `json:"agent_lore_entries,omitempty"`
	LoreCatalogRunes       int  `json:"lore_catalog_runes,omitempty"`
	PendingHistoryRunes    int  `json:"pending_history_runes,omitempty"`
}

type Turn struct {
	ID           int            `json:"id"`
	RequestID    string         `json:"request_id,omitempty"`
	PlayerInput  string         `json:"player_input"`
	RoleplayAs   string         `json:"roleplay_as,omitempty"`
	ModelOutput  string         `json:"model_output"`
	StateChanges []Change       `json:"state_changes,omitempty"`
	MatchedLore  []MatchedLore  `json:"matched_lore"`
	Budget       ContextBudget  `json:"budget"`
	Director     *DirectorNote  `json:"director,omitempty"`
	Plan         *string        `json:"plan,omitempty"`
	Execution    *TurnExecution `json:"execution,omitempty"`
	Trace        *TurnTrace     `json:"trace,omitempty"`
	TargetChars  int            `json:"target_chars,omitempty"`
}

// TurnExecution describes program validation, never independent semantic review.
type TurnExecution struct {
	Mode       string `json:"mode"`
	ModelCalls int    `json:"model_calls"`
}

// DirectorNote is a short decision artifact, never a chain of thought or a state fact.
type DirectorNote struct {
	Intent          string   `json:"intent"`
	PendingOutcomes []string `json:"pending_outcomes,omitempty"`
	Goal            string   `json:"goal"`
	NPCReactions    []string `json:"npc_reactions,omitempty"`
	Lore            []string `json:"lore,omitempty"`
	Threads         []string `json:"threads,omitempty"`
	Checked         bool     `json:"checked"`
	Revisions       int      `json:"revisions"`
}

type Session struct {
	StoryID            string                  `json:"story_id"`
	FileName           string                  `json:"file_name"`
	Card               sillytavern.ParseResult `json:"card"`
	UnsupportedScripts []string                `json:"unsupported_scripts,omitempty"`
	WorldBookRoot      string                  `json:"world_book_root,omitempty"`
	WorldBookID        string                  `json:"world_book_id,omitempty"`
	OpeningID          string                  `json:"opening_id,omitempty"`
}

type Binding struct {
	Root   string `json:"root"`
	BookID string `json:"book_id"`
}

type Change struct {
	Kind       string `json:"kind"`
	Key        string `json:"key,omitempty"`
	Value      string `json:"value"`
	Actor      string `json:"actor,omitempty"`
	SourceTurn int    `json:"source_turn,omitempty"`
}

type State struct {
	Location    string                                `json:"location,omitempty"`
	Inventory   map[string]string                     `json:"inventory"`
	Relations   map[string]string                     `json:"relations"`
	Goals       map[string]string                     `json:"goals"`
	Knowledge   map[string]map[string]string          `json:"knowledge"`
	SourceTurns map[string]int                        `json:"source_turns"`
	Schema      *StateSchema                          `json:"schema,omitempty"`
	WorldFields map[string]json.RawMessage            `json:"world_fields,omitempty"`
	ActorFields map[string]map[string]json.RawMessage `json:"actor_fields,omitempty"`
}

type Summary struct {
	CoveredTurn int    `json:"covered_turn"`
	Text        string `json:"text"`
}

type Snapshot struct {
	Revision uint64   `json:"revision"`
	Session  *Session `json:"session,omitempty"`
	Turns    []Turn   `json:"turns"`
	State    State    `json:"state"`
	Summary  Summary  `json:"summary"`
	Plan     string   `json:"plan,omitempty"`
}
