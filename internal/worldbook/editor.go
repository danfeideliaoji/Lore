package worldbook

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

var (
	ErrEditConflict  = errors.New("条目已被修改，请重新读取后处理草稿")
	ErrEditBusy      = errors.New("世界书正在保存，请稍后重试")
	ErrEditUnknown   = errors.New("条目保存结果待确认，请重新读取检查")
	ErrEditCapacity  = errors.New("世界书或编辑备份达到容量上限")
	ErrEntryNotFound = errors.New("世界书条目不存在")
	ErrInvalidEdit   = errors.New("世界书编辑参数无效")
)

const (
	MaxEditBackups     = 2048
	MaxEditBackupBytes = 64 * 1024 * 1024
)

type BookInfo struct {
	BookID     string `json:"book_id"`
	Name       string `json:"name"`
	EntryCount int    `json:"entry_count"`
}
type EntryFields struct {
	Name          string   `json:"name"`
	Keys          []string `json:"keys"`
	SecondaryKeys []string `json:"secondary_keys"`
	Enabled       *bool    `json:"enabled"`
	Content       string   `json:"content"`
	Constant      *bool    `json:"constant,omitempty"`
}

func fieldsFromBookEntry(entry sillytavern.BookEntry) EntryFields {
	return EntryFields{
		Name: entry.Name, Content: entry.Content, Keys: entry.Keys,
		SecondaryKeys: entry.SecondaryKeys, Enabled: entry.Enabled, Constant: entry.Constant,
	}
}

func (fields EntryFields) validateText() error {
	if !utf8.ValidString(fields.Name) || !utf8.ValidString(fields.Content) {
		return ErrInvalidEdit
	}
	for _, values := range [][]string{fields.Keys, fields.SecondaryKeys} {
		for _, value := range values {
			if !utf8.ValidString(value) {
				return ErrInvalidEdit
			}
		}
	}
	return nil
}

type Entry struct {
	EntryFields
	ID        string `json:"id"`
	Index     int    `json:"index"`
	Revision  string `json:"revision"`
	RequestID string `json:"request_id,omitempty"`
}
type EntrySummary struct {
	ID       string   `json:"id"`
	Index    int      `json:"index"`
	Name     string   `json:"name"`
	Keys     []string `json:"keys"`
	KeyCount int      `json:"key_count"`
	Enabled  *bool    `json:"enabled"`
	Preview  string   `json:"preview"`
	Constant *bool    `json:"constant,omitempty"`
}
type EntryPage struct {
	BookID     string         `json:"book_id"`
	Name       string         `json:"name"`
	EntryCount int            `json:"entry_count"`
	Total      int            `json:"total"`
	Offset     int            `json:"offset"`
	Limit      int            `json:"limit"`
	Entries    []EntrySummary `json:"entries"`
}

func shortText(s string, max int) string {
	r := []rune(s)
	if len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}
func revisionOf(data []byte) string { hash := sha256.Sum256(data); return hex.EncodeToString(hash[:]) }

func IsBookID(id string) bool { return validBookID(id) }

func (s *Store) Catalog(ctx context.Context) ([]BookInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(s.root); os.IsNotExist(err) {
		return []BookInfo{}, nil
	}
	if err := checkDirectory(s.root); err != nil {
		return nil, err
	}
	dir, err := os.Open(s.root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	files, err := dir.ReadDir(2001)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(files) > 2000 {
		return nil, fmt.Errorf("world book catalog exceeds 2000 directories")
	}
	result := []BookInfo{}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !validBookID(file.Name()) {
			continue
		}
		m, _, err := s.readManifest(file.Name())
		if err != nil {
			return nil, err
		}
		result = append(result, BookInfo{m.ID, shortText(m.Name, 120), m.EntryCount + len(m.AddedEntries)})
	}
	return result, nil
}

func (s *Store) ListEntries(ctx context.Context, id, query string, offset, limit int) (EntryPage, error) {
	if offset < 0 || limit < 1 || limit > 100 || utf8.RuneCountInString(query) > 200 {
		return EntryPage{}, ErrInvalidEdit
	}
	book, err := s.Load(ctx, id)
	if err != nil {
		return EntryPage{}, err
	}
	page := EntryPage{BookID: id, Name: book.Name, EntryCount: len(book.Entries), Offset: offset, Limit: limit, Entries: []EntrySummary{}}
	query = strings.ToLower(strings.TrimSpace(query))
	for i, entry := range book.Entries {
		if err := ctx.Err(); err != nil {
			return EntryPage{}, err
		}
		if query != "" && !strings.Contains(strings.ToLower(entry.Name+"\n"+strings.Join(entry.Keys, "\n")+"\n"+strings.Join(entry.SecondaryKeys, "\n")+"\n"+entry.Content), query) {
			continue
		}
		matched := page.Total
		page.Total++
		if matched < offset || len(page.Entries) >= limit {
			continue
		}
		keys := []string{}
		for k, key := range entry.Keys {
			if k >= 3 {
				break
			}
			keys = append(keys, shortText(key, 80))
		}
		page.Entries = append(page.Entries, EntrySummary{entryID(id, i), i, shortText(entry.Name, 120), keys, len(entry.Keys), entry.Enabled, shortText(entry.Content, 140), entry.Constant})
	}
	return page, nil
}

func (s *Store) readEntry(ctx context.Context, id string, index int) (Entry, []byte, string, error) {
	book, err := s.Load(ctx, id)
	if err != nil {
		return Entry{}, nil, "", err
	}
	m, bookPath, metadata, err := s.readManifestData(id)
	if err != nil {
		return Entry{}, nil, "", err
	}
	if index < 0 || index >= m.EntryCount+len(m.AddedEntries) {
		return Entry{}, nil, "", ErrEntryNotFound
	}
	if index >= m.EntryCount {
		return addedEntryValue(m, index), metadata, filepath.Join(bookPath, "book.json"), nil
	}
	path := filepath.Join(s.root, id, "entries")
	names, err := entryFiles(path, m.EntryCount)
	if err != nil {
		return Entry{}, nil, "", err
	}
	target := filepath.Join(path, names[index])
	data, err := readFile(target, MaxEntryBytes)
	if err != nil {
		return Entry{}, nil, "", err
	}
	// Decode and hash the SAME bytes; a read concurrent with replacement must
	// never pair an old form with a new version token.
	current, err := decodeEntry(data, id, index, book.Entries[index])
	if err != nil {
		return Entry{}, nil, "", err
	}
	fields := fieldsFromBookEntry(current)
	return Entry{EntryFields: fields, ID: entryID(id, index), Index: index, Revision: revisionOf(data)}, data, target, nil
}
func (s *Store) ReadEntry(ctx context.Context, id string, index int) (Entry, error) {
	entry, _, _, err := s.readEntry(ctx, id, index)
	return entry, err
}

func acquireEditLock(path string) (*os.File, error) {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("edit lock is not a regular file")
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockEditFile(file); err != nil {
		file.Close()
		return nil, fmt.Errorf("%w: %v", ErrEditBusy, err)
	}
	return file, nil
}

func (s *Store) UpdateEntry(ctx context.Context, id string, index int, expected string, fields EntryFields) (Entry, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	if len(expected) != 64 {
		return Entry{}, ErrInvalidEdit
	}
	if _, err := hex.DecodeString(expected); err != nil {
		return Entry{}, ErrInvalidEdit
	}
	_, bookPath, err := s.readManifest(id)
	if err != nil {
		return Entry{}, err
	}
	lock, err := acquireEditLock(filepath.Join(bookPath, ".edit.lock"))
	if err != nil {
		return Entry{}, err
	}
	defer func() { unlockEditFile(lock); lock.Close() }()
	m, _, metadata, err := s.readManifestData(id)
	if err != nil {
		return Entry{}, err
	}
	if index >= m.EntryCount {
		return s.updateAddedEntryLocked(ctx, m, bookPath, metadata, index, expected, fields)
	}
	current, old, target, err := s.readEntry(ctx, id, index)
	if err != nil {
		return Entry{}, err
	}
	if fields.Constant == nil {
		fields.Constant = current.Constant
	}
	if reflect.DeepEqual(current.EntryFields, fields) {
		return current, nil
	}
	if current.Revision != expected {
		return Entry{}, ErrEditConflict
	}
	if err := fields.validateText(); err != nil {
		return Entry{}, err
	}
	book, err := s.Load(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	candidate := book.Entries[index]
	candidate.Name = fields.Name
	candidate.Keys = fields.Keys
	candidate.SecondaryKeys = fields.SecondaryKeys
	candidate.Enabled = fields.Enabled
	candidate.Constant = fields.Constant
	candidate.Content = fields.Content
	data, err := encodeEntry(id, index, candidate)
	if err != nil {
		return Entry{}, fmt.Errorf("%w: %v", ErrInvalidEdit, err)
	}
	names, err := entryFiles(filepath.Dir(target), m.EntryCount)
	if err != nil {
		return Entry{}, err
	}
	total := len(data)
	if m.Version == 2 {
		total += len(metadata)
	}
	for i, name := range names {
		if i == index {
			continue
		}
		info, err := os.Lstat(filepath.Join(filepath.Dir(target), name))
		if err != nil {
			return Entry{}, err
		}
		total += int(info.Size())
	}
	if total > MaxBookMarkdownBytes {
		return Entry{}, ErrEditCapacity
	}
	if err = ctx.Err(); err != nil {
		return Entry{}, err
	}
	if err = backupEntry(bookPath, index, old); err != nil {
		return Entry{}, err
	}
	if err = s.replaceEditedFile(ctx, bookPath, target, old, data, MaxEntryBytes); err != nil {
		return Entry{}, err
	}
	decoded, err := decodeEntry(data, id, index, book.Entries[index])
	if err != nil {
		return Entry{}, fmt.Errorf("%w: %v", ErrEditUnknown, err)
	}
	return Entry{EntryFields: fieldsFromBookEntry(decoded), ID: current.ID, Index: index, Revision: revisionOf(data)}, nil
}

// replaceEditedFile stages and syncs a complete document, then checks the old
// bytes and context before publishing it. The caller holds the book edit lock
// and has already checked capacity and backed up the current document.
func (s *Store) replaceEditedFile(ctx context.Context, bookPath, target string, old, data []byte, maxBytes int) error {
	temp, err := os.CreateTemp(bookPath, ".edit-update-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	n, writeErr := temp.Write(data)
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = temp.Sync()
	}
	closeErr := temp.Close()
	if err = errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	now, err := readFile(target, maxBytes)
	if err != nil {
		return err
	}
	if !bytes.Equal(now, old) {
		return ErrEditConflict
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	replace := s.replaceFile
	if replace == nil {
		replace = replaceEntryFile
	}
	if err = replace(tempPath, target); err != nil {
		return fmt.Errorf("%w: %v", ErrEditUnknown, err)
	}
	return nil
}

func backupEntry(bookPath string, index int, data []byte) error {
	return backupEditDocument(bookPath, index, data, ".md")
}

func backupEditDocument(bookPath string, index int, data []byte, suffix string) error {
	root := filepath.Join(bookPath, ".entry-backups")
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	if err := checkDirectory(root); err != nil {
		return err
	}
	dir, err := os.Open(root)
	if err != nil {
		return err
	}
	files, readErr := dir.ReadDir(MaxEditBackups + 1)
	closeErr := dir.Close()
	if readErr != nil && readErr != io.EOF {
		return readErr
	}
	if closeErr != nil {
		return closeErr
	}
	if len(files) >= MaxEditBackups {
		return ErrEditCapacity
	}
	total := len(data)
	for _, file := range files {
		if !file.Type().IsRegular() {
			return fmt.Errorf("backup contains non-regular file")
		}
		info, err := file.Info()
		if err != nil {
			return err
		}
		total += int(info.Size())
	}
	if total > MaxEditBackupBytes {
		return ErrEditCapacity
	}
	file, err := os.CreateTemp(root, fmt.Sprintf("%06d-%s-*%s", index+1, revisionOf(data)[:12], suffix))
	if err != nil {
		return err
	}
	n, err := file.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = file.Sync()
	}
	err = errors.Join(err, file.Close())
	if err != nil {
		os.Remove(file.Name())
	}
	return err
}
