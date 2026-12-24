package storymemory

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// clone isolates all nested maps, raw JSON and slices crossing the Store boundary.
func clone[T any](value T) T {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	} // All stored values have already passed JSON validation.
	var result T
	if err := json.Unmarshal(data, &result); err != nil {
		panic(err)
	}
	return result
}

func validText(s string, max int) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= max
}

// ValidRoleplayCharacter accepts a normalized role name or the empty world perspective.
func ValidRoleplayCharacter(name string) bool {
	return name == "" || (validText(name, 512) && strings.TrimSpace(name) == name && strings.IndexFunc(name, unicode.IsControl) == -1)
}

// ApplyChanges validates the entire candidate before exposing any state modification.
// Knowledge is explicitly scoped by actor; no knowledge is propagated to other actors.
func ApplyChanges(state State, changes []Change) (State, error) {
	if len(changes) > 32 {
		return State{}, fmt.Errorf("too many state changes")
	}
	next := clone(state)
	if next.Inventory == nil {
		next.Inventory = map[string]string{}
	}
	if next.Relations == nil {
		next.Relations = map[string]string{}
	}
	if next.Goals == nil {
		next.Goals = map[string]string{}
	}
	if next.Knowledge == nil {
		next.Knowledge = map[string]map[string]string{}
	}
	if next.SourceTurns == nil {
		next.SourceTurns = map[string]int{}
	}
	for _, c := range changes {
		if !utf8.ValidString(c.Value) || utf8.RuneCountInString(c.Value) > 512 || c.SourceTurn < 0 {
			return State{}, fmt.Errorf("invalid state value or source")
		}
		// Provenance keys are encoded tuples, so punctuation in names cannot collide.
		source, _ := json.Marshal([]string{c.Kind, c.Actor, c.Key})
		var target map[string]string
		switch c.Kind {
		case "location":
			if c.Key != "" || c.Actor != "" || !validText(c.Value, 512) {
				return State{}, fmt.Errorf("invalid location")
			}
			next.Location = c.Value
		case "inventory", "relation", "goal":
			if !validText(c.Key, 80) || c.Actor != "" {
				return State{}, fmt.Errorf("invalid state key")
			}
			switch c.Kind {
			case "inventory":
				target = next.Inventory
			case "relation":
				target = next.Relations
			case "goal":
				target = next.Goals
			}
		case "knowledge":
			if !validText(c.Key, 80) || !validText(c.Actor, 80) {
				return State{}, fmt.Errorf("knowledge requires actor and key")
			}
			target = next.Knowledge[c.Actor]
			if target == nil {
				target = map[string]string{}
				next.Knowledge[c.Actor] = target
			}
		case "world_field", "actor_field":
			if next.Schema == nil || !validText(c.Key, 80) || (c.Kind == "world_field" && c.Actor != "") || (c.Kind == "actor_field" && !validText(c.Actor, 80)) {
				return State{}, fmt.Errorf("invalid custom state address")
			}
			scope := "world"
			if c.Kind == "actor_field" {
				scope = "actor"
			}
			if c.Value != "" {
				if err := next.Schema.ValidateValue(scope, c.Key, json.RawMessage(c.Value)); err != nil {
					return State{}, err
				}
			} else {
				found := false
				for _, f := range next.Schema.Fields {
					if f.Scope == scope && f.Name == c.Key {
						found = true
						break
					}
				}
				if !found {
					return State{}, fmt.Errorf("unknown custom state field")
				}
			}
			if c.Kind == "world_field" {
				if next.WorldFields == nil {
					next.WorldFields = map[string]json.RawMessage{}
				}
				if c.Value == "" {
					delete(next.WorldFields, c.Key)
				} else {
					next.WorldFields[c.Key] = json.RawMessage(c.Value)
				}
			} else {
				if next.ActorFields == nil {
					next.ActorFields = map[string]map[string]json.RawMessage{}
				}
				if next.ActorFields[c.Actor] == nil {
					next.ActorFields[c.Actor] = map[string]json.RawMessage{}
				}
				if c.Value == "" {
					delete(next.ActorFields[c.Actor], c.Key)
				} else {
					next.ActorFields[c.Actor][c.Key] = json.RawMessage(c.Value)
				}
				if len(next.ActorFields[c.Actor]) == 0 {
					delete(next.ActorFields, c.Actor)
				}
			}
		default:
			return State{}, fmt.Errorf("unknown state kind %q", c.Kind)
		}
		if target != nil {
			if c.Value == "" {
				delete(target, c.Key)
			} else {
				target[c.Key] = c.Value
			}
		}
		if c.Value == "" {
			delete(next.SourceTurns, string(source))
		} else {
			next.SourceTurns[string(source)] = c.SourceTurn
		}
		if c.Kind == "knowledge" && len(target) == 0 {
			delete(next.Knowledge, c.Actor)
		}
	}
	count := len(next.Inventory) + len(next.Relations) + len(next.Goals)
	count += len(next.WorldFields)
	for _, fields := range next.ActorFields {
		count += len(fields)
	}
	for _, known := range next.Knowledge {
		count += len(known)
	}
	data, err := json.Marshal(next)
	if err != nil || count > 128 || len(data) > MaxStateBytes {
		return State{}, fmt.Errorf("state capacity exceeded")
	}
	return next, nil
}
