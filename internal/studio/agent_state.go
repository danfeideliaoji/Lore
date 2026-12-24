package studio

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

type stateAddress struct {
	Kind  string `json:"kind"`
	Key   string `json:"key,omitempty"`
	Actor string `json:"actor,omitempty"`
}
type agentStateCandidate struct {
	Change   storymemory.Change
	Evidence *string
}

func changeAddress(c storymemory.Change) stateAddress {
	return stateAddress{Kind: c.Kind, Key: c.Key, Actor: c.Actor}
}

func currentStateValue(state storymemory.State, c storymemory.Change) string {
	switch c.Kind {
	case "location":
		return state.Location
	case "inventory":
		return state.Inventory[c.Key]
	case "goal":
		return state.Goals[c.Key]
	case "relation":
		return state.Relations[c.Key]
	case "knowledge":
		return state.Knowledge[c.Actor][c.Key]
	case "world_field":
		return string(state.WorldFields[c.Key])
	case "actor_field":
		return string(state.ActorFields[c.Actor][c.Key])
	}
	return ""
}

func decodeStateCandidates(raw json.RawMessage, schema *storymemory.StateSchema) ([]agentStateCandidate, error) {
	var rows []json.RawMessage
	if err := decodeGenerationJSON(raw, &rows); err != nil || rows == nil || len(rows) > 32 {
		return nil, fmt.Errorf("expected an array of at most32 changes")
	}
	candidates := make([]agentStateCandidate, 0, len(rows))
	seen := map[stateAddress]bool{}
	for _, row := range rows {
		var wire struct {
			Kind     *string `json:"kind"`
			Key      string  `json:"key,omitempty"`
			Value    *string `json:"value"`
			Actor    string  `json:"actor,omitempty"`
			Evidence *string `json:"evidence,omitempty"`
		}
		if err := decodeGenerationJSON(row, &wire); err != nil {
			return nil, err
		}
		if wire.Kind == nil || wire.Value == nil {
			return nil, fmt.Errorf("kind and value are required")
		}
		change := storymemory.Change{Kind: *wire.Kind, Key: wire.Key, Value: *wire.Value, Actor: wire.Actor}
		if change.Kind == "knowledge" {
			return nil, fmt.Errorf("knowledge state is no longer maintained; omit this change")
		}
		// Empty state validates shape without prematurely imposing the live state's
		// capacity on a batch that can contain both additions and deletions.
		if _, err := storymemory.ApplyChanges(storymemory.State{Schema: schema}, []storymemory.Change{change}); err != nil {
			return nil, err
		}
		address := changeAddress(change)
		if seen[address] {
			return nil, fmt.Errorf("duplicate state address in submission")
		}
		seen[address] = true
		candidates = append(candidates, agentStateCandidate{Change: change, Evidence: wire.Evidence})
	}
	return candidates, nil
}

// Patches preserve omitted proposals. Nothing mutates the journal or live state.
func (d *agentDraft) mergeStateChanges(raw json.RawMessage) ([]storymemory.Change, error) {
	incoming, err := decodeStateCandidates(raw, d.state.Schema)
	if err != nil {
		return nil, err
	}
	merged := append([]agentStateCandidate(nil), d.stateCandidates...)
	indices := map[stateAddress]int{}
	for i, c := range merged {
		indices[changeAddress(c.Change)] = i
	}
	noOp := false
	for _, candidate := range incoming {
		address := changeAddress(candidate.Change)
		if currentStateValue(d.state, candidate.Change) == candidate.Change.Value {
			// Do not erase an existing effective proposal by "repairing" it to old state.
			noOp = true
			continue
		}
		if i, exists := indices[address]; exists {
			merged[i] = candidate
		} else {
			if len(merged) == 32 {
				return nil, fmt.Errorf("state draft exceeds32 distinct change addresses")
			}
			indices[address] = len(merged)
			merged = append(merged, candidate)
		}
	}
	d.stateCandidates = merged
	if noOp {
		return nil, fmt.Errorf("same-value or nonexistent deletion is not a change; omit initial no-ops; retained effective proposals cannot be reverted to old values")
	}
	changes := make([]storymemory.Change, 0, len(merged))
	for _, candidate := range merged {
		changes = append(changes, candidate.Change)
	}
	if err := validateStateChanges(d.state, changes); err != nil {
		return nil, err
	}
	issues := []string{}
	for i, candidate := range merged {
		if (candidate.Change.Kind == "world_field" || candidate.Change.Kind == "actor_field") && candidate.Evidence == nil {
			issues = append(issues, fmt.Sprintf("change%d requires exact prose evidence", i))
			continue
		}
		if candidate.Evidence != nil {
			quote := *candidate.Evidence
			if !utf8.ValidString(quote) || strings.TrimSpace(quote) == "" || utf8.RuneCountInString(quote) > 240 || !strings.Contains(d.narrative, quote) {
				issues = append(issues, fmt.Sprintf("change%d evidence must be an exact consecutive1..240-character quotation from the retained prose", i))
			}
		} else if err := sourceConflict(d.narrative, []storymemory.Change{candidate.Change}); err != nil {
			issues = append(issues, fmt.Sprintf("change%d: %v; add evidence quoting the original prose when using canonical state names", i, err))
		}
		if len(issues) == 4 {
			break
		}
	}
	if len(issues) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(issues, "; "))
	}
	return changes, nil
}
