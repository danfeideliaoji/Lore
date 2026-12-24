package storymemory

import (
	"context"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

// PortableStory keeps the effective session and the ordered changes needed
// for replay. A snapshot of turns alone loses manual edits and schema changes.
type PortableStory struct {
	Session Session `json:"session"`
	Events  []event `json:"events"`
}

func (s *Store) ExportStory(ctx context.Context) (PortableStory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(ctx); err != nil {
		return PortableStory{}, err
	}
	if s.snapshot.Session == nil {
		return PortableStory{}, ErrConflict
	}
	out := PortableStory{Session: clone(*s.snapshot.Session)}
	out.Session.StoryID = ""
	out.Session.WorldBookRoot = ""
	out.Session.FileName = sillytavern.SourceName(out.Session.FileName)
	// Verify the full log, but only include events on the selected path.
	visible := make(map[uint64]bool)
	for node := s.tree[s.tree.index(s.snapshot.Session.StoryID)].tip; node != nil; node = node.prev {
		visible[node.snap.Revision] = true
	}
	seq, previous, err := scanEvents(ctx, s.db, func(r record) error {
		if !visible[r.Sequence] {
			return nil
		}
		switch r.Event.Kind {
		case "start":
			out.Events = nil
		case "binding", "worldbook", "character": // Already reflected in Session.
		default:
			if r.Event.Turn != nil {
				r.Event.Turn.Trace = nil
			}
			out.Events = append(out.Events, r.Event)
		}
		return nil
	})
	if err != nil {
		return PortableStory{}, err
	}
	if previous != s.hash || seq != s.snapshot.Revision {
		return PortableStory{}, ErrConflict
	}
	return out, nil
}

// RestoreStory is only used on a fresh, unpublished journal. Bindings come
// from the destination library, never from paths supplied by the archive.
func (s *Store) RestoreStory(ctx context.Context, p PortableStory, id, bookRoot, bookID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snapshot.Revision != 0 || p.Session.StoryID != "" || p.Session.WorldBookRoot != "" || p.Session.WorldBookID != bookID || (bookID == "" && p.Session.Card.WorldBook != nil) {
		return ErrConflict
	}
	p.Session.FileName = sillytavern.SourceName(p.Session.FileName)
	p.Session.StoryID = id
	p.Session.WorldBookRoot = bookRoot
	if err := s.append(ctx, 0, event{Kind: "start", Session: &p.Session}); err != nil {
		return err
	}
	for _, e := range p.Events {
		switch e.Kind {
		case "turn", "summary", "state_schema", "state_edit", "clear_knowledge":
		default:
			return ErrConflict
		}
		if e.Session != nil || e.Binding != nil || (e.Turn != nil && e.Turn.Trace != nil) {
			return ErrConflict
		}
		if err := s.append(ctx, s.snapshot.Revision, e); err != nil {
			return err
		}
	}
	return nil
}
