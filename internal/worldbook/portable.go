package worldbook

import (
	"context"
	"path/filepath"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

// Preserve exact source bytes (the book ID is their digest). JSON
// re-encoding of RawMessage would change whitespace and escapes.
type PortableBook struct {
	Metadata manifest                `json:"metadata"`
	Source   []byte                  `json:"source"`
	Entries  []sillytavern.BookEntry `json:"entries"`
}

func (s *Store) ExportBook(ctx context.Context, id string) (*PortableBook, error) {
	_, path, err := s.readManifest(id)
	if err != nil {
		return nil, err
	}
	lock, err := acquireEditLock(filepath.Join(path, ".edit.lock"))
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	defer unlockEditFile(lock)
	book, err := s.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	m, _, err := s.readManifest(id)
	if err != nil {
		return nil, err
	}
	entries := book.Entries[:m.EntryCount]
	for i := range entries {
		entries[i].RawEntry = nil
	}
	return &PortableBook{Metadata: m, Source: book.RawBook, Entries: entries}, nil
}

func (s *Store) RestoreBook(ctx context.Context, p *PortableBook) (string, error) {
	m := p.Metadata
	if m.ID != bookID(p.Source) || m.EntryCount != len(p.Entries) || (m.Version != 1 && m.Version != 2) || (m.Version == 1 && len(m.AddedEntries) > 0) {
		return "", ErrInvalidEdit
	}
	book := sillytavern.WorldBook{Name: m.Name, RawBook: p.Source, Entries: p.Entries}
	result, err := s.importBook(ctx, m.SourceName, m.SourceKind, book, m.Warnings, m.AddedEntries)
	if err != nil {
		return "", err
	}
	// Load validates the archive, immutable entry identities and added fields.
	if _, err = s.Load(ctx, result.BookID); err != nil {
		return "", err
	}
	return result.BookID, nil
}
