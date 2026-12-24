package sillytavern

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseCharacterCard_EmbeddedWorldBook_JSON(t *testing.T) {
	cardJSON := `{
  "spec": "chara_card_v2",
  "spec_version": "2.0",
  "data": {
    "name": "Eldoria Explorer",
    "character_book": {
      "name": "Chronicles of Eldoria",
      "description": "Lorebook for the kingdom",
      "scan_depth": 3,
      "entries": [
        {
          "comment": "Eldoria Capital",
          "content": "The golden city atop the mountain.",
          "keys": ["eldoria", "capital"],
          "secondary_keys": ["golden city"],
          "enabled": true
        }
      ]
    }
  }
}`

	result, err := ParseCharacterCard("card.json", []byte(cardJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.WorldBook == nil {
		t.Fatalf("expected WorldBook, got nil")
	}

	wb := result.WorldBook
	if wb.Name != "Chronicles of Eldoria" {
		t.Errorf("expected book Name %q, got %q", "Chronicles of Eldoria", wb.Name)
	}
	if len(wb.Entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(wb.Entries))
	}

	entry := wb.Entries[0]
	if entry.Name != "Eldoria Capital" {
		t.Errorf("expected entry Name %q, got %q", "Eldoria Capital", entry.Name)
	}
	if entry.Content != "The golden city atop the mountain." {
		t.Errorf("expected entry Content %q, got %q", "The golden city atop the mountain.", entry.Content)
	}
	if !reflect.DeepEqual(entry.Keys, []string{"eldoria", "capital"}) {
		t.Errorf("expected Keys [eldoria, capital], got %+v", entry.Keys)
	}
	if !reflect.DeepEqual(entry.SecondaryKeys, []string{"golden city"}) {
		t.Errorf("expected SecondaryKeys [golden city], got %+v", entry.SecondaryKeys)
	}
	if entry.Enabled == nil || *entry.Enabled != true {
		t.Errorf("expected Enabled to be &true, got %v", entry.Enabled)
	}
	if len(entry.RawEntry) == 0 {
		t.Errorf("expected RawEntry to be non-empty")
	}
	if len(wb.RawBook) == 0 {
		t.Errorf("expected RawBook to be non-empty")
	}
	if len(result.Warnings) != 0 {
		t.Errorf("expected 0 warnings, got %d: %+v", len(result.Warnings), result.Warnings)
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_PNG(t *testing.T) {
	cardJSON := `{
  "spec": "chara_card_v3",
  "spec_version": "3.0",
  "data": {
    "name": "Starlight Seer",
    "character_book": {
      "name": "Celestial Grimoire",
      "entries": [
        {
          "comment": "Orion Nebula",
          "content": "A stellar nursery deep in the void.",
          "keys": ["nebula", "orion"],
          "enabled": true
        }
      ]
    }
  }
}`

	// Test 1: Via chara chunk in PNG
	b64Chara := base64.StdEncoding.EncodeToString([]byte(cardJSON))
	pngChara := encodePNG(
		buildIHDRChunk(1, 1),
		build1x1IDATChunk(),
		buildTextChunk("chara", b64Chara),
		buildIENDChunk(),
	)

	resChara, err := ParseCharacterCard("seer.png", pngChara)
	if err != nil {
		t.Fatalf("unexpected error parsing PNG with chara: %v", err)
	}
	if resChara.SourceFormat != "png" {
		t.Errorf("expected source format png, got %s", resChara.SourceFormat)
	}
	if resChara.WorldBook == nil {
		t.Fatalf("expected WorldBook in chara PNG, got nil")
	}
	if resChara.WorldBook.Name != "Celestial Grimoire" {
		t.Errorf("expected book name %q, got %q", "Celestial Grimoire", resChara.WorldBook.Name)
	}
	if len(resChara.WorldBook.Entries) != 1 || resChara.WorldBook.Entries[0].Name != "Orion Nebula" {
		t.Errorf("unexpected entry in chara PNG: %+v", resChara.WorldBook.Entries)
	}

	// Test 2: Via ccv3 chunk in PNG
	b64CCV3 := base64.StdEncoding.EncodeToString([]byte(cardJSON))
	pngCCV3 := encodePNG(
		buildIHDRChunk(1, 1),
		build1x1IDATChunk(),
		buildTextChunk("ccv3", b64CCV3),
		buildIENDChunk(),
	)

	resCCV3, err := ParseCharacterCard("seer_v3.png", pngCCV3)
	if err != nil {
		t.Fatalf("unexpected error parsing PNG with ccv3: %v", err)
	}
	if resCCV3.WorldBook == nil {
		t.Fatalf("expected WorldBook in ccv3 PNG, got nil")
	}
	if resCCV3.WorldBook.Name != "Celestial Grimoire" {
		t.Errorf("expected book name %q, got %q", "Celestial Grimoire", resCCV3.WorldBook.Name)
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_PreservesEntryOrder(t *testing.T) {
	cardJSON := `{
  "name": "Order Test",
  "data": {
    "name": "Order Test",
    "character_book": {
      "name": "Chronology",
      "entries": [
        {"comment": "Chapter 1", "content": "Beginning"},
        {"comment": "Chapter 2", "content": "Middle"},
        {"comment": "Chapter 3", "content": "Climax"},
        {"comment": "Chapter 4", "content": "Resolution"},
        {"comment": "Chapter 5", "content": "Epilogue"}
      ]
    }
  }
}`

	res, err := ParseCharacterCard("order.json", []byte(cardJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.WorldBook == nil {
		t.Fatalf("expected WorldBook, got nil")
	}
	if len(res.WorldBook.Entries) != 5 {
		t.Fatalf("expected 5 entries, got %d", len(res.WorldBook.Entries))
	}

	expectedOrder := []string{"Chapter 1", "Chapter 2", "Chapter 3", "Chapter 4", "Chapter 5"}
	for i, exp := range expectedOrder {
		if res.WorldBook.Entries[i].Name != exp {
			t.Errorf("entry[%d]: expected Name %q, got %q", i, exp, res.WorldBook.Entries[i].Name)
		}
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_EnabledVariations(t *testing.T) {
	cardJSON := `{
  "name": "Enabled Test",
  "data": {
    "name": "Enabled Test",
    "character_book": {
      "entries": [
        {"comment": "e_true", "enabled": true},
        {"comment": "e_false", "enabled": false},
        {"comment": "e_missing"},
        {"comment": "e_null", "enabled": null},
        {"comment": "e_num1", "enabled": 1},
        {"comment": "e_num0", "enabled": 0},
        {"comment": "e_str_true", "enabled": "true"},
        {"comment": "e_str_false", "enabled": "false"}
      ]
    }
  }
}`

	res, err := ParseCharacterCard("enabled.json", []byte(cardJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.WorldBook == nil {
		t.Fatalf("expected WorldBook, got nil")
	}

	// None of the 8 entries should be filtered out!
	if len(res.WorldBook.Entries) != 8 {
		t.Fatalf("expected 8 entries, got %d", len(res.WorldBook.Entries))
	}

	entries := res.WorldBook.Entries

	// 0: enabled = true
	if entries[0].Enabled == nil || *entries[0].Enabled != true {
		t.Errorf("e_true: expected &true, got %v", entries[0].Enabled)
	}

	// 1: enabled = false (explicit false MUST be distinguishable from nil)
	if entries[1].Enabled == nil {
		t.Fatalf("e_false: expected non-nil pointer, got nil")
	}
	if *entries[1].Enabled != false {
		t.Errorf("e_false: expected &false, got %v", *entries[1].Enabled)
	}

	// 2: enabled missing -> nil
	if entries[2].Enabled != nil {
		t.Errorf("e_missing: expected nil, got %v", *entries[2].Enabled)
	}

	// 3: enabled null -> nil
	if entries[3].Enabled != nil {
		t.Errorf("e_null: expected nil, got %v", *entries[3].Enabled)
	}

	// 4: enabled = 1 -> true
	if entries[4].Enabled == nil || *entries[4].Enabled != true {
		t.Errorf("e_num1: expected &true, got %v", entries[4].Enabled)
	}

	// 5: enabled = 0 -> false
	if entries[5].Enabled == nil || *entries[5].Enabled != false {
		t.Errorf("e_num0: expected &false, got %v", entries[5].Enabled)
	}

	// 6: enabled = "true" -> true
	if entries[6].Enabled == nil || *entries[6].Enabled != true {
		t.Errorf("e_str_true: expected &true, got %v", entries[6].Enabled)
	}

	// 7: enabled = "false" -> false
	if entries[7].Enabled == nil || *entries[7].Enabled != false {
		t.Errorf("e_str_false: expected &false, got %v", entries[7].Enabled)
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_KeyAliases(t *testing.T) {
	cardJSON := `{
  "name": "Aliases Test",
  "data": {
    "name": "Aliases Test",
    "character_book": {
      "entries": [
        {"comment": "e1", "keys": ["dragon", "fire"], "secondary_keys": ["scale", "wing"]},
        {"comment": "e2", "key": ["knight", "sword"], "keysecondary": ["shield", "armor"]},
        {"comment": "e3", "keys": "forest, tree, elf", "secondary_keys": "bow, arrow"},
        {"comment": "e4", "key": "ocean, wave", "keysecondary": "ship, sail"},
        {"comment": "e5", "keys": [], "secondary_keys": []},
        {"comment": "e6"}
      ]
    }
  }
}`

	res, err := ParseCharacterCard("aliases.json", []byte(cardJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.WorldBook == nil {
		t.Fatalf("expected WorldBook, got nil")
	}

	entries := res.WorldBook.Entries
	if len(entries) != 6 {
		t.Fatalf("expected 6 entries, got %d", len(entries))
	}

	// e1: keys array + secondary_keys array
	if !reflect.DeepEqual(entries[0].Keys, []string{"dragon", "fire"}) {
		t.Errorf("e1 Keys: got %+v", entries[0].Keys)
	}
	if !reflect.DeepEqual(entries[0].SecondaryKeys, []string{"scale", "wing"}) {
		t.Errorf("e1 SecondaryKeys: got %+v", entries[0].SecondaryKeys)
	}

	// e2: key array + keysecondary array
	if !reflect.DeepEqual(entries[1].Keys, []string{"knight", "sword"}) {
		t.Errorf("e2 Keys: got %+v", entries[1].Keys)
	}
	if !reflect.DeepEqual(entries[1].SecondaryKeys, []string{"shield", "armor"}) {
		t.Errorf("e2 SecondaryKeys: got %+v", entries[1].SecondaryKeys)
	}

	// e3: keys comma-separated + secondary_keys comma-separated
	if !reflect.DeepEqual(entries[2].Keys, []string{"forest", "tree", "elf"}) {
		t.Errorf("e3 Keys: got %+v", entries[2].Keys)
	}
	if !reflect.DeepEqual(entries[2].SecondaryKeys, []string{"bow", "arrow"}) {
		t.Errorf("e3 SecondaryKeys: got %+v", entries[2].SecondaryKeys)
	}

	// e4: key comma-separated + keysecondary comma-separated
	if !reflect.DeepEqual(entries[3].Keys, []string{"ocean", "wave"}) {
		t.Errorf("e4 Keys: got %+v", entries[3].Keys)
	}
	if !reflect.DeepEqual(entries[3].SecondaryKeys, []string{"ship", "sail"}) {
		t.Errorf("e4 SecondaryKeys: got %+v", entries[3].SecondaryKeys)
	}

	// e5: empty arrays
	if entries[4].Keys == nil || len(entries[4].Keys) != 0 {
		t.Errorf("e5 Keys: expected empty slice, got %+v", entries[4].Keys)
	}
	if entries[4].SecondaryKeys == nil || len(entries[4].SecondaryKeys) != 0 {
		t.Errorf("e5 SecondaryKeys: expected empty slice, got %+v", entries[4].SecondaryKeys)
	}

	// e6: missing keys
	if entries[5].Keys != nil {
		t.Errorf("e6 Keys: expected nil, got %+v", entries[5].Keys)
	}
	if entries[5].SecondaryKeys != nil {
		t.Errorf("e6 SecondaryKeys: expected nil, got %+v", entries[5].SecondaryKeys)
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_NameAndContentAliases(t *testing.T) {
	cardJSON := `{
  "name": "Aliases Test",
  "data": {
    "name": "Aliases Test",
    "character_book": {
      "title": "Book Title By Alias",
      "entries": [
        {"comment": "By Comment", "name": "ByName", "title": "ByTitle", "content": "ContentMain", "text": "ContentText"},
        {"name": "ByNameOnly", "title": "ByTitle2", "text": "TextOnly"},
        {"title": "ByTitleOnly", "content": ""},
        {"content": "No Name Entry"},
        {"comment": "   ", "name": "FallbackFromName", "title": "IgnoredTitle"},
        {"comment": "\t  \n ", "name": "   ", "title": "FallbackFromTitle"},
        {"comment": "   ", "name": "\t \n"}
      ]
    }
  }
}`

	res, err := ParseCharacterCard("names.json", []byte(cardJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.WorldBook == nil {
		t.Fatalf("expected WorldBook, got nil")
	}

	if res.WorldBook.Name != "Book Title By Alias" {
		t.Errorf("expected book Name %q, got %q", "Book Title By Alias", res.WorldBook.Name)
	}

	entries := res.WorldBook.Entries
	if len(entries) != 7 {
		t.Fatalf("expected 7 entries, got %d", len(entries))
	}

	// 0: comment takes precedence over name and title; content takes precedence over text
	if entries[0].Name != "By Comment" {
		t.Errorf("entry 0 Name: expected %q, got %q", "By Comment", entries[0].Name)
	}
	if entries[0].Content != "ContentMain" {
		t.Errorf("entry 0 Content: expected %q, got %q", "ContentMain", entries[0].Content)
	}

	// 1: name takes precedence over title; text used when content absent
	if entries[1].Name != "ByNameOnly" {
		t.Errorf("entry 1 Name: expected %q, got %q", "ByNameOnly", entries[1].Name)
	}
	if entries[1].Content != "TextOnly" {
		t.Errorf("entry 1 Content: expected %q, got %q", "TextOnly", entries[1].Content)
	}

	// 2: title used when comment/name absent; content is explicitly empty ""
	if entries[2].Name != "ByTitleOnly" {
		t.Errorf("entry 2 Name: expected %q, got %q", "ByTitleOnly", entries[2].Name)
	}
	if entries[2].Content != "" {
		t.Errorf("entry 2 Content: expected %q, got %q", "", entries[2].Content)
	}

	// 3: no name fields -> empty string
	if entries[3].Name != "" {
		t.Errorf("entry 3 Name: expected %q, got %q", "", entries[3].Name)
	}

	// 4: comment is whitespace only -> fallback to name
	if entries[4].Name != "FallbackFromName" {
		t.Errorf("entry 4 Name: expected %q, got %q", "FallbackFromName", entries[4].Name)
	}

	// 5: comment and name are whitespace only -> fallback to title
	if entries[5].Name != "FallbackFromTitle" {
		t.Errorf("entry 5 Name: expected %q, got %q", "FallbackFromTitle", entries[5].Name)
	}

	// 6: comment and name are whitespace only and no title -> empty string ""
	if entries[6].Name != "" {
		t.Errorf("entry 6 Name: expected empty string, got %q", entries[6].Name)
	}

	// Test book title fallback when book name is whitespace only
	bookWhitespaceJSON := `{
  "name": "Whitespace Book Test",
  "data": {
    "name": "Whitespace Book Test",
    "character_book": {
      "name": "   ",
      "title": "Fallback Book Title",
      "entries": []
    }
  }
}`
	resBookWS, err := ParseCharacterCard("ws_book.json", []byte(bookWhitespaceJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resBookWS.WorldBook == nil {
		t.Fatalf("expected WorldBook, got nil")
	}
	if resBookWS.WorldBook.Name != "Fallback Book Title" {
		t.Errorf("expected book Name %q, got %q", "Fallback Book Title", resBookWS.WorldBook.Name)
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_SentinelsAndScriptsNeverExecuted(t *testing.T) {
	// Sentinels contain dangerous commands, template interpolations, and script code
	// that would trigger panic, execution, or file/network access if executed.
	dangerText := "Welcome {{user}}, <script>alert('xss')</script>; rm -rf /; $(calc.exe); import os; os.system('format c:')"

	cardJSON := `{
  "name": "Sentinel Test",
  "data": {
    "name": "Sentinel Test",
    "character_book": {
      "name": "Sentinels Lore",
      "scan_depth": 5,
      "token_budget": 1024,
      "recursive_scanning": true,
      "extensions": {
        "complex_plugin": {
          "script": "function run() { eval('danger'); return true; }"
        }
      },
      "entries": [
        {
          "comment": "Rule Sentinel",
          "content": "` + dangerText + `",
          "keys": ["trigger", "sentinel"],
          "constant": true,
          "selective": true,
          "selectiveLogic": 1,
          "position": "before_char",
          "order": 999,
          "probability": 75,
          "depth": 4,
          "preventRecursion": true,
          "cooldown": 3,
          "delay": 2,
          "extensions": {
            "stscript": "/run dangerous_macro",
            "regex_filter": "/bad/i"
          }
        }
      ]
    }
  }
}`

	res, err := ParseCharacterCard("sentinel.json", []byte(cardJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.WorldBook == nil {
		t.Fatalf("expected WorldBook, got nil")
	}

	entry := res.WorldBook.Entries[0]

	// 1. Content is preserved verbatim without templating or sanitization
	if entry.Content != dangerText {
		t.Errorf("Content mutated! Expected:\n%s\nGot:\n%s", dangerText, entry.Content)
	}

	// 2. RawEntry preserves all advanced rule fields and scripts untouched
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(entry.RawEntry, &rawMap); err != nil {
		t.Fatalf("unmarshal RawEntry: %v", err)
	}

	expectedKeys := []string{
		"constant", "selective", "selectiveLogic", "position", "order",
		"probability", "depth", "preventRecursion", "cooldown", "delay", "extensions",
	}
	for _, key := range expectedKeys {
		if _, ok := rawMap[key]; !ok {
			t.Errorf("expected RawEntry to contain field %q, but it was missing", key)
		}
	}

	// 3. RawBook preserves book-level extensions and scan parameters
	var rawBookMap map[string]json.RawMessage
	if err := json.Unmarshal(res.WorldBook.RawBook, &rawBookMap); err != nil {
		t.Fatalf("unmarshal RawBook: %v", err)
	}
	if _, ok := rawBookMap["extensions"]; !ok {
		t.Errorf("expected RawBook to preserve extensions")
	}
	if _, ok := rawBookMap["scan_depth"]; !ok {
		t.Errorf("expected RawBook to preserve scan_depth")
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_RootDataPriorityAndConflict(t *testing.T) {
	// Scenario 1: Both data and root have character_book, conflicting content
	conflictJSON := `{
  "name": "Conflict Hero",
  "data": {
    "name": "Conflict Hero",
    "character_book": {
      "name": "Data Book",
      "entries": [{"comment": "From Data", "content": "Data content"}]
    }
  },
  "character_book": {
    "name": "Root Book",
    "entries": [{"comment": "From Root", "content": "Root content"}]
  }
}`

	res, err := ParseCharacterCard("conflict.json", []byte(conflictJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.WorldBook == nil {
		t.Fatalf("expected WorldBook, got nil")
	}
	// Data value MUST be selected
	if res.WorldBook.Name != "Data Book" {
		t.Errorf("expected WorldBook Name %q from data, got %q", "Data Book", res.WorldBook.Name)
	}
	if len(res.WorldBook.Entries) != 1 || res.WorldBook.Entries[0].Name != "From Data" {
		t.Errorf("expected entry from data book, got %+v", res.WorldBook.Entries)
	}

	// MUST emit root_data_conflict warning with Path "character_book"
	var foundConflict bool
	for _, w := range res.Warnings {
		if w.Code == "root_data_conflict" && w.Path == "character_book" {
			foundConflict = true
			break
		}
	}
	if !foundConflict {
		t.Errorf("expected root_data_conflict warning for character_book, got: %+v", res.Warnings)
	}

	// Scenario 2: Both data and root have identical character_book -> no conflict warning
	identicalJSON := `{
  "name": "Identical Hero",
  "data": {
    "name": "Identical Hero",
    "character_book": {
      "name": "Identical Book",
      "entries": [{"comment": "Entry", "content": "Content"}]
    }
  },
  "character_book": {
    "name": "Identical Book",
    "entries": [{"comment": "Entry", "content": "Content"}]
  }
}`
	resIdentical, err := ParseCharacterCard("identical.json", []byte(identicalJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resIdentical.WorldBook == nil || resIdentical.WorldBook.Name != "Identical Book" {
		t.Errorf("unexpected WorldBook in identical test: %+v", resIdentical.WorldBook)
	}
	for _, w := range resIdentical.Warnings {
		if w.Code == "root_data_conflict" && w.Path == "character_book" {
			t.Errorf("unexpected root_data_conflict warning when books are identical: %+v", w)
		}
	}

	// Scenario 3: Only root has character_book -> fallback to root
	rootOnlyJSON := `{
  "name": "Root Only Hero",
  "data": {
    "name": "Root Only Hero"
  },
  "character_book": {
    "name": "Root Only Book",
    "entries": [{"comment": "Root Entry", "content": "Root Lore"}]
  }
}`
	resRootOnly, err := ParseCharacterCard("root_only.json", []byte(rootOnlyJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resRootOnly.WorldBook == nil {
		t.Fatalf("expected WorldBook from root, got nil")
	}
	if resRootOnly.WorldBook.Name != "Root Only Book" {
		t.Errorf("expected %q, got %q", "Root Only Book", resRootOnly.WorldBook.Name)
	}

	// Scenario 4: data.character_book is explicit null -> fallback to root
	dataNullJSON := `{
  "name": "Null Hero",
  "data": {
    "name": "Null Hero",
    "character_book": null
  },
  "character_book": {
    "name": "Root Fallback Book",
    "entries": [{"comment": "Fallback"}]
  }
}`
	resDataNull, err := ParseCharacterCard("null_fallback.json", []byte(dataNullJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resDataNull.WorldBook == nil || resDataNull.WorldBook.Name != "Root Fallback Book" {
		t.Errorf("expected fallback to root book when data.character_book is null: %+v", resDataNull.WorldBook)
	}

	// Scenario 5: data.character_book exists but is invalid type (string/number/array) and root has valid book
	// Must NOT fallback to root; must emit invalid_field_type at data.character_book and return WorldBook == nil.
	dataInvalidTypeJSON := `{
  "name": "Invalid Data Book Hero",
  "data": {
    "name": "Invalid Data Book Hero",
    "character_book": "this_is_an_invalid_string_book"
  },
  "character_book": {
    "name": "Root Book That Must Not Be Selected",
    "entries": [{"comment": "Root Lore", "content": "Should not appear"}]
  }
}`
	resDataInvalid, err := ParseCharacterCard("invalid_data_book.json", []byte(dataInvalidTypeJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resDataInvalid.WorldBook != nil {
		t.Errorf("expected WorldBook to be nil when data.character_book is invalid type, but got: %+v", resDataInvalid.WorldBook)
	}
	var foundInvalidType bool
	for _, w := range resDataInvalid.Warnings {
		if w.Code == "invalid_field_type" && w.Path == "data.character_book" {
			foundInvalidType = true
			break
		}
	}
	if !foundInvalidType {
		t.Errorf("expected invalid_field_type warning at data.character_book, got: %+v", resDataInvalid.Warnings)
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_Absent(t *testing.T) {
	// Neither data nor root has character_book
	noBookJSON := `{
  "name": "No Book Hero",
  "data": {
    "name": "No Book Hero",
    "description": "Just a hero without a book"
  }
}`
	res, err := ParseCharacterCard("nobook.json", []byte(noBookJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.WorldBook != nil {
		t.Errorf("expected WorldBook to be nil, got: %+v", res.WorldBook)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("expected 0 warnings, got: %+v", res.Warnings)
	}

	// Both have null character_book
	bothNullJSON := `{
  "name": "Null Book Hero",
  "data": {
    "name": "Null Book Hero",
    "character_book": null
  },
  "character_book": null
}`
	resNull, err := ParseCharacterCard("bothnull.json", []byte(bothNullJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resNull.WorldBook != nil {
		t.Errorf("expected WorldBook to be nil, got: %+v", resNull.WorldBook)
	}
	if len(resNull.Warnings) != 0 {
		t.Errorf("expected 0 warnings, got: %+v", resNull.Warnings)
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_CorruptEntriesAndLocatability(t *testing.T) {
	cardJSON := `{
  "name": "Corrupt Entries Hero",
  "data": {
    "name": "Corrupt Entries Hero",
    "character_book": {
      "name": "Mishap Book",
      "entries": [
        {"comment": "Valid Entry 0", "content": "Valid content 0"},
        "invalid_primitive_entry_string",
        42,
        {"comment": "Entry with bad types", "content": [1, 2, 3], "enabled": "not_a_bool"},
        {"comment": "Valid Entry 4", "content": "Valid content 4"}
      ]
    }
  }
}`

	res, err := ParseCharacterCard("corrupt_entries.json", []byte(cardJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.WorldBook == nil {
		t.Fatalf("expected WorldBook, got nil")
	}

	// All 5 entries MUST be retained! None should be silently dropped.
	if len(res.WorldBook.Entries) != 5 {
		t.Fatalf("expected 5 entries (none dropped), got %d", len(res.WorldBook.Entries))
	}

	entries := res.WorldBook.Entries
	if entries[0].Name != "Valid Entry 0" {
		t.Errorf("entry 0: expected 'Valid Entry 0', got %q", entries[0].Name)
	}
	if string(entries[1].RawEntry) != `"invalid_primitive_entry_string"` {
		t.Errorf("entry 1 RawEntry: got %s", string(entries[1].RawEntry))
	}
	if string(entries[2].RawEntry) != "42" {
		t.Errorf("entry 2 RawEntry: got %s", string(entries[2].RawEntry))
	}
	if entries[3].Name != "Entry with bad types" {
		t.Errorf("entry 3 Name: got %q", entries[3].Name)
	}
	if entries[4].Name != "Valid Entry 4" {
		t.Errorf("entry 4 Name: got %q", entries[4].Name)
	}

	// Check warnings for corrupt entries with paths
	expectedWarnings := map[string]string{
		"data.character_book.entries[1]":         "invalid_entry_format",
		"data.character_book.entries[2]":         "invalid_entry_format",
		"data.character_book.entries[3].content": "invalid_field_type",
		"data.character_book.entries[3].enabled": "invalid_field_type",
	}

	for path, code := range expectedWarnings {
		var found bool
		for _, w := range res.Warnings {
			if w.Path == path && w.Code == code {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected warning Code %q at Path %q, but was not found in warnings: %+v", code, path, res.Warnings)
		}
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_InvalidBookType(t *testing.T) {
	// character_book is a string instead of an object
	badBookJSON := `{
  "name": "Bad Book Hero",
  "data": {
    "name": "Bad Book Hero",
    "character_book": "this_is_not_an_object"
  }
}`
	res, err := ParseCharacterCard("badbook.json", []byte(badBookJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.WorldBook != nil {
		t.Errorf("expected WorldBook to be nil for invalid book type, got %+v", res.WorldBook)
	}

	var found bool
	for _, w := range res.Warnings {
		if w.Code == "invalid_field_type" && w.Path == "data.character_book" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected invalid_field_type warning at data.character_book, got %+v", res.Warnings)
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_InvalidEntriesType(t *testing.T) {
	// entries is a string instead of an array
	badEntriesJSON := `{
  "name": "Bad Entries Hero",
  "data": {
    "name": "Bad Entries Hero",
    "character_book": {
      "name": "Bad Entries Book",
      "entries": "not_an_array"
    }
  }
}`
	res, err := ParseCharacterCard("badentries.json", []byte(badEntriesJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.WorldBook == nil {
		t.Fatalf("expected WorldBook to exist even if entries is invalid, got nil")
	}
	if len(res.WorldBook.Entries) != 0 {
		t.Errorf("expected 0 entries, got %d", len(res.WorldBook.Entries))
	}

	var found bool
	for _, w := range res.Warnings {
		if w.Code == "invalid_field_type" && w.Path == "data.character_book.entries" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected invalid_field_type warning at data.character_book.entries, got %+v", res.Warnings)
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_CloningIntegrity(t *testing.T) {
	rawInput := []byte(`{
  "name": "Clone Hero",
  "data": {
    "name": "Clone Hero",
    "character_book": {
      "name": "Original Book",
      "entries": [
        {"comment": "Original Entry", "content": "Original text"}
      ]
    }
  }
}`)

	res, err := ParseCharacterCard("clone.json", rawInput)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.WorldBook == nil {
		t.Fatalf("expected WorldBook, got nil")
	}

	origRawBook := string(res.WorldBook.RawBook)
	origRawEntry := string(res.WorldBook.Entries[0].RawEntry)

	// Mutate input byte slice in-place
	for i := range rawInput {
		rawInput[i] = 'X'
	}

	// Verify RawBook and RawEntry did not change!
	if string(res.WorldBook.RawBook) != origRawBook {
		t.Errorf("RawBook mutated when input slice was modified!")
	}
	if string(res.WorldBook.Entries[0].RawEntry) != origRawEntry {
		t.Errorf("RawEntry mutated when input slice was modified!")
	}
}

func TestParseCharacterCard_EmbeddedWorldBook_RootDataConflict_LargeIntegers(t *testing.T) {
	cardJSON := `{
		"spec": "chara_card_v2",
		"spec_version": "2.0",
		"name": "Alice",
		"character_book": {
			"name": "Lore",
			"entries": [{"comment": "E1", "keys": ["k1"], "content": "c1", "order": 9007199254740992}]
		},
		"data": {
			"name": "Alice",
			"character_book": {
				"name": "Lore",
				"entries": [{"comment": "E1", "keys": ["k1"], "content": "c1", "order": 9007199254740993}]
			}
		}
	}`

	result, err := ParseCharacterCard("card.json", []byte(cardJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	hasConflict := false
	for _, w := range result.Warnings {
		if w.Code == "root_data_conflict" && w.Path == "character_book" {
			hasConflict = true
			break
		}
	}
	if !hasConflict {
		t.Errorf("expected root_data_conflict warning for character_book differing by large integer")
	}
}
