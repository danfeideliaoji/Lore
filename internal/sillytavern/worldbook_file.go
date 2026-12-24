package sillytavern

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"sort"
	"strings"
)

// ParseWorldBookJSON parses a standalone SillyTavern WorldBook JSON export.
// It supports two verified formats:
// 1. SillyTavern native standalone export format: "entries" is a dictionary/object indexed by UID strings.
// 2. CharacterBook V2 standalone export format: "entries" is a JSON array.
// Note: Agnai memory books (using kind: "memory" or keywords/entry fields) are not supported and return ErrUnsupportedFormat.
// Returns (WorldBook, []Warning, error).
func ParseWorldBookJSON(data []byte) (WorldBook, []Warning, error) {
	if len(data) > MaxWorldBookJSONBytes {
		return WorldBook{}, nil, fmt.Errorf("%w: size %d exceeds %d bytes", ErrCardTooLarge, len(data), MaxWorldBookJSONBytes)
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return WorldBook{}, nil, ErrEmptyData
	}
	if !bytes.HasPrefix(trimmed, []byte("{")) {
		return WorldBook{}, nil, fmt.Errorf("%w: input must start with '{'", ErrNotAnObject)
	}

	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	var root map[string]json.RawMessage
	if err := decoder.Decode(&root); err != nil {
		return WorldBook{}, nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	if root == nil {
		return WorldBook{}, nil, ErrNotAnObject
	}

	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return WorldBook{}, nil, ErrMultipleJSON
		}
		return WorldBook{}, nil, fmt.Errorf("%w: trailing data after JSON object: %v", ErrInvalidJSON, err)
	}

	// Agnai memory book rejection check (top-level kind: "memory")
	if rawKind, ok := root["kind"]; ok && len(rawKind) > 0 {
		var kindStr string
		if err := json.Unmarshal(rawKind, &kindStr); err == nil && strings.EqualFold(strings.TrimSpace(kindStr), "memory") {
			return WorldBook{}, nil, fmt.Errorf("%w: Agnai memory book format is not supported", ErrUnsupportedFormat)
		}
	}

	rawEntries, hasEntries := root["entries"]
	if !hasEntries || len(rawEntries) == 0 || bytes.Equal(rawEntries, []byte("null")) {
		return WorldBook{}, nil, ErrMissingEntries
	}

	trimmedEntries := bytes.TrimSpace(rawEntries)
	if len(trimmedEntries) == 0 {
		return WorldBook{}, nil, ErrMissingEntries
	}

	var warnings []Warning

	// 1. Extract book Name: name -> title (skipping pure whitespace)
	var bookName string
	if rawName, ok := root["name"]; ok && len(rawName) > 0 && !bytes.Equal(rawName, []byte("null")) {
		if s, ok, err := decodeString(rawName); ok {
			if strings.TrimSpace(s) != "" {
				bookName = s
			}
		} else if err != nil {
			warnings = append(warnings, Warning{
				Code:    "invalid_field_type",
				Path:    "name",
				Message: "field \"name\" cannot be parsed as string",
			})
		}
	}
	if strings.TrimSpace(bookName) == "" {
		if rawTitle, ok := root["title"]; ok && len(rawTitle) > 0 && !bytes.Equal(rawTitle, []byte("null")) {
			if s, ok, _ := decodeString(rawTitle); ok {
				if strings.TrimSpace(s) != "" {
					bookName = s
				}
			}
		}
	}

	var entries []BookEntry

	if trimmedEntries[0] == '{' {
		// Dictionary shape: {"0": {...}, "1": {...}}
		var entriesMap map[string]json.RawMessage
		if err := json.Unmarshal(trimmedEntries, &entriesMap); err != nil || entriesMap == nil {
			return WorldBook{}, nil, ErrInvalidEntries
		}

		type dictItem struct {
			key        string
			bigUID     *big.Int
			hasUID     bool
			uidPtr     *int
			isOverflow bool
			raw        json.RawMessage
		}

		items := make([]dictItem, 0, len(entriesMap))
		for k, v := range entriesMap {
			item := dictItem{key: k, raw: v}

			// Key-level UID
			keyPtr, keyIsNum, keyOverflow := parseSafeIntString(k)
			keyBig := parseBigIntString(k)
			if keyBig != nil {
				item.bigUID = keyBig
				item.hasUID = true
			}
			if keyOverflow {
				item.isOverflow = true
			} else if keyIsNum {
				item.uidPtr = keyPtr
			}

			// Check inner entry raw JSON
			trimmedV := bytes.TrimSpace(v)
			if len(trimmedV) > 0 && trimmedV[0] == '{' {
				var tempMap map[string]json.RawMessage
				if err := json.Unmarshal(trimmedV, &tempMap); err == nil && tempMap != nil {
					// Detect Agnai entry kind
					if rk, ok := tempMap["kind"]; ok {
						var ks string
						if err := json.Unmarshal(rk, &ks); err == nil && strings.EqualFold(strings.TrimSpace(ks), "memory") {
							return WorldBook{}, nil, fmt.Errorf("%w: Agnai memory book format is not supported", ErrUnsupportedFormat)
						}
					}

					var innerRaw json.RawMessage
					if rawUID, ok := tempMap["uid"]; ok && len(rawUID) > 0 && !bytes.Equal(rawUID, []byte("null")) {
						innerRaw = rawUID
					} else if rawID, ok := tempMap["id"]; ok && len(rawID) > 0 && !bytes.Equal(rawID, []byte("null")) {
						innerRaw = rawID
					}

					if len(innerRaw) > 0 {
						innerBig := parseBigInt(innerRaw)
						if innerBig != nil {
							item.bigUID = innerBig
							item.hasUID = true
						}
						innerPtr, innerIsNum, innerOverflow := parseSafeInt(innerRaw)
						if innerOverflow {
							item.isOverflow = true
							item.uidPtr = nil
						} else if innerIsNum {
							item.isOverflow = false
							item.uidPtr = innerPtr
						}
					}
				}
			}
			items = append(items, item)
		}

		// Sort items deterministically:
		// 1. Items with numeric UID sorted by UID ascending (using big.Int comparison)
		// 2. If numeric UIDs are equal, sorted by key string ascending
		// 3. Items without numeric UID sorted by key string ascending
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].hasUID && items[j].hasUID {
				cmp := items[i].bigUID.Cmp(items[j].bigUID)
				if cmp != 0 {
					return cmp < 0
				}
				return items[i].key < items[j].key
			}
			if items[i].hasUID {
				return true
			}
			if items[j].hasUID {
				return false
			}
			return items[i].key < items[j].key
		})

		entries = make([]BookEntry, 0, len(items))
		for _, item := range items {
			entryPath := fmt.Sprintf("entries[%s]", item.key)
			var entry BookEntry
			entry, warnings = parseBookEntry(item.raw, entryPath, item.uidPtr, warnings)
			if item.isOverflow && entry.UID == nil {
				alreadyWarned := false
				for _, w := range warnings {
					if w.Code == "uid_overflow" && w.Path == entryPath {
						alreadyWarned = true
						break
					}
				}
				if !alreadyWarned {
					warnings = append(warnings, Warning{
						Code:    "uid_overflow",
						Path:    entryPath,
						Message: fmt.Sprintf("entry UID %q in %s exceeds target platform integer bounds [%d, %d]", item.key, entryPath, math.MinInt, math.MaxInt),
					})
				}
			}
			entries = append(entries, entry)
		}

	} else if trimmedEntries[0] == '[' {
		// Array shape: [{...}, {...}]
		var rawEntriesList []json.RawMessage
		if err := json.Unmarshal(trimmedEntries, &rawEntriesList); err != nil {
			return WorldBook{}, nil, ErrInvalidEntries
		}

		// Detect Agnai memory book entries
		for _, rawEntry := range rawEntriesList {
			trimmedEntry := bytes.TrimSpace(rawEntry)
			if len(trimmedEntry) > 0 && trimmedEntry[0] == '{' {
				var itemMap map[string]json.RawMessage
				if err := json.Unmarshal(trimmedEntry, &itemMap); err == nil && itemMap != nil {
					// Check if kind is "memory"
					if rk, ok := itemMap["kind"]; ok {
						var ks string
						if err := json.Unmarshal(rk, &ks); err == nil && strings.EqualFold(strings.TrimSpace(ks), "memory") {
							return WorldBook{}, nil, fmt.Errorf("%w: Agnai memory book format is not supported", ErrUnsupportedFormat)
						}
					}
					// Check if keywords + entry are used without standard CharacterBook keys
					_, hasKeywords := itemMap["keywords"]
					_, hasEntry := itemMap["entry"]
					if hasKeywords && hasEntry {
						_, hasKeys := itemMap["keys"]
						_, hasKey := itemMap["key"]
						_, hasContent := itemMap["content"]
						_, hasText := itemMap["text"]
						if !hasKeys && !hasKey && !hasContent && !hasText {
							return WorldBook{}, nil, fmt.Errorf("%w: Agnai memory book format is not supported", ErrUnsupportedFormat)
						}
					}
				}
			}
		}

		entries = make([]BookEntry, 0, len(rawEntriesList))
		for i, rawEntry := range rawEntriesList {
			entryPath := fmt.Sprintf("entries[%d]", i)
			var entry BookEntry
			entry, warnings = parseBookEntry(rawEntry, entryPath, nil, warnings)
			entries = append(entries, entry)
		}
	} else {
		return WorldBook{}, nil, ErrInvalidEntries
	}

	return WorldBook{
		Name:    bookName,
		Entries: entries,
		RawBook: bytes.Clone(trimmed),
	}, warnings, nil
}
