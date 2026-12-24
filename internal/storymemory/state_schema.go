package storymemory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf8"
)

func (s *Store) UpdateStateSchema(ctx context.Context, expected uint64, schema StateSchema) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(ctx); err != nil {
		return err
	}
	return s.append(ctx, expected, event{Kind: "state_schema", StateSchema: &schema})
}

// StateSchema describes the story's configured world and actor fields.
type StateSchema struct {
	Fields []StateField `json:"fields"`
}

type StateField struct {
	Scope             string   `json:"scope"`
	Name              string   `json:"name"`
	Type              string   `json:"type"`
	Min               *float64 `json:"min,omitempty"`
	Max               *float64 `json:"max,omitempty"`
	Options           []string `json:"options,omitempty"`
	Description       string   `json:"description,omitempty"`
	UpdateInstruction string   `json:"update_instruction,omitempty"`
}

func (s StateSchema) Validate() error {
	if len(s.Fields) > 128 {
		return fmt.Errorf("too many state fields")
	}
	seen := make(map[[2]string]bool, len(s.Fields))
	for _, f := range s.Fields {
		if !utf8.ValidString(f.Description) || !utf8.ValidString(f.UpdateInstruction) || utf8.RuneCountInString(f.Description) > 1000 || utf8.RuneCountInString(f.UpdateInstruction) > 1000 {
			return fmt.Errorf("invalid field instructions")
		}
		if (f.Scope != "world" && f.Scope != "actor") || !validText(f.Name, 80) || f.Name != strings.TrimSpace(f.Name) {
			return fmt.Errorf("invalid state field scope or name")
		}
		key := [2]string{f.Scope, f.Name}
		if seen[key] {
			return fmt.Errorf("duplicate state field %q", f.Name)
		}
		seen[key] = true
		switch f.Type {
		case "string", "number", "bool", "enum", "object", "list":
		default:
			return fmt.Errorf("invalid state field type")
		}
		if (f.Min != nil || f.Max != nil) && f.Type != "number" {
			return fmt.Errorf("bounds require number")
		}
		if f.Min != nil && (math.IsNaN(*f.Min) || math.IsInf(*f.Min, 0)) {
			return fmt.Errorf("invalid minimum")
		}
		if f.Max != nil && (math.IsNaN(*f.Max) || math.IsInf(*f.Max, 0)) {
			return fmt.Errorf("invalid maximum")
		}
		if f.Min != nil && f.Max != nil && *f.Min > *f.Max {
			return fmt.Errorf("invalid number bounds")
		}
		if f.Type != "enum" && len(f.Options) != 0 {
			return fmt.Errorf("options require enum")
		}
		if f.Type == "enum" && (len(f.Options) == 0 || len(f.Options) > 64) {
			return fmt.Errorf("invalid enum options")
		}
		options := map[string]bool{}
		for _, option := range f.Options {
			if !validText(option, 80) || option != strings.TrimSpace(option) || options[option] {
				return fmt.Errorf("invalid enum option")
			}
			options[option] = true
		}
	}
	return nil
}

// ValidateValue requires a single bounded JSON value matching a defined field.
func (s StateSchema) ValidateValue(scope, name string, raw json.RawMessage) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if len(raw) == 0 || len(raw) > MaxStateBytes || !utf8.Valid(raw) {
		return fmt.Errorf("invalid state value size")
	}
	var value any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&value); err != nil {
		return fmt.Errorf("invalid state value: %w", err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("expected one state value")
	}
	for _, f := range s.Fields {
		if f.Scope != scope || f.Name != name {
			continue
		}
		switch f.Type {
		case "string":
			if _, ok := value.(string); ok {
				return nil
			}
		case "bool":
			if _, ok := value.(bool); ok {
				return nil
			}
		case "object":
			if _, ok := value.(map[string]any); ok {
				return nil
			}
		case "list":
			if _, ok := value.([]any); ok {
				return nil
			}
		case "enum":
			if v, ok := value.(string); ok {
				for _, option := range f.Options {
					if v == option {
						return nil
					}
				}
			}
		case "number":
			if n, ok := value.(json.Number); ok {
				v, err := n.Float64()
				if err == nil && !math.IsInf(v, 0) && (f.Min == nil || v >= *f.Min) && (f.Max == nil || v <= *f.Max) {
					return nil
				}
			}
		}
		return fmt.Errorf("invalid value for state field %q", name)
	}
	return fmt.Errorf("unknown state field %q", name)
}
