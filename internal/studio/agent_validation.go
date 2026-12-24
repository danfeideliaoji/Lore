package studio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"io"
	"strings"
	"unicode/utf8"
)

func decodeGenerationJSON(data []byte, value any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("模型需输出单个 JSON 值")
	}
	return nil
}

func validGeneratedNarrative(text string) bool {
	return utf8.ValidString(text) && strings.TrimSpace(text) != "" && utf8.RuneCountInString(text) <= storymemory.MaxNarrativeRunes
}

// New proposals must change each state address at most once. Journal replay
// deliberately retains historical ApplyChanges semantics.
func validateStateChanges(state storymemory.State, changes []storymemory.Change) error {
	if _, err := storymemory.ApplyChanges(state, changes); err != nil {
		return err
	}
	seen := map[[3]string]bool{}
	for i, c := range changes {
		address := [3]string{c.Kind, c.Actor, c.Key}
		if seen[address] {
			return fmt.Errorf("state_changes[%d]重复修改同一字段；每轮每个字段只能有一项最终变化", i)
		}
		seen[address] = true
		var before string
		switch c.Kind {
		case "location":
			before = state.Location
		case "inventory":
			before = state.Inventory[c.Key]
		case "relation":
			before = state.Relations[c.Key]
		case "goal":
			before = state.Goals[c.Key]
		case "knowledge":
			before = state.Knowledge[c.Actor][c.Key]
		case "world_field":
			before = string(state.WorldFields[c.Key])
		case "actor_field":
			before = string(state.ActorFields[c.Actor][c.Key])
		}
		if before == c.Value {
			return fmt.Errorf("state_changes[%d]没有改变已有事实；不要重复旧值或删除不存在的字段，无实际变化用[]", i)
		}
	}
	return nil
}

// This checks only the existing necessary literal-source condition. It does
// not infer possession, causality, obligation direction, or who knows a fact.
func unsupportedChanges(narrative string, changes []storymemory.Change) []int {
	boundaries := make([]int, 0, len(narrative)+1)
	for offset := range narrative {
		boundaries = append(boundaries, offset)
	}
	boundaries = append(boundaries, len(narrative))
	unsupported := []int{}
	for index, change := range changes {
		anchors := []string{}
		if change.Value != "" {
			anchors = append(anchors, change.Value)
		}
		if change.Kind == "inventory" || change.Value == "" {
			anchors = append(anchors, change.Key)
		}
		if change.Kind == "knowledge" {
			anchors = append(anchors, change.Actor)
		}
		possible := len(anchors) > 0
		for _, anchor := range anchors {
			if anchor == "" || !strings.Contains(narrative, anchor) {
				possible = false
				break
			}
		}
		supported := false
		if possible {
			for start := 0; start+1 < len(boundaries); start++ {
				end := start + 240
				if end >= len(boundaries) {
					end = len(boundaries) - 1
				}
				window := narrative[boundaries[start]:boundaries[end]]
				all := true
				for _, anchor := range anchors {
					if !strings.Contains(window, anchor) {
						all = false
						break
					}
				}
				if all {
					supported = true
					break
				}
			}
		}
		if !supported {
			unsupported = append(unsupported, index)
		}
	}
	return unsupported
}

func sourceConflict(narrative string, changes []storymemory.Change) error {
	indices := unsupportedChanges(narrative, changes)
	if len(indices) == 0 {
		return nil
	}
	issues := []string{}
	for _, index := range indices {
		if len(issues) == 4 {
			break
		}
		change := changes[index]
		name := change.Key
		if name == "" {
			name = change.Kind
		}
		issues = append(issues, truncateRunes(fmt.Sprintf("变更%d（%s）缺少本轮240字符内的连续原文依据，无法同时覆盖完整新值、物品或知情主体；不得新增/删除无来源事实", index, name), 240))
	}
	return fmt.Errorf("%s", strings.Join(issues, "；"))
}
