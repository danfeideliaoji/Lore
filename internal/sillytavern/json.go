package sillytavern

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strings"
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// SourceName keeps only the display name, including for archives made on
// another OS. Source paths are never needed to reload imported content.
func SourceName(name string) string {
	if name == "" {
		return ""
	}
	return filepath.Base(strings.ReplaceAll(name, "\\", "/"))
}

// ParseCharacterCard parses a SillyTavern character card from raw bytes.
//
// It supports both standalone JSON character cards (V2 and V3 specs) and PNG character cards
// containing text chunk metadata (tEXt, zTXt, iTXt chunks with "ccv3" or "chara" keywords).
// Field resolution follows data-priority over root fields, falling back to root
// when data fields are absent. Conflicting values between root and data generate
// stable "root_data_conflict" warnings.
// Unknown root, data, and extension fields are preserved in RawCard and Extensions.
func ParseCharacterCard(filename string, data []byte) (ParseResult, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return ParseResult{}, ErrEmptyData
	}

	ext := strings.ToLower(filepath.Ext(filename))
	if bytes.HasPrefix(data, pngSignature) || ext == ".png" {
		return parsePNGCharacterCard(data)
	}

	if len(data) > MaxCardJSONBytes {
		return ParseResult{}, fmt.Errorf("%w: size %d exceeds %d bytes", ErrCardTooLarge, len(data), MaxCardJSONBytes)
	}

	return parseCharacterCardJSON(data, "json", nil)
}

func parseCharacterCardJSON(data []byte, sourceFormat string, initialWarnings []Warning) (ParseResult, error) {
	// PNG metadata has no separate decoded-size limit; standalone JSON is checked by ParseCharacterCard.

	trimmed := bytes.TrimSpace(data)
	if !bytes.HasPrefix(trimmed, []byte("{")) {
		return ParseResult{}, fmt.Errorf("%w: input must start with '{'", ErrNotAnObject)
	}

	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	var root map[string]json.RawMessage
	if err := decoder.Decode(&root); err != nil {
		return ParseResult{}, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	if root == nil {
		return ParseResult{}, fmt.Errorf("%w: got null", ErrNotAnObject)
	}

	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return ParseResult{}, ErrMultipleJSON
		}
		return ParseResult{}, fmt.Errorf("%w: trailing data after JSON object: %v", ErrInvalidJSON, err)
	}

	warnings := append([]Warning(nil), initialWarnings...)

	var dataMap map[string]json.RawMessage
	if rawData, ok := root["data"]; ok && len(rawData) > 0 && !bytes.Equal(rawData, []byte("null")) {
		trimmedData := bytes.TrimSpace(rawData)
		if !bytes.HasPrefix(trimmedData, []byte("{")) {
			return ParseResult{}, fmt.Errorf("%w: data field must be a JSON object", ErrInvalidJSON)
		}
		dataDecoder := json.NewDecoder(bytes.NewReader(trimmedData))
		if err := dataDecoder.Decode(&dataMap); err != nil {
			return ParseResult{}, fmt.Errorf("%w: data field is invalid JSON object: %v", ErrInvalidJSON, err)
		}
	}

	name, warnings := resolveStringField("name", dataMap, root, warnings)
	if strings.TrimSpace(name) == "" {
		return ParseResult{}, ErrMissingName
	}

	spec, warnings := resolveStringField("spec", dataMap, root, warnings)
	specVersion, warnings := resolveStringOrNumberField("spec_version", dataMap, root, warnings)

	if !isSupportedSpec(spec, specVersion) {
		warnings = append(warnings, Warning{
			Code:    "unsupported_spec",
			Path:    "spec",
			Message: fmt.Sprintf("unsupported card spec %q or version %q", spec, specVersion),
		})
	}

	description, warnings := resolveStringField("description", dataMap, root, warnings)
	personality, warnings := resolveStringField("personality", dataMap, root, warnings)
	scenario, warnings := resolveStringField("scenario", dataMap, root, warnings)
	firstMes, warnings := resolveStringField("first_mes", dataMap, root, warnings)
	mesExample, warnings := resolveStringField("mes_example", dataMap, root, warnings)
	creatorNotes, warnings := resolveStringField("creator_notes", dataMap, root, warnings)
	systemPrompt, warnings := resolveStringField("system_prompt", dataMap, root, warnings)
	postHistoryInstructions, warnings := resolveStringField("post_history_instructions", dataMap, root, warnings)
	creator, warnings := resolveStringField("creator", dataMap, root, warnings)
	characterVersion, warnings := resolveStringOrNumberField("character_version", dataMap, root, warnings)

	tags, warnings := resolveStringSliceField("tags", dataMap, root, warnings)
	alternateGreetings, warnings := resolveStringSliceField("alternate_greetings", dataMap, root, warnings)
	extensions, warnings := resolveRawJSONField("extensions", dataMap, root, warnings)
	worldBook, warnings := parseEmbeddedWorldBook(dataMap, root, warnings)

	return ParseResult{
		SourceFormat: sourceFormat,
		Character: Character{
			Spec:                    spec,
			SpecVersion:             specVersion,
			Name:                    name,
			Description:             description,
			Personality:             personality,
			Scenario:                scenario,
			FirstMessage:            firstMes,
			ExampleDialogue:         mesExample,
			CreatorNotes:            creatorNotes,
			SystemPrompt:            systemPrompt,
			PostHistoryInstructions: postHistoryInstructions,
			Creator:                 creator,
			CharacterVersion:        characterVersion,
			Tags:                    tags,
			AlternateGreetings:      alternateGreetings,
			Extensions:              extensions,
		},
		WorldBook: worldBook,
		RawCard:   bytes.Clone(trimmed),
		Warnings:  warnings,
	}, nil
}

func isSupportedSpec(spec, specVersion string) bool {
	switch spec {
	case "chara_card_v2":
		return specVersion == "2.0" || specVersion == ""
	case "chara_card_v3":
		return specVersion == "3.0" || specVersion == ""
	case "":
		return specVersion == ""
	default:
		return false
	}
}

func resolveStringField(field string, dataMap, root map[string]json.RawMessage, warnings []Warning) (string, []Warning) {
	var dataVal, rootVal string
	var hasData, hasRoot bool

	if dataMap != nil {
		if raw, ok := dataMap[field]; ok && len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
			if s, ok, err := decodeString(raw); ok {
				dataVal = s
				hasData = true
			} else if err != nil {
				warnings = append(warnings, Warning{
					Code:    "invalid_field_type",
					Path:    "data." + field,
					Message: fmt.Sprintf("field %q in data cannot be parsed as string", field),
				})
			}
		}
	}

	if root != nil {
		if raw, ok := root[field]; ok && len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
			if s, ok, err := decodeString(raw); ok {
				rootVal = s
				hasRoot = true
			} else if err != nil {
				warnings = append(warnings, Warning{
					Code:    "invalid_field_type",
					Path:    field,
					Message: fmt.Sprintf("field %q in root cannot be parsed as string", field),
				})
			}
		}
	}

	if hasData && hasRoot {
		if dataVal != rootVal {
			warnings = append(warnings, Warning{
				Code:    "root_data_conflict",
				Path:    field,
				Message: fmt.Sprintf("root and data field %q have conflicting values; using data value", field),
			})
		}
		return dataVal, warnings
	}

	if hasData {
		return dataVal, warnings
	}
	if hasRoot {
		return rootVal, warnings
	}
	return "", warnings
}

func resolveStringOrNumberField(field string, dataMap, root map[string]json.RawMessage, warnings []Warning) (string, []Warning) {
	var dataVal, rootVal string
	var hasData, hasRoot bool

	if dataMap != nil {
		if raw, ok := dataMap[field]; ok && len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
			if s, ok, err := decodeStringOrNumber(raw); ok {
				dataVal = s
				hasData = true
			} else if err != nil {
				warnings = append(warnings, Warning{
					Code:    "invalid_field_type",
					Path:    "data." + field,
					Message: fmt.Sprintf("field %q in data cannot be parsed as string or number", field),
				})
			}
		}
	}

	if root != nil {
		if raw, ok := root[field]; ok && len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
			if s, ok, err := decodeStringOrNumber(raw); ok {
				rootVal = s
				hasRoot = true
			} else if err != nil {
				warnings = append(warnings, Warning{
					Code:    "invalid_field_type",
					Path:    field,
					Message: fmt.Sprintf("field %q in root cannot be parsed as string or number", field),
				})
			}
		}
	}

	if hasData && hasRoot {
		if dataVal != rootVal {
			warnings = append(warnings, Warning{
				Code:    "root_data_conflict",
				Path:    field,
				Message: fmt.Sprintf("root and data field %q have conflicting values; using data value", field),
			})
		}
		return dataVal, warnings
	}

	if hasData {
		return dataVal, warnings
	}
	if hasRoot {
		return rootVal, warnings
	}
	return "", warnings
}

func resolveStringSliceField(field string, dataMap, root map[string]json.RawMessage, warnings []Warning) ([]string, []Warning) {
	var dataSlice, rootSlice []string
	var hasData, hasRoot bool

	if dataMap != nil {
		if raw, ok := dataMap[field]; ok && len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
			if slice, ok, err := decodeStringSlice(raw); ok {
				dataSlice = slice
				hasData = true
			} else if err != nil {
				warnings = append(warnings, Warning{
					Code:    "invalid_field_type",
					Path:    "data." + field,
					Message: fmt.Sprintf("field %q in data cannot be parsed as string array", field),
				})
			}
		}
	}

	if root != nil {
		if raw, ok := root[field]; ok && len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
			if slice, ok, err := decodeStringSlice(raw); ok {
				rootSlice = slice
				hasRoot = true
			} else if err != nil {
				warnings = append(warnings, Warning{
					Code:    "invalid_field_type",
					Path:    field,
					Message: fmt.Sprintf("field %q in root cannot be parsed as string array", field),
				})
			}
		}
	}

	if hasData && hasRoot {
		if !slicesEqual(dataSlice, rootSlice) {
			warnings = append(warnings, Warning{
				Code:    "root_data_conflict",
				Path:    field,
				Message: fmt.Sprintf("root and data field %q have conflicting values; using data value", field),
			})
		}
		return dataSlice, warnings
	}

	if hasData {
		return dataSlice, warnings
	}
	if hasRoot {
		return rootSlice, warnings
	}
	return nil, warnings
}

func resolveRawJSONField(field string, dataMap, root map[string]json.RawMessage, warnings []Warning) (json.RawMessage, []Warning) {
	var dataRaw, rootRaw json.RawMessage
	var hasData, hasRoot bool

	if dataMap != nil {
		if raw, ok := dataMap[field]; ok && len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
			dataRaw = bytes.Clone(bytes.TrimSpace(raw))
			hasData = true
		}
	}

	if root != nil {
		if raw, ok := root[field]; ok && len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
			rootRaw = bytes.Clone(bytes.TrimSpace(raw))
			hasRoot = true
		}
	}

	if hasData && hasRoot {
		if !jsonEqual(dataRaw, rootRaw) {
			warnings = append(warnings, Warning{
				Code:    "root_data_conflict",
				Path:    field,
				Message: fmt.Sprintf("root and data field %q have conflicting values; using data value", field),
			})
			return dataRaw, warnings
		}
		return dataRaw, warnings
	}

	if hasData {
		return dataRaw, warnings
	}
	if hasRoot {
		return rootRaw, warnings
	}
	return nil, warnings
}

func decodeString(raw json.RawMessage) (string, bool, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "", false, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false, err
	}
	return s, true, nil
}

func decodeStringOrNumber(raw json.RawMessage) (string, bool, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "", false, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s, true, nil
	}
	var num json.Number
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&num); err == nil {
		return num.String(), true, nil
	}
	return "", false, errors.New("cannot decode as string or number")
}

func decodeStringSlice(raw json.RawMessage) ([]string, bool, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, false, nil
	}
	var slice []string
	if err := json.Unmarshal(raw, &slice); err == nil {
		return slice, true, nil
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		single = strings.TrimSpace(single)
		if single == "" {
			return []string{}, true, nil
		}
		parts := strings.Split(single, ",")
		result := make([]string, 0, len(parts))
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" {
				result = append(result, p)
			}
		}
		return result, true, nil
	}
	return nil, false, errors.New("cannot decode as string slice")
}

func jsonEqual(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	v1, err := decodeJSONWithNumbers(a)
	if err != nil {
		return false
	}
	v2, err := decodeJSONWithNumbers(b)
	if err != nil {
		return false
	}
	return semanticJSONEqual(v1, v2)
}

func decodeJSONWithNumbers(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var trailing json.RawMessage
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, errors.New("unexpected trailing tokens in JSON")
	}
	return v, nil
}

func semanticJSONEqual(v1, v2 any) bool {
	if v1 == nil || v2 == nil {
		return v1 == v2
	}

	switch val1 := v1.(type) {
	case map[string]any:
		val2, ok := v2.(map[string]any)
		if !ok || len(val1) != len(val2) {
			return false
		}
		for k, item1 := range val1 {
			item2, exists := val2[k]
			if !exists || !semanticJSONEqual(item1, item2) {
				return false
			}
		}
		return true

	case []any:
		val2, ok := v2.([]any)
		if !ok || len(val1) != len(val2) {
			return false
		}
		for i := range val1 {
			if !semanticJSONEqual(val1[i], val2[i]) {
				return false
			}
		}
		return true

	case json.Number:
		val2, ok := v2.(json.Number)
		if !ok {
			return false
		}
		return val1 == val2

	default:
		return reflect.DeepEqual(v1, v2)
	}
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
