package studio

import (
	"strings"
	"testing"
)

func TestNewTurnRejectsKnowledgeChanges(t *testing.T) {
	d := agentDraft{narrative: "甲看见了灯。"}
	r := d.submit(`{"state_changes":[{"kind":"knowledge","actor":"甲","key":"灯","value":"甲看见了灯。"}]}`)
	if r.Ready || !strings.Contains(strings.Join(r.Diagnostics, " "), "no longer maintained") {
		t.Fatalf("accepted retired knowledge: %+v", r)
	}
	if r = d.submit(`{"state_changes":[]}`); !r.Ready {
		t.Fatalf("cannot submit without knowledge: %+v", r)
	}
}
