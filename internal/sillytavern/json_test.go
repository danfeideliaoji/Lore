package sillytavern

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseCharacterCard_ValidV2(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "v2_sample.json"))
	if err != nil {
		t.Fatalf("read testdata/v2_sample.json: %v", err)
	}

	result, err := ParseCharacterCard("v2_sample.json", data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.SourceFormat != "json" {
		t.Errorf("expected SourceFormat %q, got %q", "json", result.SourceFormat)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("expected 0 warnings, got %d: %+v", len(result.Warnings), result.Warnings)
	}

	c := result.Character
	if c.Spec != "chara_card_v2" {
		t.Errorf("expected Spec %q, got %q", "chara_card_v2", c.Spec)
	}
	if c.SpecVersion != "2.0" {
		t.Errorf("expected SpecVersion %q, got %q", "2.0", c.SpecVersion)
	}
	if c.Name != "Seraphina" {
		t.Errorf("expected Name %q, got %q", "Seraphina", c.Name)
	}
	if c.Description != "A kind-hearted astronomer and scholar." {
		t.Errorf("expected Description %q, got %q", "A kind-hearted astronomer and scholar.", c.Description)
	}
	if c.Personality != "Gentle, inquisitive, thoughtful." {
		t.Errorf("expected Personality %q, got %q", "Gentle, inquisitive, thoughtful.", c.Personality)
	}
	if c.Scenario != "Meeting in the grand observatory under the starry night." {
		t.Errorf("expected Scenario %q, got %q", "Meeting in the grand observatory under the starry night.", c.Scenario)
	}
	if c.FirstMessage != "Welcome to the observatory! Have you looked at the stars tonight?" {
		t.Errorf("expected FirstMessage %q, got %q", "Welcome to the observatory! Have you looked at the stars tonight?", c.FirstMessage)
	}
	if c.ExampleDialogue != "<START>\n{{user}}: What are you looking at?\n{{char}}: A distant nebula." {
		t.Errorf("expected ExampleDialogue %q, got %q", "<START>\n{{user}}: What are you looking at?\n{{char}}: A distant nebula.", c.ExampleDialogue)
	}
	if c.CreatorNotes != "Created for testing V2 card parsing." {
		t.Errorf("expected CreatorNotes %q, got %q", "Created for testing V2 card parsing.", c.CreatorNotes)
	}
	if c.SystemPrompt != "You are Seraphina, an astronomer." {
		t.Errorf("expected SystemPrompt %q, got %q", "You are Seraphina, an astronomer.", c.SystemPrompt)
	}
	if c.PostHistoryInstructions != "Stay in character as Seraphina." {
		t.Errorf("expected PostHistoryInstructions %q, got %q", "Stay in character as Seraphina.", c.PostHistoryInstructions)
	}
	if c.Creator != "TestAuthor" {
		t.Errorf("expected Creator %q, got %q", "TestAuthor", c.Creator)
	}
	if c.CharacterVersion != "1.0" {
		t.Errorf("expected CharacterVersion %q, got %q", "1.0", c.CharacterVersion)
	}

	expectedTags := []string{"astronomer", "scholar", "gentle"}
	if !reflect.DeepEqual(c.Tags, expectedTags) {
		t.Errorf("expected Tags %v, got %v", expectedTags, c.Tags)
	}

	expectedGreetings := []string{
		"The night sky is especially clear today.",
		"Greetings, fellow stargazed traveler.",
	}
	if !reflect.DeepEqual(c.AlternateGreetings, expectedGreetings) {
		t.Errorf("expected AlternateGreetings %v, got %v", expectedGreetings, c.AlternateGreetings)
	}

	if len(c.Extensions) == 0 {
		t.Fatal("expected Extensions to be non-empty")
	}
	var extMap map[string]any
	if err := json.Unmarshal(c.Extensions, &extMap); err != nil {
		t.Fatalf("unmarshal extensions: %v", err)
	}
	if extMap["fav"] != true || extMap["custom_int"] != float64(42) {
		t.Errorf("unexpected extensions content: %+v", extMap)
	}

	// Verify RawCard is identical to input trimmed bytes
	if !bytes.Equal(result.RawCard, bytes.TrimSpace(data)) {
		t.Errorf("expected RawCard to match input bytes")
	}
}

func TestParseCharacterCard_ValidV3(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "v3_sample.json"))
	if err != nil {
		t.Fatalf("read testdata/v3_sample.json: %v", err)
	}

	result, err := ParseCharacterCard("v3_sample.json", data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.SourceFormat != "json" {
		t.Errorf("expected SourceFormat %q, got %q", "json", result.SourceFormat)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("expected 0 warnings, got %d: %+v", len(result.Warnings), result.Warnings)
	}

	c := result.Character
	if c.Spec != "chara_card_v3" {
		t.Errorf("expected Spec %q, got %q", "chara_card_v3", c.Spec)
	}
	if c.SpecVersion != "3.0" {
		t.Errorf("expected SpecVersion %q, got %q", "3.0", c.SpecVersion)
	}
	if c.Name != "Kaelen" {
		t.Errorf("expected Name %q, got %q", "Kaelen", c.Name)
	}
	if c.Description != "An adventurous rogue navigator." {
		t.Errorf("expected Description %q, got %q", "An adventurous rogue navigator.", c.Description)
	}
	if c.Personality != "Witty, daring, loyal." {
		t.Errorf("expected Personality %q, got %q", "Witty, daring, loyal.", c.Personality)
	}
	if c.Scenario != "Aboard the sky ship heading to uncharted islands." {
		t.Errorf("expected Scenario %q, got %q", "Aboard the sky ship heading to uncharted islands.", c.Scenario)
	}
	if c.FirstMessage != "Hold on tight! The storm clouds are breaking." {
		t.Errorf("expected FirstMessage %q, got %q", "Hold on tight! The storm clouds are breaking.", c.FirstMessage)
	}
	if c.ExampleDialogue != "<START>\n{{user}}: Can we make it through?\n{{char}}: With me at the helm? Always." {
		t.Errorf("expected ExampleDialogue %q, got %q", "<START>\n{{user}}: Can we make it through?\n{{char}}: With me at the helm? Always.", c.ExampleDialogue)
	}
	if c.CreatorNotes != "V3 character card test sample." {
		t.Errorf("expected CreatorNotes %q, got %q", "V3 character card test sample.", c.CreatorNotes)
	}
	if c.SystemPrompt != "You are Kaelen, an intrepid skyship navigator." {
		t.Errorf("expected SystemPrompt %q, got %q", "You are Kaelen, an intrepid skyship navigator.", c.SystemPrompt)
	}
	if c.PostHistoryInstructions != "Keep answers vivid and nautical." {
		t.Errorf("expected PostHistoryInstructions %q, got %q", "Keep answers vivid and nautical.", c.PostHistoryInstructions)
	}
	if c.Creator != "NavigatorGuild" {
		t.Errorf("expected Creator %q, got %q", "NavigatorGuild", c.Creator)
	}
	if c.CharacterVersion != "2.1" {
		t.Errorf("expected CharacterVersion %q, got %q", "2.1", c.CharacterVersion)
	}

	expectedTags := []string{"navigator", "rogue", "skyship"}
	if !reflect.DeepEqual(c.Tags, expectedTags) {
		t.Errorf("expected Tags %v, got %v", expectedTags, c.Tags)
	}

	expectedGreetings := []string{
		"Fair winds, traveler!",
		"Checking the horizon for dragons again?",
	}
	if !reflect.DeepEqual(c.AlternateGreetings, expectedGreetings) {
		t.Errorf("expected AlternateGreetings %v, got %v", expectedGreetings, c.AlternateGreetings)
	}

	if len(c.Extensions) == 0 {
		t.Fatal("expected Extensions to be non-empty")
	}
}

func TestParseCharacterCard_RootDataConflictAndPriority(t *testing.T) {
	jsonCard := `{
		"spec": "chara_card_v2",
		"spec_version": "2.0",
		"name": "AliceInRoot",
		"description": "RootDescription",
		"scenario": "Observatory",
		"tags": ["rootTag1", "rootTag2"],
		"extensions": {"source": "root"},
		"data": {
			"name": "AliceInData",
			"description": "DataDescription",
			"tags": ["dataTag1"],
			"extensions": {"source": "data"}
		}
	}`

	result, err := ParseCharacterCard("conflict.json", []byte(jsonCard))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// data must take precedence over root
	if result.Character.Name != "AliceInData" {
		t.Errorf("expected Name to prioritize data %q, got %q", "AliceInData", result.Character.Name)
	}
	if result.Character.Description != "DataDescription" {
		t.Errorf("expected Description to prioritize data %q, got %q", "DataDescription", result.Character.Description)
	}
	expectedTags := []string{"dataTag1"}
	if !reflect.DeepEqual(result.Character.Tags, expectedTags) {
		t.Errorf("expected Tags to prioritize data %v, got %v", expectedTags, result.Character.Tags)
	}
	var extMap map[string]any
	if err := json.Unmarshal(result.Character.Extensions, &extMap); err != nil {
		t.Fatalf("unmarshal extensions: %v", err)
	}
	if extMap["source"] != "data" {
		t.Errorf("expected Extensions source 'data', got %v", extMap["source"])
	}

	// scenario was missing in data, should cleanly fall back to root without conflict
	if result.Character.Scenario != "Observatory" {
		t.Errorf("expected Scenario to fall back to root %q, got %q", "Observatory", result.Character.Scenario)
	}

	// Verify warnings for conflicting fields
	conflictPaths := make(map[string]bool)
	for _, w := range result.Warnings {
		if w.Code == "root_data_conflict" {
			conflictPaths[w.Path] = true
		}
	}

	if !conflictPaths["name"] {
		t.Errorf("expected root_data_conflict warning for name")
	}
	if !conflictPaths["description"] {
		t.Errorf("expected root_data_conflict warning for description")
	}
	if !conflictPaths["tags"] {
		t.Errorf("expected root_data_conflict warning for tags")
	}
	if !conflictPaths["extensions"] {
		t.Errorf("expected root_data_conflict warning for extensions")
	}
	if conflictPaths["scenario"] {
		t.Errorf("did not expect conflict warning for non-conflicting scenario")
	}
}

func TestParseCharacterCard_ExplicitEmptyDataValues(t *testing.T) {
	jsonCard := `{
		"name": "FallbackName",
		"description": "RootDescription",
		"personality": "RootPersonality",
		"scenario": "ObservatoryFallback",
		"tags": ["rootTag1", "rootTag2"],
		"alternate_greetings": ["Root greeting"],
		"character_version": "1.0",
		"data": {
			"name": "Seraphina",
			"description": "",
			"personality": "",
			"tags": [],
			"alternate_greetings": [],
			"character_version": ""
		}
	}`

	result, err := ParseCharacterCard("empty_data.json", []byte(jsonCard))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// 1. Name is non-empty in data ("Seraphina")
	if result.Character.Name != "Seraphina" {
		t.Errorf("expected Name %q, got %q", "Seraphina", result.Character.Name)
	}

	// 2. Explicit empty string in data must NOT fall back to root
	if result.Character.Description != "" {
		t.Errorf("expected Description to remain explicit empty string, got %q", result.Character.Description)
	}
	if result.Character.Personality != "" {
		t.Errorf("expected Personality to remain explicit empty string, got %q", result.Character.Personality)
	}
	if result.Character.CharacterVersion != "" {
		t.Errorf("expected CharacterVersion to remain explicit empty string, got %q", result.Character.CharacterVersion)
	}

	// 3. Explicit empty array in data must NOT fall back to root
	if result.Character.Tags == nil || len(result.Character.Tags) != 0 {
		t.Errorf("expected Tags to remain explicit empty slice, got %v", result.Character.Tags)
	}
	if result.Character.AlternateGreetings == nil || len(result.Character.AlternateGreetings) != 0 {
		t.Errorf("expected AlternateGreetings to remain explicit empty slice, got %v", result.Character.AlternateGreetings)
	}

	// 4. scenario is completely absent from data, so it DOES fall back to root
	if result.Character.Scenario != "ObservatoryFallback" {
		t.Errorf("expected Scenario to fall back to root %q, got %q", "ObservatoryFallback", result.Character.Scenario)
	}

	// 5. Conflict warnings must be present for conflicting fields
	conflictPaths := make(map[string]bool)
	for _, w := range result.Warnings {
		if w.Code == "root_data_conflict" {
			conflictPaths[w.Path] = true
		}
	}

	for _, field := range []string{"name", "description", "personality", "tags", "alternate_greetings", "character_version"} {
		if !conflictPaths[field] {
			t.Errorf("expected root_data_conflict warning for %q", field)
		}
	}
	if conflictPaths["scenario"] {
		t.Errorf("did not expect conflict warning for non-conflicting scenario")
	}
}

func TestParseCharacterCard_MissingOptionalFields(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "minimal_sample.json"))
	if err != nil {
		t.Fatalf("read testdata/minimal_sample.json: %v", err)
	}

	result, err := ParseCharacterCard("minimal_sample.json", data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Character.Name != "SoloName" {
		t.Errorf("expected Name %q, got %q", "SoloName", result.Character.Name)
	}
	if result.Character.Description != "" {
		t.Errorf("expected empty Description, got %q", result.Character.Description)
	}
	if result.Character.Personality != "" {
		t.Errorf("expected empty Personality, got %q", result.Character.Personality)
	}
	if result.Character.Scenario != "" {
		t.Errorf("expected empty Scenario, got %q", result.Character.Scenario)
	}
	if result.Character.FirstMessage != "" {
		t.Errorf("expected empty FirstMessage, got %q", result.Character.FirstMessage)
	}
	if result.Character.Tags != nil {
		t.Errorf("expected nil Tags, got %v", result.Character.Tags)
	}
	if result.Character.Extensions != nil {
		t.Errorf("expected nil Extensions, got %s", result.Character.Extensions)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("expected 0 warnings, got %d: %+v", len(result.Warnings), result.Warnings)
	}
}

func TestParseCharacterCard_MissingName(t *testing.T) {
	tests := []struct {
		name string
		json string
	}{
		{
			name: "no name field at all",
			json: `{"description": "A character without name"}`,
		},
		{
			name: "root empty string name",
			json: `{"name": ""}`,
		},
		{
			name: "root whitespace name",
			json: `{"name": "   \t\n  "}`,
		},
		{
			name: "data empty name with no root name",
			json: `{"data": {"name": ""}}`,
		},
		{
			name: "data whitespace name with empty root name",
			json: `{"name": "", "data": {"name": "  "}}`,
		},
		{
			name: "data empty name with non-empty root name",
			json: `{"name": "Alice", "data": {"name": ""}}`,
		},
		{
			name: "empty object",
			json: `{}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseCharacterCard("test.json", []byte(tc.json))
			if err == nil {
				t.Fatalf("expected error for missing name, got nil")
			}
			if !errors.Is(err, ErrMissingName) {
				t.Errorf("expected ErrMissingName, got: %v", err)
			}
		})
	}
}

func TestParseCharacterCard_InvalidJSON(t *testing.T) {
	tests := []struct {
		name        string
		data        []byte
		expectedErr error
	}{
		{
			name:        "empty byte slice",
			data:        []byte(""),
			expectedErr: ErrEmptyData,
		},
		{
			name:        "whitespace only byte slice",
			data:        []byte("   \n\t  "),
			expectedErr: ErrEmptyData,
		},
		{
			name:        "json array instead of object",
			data:        []byte(`[{"name": "Alice"}]`),
			expectedErr: ErrNotAnObject,
		},
		{
			name:        "json string instead of object",
			data:        []byte(`"just a string"`),
			expectedErr: ErrNotAnObject,
		},
		{
			name:        "json number instead of object",
			data:        []byte(`12345`),
			expectedErr: ErrNotAnObject,
		},
		{
			name:        "json boolean instead of object",
			data:        []byte(`true`),
			expectedErr: ErrNotAnObject,
		},
		{
			name:        "json null instead of object",
			data:        []byte(`null`),
			expectedErr: ErrNotAnObject,
		},
		{
			name:        "malformed json syntax",
			data:        []byte(`{"name": "Alice"`),
			expectedErr: ErrInvalidJSON,
		},
		{
			name:        "multiple json objects",
			data:        []byte(`{"name": "Alice"} {"name": "Bob"}`),
			expectedErr: ErrMultipleJSON,
		},
		{
			name:        "json object with trailing garbage",
			data:        []byte(`{"name": "Alice"} trailing garbage text`),
			expectedErr: ErrInvalidJSON,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseCharacterCard("card.json", tc.data)
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !errors.Is(err, tc.expectedErr) {
				t.Errorf("expected %v, got %v", tc.expectedErr, err)
			}
		})
	}
}

func TestParseCharacterCard_PreserveUnknownFieldsInRawCard(t *testing.T) {
	inputJSON := `{
		"spec": "chara_card_v2",
		"spec_version": "2.0",
		"name": "CustomCard",
		"unknown_root_field": "keep_this_root",
		"data": {
			"name": "CustomCard",
			"unknown_data_field": {"nested": "keep_this_nested", "count": 99},
			"extensions": {
				"unknown_ext_plugin": {"enabled": true, "threshold": 0.85}
			}
		}
	}`

	result, err := ParseCharacterCard("custom.json", []byte(inputJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// 1. Check result.Character.Extensions preserves unknown plugin
	var extMap map[string]any
	if err := json.Unmarshal(result.Character.Extensions, &extMap); err != nil {
		t.Fatalf("unmarshal character extensions: %v", err)
	}
	if _, ok := extMap["unknown_ext_plugin"]; !ok {
		t.Errorf("expected unknown_ext_plugin in Character.Extensions")
	}

	// 2. Serialize ParseResult to JSON (simulating transmission / preview storage)
	marshaledResult, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal ParseResult: %v", err)
	}

	// 3. Deserialize into round-trip ParseResult
	var roundTrip ParseResult
	if err := json.Unmarshal(marshaledResult, &roundTrip); err != nil {
		t.Fatalf("unmarshal roundTrip ParseResult: %v", err)
	}

	// 4. Recover unknown fields from roundTrip.RawCard
	var rawCardMap map[string]any
	if err := json.Unmarshal(roundTrip.RawCard, &rawCardMap); err != nil {
		t.Fatalf("unmarshal roundTrip.RawCard: %v", err)
	}

	if rawCardMap["unknown_root_field"] != "keep_this_root" {
		t.Errorf("failed to recover unknown_root_field from RawCard: got %v", rawCardMap["unknown_root_field"])
	}

	dataMap, ok := rawCardMap["data"].(map[string]any)
	if !ok {
		t.Fatalf("expected data object in roundTrip.RawCard")
	}
	nestedMap, ok := dataMap["unknown_data_field"].(map[string]any)
	if !ok {
		t.Fatalf("expected unknown_data_field in data of roundTrip.RawCard")
	}
	if nestedMap["nested"] != "keep_this_nested" || nestedMap["count"] != float64(99) {
		t.Errorf("unexpected unknown_data_field content: %+v", nestedMap)
	}

	extInRaw, ok := dataMap["extensions"].(map[string]any)
	if !ok {
		t.Fatalf("expected extensions object in data of roundTrip.RawCard")
	}
	if _, ok := extInRaw["unknown_ext_plugin"]; !ok {
		t.Errorf("failed to recover unknown_ext_plugin from data.extensions in RawCard")
	}
}

func TestParseCharacterCard_UnknownSpecWarning(t *testing.T) {
	inputJSON := `{
		"spec": "chara_card_v99",
		"spec_version": "99.0",
		"data": {
			"name": "TimeTraveler"
		}
	}`

	result, err := ParseCharacterCard("future.json", []byte(inputJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Character.Name != "TimeTraveler" {
		t.Errorf("expected Name %q, got %q", "TimeTraveler", result.Character.Name)
	}
	if result.Character.Spec != "chara_card_v99" {
		t.Errorf("expected Spec %q, got %q", "chara_card_v99", result.Character.Spec)
	}
	if result.Character.SpecVersion != "99.0" {
		t.Errorf("expected SpecVersion %q, got %q", "99.0", result.Character.SpecVersion)
	}

	foundUnsupportedSpecWarning := false
	for _, w := range result.Warnings {
		if w.Code == "unsupported_spec" {
			foundUnsupportedSpecWarning = true
			break
		}
	}
	if !foundUnsupportedSpecWarning {
		t.Errorf("expected 'unsupported_spec' warning for unknown spec chara_card_v99")
	}
}

func TestParseCharacterCard_PNGDispatch(t *testing.T) {
	// PNG magic bytes header with incomplete chunk body
	pngData := make([]byte, 16)
	copy(pngData[:8], pngSignature)
	binary.BigEndian.PutUint32(pngData[8:12], 500) // chunk claims 500 bytes, but ends at 16
	copy(pngData[12:16], []byte("tEXt"))

	// Test 1: Detected by filename extension, lacks PNG signature
	_, err := ParseCharacterCard("card.png", []byte(`{"name": "Alice"}`))
	if !errors.Is(err, ErrInvalidPNGSignature) {
		t.Errorf("expected ErrInvalidPNGSignature for non-PNG content with .png extension, got: %v", err)
	}

	// Test 2: Detected by magic bytes, has truncated chunk structure
	_, err = ParseCharacterCard("card.bin", pngData)
	if !errors.Is(err, ErrTruncatedChunk) {
		t.Errorf("expected ErrTruncatedChunk for truncated PNG body, got: %v", err)
	}
}

func TestParseCharacterCard_CardTooLarge(t *testing.T) {
	oversized := make([]byte, MaxCardJSONBytes+10)
	copy(oversized, []byte(`{"name": "Big"`))
	for i := 14; i < len(oversized)-1; i++ {
		oversized[i] = ' '
	}
	oversized[len(oversized)-1] = '}'

	_, err := ParseCharacterCard("large.json", oversized)
	if !errors.Is(err, ErrCardTooLarge) {
		t.Errorf("expected ErrCardTooLarge, got: %v", err)
	}
}

func TestJSONEqual_LargeIntegers(t *testing.T) {
	a := []byte(`{"id": 9007199254740992}`)
	b := []byte(`{"id": 9007199254740993}`)
	if jsonEqual(a, b) {
		t.Errorf("expected jsonEqual to be false for distinct integers 9007199254740992 and 9007199254740993")
	}
}

func TestParseCharacterCard_RootDataConflict_LargeIntegers(t *testing.T) {
	cardJSON := `{
		"spec": "chara_card_v2",
		"spec_version": "2.0",
		"name": "Alice",
		"extensions": {"seq": 9007199254740992},
		"data": {
			"name": "Alice",
			"extensions": {"seq": 9007199254740993}
		}
	}`

	result, err := ParseCharacterCard("large_int_conflict.json", []byte(cardJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	hasWarning := false
	for _, w := range result.Warnings {
		if w.Code == "root_data_conflict" && w.Path == "extensions" {
			hasWarning = true
			break
		}
	}
	if !hasWarning {
		t.Errorf("expected root_data_conflict warning for extensions differing only by large integer beyond float64 precision")
	}
}

func TestJSONEqual_ExtremeExponent_NoResourceExhaustion(t *testing.T) {
	// Exponents like 1e1000000 would cause enormous memory and CPU usage
	// if parsed by big.Rat.SetString, but UseNumber string comparison is instant and safe.
	a := []byte(`{"exp": 1e1000000}`)
	b := []byte(`{"exp": 1e1000000}`)
	c := []byte(`{"exp": 2e1000000}`)

	if !jsonEqual(a, b) {
		t.Errorf("expected jsonEqual to be true for identical extreme exponent numbers")
	}
	if jsonEqual(a, c) {
		t.Errorf("expected jsonEqual to be false for distinct extreme exponent numbers")
	}
}

func TestParseCharacterCard_RootDataConflict_ExtremeExponent(t *testing.T) {
	cardJSON := `{
		"spec": "chara_card_v2",
		"spec_version": "2.0",
		"name": "Alice",
		"extensions": {"exp": 1e1000000},
		"data": {
			"name": "Alice",
			"extensions": {"exp": 2e1000000}
		}
	}`

	result, err := ParseCharacterCard("exp_conflict.json", []byte(cardJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	hasWarning := false
	for _, w := range result.Warnings {
		if w.Code == "root_data_conflict" && w.Path == "extensions" {
			hasWarning = true
			break
		}
	}
	if !hasWarning {
		t.Errorf("expected root_data_conflict warning for extensions with distinct extreme exponents")
	}
}
