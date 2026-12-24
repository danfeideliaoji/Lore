package studio

import (
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"testing"
)

func TestAgentTypedStateRequiresSchemaAndEvidence(t *testing.T) {
	schema := &storymemory.StateSchema{Fields: []storymemory.StateField{{Scope: "actor", Name: "体力", Type: "number"}}}
	d := agentDraft{state: storymemory.State{Schema: schema}, narrative: "柳寒衣走完山路，体力降到八十。"}
	first := d.submit(`{"state_changes":[{"kind":"actor_field","actor":"柳寒衣","key":"体力","value":"80"}]}`)
	if first.Ready {
		t.Fatal("accepted without evidence")
	}
	repair := d.submit(`{"state_changes":[{"kind":"actor_field","actor":"柳寒衣","key":"体力","value":"80","evidence":"体力降到八十"}]}`)
	if !repair.Ready || len(d.changes) != 1 {
		t.Fatalf("repair: %+v", repair)
	}
	bad := agentDraft{state: storymemory.State{Schema: schema}, narrative: "柳寒衣走路。"}
	if bad.submit(`{"state_changes":[{"kind":"actor_field","actor":"柳寒衣","key":"体力","value":"\"坏\"","evidence":"柳寒衣走路。"}]}`).Ready {
		t.Fatal("accepted invalid value")
	}
}
