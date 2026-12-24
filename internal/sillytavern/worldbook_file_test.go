package sillytavern

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseWorldBookJSON_Valid_SampleFixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "sillytavern_worldbook_sample.json"))
	if err != nil {
		t.Fatalf("read testdata fixture: %v", err)
	}

	book, warnings, err := ParseWorldBookJSON(data)
	if err != nil {
		t.Fatalf("unexpected error parsing worldbook JSON: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("expected 0 warnings, got %d: %+v", len(warnings), warnings)
	}

	if book.Name != "Chronicles of Aethelgard" {
		t.Errorf("expected book Name %q, got %q", "Chronicles of Aethelgard", book.Name)
	}
	if len(book.Entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(book.Entries))
	}

	// Entry 0
	e0 := book.Entries[0]
	if e0.UID == nil || *e0.UID != 0 {
		t.Errorf("e0: expected UID 0, got %v", e0.UID)
	}
	if e0.Name != "The Ancient Realm" {
		t.Errorf("e0: expected Name %q, got %q", "The Ancient Realm", e0.Name)
	}
	if !reflect.DeepEqual(e0.Keys, []string{"aethelgard", "realm"}) {
		t.Errorf("e0: expected Keys [aethelgard, realm], got %+v", e0.Keys)
	}
	if !reflect.DeepEqual(e0.SecondaryKeys, []string{"history"}) {
		t.Errorf("e0: expected SecondaryKeys [history], got %+v", e0.SecondaryKeys)
	}
	if e0.Enabled == nil || *e0.Enabled != true {
		t.Errorf("e0: expected Enabled &true (from disable: false), got %v", e0.Enabled)
	}
	if len(e0.RawEntry) == 0 {
		t.Errorf("e0: expected non-empty RawEntry")
	}

	// Entry 1
	e1 := book.Entries[1]
	if e1.UID == nil || *e1.UID != 1 {
		t.Errorf("e1: expected UID 1, got %v", e1.UID)
	}
	if e1.Name != "Capital City" {
		t.Errorf("e1: expected Name %q, got %q", "Capital City", e1.Name)
	}
	if e1.Enabled == nil || *e1.Enabled != true {
		t.Errorf("e1: expected Enabled &true, got %v", e1.Enabled)
	}

	// Entry 2 (disabled entry must be retained!)
	e2 := book.Entries[2]
	if e2.UID == nil || *e2.UID != 2 {
		t.Errorf("e2: expected UID 2, got %v", e2.UID)
	}
	if e2.Name != "Shadowmire Marsh" {
		t.Errorf("e2: expected Name %q, got %q", "Shadowmire Marsh", e2.Name)
	}
	if e2.Enabled == nil || *e2.Enabled != false {
		t.Errorf("e2: expected Enabled &false (from disable: true), got %v", e2.Enabled)
	}

	if len(book.RawBook) == 0 {
		t.Errorf("expected non-empty RawBook")
	}
}

func TestParseWorldBookJSON_Valid_ArrayEntries(t *testing.T) {
	arrayJSON := `{
  "name": "Array World Book",
  "description": "CharacterBook V2 array style",
  "entries": [
    {
      "keys": ["forest", "elven"],
      "secondary_keys": ["bow"],
      "comment": "Elven Woods",
      "content": "A mystical forest inhabited by elves.",
      "enabled": true
    },
    {
      "keys": ["mountain"],
      "comment": "Dwarven Keep",
      "content": "Stronghold in the granite peaks.",
      "enabled": false
    }
  ]
}`

	book, warnings, err := ParseWorldBookJSON([]byte(arrayJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("expected 0 warnings, got: %+v", warnings)
	}
	if book.Name != "Array World Book" {
		t.Errorf("expected Name %q, got %q", "Array World Book", book.Name)
	}
	if len(book.Entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(book.Entries))
	}
	if book.Entries[0].Name != "Elven Woods" || book.Entries[0].Enabled == nil || *book.Entries[0].Enabled != true {
		t.Errorf("entry 0 mismatch: %+v", book.Entries[0])
	}
	if book.Entries[1].Name != "Dwarven Keep" || book.Entries[1].Enabled == nil || *book.Entries[1].Enabled != false {
		t.Errorf("entry 1 mismatch: %+v", book.Entries[1])
	}
}

func TestParseWorldBookJSON_DeterministicOrdering_ObjectEntries(t *testing.T) {
	// Keys out of order: "10", "2", "0", "1", "100", plus non-numeric "beta", "alpha"
	unorderedJSON := `{
  "name": "Order Test",
  "entries": {
    "10": {"comment": "Entry 10", "content": "ten"},
    "2": {"comment": "Entry 2", "content": "two"},
    "0": {"comment": "Entry 0", "content": "zero"},
    "beta": {"comment": "Entry Beta", "content": "beta"},
    "100": {"comment": "Entry 100", "content": "hundred"},
    "1": {"comment": "Entry 1", "content": "one"},
    "alpha": {"comment": "Entry Alpha", "content": "alpha"}
  }
}`

	book, warnings, err := ParseWorldBookJSON([]byte(unorderedJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("expected 0 warnings, got: %+v", warnings)
	}
	if len(book.Entries) != 7 {
		t.Fatalf("expected 7 entries, got %d", len(book.Entries))
	}

	// Expected deterministic order:
	// Numerical UIDs first: 0, 1, 2, 10, 100
	// Followed by non-numeric keys alphabetically: alpha, beta
	expectedNames := []string{
		"Entry 0",
		"Entry 1",
		"Entry 2",
		"Entry 10",
		"Entry 100",
		"Entry Alpha",
		"Entry Beta",
	}

	for i, exp := range expectedNames {
		if book.Entries[i].Name != exp {
			t.Errorf("entry[%d]: expected Name %q, got %q", i, exp, book.Entries[i].Name)
		}
	}

	// Verify numeric UID pointers
	if book.Entries[0].UID == nil || *book.Entries[0].UID != 0 {
		t.Errorf("entry 0 UID: expected 0, got %v", book.Entries[0].UID)
	}
	if book.Entries[1].UID == nil || *book.Entries[1].UID != 1 {
		t.Errorf("entry 1 UID: expected 1, got %v", book.Entries[1].UID)
	}
	if book.Entries[2].UID == nil || *book.Entries[2].UID != 2 {
		t.Errorf("entry 2 UID: expected 2, got %v", book.Entries[2].UID)
	}
	if book.Entries[3].UID == nil || *book.Entries[3].UID != 10 {
		t.Errorf("entry 3 UID: expected 10, got %v", book.Entries[3].UID)
	}
	if book.Entries[4].UID == nil || *book.Entries[4].UID != 100 {
		t.Errorf("entry 4 UID: expected 100, got %v", book.Entries[4].UID)
	}
	// Non-numeric keys have nil UID
	if book.Entries[5].UID != nil {
		t.Errorf("entry 5 (alpha) UID: expected nil, got %v", book.Entries[5].UID)
	}
	if book.Entries[6].UID != nil {
		t.Errorf("entry 6 (beta) UID: expected nil, got %v", book.Entries[6].UID)
	}
}

func TestParseWorldBookJSON_EmptyEntries(t *testing.T) {
	// 1. Empty dictionary
	dictJSON := `{"name": "Empty Dict Book", "entries": {}}`
	bookDict, warnings, err := ParseWorldBookJSON([]byte(dictJSON))
	if err != nil {
		t.Fatalf("unexpected error for empty dict: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("expected 0 warnings, got: %+v", warnings)
	}
	if bookDict.Name != "Empty Dict Book" || len(bookDict.Entries) != 0 {
		t.Errorf("unexpected bookDict: %+v", bookDict)
	}

	// 2. Empty array
	arrayJSON := `{"name": "Empty Array Book", "entries": []}`
	bookArray, warnings, err := ParseWorldBookJSON([]byte(arrayJSON))
	if err != nil {
		t.Fatalf("unexpected error for empty array: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("expected 0 warnings, got: %+v", warnings)
	}
	if bookArray.Name != "Empty Array Book" || len(bookArray.Entries) != 0 {
		t.Errorf("unexpected bookArray: %+v", bookArray)
	}
}

func TestParseWorldBookJSON_EnabledDisable_VariationsAndConflict(t *testing.T) {
	testJSON := `{
  "name": "State Test",
  "entries": [
    {"comment": "e0_disable_false", "disable": false},
    {"comment": "e1_disable_true", "disable": true},
    {"comment": "e2_enabled_true", "enabled": true},
    {"comment": "e3_enabled_false", "enabled": false},
    {"comment": "e4_agree_true", "enabled": true, "disable": false},
    {"comment": "e5_agree_false", "enabled": false, "disable": true},
    {"comment": "e6_conflict_both_true", "enabled": true, "disable": true},
    {"comment": "e7_conflict_both_false", "enabled": false, "disable": false},
    {"comment": "e8_unspecified"}
  ]
}`

	book, warnings, err := ParseWorldBookJSON([]byte(testJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// None of the 9 entries should be dropped
	if len(book.Entries) != 9 {
		t.Fatalf("expected 9 entries, got %d", len(book.Entries))
	}

	entries := book.Entries

	// e0: disable=false -> Enabled=&true
	if entries[0].Enabled == nil || *entries[0].Enabled != true {
		t.Errorf("e0: expected &true, got %v", entries[0].Enabled)
	}

	// e1: disable=true -> Enabled=&false
	if entries[1].Enabled == nil || *entries[1].Enabled != false {
		t.Errorf("e1: expected &false, got %v", entries[1].Enabled)
	}

	// e2: enabled=true -> Enabled=&true
	if entries[2].Enabled == nil || *entries[2].Enabled != true {
		t.Errorf("e2: expected &true, got %v", entries[2].Enabled)
	}

	// e3: enabled=false -> Enabled=&false
	if entries[3].Enabled == nil || *entries[3].Enabled != false {
		t.Errorf("e3: expected &false, got %v", entries[3].Enabled)
	}

	// e4: enabled=true, disable=false (agree) -> Enabled=&true
	if entries[4].Enabled == nil || *entries[4].Enabled != true {
		t.Errorf("e4: expected &true, got %v", entries[4].Enabled)
	}

	// e5: enabled=false, disable=true (agree) -> Enabled=&false
	if entries[5].Enabled == nil || *entries[5].Enabled != false {
		t.Errorf("e5: expected &false, got %v", entries[5].Enabled)
	}

	// e6: enabled=true, disable=true (conflict!) -> prioritizing enabled=&true
	if entries[6].Enabled == nil || *entries[6].Enabled != true {
		t.Errorf("e6: expected &true, got %v", entries[6].Enabled)
	}

	// e7: enabled=false, disable=false (conflict!) -> prioritizing enabled=&false
	if entries[7].Enabled == nil || *entries[7].Enabled != false {
		t.Errorf("e7: expected &false, got %v", entries[7].Enabled)
	}

	// e8: unspecified -> Enabled=nil
	if entries[8].Enabled != nil {
		t.Errorf("e8: expected nil, got %v", entries[8].Enabled)
	}

	// Check conflict warnings for e6 and e7
	expectedConflicts := map[string]bool{
		"entries[6]": false,
		"entries[7]": false,
	}

	for _, w := range warnings {
		if w.Code == "enabled_disable_conflict" {
			if _, ok := expectedConflicts[w.Path]; ok {
				expectedConflicts[w.Path] = true
			}
		}
	}

	for path, found := range expectedConflicts {
		if !found {
			t.Errorf("expected enabled_disable_conflict warning at %q, but was not found in warnings: %+v", path, warnings)
		}
	}
}

func TestParseWorldBookJSON_FieldAliases(t *testing.T) {
	aliasJSON := `{
  "title": "Title Alias Book",
  "entries": [
    {
      "comment": "By Comment",
      "key": "dragon, fire",
      "keysecondary": "scale, wing",
      "content": "Dragon lore content"
    },
    {
      "name": "By Name",
      "keys": ["knight", "sword"],
      "secondary_keys": ["shield", "armor"],
      "text": "Knight lore text"
    },
    {
      "comment": "   ",
      "name": " \t\n ",
      "title": "By Title After Whitespace",
      "keys": [],
      "secondary_keys": []
    }
  ]
}`

	book, warnings, err := ParseWorldBookJSON([]byte(aliasJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("expected 0 warnings, got: %+v", warnings)
	}
	if book.Name != "Title Alias Book" {
		t.Errorf("expected book Name %q, got %q", "Title Alias Book", book.Name)
	}
	if len(book.Entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(book.Entries))
	}

	// Entry 0
	if book.Entries[0].Name != "By Comment" {
		t.Errorf("e0 Name: expected %q, got %q", "By Comment", book.Entries[0].Name)
	}
	if !reflect.DeepEqual(book.Entries[0].Keys, []string{"dragon", "fire"}) {
		t.Errorf("e0 Keys: got %+v", book.Entries[0].Keys)
	}
	if !reflect.DeepEqual(book.Entries[0].SecondaryKeys, []string{"scale", "wing"}) {
		t.Errorf("e0 SecondaryKeys: got %+v", book.Entries[0].SecondaryKeys)
	}
	if book.Entries[0].Content != "Dragon lore content" {
		t.Errorf("e0 Content: got %q", book.Entries[0].Content)
	}

	// Entry 1
	if book.Entries[1].Name != "By Name" {
		t.Errorf("e1 Name: expected %q, got %q", "By Name", book.Entries[1].Name)
	}
	if !reflect.DeepEqual(book.Entries[1].Keys, []string{"knight", "sword"}) {
		t.Errorf("e1 Keys: got %+v", book.Entries[1].Keys)
	}
	if !reflect.DeepEqual(book.Entries[1].SecondaryKeys, []string{"shield", "armor"}) {
		t.Errorf("e1 SecondaryKeys: got %+v", book.Entries[1].SecondaryKeys)
	}
	if book.Entries[1].Content != "Knight lore text" {
		t.Errorf("e1 Content: got %q", book.Entries[1].Content)
	}

	// Entry 2 (whitespace fallback)
	if book.Entries[2].Name != "By Title After Whitespace" {
		t.Errorf("e2 Name: expected %q, got %q", "By Title After Whitespace", book.Entries[2].Name)
	}
	if book.Entries[2].Keys == nil || len(book.Entries[2].Keys) != 0 {
		t.Errorf("e2 Keys: expected empty slice, got %+v", book.Entries[2].Keys)
	}
}

func TestParseWorldBookJSON_SentinelsAndScriptsNeverExecuted(t *testing.T) {
	dangerText := "Danger {{user}}, <script>evil()</script>, rm -rf /; $(calc.exe); os.system('format c:')"

	jsonContent := `{
  "name": "Sentinel Book",
  "entries": {
    "0": {
      "uid": 0,
      "comment": "Sentinel Entry",
      "content": "` + dangerText + `",
      "constant": true,
      "selective": true,
      "selectiveLogic": 1,
      "order": 99,
      "insertionOrder": 150,
      "position": 0,
      "excludeRecursion": true,
      "probability": 75,
      "depth": 4,
      "group": "danger_group",
      "extensions": {
        "stscript": "/run dangerous_macro",
        "custom_plugin": {"key": "val"}
      }
    }
  }
}`

	book, warnings, err := ParseWorldBookJSON([]byte(jsonContent))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("expected 0 warnings, got: %+v", warnings)
	}

	entry := book.Entries[0]
	// 1. Content is unmodified verbatim
	if entry.Content != dangerText {
		t.Errorf("Content modified! Expected %q, got %q", dangerText, entry.Content)
	}

	// 2. All advanced rule fields preserved in RawEntry
	var rawMap map[string]any
	if err := jsonUnmarshalBytes(entry.RawEntry, &rawMap); err != nil {
		t.Fatalf("unmarshal RawEntry: %v", err)
	}
	expectedKeys := []string{
		"constant", "selective", "selectiveLogic", "order", "insertionOrder",
		"position", "excludeRecursion", "probability", "depth", "group", "extensions",
	}
	for _, key := range expectedKeys {
		if _, ok := rawMap[key]; !ok {
			t.Errorf("field %q missing from RawEntry", key)
		}
	}
}

func TestParseWorldBookJSON_InvalidInputs(t *testing.T) {
	tests := []struct {
		name        string
		data        []byte
		expectedErr error
	}{
		{
			name:        "empty slice",
			data:        []byte(""),
			expectedErr: ErrEmptyData,
		},
		{
			name:        "whitespace only",
			data:        []byte("   \n\t  "),
			expectedErr: ErrEmptyData,
		},
		{
			name:        "not an object - array",
			data:        []byte(`[{"entries": []}]`),
			expectedErr: ErrNotAnObject,
		},
		{
			name:        "not an object - string",
			data:        []byte(`"not an object"`),
			expectedErr: ErrNotAnObject,
		},
		{
			name:        "not an object - number",
			data:        []byte(`12345`),
			expectedErr: ErrNotAnObject,
		},
		{
			name:        "malformed syntax",
			data:        []byte(`{"name": "broken", "entries": `),
			expectedErr: ErrInvalidJSON,
		},
		{
			name:        "multiple json objects",
			data:        []byte(`{"name": "first", "entries": []} {"name": "second", "entries": []}`),
			expectedErr: ErrMultipleJSON,
		},
		{
			name:        "missing entries field",
			data:        []byte(`{"name": "just a character card", "description": "not a world book"}`),
			expectedErr: ErrMissingEntries,
		},
		{
			name:        "entries field is null",
			data:        []byte(`{"name": "null entries", "entries": null}`),
			expectedErr: ErrMissingEntries,
		},
		{
			name:        "entries field is string",
			data:        []byte(`{"name": "bad entries", "entries": "string_not_dict_or_array"}`),
			expectedErr: ErrInvalidEntries,
		},
		{
			name:        "entries field is number",
			data:        []byte(`{"name": "bad entries", "entries": 42}`),
			expectedErr: ErrInvalidEntries,
		},
		{
			name:        "data too large",
			data:        makeLargeWorldBookJSON(MaxWorldBookJSONBytes + 10),
			expectedErr: ErrCardTooLarge,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := ParseWorldBookJSON(tc.data)
			if err == nil {
				t.Fatalf("expected error %v, got nil", tc.expectedErr)
			}
			if !errors.Is(err, tc.expectedErr) {
				t.Errorf("expected error %v, got %v", tc.expectedErr, err)
			}
		})
	}
}

func TestParseWorldBookJSON_CorruptEntries(t *testing.T) {
	// 1. In dictionary: entry is a string
	dictCorrupt := `{
  "name": "Dict Corrupt",
  "entries": {
    "0": {"comment": "Valid 0", "content": "Text 0"},
    "1": "corrupt_primitive_string",
    "2": {"comment": "Valid 2", "content": "Text 2"}
  }
}`
	bookDict, warningsDict, err := ParseWorldBookJSON([]byte(dictCorrupt))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bookDict.Entries) != 3 {
		t.Fatalf("expected 3 entries (none dropped), got %d", len(bookDict.Entries))
	}
	var foundDictWarn bool
	for _, w := range warningsDict {
		if w.Code == "invalid_entry_format" && w.Path == "entries[1]" {
			foundDictWarn = true
			break
		}
	}
	if !foundDictWarn {
		t.Errorf("expected invalid_entry_format at entries[1], got: %+v", warningsDict)
	}

	// 2. In array: entry is a number
	arrayCorrupt := `{
  "name": "Array Corrupt",
  "entries": [
    {"comment": "Valid 0", "content": "Text 0"},
    12345,
    {"comment": "Valid 2", "content": "Text 2"}
  ]
}`
	bookArray, warningsArray, err := ParseWorldBookJSON([]byte(arrayCorrupt))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bookArray.Entries) != 3 {
		t.Fatalf("expected 3 entries (none dropped), got %d", len(bookArray.Entries))
	}
	var foundArrayWarn bool
	for _, w := range warningsArray {
		if w.Code == "invalid_entry_format" && w.Path == "entries[1]" {
			foundArrayWarn = true
			break
		}
	}
	if !foundArrayWarn {
		t.Errorf("expected invalid_entry_format at entries[1], got: %+v", warningsArray)
	}
}

func TestParseWorldBookJSON_CloningIntegrity(t *testing.T) {
	input := []byte(`{
  "name": "Clone Book",
  "entries": {
    "0": {"comment": "Entry 0", "content": "Clone text"}
  }
}`)

	book, _, err := ParseWorldBookJSON(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	origRawBook := string(book.RawBook)
	origRawEntry := string(book.Entries[0].RawEntry)

	// Mutate input slice in place
	for i := range input {
		input[i] = 'Z'
	}

	if string(book.RawBook) != origRawBook {
		t.Errorf("RawBook mutated when input slice changed!")
	}
	if string(book.Entries[0].RawEntry) != origRawEntry {
		t.Errorf("RawEntry mutated when input slice changed!")
	}
}

func jsonUnmarshalBytes(data []byte, v any) error {
	return json.Unmarshal(data, v)
}

func makeLargeWorldBookJSON(size int) []byte {
	prefix := []byte(`{"name": "large", "entries": {}}`)
	padding := make([]byte, size-len(prefix))
	for i := range padding {
		padding[i] = ' '
	}
	return append(prefix, padding...)
}

func TestParseWorldBookJSON_UnsupportedAgnaiFormat(t *testing.T) {
	// Case 1: Top-level kind is "memory"
	agnaiTopJSON := `{
  "kind": "memory",
  "name": "Agnai Lorebook",
  "entries": [
    {
      "keywords": ["dragon", "fire"],
      "entry": "Ancient fire drake.",
      "kind": "memory"
    }
  ]
}`
	_, _, err := ParseWorldBookJSON([]byte(agnaiTopJSON))
	if err == nil {
		t.Fatalf("expected error for Agnai memory book with top-level kind: memory, got nil")
	}
	if !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("expected error wrapping ErrUnsupportedFormat, got: %v", err)
	}

	// Case 2: Array entries using Agnai memory structure (keywords + entry + kind: memory)
	agnaiEntriesJSON := `{
  "name": "Agnai Entries Lorebook",
  "entries": [
    {
      "keywords": ["knight"],
      "entry": "Brave knight.",
      "kind": "memory"
    }
  ]
}`
	_, _, err2 := ParseWorldBookJSON([]byte(agnaiEntriesJSON))
	if err2 == nil {
		t.Fatalf("expected error for Agnai entries array format, got nil")
	}
	if !errors.Is(err2, ErrUnsupportedFormat) {
		t.Errorf("expected error wrapping ErrUnsupportedFormat, got: %v", err2)
	}
}

func TestParseWorldBookJSON_UID_OverflowAndPlatformBounds(t *testing.T) {
	overflowJSON := `{
  "name": "Overflow UID Test",
  "entries": {
    "999999999999999999999999999999": {"comment": "Beyond Int64", "content": "text beyond int64"},
    "3000000000": {"comment": "Beyond Int32", "content": "text beyond int32"},
    "42": {"comment": "Normal UID", "content": "text normal"},
    "0": {"comment": "Zero UID", "content": "text zero"}
  }
}`

	book, warnings, err := ParseWorldBookJSON([]byte(overflowJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(book.Entries) != 4 {
		t.Fatalf("expected 4 entries, got %d", len(book.Entries))
	}

	// 1. Verify deterministic numerical sort order:
	// 0 < 42 < 3000000000 < 999999999999999999999999999999
	expectedNames := []string{
		"Zero UID",
		"Normal UID",
		"Beyond Int32",
		"Beyond Int64",
	}
	for i, exp := range expectedNames {
		if book.Entries[i].Name != exp {
			t.Errorf("entry[%d]: expected Name %q, got %q", i, exp, book.Entries[i].Name)
		}
	}

	// 2. Normal UID (0 and 42) must have valid pointers on all platforms
	if book.Entries[0].UID == nil || *book.Entries[0].UID != 0 {
		t.Errorf("entry 0 UID: expected 0, got %v", book.Entries[0].UID)
	}
	if book.Entries[1].UID == nil || *book.Entries[1].UID != 42 {
		t.Errorf("entry 1 UID: expected 42, got %v", book.Entries[1].UID)
	}

	// 3. Beyond Int64 (999999999999999999999999999999):
	// Cannot fit in int on any platform (32-bit or 64-bit).
	// UID MUST be nil (never truncated/sign-flipped), and warning must be emitted.
	if book.Entries[3].UID != nil {
		t.Errorf("entry 3 (Beyond Int64) UID must be nil, got: %v", *book.Entries[3].UID)
	}
	if !strings.Contains(string(book.Entries[3].RawEntry), "Beyond Int64") {
		t.Errorf("entry 3 RawEntry missing expected content")
	}

	// Check that uid_overflow warning is present for the beyond-int64 entry
	var foundOverflowWarn bool
	for _, w := range warnings {
		if w.Code == "uid_overflow" {
			foundOverflowWarn = true
			break
		}
	}
	if !foundOverflowWarn {
		t.Errorf("expected uid_overflow warning for 999999999999999999999999999999, but got warnings: %+v", warnings)
	}

	// 4. Test platform-specific behavior for 3000000000 (beyond 32-bit int):
	// On 64-bit platforms (where math.MaxInt == math.MaxInt64):
	// 3000000000 fits in 64-bit int, so UID should be &3000000000.
	// On 32-bit platforms (where math.MaxInt == math.MaxInt32):
	// 3000000000 overflows, so UID should be nil.
	if math.MaxInt > math.MaxInt32 {
		// 64-bit platform
		if book.Entries[2].UID == nil || int64(*book.Entries[2].UID) != int64(3000000000) {
			t.Errorf("on 64-bit platform, expected UID 3000000000, got %v", book.Entries[2].UID)
		}
	} else {
		// 32-bit platform
		if book.Entries[2].UID != nil {
			t.Errorf("on 32-bit platform, expected UID nil for 3000000000, got %v", *book.Entries[2].UID)
		}
	}

	// 5. Test bounds check helper directly against 32-bit limits to verify 32-bit behavior deterministically
	int32Val, isNum, isOverflow := parseSafeIntStringWithBounds("3000000000", math.MinInt32, math.MaxInt32)
	if !isNum || !isOverflow || int32Val != nil {
		t.Errorf("simulated 32-bit bound: expected isNum=true, isOverflow=true, int32Val=nil, got: %v, %v, %v", int32Val, isNum, isOverflow)
	}

	normalVal, isNum2, isOverflow2 := parseSafeIntStringWithBounds("42", math.MinInt32, math.MaxInt32)
	if !isNum2 || isOverflow2 || normalVal == nil || *normalVal != 42 {
		t.Errorf("simulated 32-bit bound for 42: expected &42, true, false, got: %v, %v, %v", normalVal, isNum2, isOverflow2)
	}
}
