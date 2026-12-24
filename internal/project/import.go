package project

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
)

// Import publishes a complete independent project without changing selection.
// populate writes only under stage and uses final for permanent references.
func (s *Store) Import(ctx context.Context, id string, f Fields, populate func(stage, final string) error) (Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(ctx); err != nil {
		return Info{}, err
	}
	final, err := s.Dir(id)
	if err != nil {
		return Info{}, err
	}
	if err = validate(f); err != nil {
		return Info{}, err
	}
	items, err := s.list(ctx)
	if err != nil {
		return Info{}, err
	}
	if len(items) >= 100 {
		return Info{}, ErrFull
	}
	if archived, err := s.archived(id, ""); err != nil {
		return Info{}, err
	} else if archived {
		return Info{}, ErrConflict
	}
	if _, err = os.Lstat(final); err == nil {
		return Info{}, ErrConflict
	} else if !os.IsNotExist(err) {
		return Info{}, err
	}
	doc := diskDocument{Version: 1, ID: id, InitialTitle: f.Title, Fields: f}
	data, err := json.Marshal(doc)
	if err != nil || len(data) > MaxDocumentBytes {
		return Info{}, ErrFull
	}
	stage, err := os.MkdirTemp(s.root, ".import-")
	if err != nil {
		return Info{}, err
	}
	defer os.RemoveAll(stage)
	if err = s.atomic(ctx, filepath.Join(stage, "project.json"), data); err != nil {
		return Info{}, err
	}
	if err = populate(stage, final); err != nil {
		return Info{}, err
	}
	if err = ctx.Err(); err != nil {
		return Info{}, err
	}
	if err = os.Rename(stage, final); err != nil {
		return Info{}, err
	}
	return Info{ID: id, Title: f.Title}, nil
}
