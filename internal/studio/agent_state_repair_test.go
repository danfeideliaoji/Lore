package studio

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

func TestStateRepairLiveReturnCannotDropTransferAndGoal(t *testing.T) {
	data, err := os.ReadFile("testdata/return-lamp-repair.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		State                       storymemory.State
		Narrative, Initial, Dropped string
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	d := agentDraft{state: fixture.State, narrative: fixture.Narrative, planning: true}
	if r := d.submit(fixture.Initial); r.Ready {
		t.Fatal("initial source mismatch should require repair")
	}
	if r := d.submit(fixture.Dropped); r.Ready || d.stateAccepted {
		t.Fatal("dropping rejected transfer/goal silently accepted inconsistent turn")
	}
	if fixture.State.Inventory["黄铜壳的普通检修灯"] != "林舟" || fixture.State.Goals["归还检修灯"] == "" {
		t.Fatal("draft changed source snapshot")
	}
}

func TestStateRepairCanonicalFieldsCanCiteOriginalProse(t *testing.T) {
	state := storymemory.State{Inventory: map[string]string{"黄铜壳的普通检修灯": "林舟"}, Goals: map[string]string{"归还检修灯": "今晚归还"}}
	prose := "林舟把检修灯交给秦禾。秦禾接过灯说：“收到了，今晚借灯的约定已经履行。”"
	d := agentDraft{state: state, narrative: prose}
	first := `{"state_changes":[{"kind":"inventory","key":"黄铜壳的普通检修灯","value":"秦禾"},{"kind":"goal","key":"归还检修灯","value":""}]}`
	if d.submit(first).Ready {
		t.Fatal("legacy literal mismatch should not pass without evidence")
	}
	repair := `{"state_changes":[{"kind":"inventory","key":"黄铜壳的普通检修灯","value":"秦禾","evidence":"林舟把检修灯交给秦禾。"},{"kind":"goal","key":"归还检修灯","value":"","evidence":"秦禾接过灯说：“收到了，今晚借灯的约定已经履行。”"}]}`
	if r := d.submit(repair); !r.Ready {
		t.Fatalf("valid original quotations did not repair: %+v", r)
	}
	after, err := storymemory.ApplyChanges(state, d.changes)
	if err != nil || after.Inventory["黄铜壳的普通检修灯"] != "秦禾" || after.Goals["归还检修灯"] != "" {
		t.Fatalf("return did not update holder and obligation: %+v %v", after, err)
	}
	wire, _ := json.Marshal(d.changes)
	if strings.Contains(string(wire), "evidence") {
		t.Fatal("model evidence leaked into canonical state schema")
	}
}

func TestStateRepairKeepsOmittedValidProposals(t *testing.T) {
	d := agentDraft{state: storymemory.State{Inventory: map[string]string{"银铃": "甲"}, Goals: map[string]string{"旧归还约定": "明日归还"}}, narrative: "银铃由乙保管。甲确认归还约定已经履行。"}
	if d.submit(`{"state_changes":[{"kind":"inventory","key":"银铃","value":"乙"},{"kind":"goal","key":"旧归还约定","value":""}]}`).Ready {
		t.Fatal("missing deletion source accepted")
	}
	if r := d.submit(`{"state_changes":[{"kind":"goal","key":"旧归还约定","value":"","evidence":"甲确认归还约定已经履行。"}]}`); !r.Ready || len(d.changes) != 2 {
		t.Fatalf("omitted valid inventory delta was discarded: %+v %+v", r, d.changes)
	}
}

func TestStateRepairNoOpDoesNotBecomeAnUnclearableProposal(t *testing.T) {
	d := agentDraft{state: storymemory.State{Location: "码头", Inventory: map[string]string{"银铃": "甲"}}, narrative: "银铃由乙保管。"}
	if d.submit(`{"state_changes":[{"kind":"location","value":"码头"},{"kind":"inventory","key":"银铃","value":"乙"}]}`).Ready {
		t.Fatal("no-op should get a diagnostic")
	}
	if r := d.submit(`{"state_changes":[]}`); !r.Ready || len(d.changes) != 1 || d.changes[0].Value != "乙" {
		t.Fatalf("no-op blocked repair or valid transfer vanished: %+v %+v", r, d.changes)
	}
}

func TestStateRepairCannotClearPendingByRevertingToOldValue(t *testing.T) {
	d := agentDraft{state: storymemory.State{Inventory: map[string]string{"银铃": "甲"}}, narrative: "甲站在桥上等待。"}
	if d.submit(`{"state_changes":[{"kind":"inventory","key":"银铃","value":"乙"}]}`).Ready {
		t.Fatal("ungrounded transfer accepted")
	}
	if d.submit(`{"state_changes":[{"kind":"inventory","key":"银铃","value":"甲"}]}`).Ready {
		t.Fatal("reversion accepted")
	}
	if d.submit(`{"state_changes":[]}`).Ready {
		t.Fatal("reversion cleared pending proposal")
	}
}

func TestStateEvidenceMustBeBoundedOriginalTextAndCannotForgeFields(t *testing.T) {
	for _, extra := range []string{
		`"evidence":"并没有写过的归还。"`,
		`"evidence":""`,
		`"evidence":"` + strings.Repeat("字", 241) + `"`,
		`"evidence":"银铃由乙保管。","source_turn":0`,
	} {
		d := agentDraft{state: storymemory.State{Inventory: map[string]string{"银铃": "甲"}}, narrative: "银铃由乙保管。" + strings.Repeat("字", 241)}
		args := `{"state_changes":[{"kind":"inventory","key":"银铃","value":"乙",` + extra + `}]}`
		if r := d.submit(args); r.Ready {
			t.Fatalf("invalid evidence/fields accepted: %s", extra)
		}
	}
}

func TestStateRepairBoundsAccumulatedDraftAcrossCalls(t *testing.T) {
	d := agentDraft{narrative: "角色站在桥上。"}
	rows := make([]map[string]string, 32)
	for i := range rows {
		rows[i] = map[string]string{"kind": "goal", "key": fmt.Sprintf("线索%d", i), "value": "未出现在正文的事实"}
	}
	first, _ := json.Marshal(map[string]any{"state_changes": rows})
	receipt := d.submit(string(first))
	if receipt.Ready || len(receipt.PendingStateChanges) != 32 {
		t.Fatal("initial rejected proposals not retained")
	}
	extra := d.submit(`{"state_changes":[{"kind":"goal","key":"新第33项","value":"角色站在桥上"}]}`)
	if extra.Ready || len(d.stateCandidates) != 32 {
		t.Fatal("draft capacity is per call rather than per turn")
	}
	if d.submit(`{"state_changes":[]}`).Ready {
		t.Fatal("capacity failure erased pending draft")
	}
}
