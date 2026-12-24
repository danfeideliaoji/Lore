package sillytavern

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
)

// parseEmbeddedWorldBook extracts the character_book from dataMap and root according to SillyTavern priority rules.
// data.character_book is prioritized; root.character_book is used only when data.character_book is missing or null.
// If data.character_book exists but is invalid, it does NOT fallback to root.
// If both exist and differ, data.character_book is used and a "root_data_conflict" warning is recorded.
// Returns (*WorldBook, []Warning).
func parseEmbeddedWorldBook(dataMap, root map[string]json.RawMessage, warnings []Warning) (*WorldBook, []Warning) {
	var dataRaw, rootRaw json.RawMessage
	var hasData, hasRoot bool

	if dataMap != nil {
		if raw, ok := dataMap["character_book"]; ok && len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
			dataRaw = bytes.TrimSpace(raw)
			hasData = true
		}
	}

	if root != nil {
		if raw, ok := root["character_book"]; ok && len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
			rootRaw = bytes.TrimSpace(raw)
			hasRoot = true
		}
	}

	if !hasData && !hasRoot {
		return nil, warnings
	}

	var chosenRaw json.RawMessage
	var sourcePath string

	if hasData && hasRoot {
		if !jsonEqual(dataRaw, rootRaw) {
			warnings = append(warnings, Warning{
				Code:    "root_data_conflict",
				Path:    "character_book",
				Message: `root and data field "character_book" have conflicting values; using data value`,
			})
		}
		chosenRaw = dataRaw
		sourcePath = "data.character_book"
	} else if hasData {
		chosenRaw = dataRaw
		sourcePath = "data.character_book"
	} else {
		chosenRaw = rootRaw
		sourcePath = "character_book"
	}

	trimmed := bytes.TrimSpace(chosenRaw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		warnings = append(warnings, Warning{
			Code:    "invalid_field_type",
			Path:    sourcePath,
			Message: fmt.Sprintf("field %q cannot be parsed as JSON object", sourcePath),
		})
		return nil, warnings
	}

	var bookMap map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &bookMap); err != nil || bookMap == nil {
		warnings = append(warnings, Warning{
			Code:    "invalid_field_type",
			Path:    sourcePath,
			Message: fmt.Sprintf("field %q cannot be parsed as JSON object", sourcePath),
		})
		return nil, warnings
	}

	// 1. Book name: name -> title
	var bookName string
	if rawName, ok := bookMap["name"]; ok && len(rawName) > 0 && !bytes.Equal(rawName, []byte("null")) {
		if s, ok, err := decodeString(rawName); ok {
			if strings.TrimSpace(s) != "" {
				bookName = s
			}
		} else if err != nil {
			warnings = append(warnings, Warning{
				Code:    "invalid_field_type",
				Path:    sourcePath + ".name",
				Message: fmt.Sprintf("field %q in %s cannot be parsed as string", "name", sourcePath),
			})
		}
	}
	if strings.TrimSpace(bookName) == "" {
		if rawTitle, ok := bookMap["title"]; ok && len(rawTitle) > 0 && !bytes.Equal(rawTitle, []byte("null")) {
			if s, ok, _ := decodeString(rawTitle); ok {
				if strings.TrimSpace(s) != "" {
					bookName = s
				}
			}
		}
	}

	// 2. Entries: entries array
	entries := []BookEntry{}
	if rawEntriesData, ok := bookMap["entries"]; ok && len(rawEntriesData) > 0 && !bytes.Equal(rawEntriesData, []byte("null")) {
		trimmedEntries := bytes.TrimSpace(rawEntriesData)
		if len(trimmedEntries) == 0 || trimmedEntries[0] != '[' {
			warnings = append(warnings, Warning{
				Code:    "invalid_field_type",
				Path:    sourcePath + ".entries",
				Message: fmt.Sprintf("field \"entries\" in %s cannot be parsed as JSON array", sourcePath),
			})
		} else {
			var rawEntries []json.RawMessage
			if err := json.Unmarshal(trimmedEntries, &rawEntries); err != nil {
				warnings = append(warnings, Warning{
					Code:    "invalid_field_type",
					Path:    sourcePath + ".entries",
					Message: fmt.Sprintf("field \"entries\" in %s cannot be parsed as JSON array", sourcePath),
				})
			} else {
				entries = make([]BookEntry, 0, len(rawEntries))
				for i, rawEntry := range rawEntries {
					entryPath := fmt.Sprintf("%s.entries[%d]", sourcePath, i)
					var entry BookEntry
					entry, warnings = parseBookEntry(rawEntry, entryPath, nil, warnings)
					entries = append(entries, entry)
				}
			}
		}
	}

	return &WorldBook{
		Name:    bookName,
		Entries: entries,
		RawBook: bytes.Clone(chosenRaw),
	}, warnings
}

func decodeBoolPointer(raw json.RawMessage) (*bool, bool, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, false, nil
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err == nil {
		return &b, true, nil
	}
	var num json.Number
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&num); err == nil {
		switch num.String() {
		case "1":
			val := true
			return &val, true, nil
		case "0":
			val := false
			return &val, true, nil
		}
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "true", "1":
			val := true
			return &val, true, nil
		case "false", "0":
			val := false
			return &val, true, nil
		}
	}
	return nil, false, errors.New("cannot decode as boolean")
}

// parseBookEntry extracts a BookEntry from a raw JSON entry.
// defaultUID is applied if the entry object lacks an explicit numeric uid/id.
func parseBookEntry(rawEntry json.RawMessage, entryPath string, defaultUID *int, warnings []Warning) (BookEntry, []Warning) {
	trimmedEntry := bytes.TrimSpace(rawEntry)
	if len(trimmedEntry) == 0 || trimmedEntry[0] != '{' {
		warnings = append(warnings, Warning{
			Code:    "invalid_entry_format",
			Path:    entryPath,
			Message: "entry is not a JSON object",
		})
		return BookEntry{
			RawEntry: bytes.Clone(trimmedEntry),
		}, warnings
	}

	var entryMap map[string]json.RawMessage
	if err := json.Unmarshal(trimmedEntry, &entryMap); err != nil || entryMap == nil {
		warnings = append(warnings, Warning{
			Code:    "invalid_entry_format",
			Path:    entryPath,
			Message: "entry is not a JSON object",
		})
		return BookEntry{
			RawEntry: bytes.Clone(trimmedEntry),
		}, warnings
	}

	entry := BookEntry{
		RawEntry: bytes.Clone(trimmedEntry),
	}

	// 1. Name: comment -> name -> title (skipping whitespace-only values)
	if rawVal, ok := entryMap["comment"]; ok && len(rawVal) > 0 && !bytes.Equal(rawVal, []byte("null")) {
		if s, ok, err := decodeString(rawVal); ok {
			if strings.TrimSpace(s) != "" {
				entry.Name = s
			}
		} else if err != nil {
			warnings = append(warnings, Warning{
				Code:    "invalid_field_type",
				Path:    entryPath + ".comment",
				Message: fmt.Sprintf("field \"comment\" in %s cannot be parsed as string", entryPath),
			})
		}
	}
	if strings.TrimSpace(entry.Name) == "" {
		if rawVal, ok := entryMap["name"]; ok && len(rawVal) > 0 && !bytes.Equal(rawVal, []byte("null")) {
			if s, ok, err := decodeString(rawVal); ok {
				if strings.TrimSpace(s) != "" {
					entry.Name = s
				}
			} else if err != nil {
				warnings = append(warnings, Warning{
					Code:    "invalid_field_type",
					Path:    entryPath + ".name",
					Message: fmt.Sprintf("field \"name\" in %s cannot be parsed as string", entryPath),
				})
			}
		}
	}
	if strings.TrimSpace(entry.Name) == "" {
		if rawTitle, ok := entryMap["title"]; ok && len(rawTitle) > 0 && !bytes.Equal(rawTitle, []byte("null")) {
			if s, ok, _ := decodeString(rawTitle); ok {
				if strings.TrimSpace(s) != "" {
					entry.Name = s
				}
			}
		}
	}

	// 2. Content: content -> text
	if rawVal, ok := entryMap["content"]; ok && len(rawVal) > 0 && !bytes.Equal(rawVal, []byte("null")) {
		if s, ok, err := decodeString(rawVal); ok {
			entry.Content = s
		} else if err != nil {
			warnings = append(warnings, Warning{
				Code:    "invalid_field_type",
				Path:    entryPath + ".content",
				Message: fmt.Sprintf("field \"content\" in %s cannot be parsed as string", entryPath),
			})
		}
	} else if rawVal, ok := entryMap["text"]; ok && len(rawVal) > 0 && !bytes.Equal(rawVal, []byte("null")) {
		if s, ok, err := decodeString(rawVal); ok {
			entry.Content = s
		} else if err != nil {
			warnings = append(warnings, Warning{
				Code:    "invalid_field_type",
				Path:    entryPath + ".text",
				Message: fmt.Sprintf("field \"text\" in %s cannot be parsed as string", entryPath),
			})
		}
	}

	// 3. Keys: keys -> key
	if rawVal, ok := entryMap["keys"]; ok && len(rawVal) > 0 && !bytes.Equal(rawVal, []byte("null")) {
		if slice, ok, err := decodeStringSlice(rawVal); ok {
			entry.Keys = slice
		} else if err != nil {
			warnings = append(warnings, Warning{
				Code:    "invalid_field_type",
				Path:    entryPath + ".keys",
				Message: fmt.Sprintf("field \"keys\" in %s cannot be parsed as string array", entryPath),
			})
		}
	} else if rawVal, ok := entryMap["key"]; ok && len(rawVal) > 0 && !bytes.Equal(rawVal, []byte("null")) {
		if slice, ok, err := decodeStringSlice(rawVal); ok {
			entry.Keys = slice
		} else if err != nil {
			warnings = append(warnings, Warning{
				Code:    "invalid_field_type",
				Path:    entryPath + ".key",
				Message: fmt.Sprintf("field \"key\" in %s cannot be parsed as string array", entryPath),
			})
		}
	}

	// 4. SecondaryKeys: secondary_keys -> keysecondary
	if rawVal, ok := entryMap["secondary_keys"]; ok && len(rawVal) > 0 && !bytes.Equal(rawVal, []byte("null")) {
		if slice, ok, err := decodeStringSlice(rawVal); ok {
			entry.SecondaryKeys = slice
		} else if err != nil {
			warnings = append(warnings, Warning{
				Code:    "invalid_field_type",
				Path:    entryPath + ".secondary_keys",
				Message: fmt.Sprintf("field \"secondary_keys\" in %s cannot be parsed as string array", entryPath),
			})
		}
	} else if rawVal, ok := entryMap["keysecondary"]; ok && len(rawVal) > 0 && !bytes.Equal(rawVal, []byte("null")) {
		if slice, ok, err := decodeStringSlice(rawVal); ok {
			entry.SecondaryKeys = slice
		} else if err != nil {
			warnings = append(warnings, Warning{
				Code:    "invalid_field_type",
				Path:    entryPath + ".keysecondary",
				Message: fmt.Sprintf("field \"keysecondary\" in %s cannot be parsed as string array", entryPath),
			})
		}
	}

	// 5. Enabled & Disable
	var enabledVal, disableVal bool
	var hasEnabled, hasDisable bool

	if rawVal, ok := entryMap["enabled"]; ok && len(rawVal) > 0 && !bytes.Equal(rawVal, []byte("null")) {
		if b, ok, err := decodeBoolPointer(rawVal); ok && b != nil {
			enabledVal = *b
			hasEnabled = true
		} else if err != nil {
			warnings = append(warnings, Warning{
				Code:    "invalid_field_type",
				Path:    entryPath + ".enabled",
				Message: fmt.Sprintf("field \"enabled\" in %s cannot be parsed as boolean", entryPath),
			})
		}
	}

	if rawVal, ok := entryMap["disable"]; ok && len(rawVal) > 0 && !bytes.Equal(rawVal, []byte("null")) {
		if b, ok, err := decodeBoolPointer(rawVal); ok && b != nil {
			disableVal = *b
			hasDisable = true
		} else if err != nil {
			warnings = append(warnings, Warning{
				Code:    "invalid_field_type",
				Path:    entryPath + ".disable",
				Message: fmt.Sprintf("field \"disable\" in %s cannot be parsed as boolean", entryPath),
			})
		}
	}

	if hasEnabled && hasDisable {
		desiredFromDisable := !disableVal
		if enabledVal != desiredFromDisable {
			warnings = append(warnings, Warning{
				Code:    "enabled_disable_conflict",
				Path:    entryPath,
				Message: fmt.Sprintf("conflicting enabled (%v) and disable (%v) values in %s; prioritizing enabled", enabledVal, disableVal, entryPath),
			})
		}
		val := enabledVal
		entry.Enabled = &val
	} else if hasEnabled {
		val := enabledVal
		entry.Enabled = &val
	} else if hasDisable {
		val := !disableVal
		entry.Enabled = &val
	}

	if constant, _, err := decodeBoolPointer(entryMap["constant"]); err != nil {
		warnings = append(warnings, Warning{
			Code: "invalid_field_type", Path: entryPath + ".constant",
			Message: fmt.Sprintf("field \"constant\" in %s cannot be parsed as boolean", entryPath),
		})
	} else {
		entry.Constant = constant
	}

	// 6. UID: uid -> id -> defaultUID
	hasExplicitUID := false
	if rawVal, ok := entryMap["uid"]; ok && len(rawVal) > 0 && !bytes.Equal(rawVal, []byte("null")) {
		hasExplicitUID = true
		val, isNum, isOverflow := parseSafeInt(rawVal)
		if isOverflow {
			warnings = append(warnings, Warning{
				Code:    "uid_overflow",
				Path:    entryPath,
				Message: fmt.Sprintf("entry UID %s in %s exceeds target platform integer bounds [%d, %d]", string(bytes.TrimSpace(rawVal)), entryPath, math.MinInt, math.MaxInt),
			})
		} else if isNum {
			entry.UID = val
		}
	}
	if !hasExplicitUID {
		if rawVal, ok := entryMap["id"]; ok && len(rawVal) > 0 && !bytes.Equal(rawVal, []byte("null")) {
			hasExplicitUID = true
			val, isNum, isOverflow := parseSafeInt(rawVal)
			if isOverflow {
				warnings = append(warnings, Warning{
					Code:    "uid_overflow",
					Path:    entryPath,
					Message: fmt.Sprintf("entry id %s in %s exceeds target platform integer bounds [%d, %d]", string(bytes.TrimSpace(rawVal)), entryPath, math.MinInt, math.MaxInt),
				})
			} else if isNum {
				entry.UID = val
			}
		}
	}
	if !hasExplicitUID && entry.UID == nil && defaultUID != nil {
		val := *defaultUID
		entry.UID = &val
	}

	return entry, warnings
}

// parseSafeIntStringWithBounds parses a numeric string into an integer within [minBound, maxBound].
// Returns:
// - *int: pointer to parsed int, or nil if overflowing or not a number
// - isNum: true if the string is a valid integer representation
// - isOverflow: true if isNum is true, but exceeds [minBound, maxBound]
func parseSafeIntStringWithBounds(s string, minBound, maxBound int64) (*int, bool, bool) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil, false, false
	}
	bi := new(big.Int)
	if _, ok := bi.SetString(trimmed, 10); !ok {
		return nil, false, false
	}
	minBI := big.NewInt(minBound)
	maxBI := big.NewInt(maxBound)
	if bi.Cmp(minBI) < 0 || bi.Cmp(maxBI) > 0 {
		return nil, true, true
	}
	val := int(bi.Int64())
	return &val, true, false
}

// parseSafeIntString parses a numeric string into an integer within target platform int bounds.
func parseSafeIntString(s string) (*int, bool, bool) {
	return parseSafeIntStringWithBounds(s, int64(math.MinInt), int64(math.MaxInt))
}

// parseSafeInt decodes a raw JSON number or string into an integer within target platform int bounds.
func parseSafeInt(raw json.RawMessage) (*int, bool, bool) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, false, false
	}
	trimmed := bytes.TrimSpace(raw)
	var num json.Number
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	if err := decoder.Decode(&num); err == nil && num.String() != "" {
		return parseSafeIntString(num.String())
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return parseSafeIntString(s)
	}
	return nil, false, false
}

// parseBigInt decodes a raw JSON number or string into an arbitrary precision *big.Int.
func parseBigInt(raw json.RawMessage) *big.Int {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	trimmed := bytes.TrimSpace(raw)
	var num json.Number
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	if err := decoder.Decode(&num); err == nil && num.String() != "" {
		bi := new(big.Int)
		if _, ok := bi.SetString(num.String(), 10); ok {
			return bi
		}
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		bi := new(big.Int)
		if _, ok := bi.SetString(strings.TrimSpace(s), 10); ok {
			return bi
		}
	}
	return nil
}

// parseBigIntString parses a numeric string into an arbitrary precision *big.Int.
func parseBigIntString(s string) *big.Int {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	bi := new(big.Int)
	if _, ok := bi.SetString(trimmed, 10); ok {
		return bi
	}
	return nil
}
