package storymemory

import (
	"errors"
	"os"
	"path/filepath"
)

// ReadSnapshot never creates a missing database or upgrades a source archive.
func ReadSnapshot(root string) (Snapshot, error) {
	if _, err := os.Lstat(filepath.Join(root, dbName)); errors.Is(err, os.ErrNotExist) {
		return Snapshot{}, nil
	}
	s, err := openStore(root, true)
	if err != nil {
		return Snapshot{}, err
	}
	return s.snapshot, s.Close()
}
