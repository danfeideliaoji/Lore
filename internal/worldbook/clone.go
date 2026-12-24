package worldbook

import (
	"context"
	"os"
	"path/filepath"
)

// CloneTo publishes the current edited fields with the unchanged original archive.
// An existing destination is retained so retries never overwrite its independent edits.
func (s *Store) CloneTo(ctx context.Context, target *Store, id string) (ImportResult, error) {
	if target == nil || !validBookID(id) {
		return ImportResult{}, ErrInvalidEdit
	}
	if _, err := os.Lstat(filepath.Join(target.root, id)); err == nil {
		if _, err = target.Load(ctx, id); err != nil {
			return ImportResult{}, err
		}
		m, path, err := target.readManifest(id)
		return result(m, path, true), err
	} else if !os.IsNotExist(err) {
		return ImportResult{}, err
	}
	// Coordinate with the existing editor while taking a complete source snapshot.
	_, path, err := s.readManifest(id)
	if err != nil {
		return ImportResult{}, err
	}
	lock, err := acquireEditLock(filepath.Join(path, ".edit.lock"))
	if err != nil {
		return ImportResult{}, err
	}
	defer lock.Close()
	defer unlockEditFile(lock)
	book, err := s.Load(ctx, id)
	if err != nil {
		return ImportResult{}, err
	}
	m, _, err := s.readManifest(id)
	if err != nil {
		return ImportResult{}, err
	}
	book.Entries = book.Entries[:m.EntryCount]
	return target.importBook(ctx, m.SourceName, m.SourceKind, book, m.Warnings, m.AddedEntries)
}
