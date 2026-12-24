// Package worldbook stores editable Markdown lore separately from the pure
// SillyTavern parser and the task execution platform.
package worldbook

import (
	"errors"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

const (
	formatVersion        = 1
	MaxEntries           = 10000
	MaxHeaderBytes       = 64 * 1024
	MaxEntryBytes        = sillytavern.MaxWorldBookJSONBytes + MaxHeaderBytes
	MaxBookMarkdownBytes = 16 * 1024 * 1024
)

var ErrNoWorldBook = errors.New("character card has no parseable embedded world book")

// ImportResult reports the published book without exposing its raw content.
type ImportResult struct {
	BookID     string                `json:"book_id"`
	Directory  string                `json:"directory"`
	Name       string                `json:"name"`
	EntryCount int                   `json:"entry_count"`
	Reused     bool                  `json:"reused"`
	Warnings   []sillytavern.Warning `json:"warnings,omitempty"`
}

type manifest struct {
	Version      int                   `json:"version"`
	ID           string                `json:"id"`
	Name         string                `json:"name"`
	SourceName   string                `json:"source_name"`
	SourceKind   string                `json:"source_kind"`
	EntryCount   int                   `json:"entry_count"`
	Warnings     []sillytavern.Warning `json:"warnings,omitempty"`
	AddedEntries []addedEntry          `json:"added_entries,omitempty"`
}

// Identity is immutable; the remaining fields and Markdown body are editable.
type entryHeader struct {
	Version       int       `yaml:"version"`
	ID            string    `yaml:"id"`
	SourceIndex   int       `yaml:"source_index"`
	UID           *int      `yaml:"uid"`
	Name          string    `yaml:"name"`
	Keys          *[]string `yaml:"keys"`
	SecondaryKeys *[]string `yaml:"secondary_keys"`
	Enabled       *bool     `yaml:"enabled"`
	Constant      *bool     `yaml:"constant,omitempty"`
}
