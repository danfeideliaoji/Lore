package studio

import (
	"encoding/json"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"os"
	"strings"
	"testing"
)

func TestAgentPlanLiveRepairAllowsEmptyAcceptedStateAcknowledgement(t *testing.T) {
	data, err := os.ReadFile("testdata/plan-repair-empty-state.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		State                            storymemory.State
		Plan, Narrative, Initial, Repair string
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	var initial map[string]json.RawMessage
	if err := json.Unmarshal([]byte(fixture.Initial), &initial); err != nil {
		t.Fatal(err)
	}
	initial["state_changes"] = json.RawMessage(`[]`)
	encoded, _ := json.Marshal(initial)
	d := agentDraft{state: fixture.State, plan: fixture.Plan, narrative: fixture.Narrative, planning: true}
	if receipt := d.submit(string(encoded)); receipt.Ready || !d.stateAccepted || len(d.changes) != 0 {
		t.Fatalf("expected independent state acceptance and rejected plan: %+v", receipt)
	}
	if receipt := d.submit(fixture.Repair); !receipt.Ready || len(d.changes) != 0 {
		t.Fatalf("empty acknowledgement blocked valid plan repair or erased accepted changes: %+v", receipt)
	}
	if fixture.State.Knowledge["林舟"]["潮洞验潮规则"] != "" {
		t.Fatal("run-local repair mutated committed source state")
	}
	for _, bad := range []string{`null`, `[{}]`, `[{"kind":"knowledge","actor":"林舟","key":"潮洞验潮规则","value":"改写"}]`} {
		if receipt := d.submit(`{"state_changes":` + bad + `}`); receipt.Ready {
			t.Fatalf("accepted state module was editable through %s", bad)
		}
	}
}

func TestAgentPlanRetainsAcceptedSectionsDuringRepair(t *testing.T) {
	d := agentDraft{planning: true, plan: "## 近期安排\n等待。\n\n## 线索\n旧线索。", state: storymemory.State{}, narrative: "旅人在桥头等待。"}
	r := d.submit(`{"state_changes":[],"plan_update":{"mode":"replace_sections","sections":[{"heading":"近期安排","markdown":"调查城门。"},{"heading":"不存在","markdown":"修正"}]}}`)
	if r.Ready || !d.stateAccepted || len(r.RetrySections) != 1 || r.RetrySections[0] != "不存在" || !strings.Contains(d.plan, "调查城门") {
		t.Fatalf("lost independent acceptance: %+v", r)
	}
	r = d.submit(`{"plan_update":{"mode":"replace_sections","sections":[{"heading":"线索","markdown":"追查铜钥匙。"}]}}`)
	if !r.Ready || !strings.Contains(d.plan, "调查城门") || !strings.Contains(d.plan, "追查铜钥匙") {
		t.Fatalf("repair failed: %+v plan=%s", r, d.plan)
	}
}

func TestAgentPlanMarkdownStructureAndCapacity(t *testing.T) {
	current := "## 线索\n保留。\n\n```md\n## 代码块内非标题\n```\n\n## 近期安排\n等待。"
	for _, update := range []agentPlanUpdate{
		{Mode: "replace_document", Markdown: strings.Repeat("字", storymemory.MaxPlanBytes)},
		{Mode: "replace_document", Markdown: "## 重复\na\n## 重复\nb"},
		{Mode: "replace_sections", Sections: []TurnPlanSectionUpdate{{Heading: "代码块内非标题", Markdown: "不能修改"}}},
		{Mode: "replace_sections", Sections: []TurnPlanSectionUpdate{{Heading: "线索", Markdown: "## 新标题\n不能更改结构"}}},
		{Mode: "replace_sections", Sections: []TurnPlanSectionUpdate{{Heading: "线索", Markdown: "a"}, {Heading: "线索", Markdown: "b"}}},
	} {
		if _, _, err := applyAgentPlan(current, update); err == nil {
			t.Fatalf("accepted invalid plan: %+v", update)
		}
	}
	doc, _, err := applyAgentPlan(current, agentPlanUpdate{Mode: "replace_sections", Sections: []TurnPlanSectionUpdate{{Heading: "近期安排", Markdown: "调查。"}}})
	if err != nil || !strings.Contains(doc, "## 代码块内非标题") || !strings.Contains(doc, "调查。") {
		t.Fatal(doc, err)
	}
}
