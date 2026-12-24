package studio

import (
	"context"
	"fmt"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

// LoadWorldBook binds a local book to the current card and starts a fresh story.
// Future actions reload its Markdown so saved edits take effect immediately.
func (s *Service) LoadWorldBook(ctx context.Context, store *worldbook.Store, bookID string) error {
	if store == nil {
		return fmt.Errorf("world book store is nil")
	}
	s.mu.RLock()
	hasCard, revision, library := s.hasCard, s.sessionRevision, s.worldBookLibrary
	s.mu.RUnlock()
	if !hasCard {
		return ErrNoCardLoaded
	}
	if library != nil && store.Root() != library.Root() {
		if _, err := store.CloneTo(ctx, library, bookID); err != nil {
			return err
		}
		store = library
	}
	book, err := store.Load(ctx, bookID)
	if err != nil {
		return fmt.Errorf("load local world book: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionRevision != revision {
		return ErrSessionChanged
	}
	if s.closed {
		return storymemory.ErrClosed
	}
	if s.journal != nil {
		parsed := s.parseRes
		parsed.WorldBook = &book
		if err := s.startPersistentLocked(parsed, s.fileName, s.unsuppKeys, store, bookID, s.openingID); err != nil {
			return err
		}
	}
	s.cancelInflightLocked()
	s.worldBookStore = store
	s.worldBookID = bookID
	s.parseRes.WorldBook = &book
	s.turns = nil
	s.turnSeq = 0
	s.sessionRevision++
	return nil
}
