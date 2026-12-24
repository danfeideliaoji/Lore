package storymemory

import (
	"encoding/json"
	"testing"
)

func TestStateSchemaValidatesValuesAndScopes(t *testing.T) {
	min, max := 0.0, 100.0
	schema := StateSchema{Fields: []StateField{
		{Scope: "actor", Name: "生命", Type: "number", Min: &min, Max: &max},
		{Scope: "world", Name: "天气", Type: "enum", Options: []string{"晴", "雨"}},
		{Scope: "actor", Name: "背包", Type: "list"},
	}}
	if err := schema.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		scope, name, value string
		valid              bool
	}{
		{"actor", "生命", `75`, true}, {"actor", "生命", `101`, false},
		{"world", "天气", `"晴"`, true}, {"world", "天气", `"雪"`, false},
		{"actor", "背包", `["灯"]`, true}, {"actor", "背包", `{}`, false},
		{"world", "生命", `75`, false},
	} {
		err := schema.ValidateValue(tc.scope, tc.name, json.RawMessage(tc.value))
		if (err == nil) != tc.valid {
			t.Errorf("%s/%s %s: %v", tc.scope, tc.name, tc.value, err)
		}
	}
}

func TestStateSchemaRejectsAmbiguousDefinitions(t *testing.T) {
	for _, fields := range [][]StateField{
		{{Scope: "actor", Name: "生命", Type: "number"}, {Scope: "actor", Name: "生命", Type: "string"}},
		{{Scope: "actor", Name: "天气", Type: "enum", Options: []string{"晴", "晴"}}},
		{{Scope: "other", Name: "天气", Type: "string"}},
	} {
		if err := (StateSchema{Fields: fields}).Validate(); err == nil {
			t.Errorf("accepted invalid fields: %+v", fields)
		}
	}
}
