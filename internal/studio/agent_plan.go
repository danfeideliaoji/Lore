// Adapted from Denova's branch-plan update contract (Apache-2.0).
// See third_party/denova/NOTICE.md for upstream attribution and local changes.
package studio

import (
	"fmt"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"strings"
	"unicode/utf8"
)

const maxBranchPlanBytes = storymemory.MaxPlanBytes

type TurnPlanSectionUpdate struct {
	Heading     string `json:"heading"`
	Markdown    string `json:"markdown"`
	sourceIndex *int
}

type agentPlanUpdate struct {
	Mode     string                  `json:"mode"`
	Markdown string                  `json:"markdown,omitempty"`
	Sections []TurnPlanSectionUpdate `json:"sections,omitempty"`
}

func normalizeBranchPlanMarkdown(value string) string {
	return strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n"))
}

func validateBranchPlanMarkdown(value string) error {
	if !utf8.ValidString(value) || strings.TrimSpace(value) == "" || len(value) > maxBranchPlanBytes {
		return fmt.Errorf("plan must contain 1 to %d UTF-8 bytes", maxBranchPlanBytes)
	}
	return nil
}

func applyAgentPlan(current string, update agentPlanUpdate) (string, []string, error) {
	switch update.Mode {
	case "replace_document":
		if update.Sections != nil {
			return current, nil, fmt.Errorf("replace_document does not accept sections")
		}
		doc := normalizeBranchPlanMarkdown(update.Markdown)
		if err := validateBranchPlanMarkdown(doc); err != nil {
			return current, nil, err
		}
		if _, err := parseBranchPlanSections(doc); err != nil {
			return current, nil, err
		}
		return doc, nil, nil
	case "replace_sections":
		if update.Markdown != "" || len(update.Sections) == 0 || len(update.Sections) > 32 {
			return current, nil, fmt.Errorf("replace_sections requires 1 to 32 sections and no document")
		}
		doc, _, rejected, err := applyBranchPlanSectionUpdates(current, update.Sections)
		if err != nil {
			return current, nil, err
		}
		retry := []string{}
		for _, rejection := range rejected {
			retry = append(retry, rejection.Heading)
		}
		if len(rejected) > 0 {
			return doc, retry, fmt.Errorf("plan sections rejected: %s", rejected[0].Message)
		}
		return doc, nil, nil
	default:
		return current, nil, fmt.Errorf("plan_update.mode must be replace_document or replace_sections")
	}
}
