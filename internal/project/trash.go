package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

// archived is called under the store lock. It never creates a directory.
func (s *Store) archived(id, revision string) (bool, error) {
	if !IsID(id) {
		return false, ErrInvalid
	}
	if err := directory(s.root); err != nil {
		return false, err
	}
	trash := filepath.Join(s.root, ".trash")
	if err := directory(trash); os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	_, data, err := s.loadAt(filepath.Join(trash, id), id)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if revision != "" && hash(data) != revision {
		return false, ErrConflict
	}
	return true, nil
}

func (s *Store) IsArchived(ctx context.Context, id, revision string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return s.archived(id, revision)
}

// Archive moves only an unselected project to a same-filesystem recovery area.
// The caller must release the project's story journal before invoking it.
func (s *Store) Archive(ctx context.Context, id, revision string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(ctx); err != nil {
		return err
	}
	if !IsID(id) || revision == "" {
		return ErrInvalid
	}
	selected, err := s.selected(ctx)
	if err != nil {
		return err
	}
	if selected == id {
		return ErrConflict
	}
	if yes, err := s.archived(id, revision); err != nil {
		return err
	} else if yes {
		return nil
	}
	_, data, err := s.load(id)
	if err != nil {
		return err
	}
	if hash(data) != revision {
		return ErrConflict
	}
	trash := filepath.Join(s.root, ".trash")
	if err = os.Mkdir(trash, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if err = directory(trash); err != nil {
		return err
	}
	source, _ := s.Dir(id)
	target := filepath.Join(trash, id)
	// IDs are fixed single components; verify absolute containment before moving.
	if filepath.Dir(source) != s.root || filepath.Dir(target) != trash || !filepath.IsAbs(source) || !filepath.IsAbs(target) {
		return ErrInvalid
	}
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		if err == nil {
			return ErrConflict
		}
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = moveProjectDirectory(source, target); err != nil {
		s.poisoned = true
		return errors.Join(ErrUnknown, err)
	}
	_, moved, err := s.loadAt(target, id)
	if err != nil || hash(moved) != revision {
		s.poisoned = true
		return errors.Join(ErrUnknown, err)
	}
	if _, err = os.Lstat(source); !os.IsNotExist(err) {
		s.poisoned = true
		return errors.Join(ErrUnknown, err)
	}
	return nil
}
