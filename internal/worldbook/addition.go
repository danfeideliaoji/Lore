package worldbook

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

// Additions share one atomic publication boundary with their creation receipts.
// Original Markdown files and source.json retain their existing identity.
type addedEntry struct {
	RequestID string      `json:"request_id"`
	Initial   EntryFields `json:"initial"`
	Current   EntryFields `json:"current"`
}

func (fields EntryFields) bookEntry() sillytavern.BookEntry {
	return sillytavern.BookEntry{Name: fields.Name, Content: fields.Content, Keys: fields.Keys, SecondaryKeys: fields.SecondaryKeys, Enabled: fields.Enabled, Constant: fields.Constant}
}

func validCreationID(id string) bool {
	if len(id) < 1 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func validateAddedFields(id string, index int, fields EntryFields) error {
	if err := fields.validateText(); err != nil {
		return err
	}
	if _, err := encodeEntry(id, index, fields.bookEntry()); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidEdit, err)
	}
	return nil
}

func addedEntryValue(m manifest, index int) Entry {
	added := m.AddedEntries[index-m.EntryCount]
	data, _ := json.Marshal(added.Current)
	return Entry{EntryFields: added.Current, ID: entryID(m.ID, index), Index: index, Revision: revisionOf(data), RequestID: added.RequestID}
}

func (s *Store) FindCreatedEntry(ctx context.Context, id, requestID string) (Entry, error) {
	if !validCreationID(requestID) {
		return Entry{}, ErrInvalidEdit
	}
	if _, err := s.Load(ctx, id); err != nil {
		return Entry{}, err
	}
	m, _, err := s.readManifest(id)
	if err != nil {
		return Entry{}, err
	}
	for i, added := range m.AddedEntries {
		if added.RequestID == requestID {
			return addedEntryValue(m, m.EntryCount+i), nil
		}
	}
	return Entry{}, ErrEntryNotFound
}

func (s *Store) CreateEntry(ctx context.Context, id, requestID string, fields EntryFields) (Entry, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	if !validCreationID(requestID) || strings.TrimSpace(fields.Name) == "" || strings.TrimSpace(fields.Content) == "" {
		return Entry{}, ErrInvalidEdit
	}
	_, path, err := s.readManifest(id)
	if err != nil {
		return Entry{}, err
	}
	lock, err := acquireEditLock(filepath.Join(path, ".edit.lock"))
	if err != nil {
		return Entry{}, err
	}
	defer func() { unlockEditFile(lock); lock.Close() }()
	if _, err = s.Load(ctx, id); err != nil {
		return Entry{}, err
	}
	m, _, old, err := s.readManifestData(id)
	if err != nil {
		return Entry{}, err
	}
	for i, added := range m.AddedEntries {
		if added.RequestID != requestID {
			continue
		}
		if !reflect.DeepEqual(added.Initial, fields) {
			return Entry{}, ErrEditConflict
		}
		return addedEntryValue(m, m.EntryCount+i), nil
	}
	index := m.EntryCount + len(m.AddedEntries)
	if index >= MaxEntries {
		return Entry{}, ErrEditCapacity
	}
	if err = validateAddedFields(id, index, fields); err != nil {
		return Entry{}, err
	}
	m.Version = 2
	m.AddedEntries = append(m.AddedEntries, addedEntry{RequestID: requestID, Initial: fields, Current: fields})
	if err = s.publishAddedEntries(ctx, m, path, old, index); err != nil {
		return Entry{}, err
	}
	return addedEntryValue(m, index), nil
}

func (s *Store) updateAddedEntryLocked(ctx context.Context, m manifest, path string, old []byte, index int, expected string, fields EntryFields) (Entry, error) {
	if index < m.EntryCount || index >= m.EntryCount+len(m.AddedEntries) {
		return Entry{}, ErrEntryNotFound
	}
	if _, err := s.Load(ctx, m.ID); err != nil {
		return Entry{}, err
	}
	current := addedEntryValue(m, index)
	if fields.Constant == nil {
		fields.Constant = current.Constant
	}
	if reflect.DeepEqual(current.EntryFields, fields) {
		return current, nil
	}
	if current.Revision != expected {
		return Entry{}, ErrEditConflict
	}
	if err := validateAddedFields(m.ID, index, fields); err != nil {
		return Entry{}, err
	}
	m.AddedEntries[index-m.EntryCount].Current = fields
	if err := s.publishAddedEntries(ctx, m, path, old, index); err != nil {
		return Entry{}, err
	}
	return addedEntryValue(m, index), nil
}

func (s *Store) publishAddedEntries(ctx context.Context, m manifest, path string, old []byte, index int) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	names, err := entryFiles(filepath.Join(path, "entries"), m.EntryCount)
	if err != nil {
		return err
	}
	total := len(data)
	for _, name := range names {
		info, err := os.Lstat(filepath.Join(path, "entries", name))
		if err != nil {
			return err
		}
		total += int(info.Size())
	}
	if total > MaxBookMarkdownBytes {
		return ErrEditCapacity
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = backupEditDocument(path, index, old, ".json"); err != nil {
		return err
	}
	return s.replaceEditedFile(ctx, path, filepath.Join(path, "book.json"), old, data, MaxBookMarkdownBytes)
}
