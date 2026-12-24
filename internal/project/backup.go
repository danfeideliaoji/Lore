package project

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxHotBackups         = 32
	maxBackupArchives     = 1024
	maxBackupArchiveBytes = 128 * 1024 * 1024
)

// The writer lock excludes live publishers. Reserved numeric .save-* files are
// unpublished copies: publication always precedes any source cleanup.
func recoverBackupTemps(ctx context.Context, dir string, limit, maxBytes int) error {
	if err := directory(dir); err != nil {
		return err
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	entries, err := f.ReadDir(limit + 33)
	f.Close()
	if err != nil && err != io.EOF {
		return err
	}
	if len(entries) > limit+32 {
		return ErrFull
	}
	for _, entry := range entries {
		suffix, ok := strings.CutPrefix(entry.Name(), ".save-")
		if !ok || len(suffix) == 0 || len(suffix) > 10 {
			continue
		}
		numeric := true
		for _, c := range suffix {
			if c < '0' || c > '9' {
				numeric = false
				break
			}
		}
		if !numeric {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > int64(maxBytes) {
			return ErrInvalid
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

func backupName(name, suffix string) bool {
	if len(name) != 64+len(suffix) || !strings.HasSuffix(name, suffix) {
		return false
	}
	_, err := hex.DecodeString(name[:64])
	return err == nil && strings.ToLower(name) == name
}

func backupFiles(dir, suffix string, limit int) ([]string, error) {
	if err := directory(dir); err != nil {
		return nil, err
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(limit + 1)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(entries) > limit {
		return nil, ErrFull
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !backupName(entry.Name(), suffix) || !entry.Type().IsRegular() {
			return nil, ErrInvalid
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names, nil
}

func validBackup(data []byte, name, id string) bool {
	var doc diskDocument
	return name == hash(data)+".json" && decode(data, &doc) == nil && doc.Version == 1 && doc.ID == id && textOK(doc.InitialTitle, 120, true) && validate(doc.Fields) == nil
}

// A separately opened ZIP must contain every original byte before any source is removed.
func verifyBackupArchive(path string, names []string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > maxBackupArchiveBytes {
		return ErrInvalid
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer z.Close()
	if len(z.File) != len(names) {
		return ErrInvalid
	}
	for i, file := range z.File {
		if file.Name != names[i] || file.UncompressedSize64 > MaxDocumentBytes {
			return ErrInvalid
		}
		r, err := file.Open()
		if err != nil {
			return err
		}
		data, readErr := io.ReadAll(io.LimitReader(r, MaxDocumentBytes+1))
		err = errors.Join(readErr, r.Close())
		if err != nil {
			return err
		}
		if len(data) > MaxDocumentBytes || hash(data)+".json" != file.Name {
			return ErrInvalid
		}
	}
	return nil
}

func (s *Store) archiveBackups(ctx context.Context, dir, id string, names []string) error {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := read(filepath.Join(dir, "backups", name), MaxDocumentBytes)
		if err != nil {
			return err
		}
		if !validBackup(data, name, id) {
			return ErrInvalid
		}
		entry, err := z.Create(name)
		if err != nil {
			return err
		}
		if _, err = entry.Write(data); err != nil {
			return err
		}
		if buf.Len() > maxBackupArchiveBytes {
			return ErrFull
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	if buf.Len() > maxBackupArchiveBytes {
		return ErrFull
	}
	archives := filepath.Join(dir, "backup-archives")
	if err := os.MkdirAll(archives, 0700); err != nil {
		return err
	}
	if err := directory(archives); err != nil {
		return err
	}
	if err := recoverBackupTemps(ctx, archives, maxBackupArchives, maxBackupArchiveBytes); err != nil {
		return err
	}
	target := filepath.Join(archives, hash([]byte(strings.Join(names, "\n")))+".zip")
	if _, err := os.Lstat(target); os.IsNotExist(err) {
		files, err := backupFiles(archives, ".zip", maxBackupArchives)
		if err != nil {
			return err
		}
		if len(files) == maxBackupArchives {
			return ErrFull
		}
		total := int64(buf.Len())
		for _, name := range files {
			info, err := os.Lstat(filepath.Join(archives, name))
			if err != nil {
				return err
			}
			total += info.Size()
			if total > maxBackupArchiveBytes {
				return ErrFull
			}
		}
		if err := s.atomic(ctx, target, buf.Bytes()); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if err := verifyBackupArchive(target, names); err != nil {
		return err
	}
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(dir, "backups", name)
		data, err := read(path, MaxDocumentBytes)
		if err != nil {
			return err
		}
		if hash(data)+".json" != name {
			return ErrInvalid
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) backup(ctx context.Context, dir, id string, previous []byte) error {
	backups := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backups, 0700); err != nil {
		return err
	}
	if err := recoverBackupTemps(ctx, backups, maxHotBackups, MaxDocumentBytes); err != nil {
		return err
	}
	names, err := backupFiles(backups, ".json", maxHotBackups)
	if err != nil {
		return err
	}
	name := hash(previous) + ".json"
	path := filepath.Join(backups, name)
	if existing, err := read(path, MaxDocumentBytes); err == nil {
		if !bytes.Equal(existing, previous) {
			return ErrInvalid
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if len(names) == maxHotBackups {
		if err := s.archiveBackups(ctx, dir, id, names); err != nil {
			return err
		}
	}
	// Publish backups atomically too: an interrupted write must not look complete.
	return s.atomicReplace(ctx, path, previous, replaceFile)
}
