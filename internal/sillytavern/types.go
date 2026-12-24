package sillytavern

import (
	"encoding/json"
	"errors"
)

// Maximum input size constants.
const (
	// MaxCardJSONBytes is the upper bound for standalone JSON character card inputs (4 MiB).
	MaxCardJSONBytes = 4 * 1024 * 1024
	// MaxCardPNGBytes is the upper bound for PNG character card inputs (16 MiB).
	MaxCardPNGBytes = 16 * 1024 * 1024
	// MaxDecompressedMetadataBytes is the legacy metadata limit, retained for source compatibility.
	// PNG metadata parsing no longer enforces this value.
	MaxDecompressedMetadataBytes = 4 * 1024 * 1024
	// MaxWorldBookJSONBytes is the upper bound for standalone JSON world book inputs (4 MiB).
	MaxWorldBookJSONBytes = 4 * 1024 * 1024
)

// Sentinel errors for character card parsing.
var (
	ErrEmptyData       = errors.New("character card data is empty")
	ErrCardTooLarge    = errors.New("character card exceeds maximum allowed size")
	ErrPNGNotSupported = errors.New("png character card parsing is not supported yet")
	ErrInvalidJSON     = errors.New("invalid character card JSON")
	ErrNotAnObject     = errors.New("character card must be a single JSON object")
	ErrMultipleJSON    = errors.New("multiple JSON objects found")
	ErrMissingName     = errors.New("character card missing required name")

	// WorldBook specific sentinel errors.
	ErrMissingEntries    = errors.New("world book missing entries field")
	ErrInvalidEntries    = errors.New("world book entries field has invalid shape")
	ErrUnsupportedFormat = errors.New("unsupported world book format")

	// PNG specific sentinel errors.
	ErrInvalidPNGSignature = errors.New("invalid PNG signature")
	ErrTruncatedChunk      = errors.New("truncated PNG chunk")
	ErrInvalidChunkCRC     = errors.New("invalid PNG chunk CRC")
	ErrMissingIEND         = errors.New("missing PNG IEND chunk")
	ErrNoCardMetadata      = errors.New("no character card metadata found in PNG")
	ErrCorruptMetadata     = errors.New("corrupt character card metadata in PNG")
	ErrMetadataTooLarge    = errors.New("card metadata exceeds maximum allowed size")
)

// Warning records non-fatal issues encountered during parsing.
type Warning struct {
	Code    string `json:"code"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

// Character represents the normalized metadata of a character card.
type Character struct {
	Spec                    string          `json:"spec,omitempty"`
	SpecVersion             string          `json:"spec_version,omitempty"`
	Name                    string          `json:"name"`
	Description             string          `json:"description,omitempty"`
	Personality             string          `json:"personality,omitempty"`
	Scenario                string          `json:"scenario,omitempty"`
	FirstMessage            string          `json:"first_mes,omitempty"`
	ExampleDialogue         string          `json:"mes_example,omitempty"`
	CreatorNotes            string          `json:"creator_notes,omitempty"`
	SystemPrompt            string          `json:"system_prompt,omitempty"`
	PostHistoryInstructions string          `json:"post_history_instructions,omitempty"`
	Creator                 string          `json:"creator,omitempty"`
	CharacterVersion        string          `json:"character_version,omitempty"`
	Tags                    []string        `json:"tags,omitempty"`
	AlternateGreetings      []string        `json:"alternate_greetings,omitempty"`
	Extensions              json.RawMessage `json:"extensions,omitempty"` // data.extensions raw JSON; nil if absent
}

// BookEntry represents a single lorebook entry in an embedded character book or standalone world book.
type BookEntry struct {
	Name          string          `json:"name,omitempty"`
	Content       string          `json:"content,omitempty"`
	Keys          []string        `json:"keys,omitempty"`
	SecondaryKeys []string        `json:"secondary_keys,omitempty"`
	Enabled       *bool           `json:"enabled,omitempty"` // nil = origin not specified; distinction from explicit false
	UID           *int            `json:"uid,omitempty"`     // nil = not specified
	Constant      *bool           `json:"constant,omitempty"`
	RawEntry      json.RawMessage `json:"raw_entry,omitempty"`
}

// WorldBook represents a collection of lorebook entries.
// Full extraction logic is scheduled for Task 3.
type WorldBook struct {
	Name    string          `json:"name,omitempty"`
	Entries []BookEntry     `json:"entries,omitempty"`
	RawBook json.RawMessage `json:"raw_book,omitempty"`
}

// ParseResult represents the output of parsing a character card.
type ParseResult struct {
	SourceFormat string          `json:"source_format"` // "json" or "png"
	Character    Character       `json:"character"`
	WorldBook    *WorldBook      `json:"world_book,omitempty"`
	RawCard      json.RawMessage `json:"raw_card"` // Unmodified original JSON bytes
	Warnings     []Warning       `json:"warnings,omitempty"`
}
