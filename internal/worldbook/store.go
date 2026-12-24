package worldbook

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

// Store owns one local book directory. Published books are immutable on import;
// subsequent user edits are read from Markdown, never written back to archives.
type Store struct {
	root        string
	replaceFile func(string, string) error // nil in production; fault injection for write-boundary tests
}

// Root returns the resolved library path for runtime comparisons only.
func (s *Store) Root() string { return s.root }

func NewStore(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("world book root is empty")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve world book root: %w", err)
	}
	return &Store{root: absolute}, nil
}

func (s *Store) ImportCard(ctx context.Context, filename string, data []byte) (ImportResult, error) {
	if err := ctx.Err(); err != nil {
		return ImportResult{}, err
	}
	parsed, err := sillytavern.ParseCharacterCard(filename, data)
	if err != nil {
		return ImportResult{}, fmt.Errorf("parse character card: %w", err)
	}
	if parsed.WorldBook == nil {
		return ImportResult{}, ErrNoWorldBook
	}
	return s.ImportParsedCard(ctx, filename, parsed)
}

// ImportParsedCard reuses a parser result without reparsing PNG metadata.
func (s *Store) ImportParsedCard(ctx context.Context, filename string, parsed sillytavern.ParseResult) (ImportResult, error) {
	if parsed.WorldBook == nil {
		return ImportResult{}, ErrNoWorldBook
	}
	return s.importBook(ctx, filename, "embedded", *parsed.WorldBook, parsed.Warnings)
}

// RecoverParsedCard associates old journal JSON with a UNIQUE existing archive.
// Journal JSON serialization may normalize whitespace/escapes, so its raw-byte
// digest need not equal the original file-library digest. Normal imports keep
// their exact byte identity; only legacy association uses JSON equivalence.
func (s *Store) RecoverParsedCard(ctx context.Context, filename string, parsed sillytavern.ParseResult) (ImportResult, error) {
	if parsed.WorldBook == nil {
		return ImportResult{}, ErrNoWorldBook
	}
	if _, err := os.Lstat(filepath.Join(s.root, bookID(parsed.WorldBook.RawBook))); err == nil {
		return s.ImportParsedCard(ctx, filename, parsed)
	} else if !os.IsNotExist(err) {
		return ImportResult{}, err
	}
	canonical := func(data []byte) ([]byte, error) {
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return nil, fmt.Errorf("archive must contain one JSON value")
		}
		return json.Marshal(value)
	}
	expected, err := canonical(parsed.WorldBook.RawBook)
	if err != nil {
		return ImportResult{}, err
	}
	items, err := s.Catalog(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	matched := ""
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return ImportResult{}, err
		}
		m, path, err := s.readManifest(item.BookID)
		if err != nil {
			return ImportResult{}, err
		}
		if m.SourceKind != "embedded" || m.EntryCount != len(parsed.WorldBook.Entries) {
			continue
		}
		archive, err := readFile(filepath.Join(path, "source.json"), sillytavern.MaxWorldBookJSONBytes)
		if err != nil {
			return ImportResult{}, err
		}
		if bookID(archive) != item.BookID {
			return ImportResult{}, fmt.Errorf("source archive digest mismatch")
		}
		actual, err := canonical(archive)
		if err != nil {
			return ImportResult{}, err
		}
		if bytes.Equal(expected, actual) {
			if matched != "" {
				return ImportResult{}, fmt.Errorf("旧存档对应多个等价世界书归档，无法自动选择；请指定独立文件库根")
			}
			matched = item.BookID
		}
	}
	if matched != "" {
		if _, err = s.Load(ctx, matched); err != nil {
			return ImportResult{}, err
		}
		m, path, err := s.readManifest(matched)
		if err != nil {
			return ImportResult{}, err
		}
		return result(m, path, true), nil
	}
	return s.ImportParsedCard(ctx, filename, parsed)
}

func (s *Store) ImportJSON(ctx context.Context, filename string, data []byte) (ImportResult, error) {
	if err := ctx.Err(); err != nil {
		return ImportResult{}, err
	}
	book, warnings, err := sillytavern.ParseWorldBookJSON(data)
	if err != nil {
		return ImportResult{}, fmt.Errorf("parse world book: %w", err)
	}
	return s.importBook(ctx, filename, "standalone", book, warnings)
}

func bookID(raw []byte) string {
	digest := sha256.Sum256(raw)
	return "wb_" + hex.EncodeToString(digest[:])
}

func (s *Store) importBook(ctx context.Context, filename, kind string, book sillytavern.WorldBook, warnings []sillytavern.Warning, additions ...[]addedEntry) (ImportResult, error) {
	var added []addedEntry
	if len(additions) > 0 {
		added = additions[0]
	}
	if len(book.Entries)+len(added) > MaxEntries {
		return ImportResult{}, fmt.Errorf("world book has %d entries; limit is %d", len(book.Entries), MaxEntries)
	}
	if len(book.RawBook) == 0 || len(book.RawBook) > sillytavern.MaxWorldBookJSONBytes {
		return ImportResult{}, fmt.Errorf("world book archive size is invalid")
	}
	if err := ctx.Err(); err != nil {
		return ImportResult{}, err
	}
	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return ImportResult{}, fmt.Errorf("create world book root: %w", err)
	}
	if err := checkDirectory(s.root); err != nil {
		return ImportResult{}, err
	}
	id := bookID(book.RawBook)
	destination := filepath.Join(s.root, id)
	if _, err := os.Lstat(destination); err == nil {
		return s.existing(ctx, id, book)
	} else if !os.IsNotExist(err) {
		return ImportResult{}, err
	}
	stage, err := os.MkdirTemp(s.root, ".import-")
	if err != nil {
		return ImportResult{}, fmt.Errorf("create staging directory: %w", err)
	}
	// Only remove the exact directory allocated by MkdirTemp, never a user path.
	defer os.RemoveAll(stage)
	entriesPath := filepath.Join(stage, "entries")
	if err := os.Mkdir(entriesPath, 0o755); err != nil {
		return ImportResult{}, err
	}
	m := manifest{Version: formatVersion, ID: id, Name: book.Name, SourceName: sillytavern.SourceName(filename), SourceKind: kind, EntryCount: len(book.Entries), Warnings: warnings, AddedEntries: added}
	if len(added) > 0 {
		m.Version = 2
	}
	metadata, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return ImportResult{}, err
	}
	if len(metadata) > MaxBookMarkdownBytes || (m.Version == 1 && len(metadata) > 1024*1024) {
		return ImportResult{}, fmt.Errorf("book metadata exceeds size limit")
	}
	if err := writeFile(filepath.Join(stage, "book.json"), append(metadata, '\n')); err != nil {
		return ImportResult{}, err
	}
	if err := writeFile(filepath.Join(stage, "source.json"), book.RawBook); err != nil {
		return ImportResult{}, err
	}
	totalBytes := 0
	if m.Version == 2 {
		totalBytes = len(metadata) + 1
	}
	for i, entry := range book.Entries {
		if err := ctx.Err(); err != nil {
			return ImportResult{}, err
		}
		data, err := encodeEntry(id, i, entry)
		if err != nil {
			return ImportResult{}, fmt.Errorf("entry %d: %w", i, err)
		}
		totalBytes += len(data)
		if totalBytes > MaxBookMarkdownBytes {
			return ImportResult{}, fmt.Errorf("total Markdown exceeds 16 MiB")
		}
		if err := writeFile(filepath.Join(entriesPath, namedEntryFile(i, entry.Name)), data); err != nil {
			return ImportResult{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return ImportResult{}, err
	}
	if err := os.Rename(stage, destination); err != nil {
		// Another import may have published the same nonempty directory first.
		if _, existsErr := os.Lstat(destination); existsErr == nil {
			return s.existing(ctx, id, book)
		}
		return ImportResult{}, fmt.Errorf("publish world book: %w", err)
	}
	return result(m, destination, false), nil
}

func result(m manifest, path string, reused bool) ImportResult {
	return ImportResult{m.ID, path, m.Name, m.EntryCount + len(m.AddedEntries), reused, m.Warnings}
}

func (s *Store) existing(ctx context.Context, id string, expected sillytavern.WorldBook) (ImportResult, error) {
	loaded, err := s.Load(ctx, id)
	if err != nil {
		return ImportResult{}, fmt.Errorf("existing book is invalid; preserved without overwrite: %w", err)
	}
	m, path, err := s.readManifest(id)
	if err != nil {
		return ImportResult{}, err
	}
	original, err := parseArchive(loaded.RawBook, m.SourceKind)
	if err != nil {
		return ImportResult{}, err
	}
	if !reflect.DeepEqual(original, expected) {
		return ImportResult{}, fmt.Errorf("identical archive has different embedded/standalone parser meaning; existing book preserved, use a separate root")
	}
	return result(m, path, true), nil
}

// Load reconstructs a complete book in original order. Editable fields come
// from Markdown; RawBook and RawEntry remain unmodified source evidence.
func (s *Store) Load(ctx context.Context, id string) (sillytavern.WorldBook, error) {
	if err := ctx.Err(); err != nil {
		return sillytavern.WorldBook{}, err
	}
	m, path, err := s.readManifest(id)
	if err != nil {
		return sillytavern.WorldBook{}, err
	}
	archive, err := readFile(filepath.Join(path, "source.json"), sillytavern.MaxWorldBookJSONBytes)
	if err != nil {
		return sillytavern.WorldBook{}, err
	}
	if bookID(archive) != id {
		return sillytavern.WorldBook{}, fmt.Errorf("source archive digest does not match book ID")
	}
	book, err := parseArchive(archive, m.SourceKind)
	if err != nil {
		return sillytavern.WorldBook{}, fmt.Errorf("parse archived world book: %w", err)
	}
	if len(book.Entries) != m.EntryCount {
		return sillytavern.WorldBook{}, fmt.Errorf("source entry count does not match book metadata")
	}
	entriesPath := filepath.Join(path, "entries")
	files, err := entryFiles(entriesPath, m.EntryCount)
	if err != nil {
		return sillytavern.WorldBook{}, err
	}
	totalBytes := 0
	if m.Version == 2 {
		metadata, err := readFile(filepath.Join(path, "book.json"), MaxBookMarkdownBytes)
		if err != nil {
			return sillytavern.WorldBook{}, err
		}
		totalBytes = len(metadata)
	}
	for i, original := range book.Entries {
		if err := ctx.Err(); err != nil {
			return sillytavern.WorldBook{}, err
		}
		data, err := readFile(filepath.Join(entriesPath, files[i]), MaxEntryBytes)
		if err != nil {
			return sillytavern.WorldBook{}, fmt.Errorf("read entry %d: %w", i, err)
		}
		totalBytes += len(data)
		if totalBytes > MaxBookMarkdownBytes {
			return sillytavern.WorldBook{}, fmt.Errorf("total Markdown exceeds 16 MiB")
		}
		entry, err := decodeEntry(data, id, i, original)
		if err != nil {
			return sillytavern.WorldBook{}, fmt.Errorf("decode entry %d: %w", i, err)
		}
		book.Entries[i] = entry
	}
	book.Name = m.Name
	for _, added := range m.AddedEntries {
		book.Entries = append(book.Entries, added.Current.bookEntry())
	}
	return book, nil
}

func parseArchive(data []byte, kind string) (sillytavern.WorldBook, error) {
	if kind == "standalone" {
		book, _, err := sillytavern.ParseWorldBookJSON(data)
		return book, err
	}
	if kind != "embedded" {
		return sillytavern.WorldBook{}, fmt.Errorf("unsupported archive source kind")
	}
	// Embedded books have different tolerance/priority rules; keep their parser
	// semantics rather than silently treating them as standalone exports.
	wrapper := append([]byte(`{"name":"a","character_book":`), data...)
	wrapper = append(wrapper, '}')
	parsed, err := sillytavern.ParseCharacterCard("archive.json", wrapper)
	if err != nil {
		return sillytavern.WorldBook{}, err
	}
	if parsed.WorldBook == nil {
		return sillytavern.WorldBook{}, ErrNoWorldBook
	}
	return *parsed.WorldBook, nil
}

func (s *Store) readManifest(id string) (manifest, string, error) {
	m, path, _, err := s.readManifestData(id)
	return m, path, err
}

func (s *Store) readManifestData(id string) (manifest, string, []byte, error) {
	if !validBookID(id) {
		return manifest{}, "", nil, fmt.Errorf("invalid world book ID")
	}
	if err := checkDirectory(s.root); err != nil {
		return manifest{}, "", nil, err
	}
	path := filepath.Join(s.root, id)
	if err := checkDirectory(path); err != nil {
		return manifest{}, "", nil, err
	}
	data, err := readFile(filepath.Join(path, "book.json"), MaxBookMarkdownBytes)
	if err != nil {
		return manifest{}, "", nil, err
	}
	if !utf8.Valid(data) {
		return manifest{}, "", nil, fmt.Errorf("book metadata must be UTF-8")
	}
	var m manifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return manifest{}, "", nil, fmt.Errorf("invalid book metadata: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return manifest{}, "", nil, fmt.Errorf("book metadata must contain one JSON object")
	}
	if m.ID != id || (m.Version != 1 && m.Version != 2) || m.EntryCount < 0 || m.EntryCount > MaxEntries || m.EntryCount+len(m.AddedEntries) > MaxEntries ||
		(m.Version == 1 && (len(m.AddedEntries) != 0 || len(data) > 1024*1024)) {
		return manifest{}, "", nil, fmt.Errorf("book identity, version or entry count is invalid")
	}
	seen := make(map[string]bool, len(m.AddedEntries))
	for i, added := range m.AddedEntries {
		if !validCreationID(added.RequestID) || seen[added.RequestID] {
			return manifest{}, "", nil, fmt.Errorf("invalid or duplicate creation identity")
		}
		seen[added.RequestID] = true
		for _, fields := range []EntryFields{added.Initial, added.Current} {
			if err := validateAddedFields(id, m.EntryCount+i, fields); err != nil {
				return manifest{}, "", nil, err
			}
		}
	}
	return m, path, data, nil
}

func validBookID(id string) bool {
	if len(id) != 67 || !strings.HasPrefix(id, "wb_") {
		return false
	}
	for _, c := range id[3:] {
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func checkDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("read directory %s: %w", path, err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("managed directory must be a real directory: %s", path)
	}
	return nil
}

func readFile(path string, limit int) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, fmt.Errorf("managed file is not regular or exceeds size limit: %s", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("file exceeds size limit: %s", path)
	}
	return data, nil
}

func writeFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create managed file: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("write managed file: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync managed file: %w", err)
	}
	return file.Close()
}
