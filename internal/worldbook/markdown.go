package worldbook

import (
	"bytes"
	"fmt"
	"io"
	"unicode/utf8"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"gopkg.in/yaml.v3"
)

func encodeEntry(bookID string, index int, entry sillytavern.BookEntry) ([]byte, error) {
	header := entryHeader{formatVersion, entryID(bookID, index), index, entry.UID, entry.Name, stringListPointer(entry.Keys), stringListPointer(entry.SecondaryKeys), entry.Enabled, entry.Constant}
	metadata, err := yaml.Marshal(header)
	if err != nil {
		return nil, fmt.Errorf("encode entry metadata: %w", err)
	}
	if len(metadata) > MaxHeaderBytes || len(entry.Content) > sillytavern.MaxWorldBookJSONBytes {
		return nil, fmt.Errorf("entry exceeds Markdown size limit")
	}
	data := append([]byte("---\n"), metadata...)
	data = append(data, []byte("---\n")...)
	data = append(data, []byte(entry.Content)...)
	if len(data) > MaxEntryBytes {
		return nil, fmt.Errorf("entry exceeds Markdown size limit")
	}
	return data, nil
}

func decodeEntry(data []byte, bookID string, index int, original sillytavern.BookEntry) (sillytavern.BookEntry, error) {
	if !utf8.Valid(data) {
		return sillytavern.BookEntry{}, fmt.Errorf("Markdown must be UTF-8")
	}
	start := 0
	if bytes.HasPrefix(data, []byte("---\r\n")) {
		start = 5
	} else if bytes.HasPrefix(data, []byte("---\n")) {
		start = 4
	} else {
		return sillytavern.BookEntry{}, fmt.Errorf("missing YAML opening delimiter")
	}
	end, bodyStart := -1, -1
	for pos := start; pos < len(data); {
		if pos-start > MaxHeaderBytes {
			break
		}
		next := bytes.IndexByte(data[pos:], '\n')
		if next < 0 {
			break
		}
		lineEnd := pos + next
		if bytes.Equal(bytes.TrimSuffix(data[pos:lineEnd], []byte("\r")), []byte("---")) {
			end = pos
			bodyStart = lineEnd + 1
			break
		}
		pos = lineEnd + 1
	}
	if end < 0 || end-start > MaxHeaderBytes {
		return sillytavern.BookEntry{}, fmt.Errorf("missing or oversized YAML closing delimiter")
	}
	if err := validateIdentityFields(data[start:end]); err != nil {
		return sillytavern.BookEntry{}, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data[start:end]))
	decoder.KnownFields(true)
	var header entryHeader
	if err := decoder.Decode(&header); err != nil {
		return sillytavern.BookEntry{}, fmt.Errorf("invalid YAML metadata: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return sillytavern.BookEntry{}, fmt.Errorf("metadata must contain one YAML document")
	}
	if header.Version != formatVersion || header.ID != entryID(bookID, index) || header.SourceIndex != index || !sameInt(header.UID, original.UID) {
		return sillytavern.BookEntry{}, fmt.Errorf("entry source identity or format version changed")
	}
	if len(data[bodyStart:]) > sillytavern.MaxWorldBookJSONBytes {
		return sillytavern.BookEntry{}, fmt.Errorf("Markdown body exceeds size limit")
	}
	original.Name = header.Name
	original.Keys = stringListValue(header.Keys)
	original.SecondaryKeys = stringListValue(header.SecondaryKeys)
	original.Enabled = header.Enabled
	if header.Constant != nil {
		original.Constant = header.Constant
	}
	original.Content = string(data[bodyStart:])
	return original, nil
}

// Typed decoding alone cannot distinguish a missing/null integer from zero.
// Identity must be written explicitly; null UID is valid, an absent UID is not.
func validateIdentityFields(data []byte) error {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return fmt.Errorf("invalid YAML identity metadata: %w", err)
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("metadata must be a YAML mapping")
	}
	fields := map[string]*yaml.Node{}
	mapping := document.Content[0]
	for i := 0; i < len(mapping.Content); i += 2 {
		fields[mapping.Content[i].Value] = mapping.Content[i+1]
	}
	for _, field := range []string{"version", "id", "source_index", "uid"} {
		node, ok := fields[field]
		if !ok || node.Kind != yaml.ScalarNode {
			return fmt.Errorf("identity field %s must be present as a scalar", field)
		}
		expectedTag := "!!int"
		if field == "id" {
			expectedTag = "!!str"
		}
		if node.Tag != expectedTag && !(field == "uid" && node.Tag == "!!null") {
			return fmt.Errorf("identity field %s has invalid type", field)
		}
	}
	return nil
}

func sameInt(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func stringListPointer(value []string) *[]string {
	if value == nil {
		return nil
	}
	return &value
}

func stringListValue(value *[]string) []string {
	if value == nil {
		return nil
	}
	return *value
}
func entryID(bookID string, index int) string { return fmt.Sprintf("%s_%06d", bookID, index+1) }
func entryFile(index int) string              { return fmt.Sprintf("%06d.md", index+1) }
