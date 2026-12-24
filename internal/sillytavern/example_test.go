package sillytavern

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// ExampleParseCharacterCard demonstrates parsing a character card from raw bytes
// and extracting a concise, previewable summary using only the public API.
func ExampleParseCharacterCard() {
	sampleJSON := []byte(`{
		"spec": "chara_card_v2",
		"spec_version": "2.0",
		"data": {
			"name": "Astrid",
			"creator": "Archivist",
			"character_version": "1.0",
			"tags": ["scholar", "astronomy"],
			"description": "A researcher studying stellar cartography in the high tower.",
			"first_mes": "The celestial alignment is approaching. Welcome to the observatory."
		}
	}`)

	result, err := ParseCharacterCard("astrid.json", sampleJSON)
	if err != nil {
		fmt.Printf("parse error: %v\n", err)
		return
	}

	// Produce a safe, previewable character summary without dumping full raw text.
	fmt.Printf("Card: %s (Spec: %s %s, Creator: %s, Tags: %v)\n",
		result.Character.Name,
		result.Character.Spec,
		result.Character.SpecVersion,
		result.Character.Creator,
		result.Character.Tags,
	)
	fmt.Printf("Format: %s, Warnings: %d\n", result.SourceFormat, len(result.Warnings))

	// Output:
	// Card: Astrid (Spec: chara_card_v2 2.0, Creator: Archivist, Tags: [scholar astronomy])
	// Format: json, Warnings: 0
}

// ExampleParseWorldBookJSON demonstrates parsing a standalone world book export
// and extracting an entry summary using only the public API.
func ExampleParseWorldBookJSON() {
	sampleWorldBook := []byte(`{
		"name": "Aethelgard Lore",
		"entries": {
			"0": {
				"uid": 0,
				"comment": "Ancient Spire",
				"key": ["spire", "landmark"],
				"content": "A crystalline spire visible across the northern valleys.",
				"disable": false
			},
			"1": {
				"uid": 1,
				"comment": "Forbidden Archive",
				"key": ["archive", "restricted"],
				"content": "Deep subterranean vaults sealed by elder decree.",
				"disable": true
			}
		}
	}`)

	wb, warnings, err := ParseWorldBookJSON(sampleWorldBook)
	if err != nil {
		fmt.Printf("parse error: %v\n", err)
		return
	}

	enabledCount := 0
	disabledCount := 0
	for _, entry := range wb.Entries {
		if entry.Enabled != nil && *entry.Enabled {
			enabledCount++
		} else if entry.Enabled != nil && !*entry.Enabled {
			disabledCount++
		}
	}

	// Produce a safe, previewable world book summary without dumping full entry contents.
	fmt.Printf("WorldBook: %s (Total Entries: %d, Enabled: %d, Disabled: %d, Warnings: %d)\n",
		wb.Name, len(wb.Entries), enabledCount, disabledCount, len(warnings))

	// Output:
	// WorldBook: Aethelgard Lore (Total Entries: 2, Enabled: 1, Disabled: 1, Warnings: 0)
}

// CharacterCardPreviewSummary represents a consumer preview view model.
// Future application services can construct this from ParseResult to show
// high-level metadata without leaking or dumping extensive lore/script text.
type CharacterCardPreviewSummary struct {
	SourceFormat       string
	Name               string
	Spec               string
	SpecVersion        string
	Creator            string
	CharacterVersion   string
	Tags               []string
	AlternateGreetings []string
	DescriptionHead    string
	HasExtensions      bool
	WorldBookName      string
	WorldBookEntries   int
	WorldBookEnabled   int
	WorldBookDisabled  int
	WarningCount       int
}

// WorldBookPreviewSummary represents a consumer world book preview model.
type WorldBookPreviewSummary struct {
	Name           string
	TotalEntries   int
	EnabledCount   int
	DisabledCount  int
	EntrySummaries []BookEntryPreviewSummary
	WarningCount   int
}

// BookEntryPreviewSummary summarizes a single entry without full content.
type BookEntryPreviewSummary struct {
	Name    string
	UID     *int
	Keys    []string
	Enabled *bool
}

// summarizeCharacterCard builds a safe preview from ParseResult using only public fields.
func summarizeCharacterCard(res ParseResult) CharacterCardPreviewSummary {
	descRunes := []rune(res.Character.Description)
	descHead := res.Character.Description
	if len(descRunes) > 30 {
		descHead = string(descRunes[:30]) + "..."
	}

	summary := CharacterCardPreviewSummary{
		SourceFormat:       res.SourceFormat,
		Name:               res.Character.Name,
		Spec:               res.Character.Spec,
		SpecVersion:        res.Character.SpecVersion,
		Creator:            res.Character.Creator,
		CharacterVersion:   res.Character.CharacterVersion,
		Tags:               res.Character.Tags,
		AlternateGreetings: res.Character.AlternateGreetings,
		DescriptionHead:    descHead,
		HasExtensions:      len(res.Character.Extensions) > 0,
		WarningCount:       len(res.Warnings),
	}

	if res.WorldBook != nil {
		summary.WorldBookName = res.WorldBook.Name
		summary.WorldBookEntries = len(res.WorldBook.Entries)
		for _, e := range res.WorldBook.Entries {
			if e.Enabled != nil && *e.Enabled {
				summary.WorldBookEnabled++
			} else if e.Enabled != nil && !*e.Enabled {
				summary.WorldBookDisabled++
			}
		}
	}

	return summary
}

// summarizeWorldBook builds a safe preview from WorldBook using only public fields.
func summarizeWorldBook(wb WorldBook, warnings []Warning) WorldBookPreviewSummary {
	summary := WorldBookPreviewSummary{
		Name:         wb.Name,
		TotalEntries: len(wb.Entries),
		WarningCount: len(warnings),
	}

	for _, e := range wb.Entries {
		if e.Enabled != nil && *e.Enabled {
			summary.EnabledCount++
		} else if e.Enabled != nil && !*e.Enabled {
			summary.DisabledCount++
		}
		summary.EntrySummaries = append(summary.EntrySummaries, BookEntryPreviewSummary{
			Name:    e.Name,
			UID:     e.UID,
			Keys:    e.Keys,
			Enabled: e.Enabled,
		})
	}

	return summary
}

func assertCharactersEquivalent(t *testing.T, orig, rest Character) {
	t.Helper()
	if orig.Spec != rest.Spec || orig.SpecVersion != rest.SpecVersion {
		t.Errorf("spec mismatch: %s %s vs %s %s", orig.Spec, orig.SpecVersion, rest.Spec, rest.SpecVersion)
	}
	if orig.Name != rest.Name || orig.Description != rest.Description || orig.Personality != rest.Personality {
		t.Errorf("identity fields mismatch: name=%q vs %q", orig.Name, rest.Name)
	}
	if orig.Scenario != rest.Scenario || orig.FirstMessage != rest.FirstMessage || orig.ExampleDialogue != rest.ExampleDialogue {
		t.Errorf("dialogue fields mismatch")
	}
	if orig.CreatorNotes != rest.CreatorNotes || orig.SystemPrompt != rest.SystemPrompt || orig.PostHistoryInstructions != rest.PostHistoryInstructions {
		t.Errorf("instruction fields mismatch")
	}
	if orig.Creator != rest.Creator || orig.CharacterVersion != rest.CharacterVersion {
		t.Errorf("creator/version mismatch")
	}
	if !reflect.DeepEqual(orig.Tags, rest.Tags) {
		t.Errorf("tags mismatch: %v vs %v", orig.Tags, rest.Tags)
	}
	if !reflect.DeepEqual(orig.AlternateGreetings, rest.AlternateGreetings) {
		t.Errorf("alternate greetings mismatch: %v vs %v", orig.AlternateGreetings, rest.AlternateGreetings)
	}
	if !jsonEqual(orig.Extensions, rest.Extensions) {
		t.Errorf("extensions mismatch: %s vs %s", orig.Extensions, rest.Extensions)
	}
}

func TestMinimalPreview(t *testing.T) {
	t.Run("JSON Card with metadata and fixture", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("testdata", "v2_sample.json"))
		if err != nil {
			t.Fatalf("read v2_sample.json: %v", err)
		}

		result, err := ParseCharacterCard("v2_sample.json", data)
		if err != nil {
			t.Fatalf("ParseCharacterCard failed: %v", err)
		}

		summary := summarizeCharacterCard(result)
		if summary.Name != "Seraphina" {
			t.Errorf("expected Name %q, got %q", "Seraphina", summary.Name)
		}
		if summary.SourceFormat != "json" {
			t.Errorf("expected SourceFormat %q, got %q", "json", summary.SourceFormat)
		}
		if summary.Creator != "TestAuthor" {
			t.Errorf("expected Creator %q, got %q", "TestAuthor", summary.Creator)
		}
		if len(summary.Tags) != 3 {
			t.Errorf("expected 3 tags, got %d", len(summary.Tags))
		}
		if !strings.HasPrefix(summary.DescriptionHead, "A kind-hearted astronomer") {
			t.Errorf("unexpected description head: %q", summary.DescriptionHead)
		}
		if !summary.HasExtensions {
			t.Error("expected HasExtensions true")
		}
		if summary.WarningCount != 0 {
			t.Errorf("expected 0 warnings, got %d", summary.WarningCount)
		}
		if len(result.RawCard) == 0 {
			t.Error("expected non-empty RawCard")
		}
	})

	t.Run("JSON Card with UTF8 Chinese description rune truncation", func(t *testing.T) {
		chineseDesc := "Seraphina: 观星学者，常年在雪山之巅观测星轨与星空奥秘。"
		cardJSON := []byte(`{
			"spec": "chara_card_v2",
			"spec_version": "2.0",
			"data": {
				"name": "云澈",
				"description": "` + chineseDesc + `"
			}
		}`)

		result, err := ParseCharacterCard("chinese.json", cardJSON)
		if err != nil {
			t.Fatalf("ParseCharacterCard failed: %v", err)
		}

		summary := summarizeCharacterCard(result)
		if !utf8.ValidString(summary.DescriptionHead) {
			t.Errorf("DescriptionHead is invalid UTF-8: %q (bytes: %x)", summary.DescriptionHead, summary.DescriptionHead)
		}
		if strings.ContainsRune(summary.DescriptionHead, utf8.RuneError) {
			t.Errorf("DescriptionHead contains utf8.RuneError: %q", summary.DescriptionHead)
		}
		if !strings.HasSuffix(summary.DescriptionHead, "...") {
			t.Errorf("expected DescriptionHead to have suffix '...': %q", summary.DescriptionHead)
		}

		headText := strings.TrimSuffix(summary.DescriptionHead, "...")
		origRunes := []rune(chineseDesc)
		expectedHead := string(origRunes[:30])
		if headText != expectedHead {
			t.Errorf("expected rune-truncated head %q, got %q", expectedHead, headText)
		}
		if runeCount := utf8.RuneCountInString(headText); runeCount != 30 {
			t.Errorf("expected 30 runes, got %d", runeCount)
		}
	})

	t.Run("JSON Card with embedded world book", func(t *testing.T) {
		cardJSON := []byte(`{
			"spec": "chara_card_v2",
			"spec_version": "2.0",
			"data": {
				"name": "Lyra",
				"creator": "Archivist",
				"description": "Guardian of celestial records.",
				"character_book": {
					"name": "Lyra's Codex",
					"entries": [
						{
							"comment": "Star Chart",
							"keys": ["stars", "map"],
							"content": "Extensive astronomical charts detailing the seven constellations.",
							"enabled": true
						},
						{
							"comment": "Forbidden Void",
							"keys": ["void", "abyss"],
							"content": "An unmapped region beyond the northern celestial sphere.",
							"enabled": false
						}
					]
				}
			}
		}`)

		result, err := ParseCharacterCard("lyra.json", cardJSON)
		if err != nil {
			t.Fatalf("ParseCharacterCard failed: %v", err)
		}

		summary := summarizeCharacterCard(result)
		if summary.Name != "Lyra" {
			t.Errorf("expected Name %q, got %q", "Lyra", summary.Name)
		}
		if summary.WorldBookName != "Lyra's Codex" {
			t.Errorf("expected WorldBookName %q, got %q", "Lyra's Codex", summary.WorldBookName)
		}
		if summary.WorldBookEntries != 2 {
			t.Errorf("expected 2 WorldBookEntries, got %d", summary.WorldBookEntries)
		}
		if summary.WorldBookEnabled != 1 {
			t.Errorf("expected 1 WorldBookEnabled, got %d", summary.WorldBookEnabled)
		}
		if summary.WorldBookDisabled != 1 {
			t.Errorf("expected 1 WorldBookDisabled, got %d", summary.WorldBookDisabled)
		}
	})

	t.Run("PNG Card with embedded world book", func(t *testing.T) {
		cardJSON := []byte(`{
			"spec": "chara_card_v3",
			"spec_version": "3.0",
			"data": {
				"name": "Elena",
				"creator": "AuthorB",
				"tags": ["hero", "mage"],
				"description": "A battle mage protecting the southern realm border.",
				"character_book": {
					"name": "Elena's Chronicles",
					"entries": [
						{
							"comment": "Fire Magic",
							"keys": ["fire", "pyro"],
							"content": "Incantations of high flame.",
							"enabled": true
						}
					]
				}
			}
		}`)

		pngBytes := encodePNG(
			buildIHDRChunk(1, 1),
			buildTextChunk("ccv3", string(cardJSON)),
			build1x1IDATChunk(),
			buildIENDChunk(),
		)

		result, err := ParseCharacterCard("elena.png", pngBytes)
		if err != nil {
			t.Fatalf("ParseCharacterCard on PNG failed: %v", err)
		}

		summary := summarizeCharacterCard(result)
		if summary.SourceFormat != "png" {
			t.Errorf("expected SourceFormat %q, got %q", "png", summary.SourceFormat)
		}
		if summary.Name != "Elena" {
			t.Errorf("expected Name %q, got %q", "Elena", summary.Name)
		}
		if summary.Spec != "chara_card_v3" || summary.SpecVersion != "3.0" {
			t.Errorf("unexpected spec: %s %s", summary.Spec, summary.SpecVersion)
		}
		if summary.WorldBookName != "Elena's Chronicles" {
			t.Errorf("expected WorldBookName %q, got %q", "Elena's Chronicles", summary.WorldBookName)
		}
		if summary.WorldBookEntries != 1 || summary.WorldBookEnabled != 1 {
			t.Errorf("unexpected world book entry counts: entries=%d, enabled=%d", summary.WorldBookEntries, summary.WorldBookEnabled)
		}
	})

	t.Run("Standalone World Book JSON", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("testdata", "sillytavern_worldbook_sample.json"))
		if err != nil {
			t.Fatalf("read testdata/sillytavern_worldbook_sample.json: %v", err)
		}

		wb, warnings, err := ParseWorldBookJSON(data)
		if err != nil {
			t.Fatalf("ParseWorldBookJSON failed: %v", err)
		}

		summary := summarizeWorldBook(wb, warnings)
		if summary.Name != "Chronicles of Aethelgard" {
			t.Errorf("expected Name %q, got %q", "Chronicles of Aethelgard", summary.Name)
		}
		if summary.TotalEntries != 3 {
			t.Fatalf("expected 3 entries, got %d", summary.TotalEntries)
		}
		if summary.EnabledCount != 2 {
			t.Errorf("expected 2 enabled entries, got %d", summary.EnabledCount)
		}
		if summary.DisabledCount != 1 {
			t.Errorf("expected 1 disabled entry, got %d", summary.DisabledCount)
		}
		if summary.WarningCount != 0 {
			t.Errorf("expected 0 warnings, got %d", summary.WarningCount)
		}

		// Verify entry preview items have keys and names without leaking content
		expectedNames := []string{"The Ancient Realm", "Capital City", "Shadowmire Marsh"}
		for i, es := range summary.EntrySummaries {
			if es.Name != expectedNames[i] {
				t.Errorf("entry %d: expected name %q, got %q", i, expectedNames[i], es.Name)
			}
			if es.UID == nil || *es.UID != i {
				t.Errorf("entry %d: expected UID %d, got %v", i, i, es.UID)
			}
			if len(es.Keys) == 0 {
				t.Errorf("entry %d: expected non-empty keys", i)
			}
		}
	})
}

func TestSerialization_RoundTrip(t *testing.T) {
	t.Run("JSON Card ParseResult round-trip", func(t *testing.T) {
		cardJSON := []byte(`{
			"spec": "chara_card_v2",
			"spec_version": "2.0",
			"data": {
				"name": "Seraphina",
				"description": "Astronomer",
				"personality": "Gentle",
				"scenario": "Observatory",
				"first_mes": "Welcome",
				"mes_example": "<START>",
				"creator_notes": "Notes",
				"system_prompt": "Prompt",
				"post_history_instructions": "Instructions",
				"creator": "Author",
				"character_version": "1.0",
				"tags": ["astronomy", "scholar"],
				"alternate_greetings": ["Hello", "Hi"],
				"extensions": {"fav": true, "score": 99},
				"character_book": {
					"name": "Stars Codex",
					"entries": [
						{
							"comment": "Orion",
							"keys": ["orion", "hunter"],
							"secondary_keys": ["winter"],
							"content": "The Hunter constellation.",
							"enabled": true,
							"uid": 10,
							"constant": true,
							"unknown_field": "preserved"
						},
						{
							"comment": "Ursa",
							"keys": ["ursa", "bear"],
							"content": "The Great Bear.",
							"enabled": false,
							"uid": 20
						}
					]
				}
			}
		}`)

		original, err := ParseCharacterCard("test.json", cardJSON)
		if err != nil {
			t.Fatalf("ParseCharacterCard: %v", err)
		}

		// Marshal ParseResult to JSON
		marshaled, err := json.Marshal(original)
		if err != nil {
			t.Fatalf("json.Marshal(ParseResult): %v", err)
		}

		// Unmarshal back to ParseResult
		var restored ParseResult
		if err := json.Unmarshal(marshaled, &restored); err != nil {
			t.Fatalf("json.Unmarshal(ParseResult): %v", err)
		}

		// Check structured Character fields
		assertCharactersEquivalent(t, original.Character, restored.Character)

		// Check WorldBook fields
		if original.WorldBook == nil || restored.WorldBook == nil {
			t.Fatal("expected non-nil WorldBook in both original and restored")
		}
		if original.WorldBook.Name != restored.WorldBook.Name {
			t.Errorf("WorldBook.Name mismatch: %q vs %q", original.WorldBook.Name, restored.WorldBook.Name)
		}
		if len(original.WorldBook.Entries) != len(restored.WorldBook.Entries) {
			t.Fatalf("WorldBook.Entries count mismatch: %d vs %d",
				len(original.WorldBook.Entries), len(restored.WorldBook.Entries))
		}
		for i := range original.WorldBook.Entries {
			origEntry := original.WorldBook.Entries[i]
			restEntry := restored.WorldBook.Entries[i]
			if origEntry.Name != restEntry.Name || origEntry.Content != restEntry.Content {
				t.Errorf("entry %d content mismatch", i)
			}
			if !reflect.DeepEqual(origEntry.Keys, restEntry.Keys) {
				t.Errorf("entry %d keys mismatch", i)
			}
			if !reflect.DeepEqual(origEntry.SecondaryKeys, restEntry.SecondaryKeys) {
				t.Errorf("entry %d secondary keys mismatch", i)
			}
			if (origEntry.Enabled == nil) != (restEntry.Enabled == nil) ||
				(origEntry.Enabled != nil && *origEntry.Enabled != *restEntry.Enabled) {
				t.Errorf("entry %d enabled mismatch", i)
			}
			if (origEntry.UID == nil) != (restEntry.UID == nil) ||
				(origEntry.UID != nil && *origEntry.UID != *restEntry.UID) {
				t.Errorf("entry %d UID mismatch", i)
			}
			if !jsonEqual(origEntry.RawEntry, restEntry.RawEntry) {
				t.Errorf("entry %d RawEntry mismatch: %s vs %s", i, origEntry.RawEntry, restEntry.RawEntry)
			}
		}

		// Check RawBook preservation
		if !jsonEqual(original.WorldBook.RawBook, restored.WorldBook.RawBook) {
			t.Errorf("WorldBook.RawBook mismatch")
		}

		// Check RawCard preservation
		if !jsonEqual(original.RawCard, restored.RawCard) {
			t.Errorf("RawCard mismatch")
		}
	})

	t.Run("PNG Card ParseResult round-trip", func(t *testing.T) {
		cardJSON := []byte(`{
			"spec": "chara_card_v3",
			"spec_version": "3.0",
			"data": {
				"name": "Kaelen",
				"creator": "AuthorC",
				"description": "Silent ranger",
				"character_book": {
					"name": "Ranger Lore",
					"entries": [
						{"comment": "Wilderness", "keys": ["forest"], "content": "The great forest."}
					]
				}
			}
		}`)

		pngBytes := encodePNG(
			buildIHDRChunk(1, 1),
			buildTextChunk("ccv3", string(cardJSON)),
			build1x1IDATChunk(),
			buildIENDChunk(),
		)

		original, err := ParseCharacterCard("ranger.png", pngBytes)
		if err != nil {
			t.Fatalf("ParseCharacterCard: %v", err)
		}

		marshaled, err := json.Marshal(original)
		if err != nil {
			t.Fatalf("json.Marshal(ParseResult): %v", err)
		}

		var restored ParseResult
		if err := json.Unmarshal(marshaled, &restored); err != nil {
			t.Fatalf("json.Unmarshal(ParseResult): %v", err)
		}

		if restored.SourceFormat != "png" {
			t.Errorf("expected SourceFormat png, got %q", restored.SourceFormat)
		}
		if restored.Character.Name != "Kaelen" {
			t.Errorf("expected Character.Name Kaelen, got %q", restored.Character.Name)
		}
		if restored.WorldBook == nil || restored.WorldBook.Name != "Ranger Lore" {
			t.Errorf("unexpected restored WorldBook: %+v", restored.WorldBook)
		}
		if !jsonEqual(original.RawCard, restored.RawCard) {
			t.Errorf("RawCard mismatch in PNG card round-trip")
		}
	})

	t.Run("Standalone WorldBook round-trip (dict and array shapes)", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("testdata", "sillytavern_worldbook_sample.json"))
		if err != nil {
			t.Fatalf("read testdata/sillytavern_worldbook_sample.json: %v", err)
		}

		original, warnings, err := ParseWorldBookJSON(data)
		if err != nil {
			t.Fatalf("ParseWorldBookJSON: %v", err)
		}
		if len(warnings) != 0 {
			t.Errorf("expected 0 warnings, got %d", len(warnings))
		}

		marshaled, err := json.Marshal(original)
		if err != nil {
			t.Fatalf("json.Marshal(WorldBook): %v", err)
		}

		var restored WorldBook
		if err := json.Unmarshal(marshaled, &restored); err != nil {
			t.Fatalf("json.Unmarshal(WorldBook): %v", err)
		}

		if original.Name != restored.Name {
			t.Errorf("Name mismatch: %q vs %q", original.Name, restored.Name)
		}
		if len(original.Entries) != len(restored.Entries) {
			t.Fatalf("Entries count mismatch: %d vs %d", len(original.Entries), len(restored.Entries))
		}

		for i := range original.Entries {
			origE := original.Entries[i]
			restE := restored.Entries[i]
			if origE.Name != restE.Name || origE.Content != restE.Content {
				t.Errorf("entry %d name/content mismatch", i)
			}
			if !reflect.DeepEqual(origE.Keys, restE.Keys) {
				t.Errorf("entry %d keys mismatch", i)
			}
			if !reflect.DeepEqual(origE.SecondaryKeys, restE.SecondaryKeys) {
				t.Errorf("entry %d secondary keys mismatch", i)
			}
			if (origE.Enabled == nil) != (restE.Enabled == nil) ||
				(origE.Enabled != nil && *origE.Enabled != *restE.Enabled) {
				t.Errorf("entry %d enabled mismatch", i)
			}
			if (origE.UID == nil) != (restE.UID == nil) ||
				(origE.UID != nil && *origE.UID != *restE.UID) {
				t.Errorf("entry %d UID mismatch", i)
			}
			if !jsonEqual(origE.RawEntry, restE.RawEntry) {
				t.Errorf("entry %d RawEntry mismatch", i)
			}
		}

		if !jsonEqual(original.RawBook, restored.RawBook) {
			t.Errorf("RawBook mismatch")
		}

		// Also verify array-shaped standalone worldbook
		arrayJSON := []byte(`{
			"name": "Array Lore",
			"entries": [
				{
					"comment": "Item A",
					"content": "Content A",
					"keys": ["alpha"],
					"enabled": true
				}
			]
		}`)
		wbArray, _, err := ParseWorldBookJSON(arrayJSON)
		if err != nil {
			t.Fatalf("ParseWorldBookJSON (array): %v", err)
		}
		marshaledArray, err := json.Marshal(wbArray)
		if err != nil {
			t.Fatalf("marshal array WorldBook: %v", err)
		}
		var restoredArray WorldBook
		if err := json.Unmarshal(marshaledArray, &restoredArray); err != nil {
			t.Fatalf("unmarshal array WorldBook: %v", err)
		}
		if restoredArray.Name != "Array Lore" || len(restoredArray.Entries) != 1 {
			t.Errorf("unexpected restored array WorldBook: %+v", restoredArray)
		}
	})
}
