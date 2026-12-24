package studio

import (
	"context"
	"errors"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

type WorldBookChoice struct {
	worldbook.BookInfo
	Scope   string `json:"scope"`
	Current bool   `json:"current"`
}
type WorldBookCatalog struct {
	StoryID string            `json:"story_id"`
	Books   []WorldBookChoice `json:"books"`
}

func (s *Service) checkBookStoryLocked(story string) error {
	if s.closed {
		return storymemory.ErrClosed
	}
	current := ""
	if s.journal != nil {
		snap := s.journal.Snapshot()
		if snap.Session != nil {
			current = snap.Session.StoryID
		}
	}
	if current != story {
		if s.projects != nil && current == "" && story == "empty:"+s.projectID {
			return nil
		}
		return ErrSessionChanged
	}
	return nil
}

func (s *Service) WorldBooks(ctx context.Context, story string) (WorldBookCatalog, error) {
	s.mu.RLock()
	err := s.checkBookStoryLocked(story)
	library, current, currentID := s.worldBookLibrary, s.worldBookStore, s.worldBookID
	s.mu.RUnlock()
	if err != nil {
		return WorldBookCatalog{}, err
	}
	result := WorldBookCatalog{StoryID: story, Books: []WorldBookChoice{}}
	found := false
	if library != nil {
		items, err := library.Catalog(ctx)
		if err != nil {
			return result, err
		}
		for _, item := range items {
			active := current != nil && library.Root() == current.Root() && item.BookID == currentID
			found = found || active
			result.Books = append(result.Books, WorldBookChoice{item, "library", active})
		}
	}
	if current != nil && !found {
		book, err := current.Load(ctx, currentID)
		if err != nil {
			return result, err
		}
		result.Books = append(result.Books, WorldBookChoice{worldbook.BookInfo{BookID: currentID, Name: book.Name, EntryCount: len(book.Entries)}, "current", true})
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err = s.checkBookStoryLocked(story); err != nil {
		return WorldBookCatalog{}, err
	}
	return result, nil
}

func (s *Service) bookReferenceLocked(story, scope, id string) (*worldbook.Store, string, error) {
	if err := s.checkBookStoryLocked(story); err != nil {
		return nil, "", err
	}
	switch scope {
	case "", "current":
		if s.worldBookStore == nil {
			return nil, "", worldbook.ErrNoWorldBook
		}
		if id != "" && id != s.worldBookID {
			return nil, "", worldbook.ErrInvalidEdit
		}
		return s.worldBookStore, s.worldBookID, nil
	case "library":
		if s.worldBookLibrary == nil || !worldbook.IsBookID(id) {
			return nil, "", worldbook.ErrInvalidEdit
		}
		return s.worldBookLibrary, id, nil
	default:
		return nil, "", worldbook.ErrInvalidEdit
	}
}

func (s *Service) WorldBookEntries(ctx context.Context, story, scope, id, query string, offset, limit int) (worldbook.EntryPage, error) {
	s.mu.RLock()
	store, id, err := s.bookReferenceLocked(story, scope, id)
	s.mu.RUnlock()
	if err != nil {
		return worldbook.EntryPage{}, err
	}
	page, err := store.ListEntries(ctx, id, query, offset, limit)
	if err != nil {
		return page, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return page, s.checkBookStoryLocked(story)
}

func (s *Service) WorldBookEntry(ctx context.Context, story, scope, id string, index int) (worldbook.Entry, error) {
	s.mu.RLock()
	store, id, err := s.bookReferenceLocked(story, scope, id)
	s.mu.RUnlock()
	if err != nil {
		return worldbook.Entry{}, err
	}
	entry, err := store.ReadEntry(ctx, id, index)
	if err != nil {
		return entry, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return entry, s.checkBookStoryLocked(story)
}

func (s *Service) SaveWorldBookEntry(ctx context.Context, story, scope, id string, index int, revision string, fields worldbook.EntryFields) (worldbook.Entry, error) {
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
	entry, err := store.UpdateEntry(ctx, id, index, revision, fields)
	if err != nil {
		return entry, err
	}
	if s.worldBookStore != nil && store.Root() == s.worldBookStore.Root() && id == s.worldBookID {
		// Refresh display metadata, while all future actions still read the files.
		book, loadErr := store.Load(ctx, id)
		if loadErr == nil {
			s.parseRes.WorldBook = &book
		} else {
			return worldbook.Entry{}, errors.Join(worldbook.ErrEditUnknown, loadErr)
		}
	}
	return entry, nil
}
