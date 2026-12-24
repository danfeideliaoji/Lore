package studio

import (
	"context"
	"errors"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

func (s *Service) FindCreatedWorldBookEntry(ctx context.Context, story, scope, id, requestID string) (worldbook.Entry, error) {
	s.mu.RLock()
	store, id, err := s.bookReferenceLocked(story, scope, id)
	s.mu.RUnlock()
	if err != nil {
		return worldbook.Entry{}, err
	}
	entry, err := store.FindCreatedEntry(ctx, id, requestID)
	if err != nil {
		return worldbook.Entry{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return entry, s.checkBookStoryLocked(story)
}

func (s *Service) CreateWorldBookEntry(ctx context.Context, story, scope, id, requestID string, fields worldbook.EntryFields) (worldbook.Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	store, id, err := s.bookReferenceLocked(story, scope, id)
	if err != nil {
		return worldbook.Entry{}, err
	}
	if s.busy {
		return worldbook.Entry{}, ErrBusy
	}
	if s.projects != nil {
		if err = s.projects.CheckWritable(ctx); err != nil {
			return worldbook.Entry{}, err
		}
	}
	if s.journal != nil {
		if err = s.journal.CheckWritable(ctx); err != nil {
			return worldbook.Entry{}, err
		}
	}
	entry, err := store.CreateEntry(ctx, id, requestID, fields)
	if err != nil {
		return entry, err
	}
	if s.worldBookStore != nil && store.Root() == s.worldBookStore.Root() && id == s.worldBookID {
		book, err := store.Load(ctx, id)
		if err != nil {
			return worldbook.Entry{}, errors.Join(worldbook.ErrEditUnknown, err)
		}
		s.parseRes.WorldBook = &book
	}
	return entry, nil
}
