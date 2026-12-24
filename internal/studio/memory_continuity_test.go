package studio

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

func TestMemoryContextExplainsKnowledgeUpdatesAndBeliefBoundary(t *testing.T) {
	data, err := os.ReadFile("testdata/memory-continuity.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		BorrowKnowledge string `json:"borrow_knowledge"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	snap := storymemory.Snapshot{State: storymemory.State{
		Inventory: map[string]string{"手电": "沈砚"},
		Knowledge: map[string]map[string]string{"林舟": {"检修灯借用约定": fixture.BorrowKnowledge}},
	}}
	before, _ := json.Marshal(snap)
	messages, budget := assembleMemoryContext(sillytavern.Character{Name: "沈砚"}, nil, 0, snap, "核对已归还的检修灯")
	prompt := messages[0].Content
	for _, rule := range []string{"【记忆使用约定】", "人物只能依据实际获知的信息行动", "物品清单", "不要提交 knowledge 状态"} {
		if !strings.Contains(prompt, rule) {
			t.Errorf("request omitted continuity rule %q", rule)
		}
	}
	if !strings.Contains(prompt, fixture.BorrowKnowledge) {
		t.Fatal("context silently rewrote committed knowledge")
	}
	after, _ := json.Marshal(snap)
	if string(before) != string(after) {
		t.Fatal("context assembly changed source state")
	}
	if budget.SystemPromptRunes != utf8.RuneCountInString(prompt) || budget.TotalRunes != budget.SystemPromptRunes+budget.ActionRunes {
		t.Fatal("continuity instructions escaped context accounting")
	}
}

func TestSummaryRequestMarksOldCoverageBeforeNewTurns(t *testing.T) {
	data, err := os.ReadFile("testdata/memory-continuity.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		PreviousSummary storymemory.Summary `json:"previous_summary"`
		Turn2           Turn                `json:"turn_2"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	calls := 0
	client := summaryRecoveryClient(func(req ChatCompletionRequest) (string, string) {
		calls++
		var source struct {
			PreviousSummary            string              `json:"previous_summary"`
			PreviousSummaryCoveredTurn *int                `json:"previous_summary_covered_turn"`
			Turns                      []summaryTurnSource `json:"turns"`
		}
		if err := json.Unmarshal([]byte(req.Messages[1].Content), &source); err != nil {
			t.Fatal(err)
		}
		if source.PreviousSummaryCoveredTurn == nil || *source.PreviousSummaryCoveredTurn != 1 {
			t.Error("old summary has no explicit turn boundary")
		}
		if source.PreviousSummary != fixture.PreviousSummary.Text || len(source.Turns) != 1 || source.Turns[0].ID != 2 || source.Turns[0].Narrative != fixture.Turn2.ModelOutput {
			t.Error("summary source lost or replayed committed text")
		}
		for _, rule := range []string{"previous_summary_covered_turn", "按 id 递增", "先于", "当时"} {
			if !strings.Contains(req.Messages[0].Content, rule) {
				t.Errorf("summary request omitted chronology rule %q", rule)
			}
		}
		if strings.Contains(req.Messages[1].Content, "FUTURE_FACT_MUST_STAY_OUT") {
			t.Error("summary source leaked later state, plan, or diagnostics")
		}
		return "第1回合，两人走到修理棚附近。第2回合，两人进入茶馆打听见闻。", "stop"
	})
	s := NewService(LLMConfig{}, client)
	snap := storymemory.Snapshot{
		Summary: fixture.PreviousSummary,
		Turns:   []Turn{{ID: 1, ModelOutput: "ALREADY_COVERED_RAW"}, fixture.Turn2, {ID: 3, ModelOutput: "FUTURE_FACT_MUST_STAY_OUT"}},
		State:   storymemory.State{Location: "FUTURE_FACT_MUST_STAY_OUT"},
		Plan:    "FUTURE_FACT_MUST_STAY_OUT",
	}
	text, err := s.summarizeHistory(context.Background(), LLMConfig{APIBase: "http://model.invalid", Model: "m", APIKey: "synthetic"}, snap, 2)
	if err != nil || calls != 1 || !strings.HasPrefix(text, "第1回合") {
		t.Fatal(text, calls, err)
	}
}

func TestSummarySourceCoverageIncludesZeroAndPreservesSnapshot(t *testing.T) {
	for _, covered := range []int{0, 1} {
		snap := storymemory.Snapshot{
			Summary: storymemory.Summary{CoveredTurn: covered, Text: "旧格式摘要也可继续合并"},
			Turns:   []Turn{{ID: 1, ModelOutput: "首轮"}, {ID: 2, ModelOutput: "次轮"}},
		}
		before := snap
		source, err := buildSummarySource(snap, 2)
		if err != nil {
			t.Fatal(err)
		}
		wire, _ := json.Marshal(source)
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(wire, &fields)
		if string(fields["previous_summary_covered_turn"]) != strconv.Itoa(covered) {
			t.Errorf("coverage %d was missing from source %s", covered, wire)
		}
		if len(source.Turns) != 2-covered || !reflect.DeepEqual(before, snap) {
			t.Fatal("source changed snapshot or omitted new turns")
		}
	}
}
