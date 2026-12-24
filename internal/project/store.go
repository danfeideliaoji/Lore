package project

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"unicode/utf8"
)

type Store struct {
	mu               sync.Mutex
	root             string
	lock             *os.File
	closed, poisoned bool
	replace          func(string, string) error
}

func IsID(id string) bool {
	if len(id) != 34 || !strings.HasPrefix(id, "p_") {
		return false
	}
	_, err := hex.DecodeString(id[2:])
	return err == nil && strings.ToLower(id) == id
}
func textOK(s string, max int, required bool) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && (!required || strings.TrimSpace(s) != "")
}
func validate(f Fields) error {
	if !textOK(f.Title, 120, true) || !textOK(f.Description, 2000, false) || !textOK(f.Outline, 20000, false) || len(f.Characters) > 16 || len(f.Chapters) > 100 {
		return ErrInvalid
	}
	names := map[string]bool{}
	ids := map[string]bool{}
	for _, c := range f.Characters {
		if !textOK(c.Name, 120, true) || !textOK(c.Description, 4000, false) || names[c.Name] {
			return ErrInvalid
		}
		names[c.Name] = true
	}
	for _, c := range f.Chapters {
		if !textOK(c.ID, 80, true) || !textOK(c.Title, 120, true) || !textOK(c.Content, 100000, false) || ids[c.ID] {
			return ErrInvalid
		}
		ids[c.ID] = true
	}
	return validateSkills(f.Skills)
}
func hash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func directory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ErrInvalid
	}
	return nil
}
func read(path string, max int) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > int64(max) {
		return nil, ErrInvalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(max+1)))
	if len(data) > max {
		return nil, ErrFull
	}
	return data, err
}
func decode(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return ErrInvalid
	}
	return nil
}

func Open(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, ErrInvalid
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	if err = directory(root); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(root, ".writer.lock")
	if info, err := os.Lstat(lockPath); err == nil && !info.Mode().IsRegular() {
		return nil, ErrInvalid
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockFile(f); err != nil {
		f.Close()
		return nil, err
	}
	return &Store{root: root, lock: f, replace: replaceFile}, nil
}
func (s *Store) Root() string { return s.root }
func (s *Store) Dir(id string) (string, error) {
	if !IsID(id) {
		return "", ErrInvalid
	}
	return filepath.Join(s.root, id), nil
}
func (s *Store) writable(ctx context.Context) error {
	if s.closed {
		return ErrClosed
	}
	if s.poisoned {
		return ErrUnknown
	}
	return ctx.Err()
}
func (s *Store) CheckWritable(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writable(ctx)
}
func (s *Store) load(id string) (diskDocument, []byte, error) {
	var doc diskDocument
	dir, err := s.Dir(id)
	if err != nil {
		return doc, nil, err
	}
	return s.loadAt(dir, id)
}
func (s *Store) loadAt(dir, id string) (diskDocument, []byte, error) {
	var doc diskDocument
	var err error
	if err = directory(s.root); err != nil {
		return doc, nil, err
	}
	if err = directory(dir); err != nil {
		return doc, nil, err
	}
	data, err := read(filepath.Join(dir, "project.json"), MaxDocumentBytes)
	if err != nil {
		return doc, nil, err
	}
	if err = decode(data, &doc); err != nil {
		return doc, nil, err
	}
	if doc.Version != 1 || doc.ID != id || !textOK(doc.InitialTitle, 120, true) {
		return doc, nil, ErrInvalid
	}
	if err = validate(doc.Fields); err != nil {
		return doc, nil, err
	}
	return doc, data, nil
}
func output(doc diskDocument, data []byte) Document {
	return Document{ID: doc.ID, Fields: doc.Fields, Revision: hash(data)}
}
func (s *Store) Get(ctx context.Context, id string) (Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Document{}, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return Document{}, err
	}
	doc, data, err := s.load(id)
	return output(doc, data), err
}
func (s *Store) list(ctx context.Context) ([]Info, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := directory(s.root); err != nil {
		return nil, err
	}
	dir, err := os.Open(s.root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	files, err := dir.ReadDir(202)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(files) > 201 {
		return nil, ErrFull
	}
	items := []Info{}
	for _, file := range files {
		if !IsID(file.Name()) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		doc, _, err := s.load(file.Name())
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		items = append(items, Info{doc.ID, doc.Title})
		if len(items) > 100 {
			return nil, ErrFull
		}
	}
	return items, nil
}
func (s *Store) List(ctx context.Context) ([]Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrClosed
	}
	return s.list(ctx)
}
func (s *Store) atomic(ctx context.Context, target string, data []byte) error {
	return s.atomicReplace(ctx, target, data, s.replace)
}
func (s *Store) atomicReplace(ctx context.Context, target string, data []byte, replace func(string, string) error) error {
	if err := s.writable(ctx); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(target), ".save-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = replace(tmp, target); err != nil {
		s.poisoned = true
		return errors.Join(ErrUnknown, err)
	}
	return nil
}
func (s *Store) Create(ctx context.Context, id, title string) (Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(ctx); err != nil {
		return Document{}, err
	}
	if !IsID(id) || !textOK(title, 120, true) {
		return Document{}, ErrInvalid
	}
	if archived, err := s.archived(id, ""); err != nil {
		return Document{}, err
	} else if archived {
		return Document{}, ErrConflict
	}
	if existing, data, err := s.load(id); err == nil {
		if existing.InitialTitle != title {
			return Document{}, ErrConflict
		}
		return output(existing, data), nil
	} else if !os.IsNotExist(err) {
		return Document{}, err
	}
	list, err := s.list(ctx)
	if err != nil {
		return Document{}, err
	}
	if len(list) >= 100 {
		return Document{}, ErrFull
	}
	dir, _ := s.Dir(id)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return Document{}, err
	}
	if err = directory(dir); err != nil {
		return Document{}, err
	}
	doc := diskDocument{Version: 1, ID: id, InitialTitle: title, Fields: Fields{Title: title, Characters: []Character{}, Chapters: []Chapter{}}}
	data, _ := json.Marshal(doc)
	if err = s.atomic(ctx, filepath.Join(dir, "project.json"), data); err != nil {
		return Document{}, err
	}
	return output(doc, data), nil
}
func (s *Store) Save(ctx context.Context, id, revision string, fields Fields) (Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(ctx); err != nil {
		return Document{}, err
	}
	if err := validate(fields); err != nil {
		return Document{}, err
	}
	doc, previous, err := s.load(id)
	if err != nil {
		return Document{}, err
	}
	// Omitted skills preserve data from clients predating the optional field.
	// An explicit empty list clears it and normalizes to the on-disk omission.
	if fields.Skills == nil {
		fields.Skills = doc.Skills
	} else if len(fields.Skills) == 0 {
		fields.Skills = nil
	}
	if reflect.DeepEqual(doc.Fields, fields) {
		return output(doc, previous), nil
	}
	if revision != hash(previous) {
		return Document{}, ErrConflict
	}
	doc.Fields = fields
	data, _ := json.Marshal(doc)
	if len(data) > MaxDocumentBytes {
		return Document{}, ErrFull
	}
	dir, _ := s.Dir(id)
	if err = s.backup(ctx, dir, id, previous); err != nil {
		return Document{}, err
	}
	if err = s.atomic(ctx, filepath.Join(dir, "project.json"), data); err != nil {
		return Document{}, err
	}
	return output(doc, data), nil
}
func (s *Store) Selected(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.selected(ctx)
}
func (s *Store) selected(ctx context.Context) (string, error) {
	if s.closed {
		return "", ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	data, err := read(filepath.Join(s.root, "selected.json"), 1024)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var selection struct {
		Version int    `json:"version"`
		ID      string `json:"id"`
	}
	if err = decode(data, &selection); err != nil {
		return "", err
	}
	if selection.Version != 1 || !IsID(selection.ID) {
		return "", ErrInvalid
	}
	if _, _, err = s.load(selection.ID); err != nil {
		return "", err
	}
	return selection.ID, nil
}
func (s *Store) Select(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(ctx); err != nil {
		return err
	}
	if _, _, err := s.load(id); err != nil {
		return err
	}
	data, _ := json.Marshal(struct {
		Version int    `json:"version"`
		ID      string `json:"id"`
	}{1, id})
	return s.atomic(ctx, filepath.Join(s.root, "selected.json"), data)
}
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	return errors.Join(unlockFile(s.lock), s.lock.Close())
}
