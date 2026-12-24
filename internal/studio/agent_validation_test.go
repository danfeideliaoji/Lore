package studio

import (
	"strings"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

func TestAgentStateDeltaRejectsNoOpsAndDuplicates(t *testing.T) {
	state, err := storymemory.ApplyChanges(storymemory.State{}, []storymemory.Change{
		{Kind: "inventory", Key: "银铃", Value: "甲"}, {Kind: "goal", Key: "约定", Value: "明日归还"},
		{Kind: "location", Value: "码头"}, {Kind: "relation", Key: "甲乙", Value: "旅伴"},
		{Kind: "knowledge", Actor: "甲", Key: "木箱", Value: "井底"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, changes := range [][]storymemory.Change{
		{{Kind: "inventory", Key: "银铃", Value: "甲"}}, {{Kind: "goal", Key: "约定", Value: "明日归还"}},
		{{Kind: "location", Value: "码头"}}, {{Kind: "relation", Key: "甲乙", Value: "旅伴"}},
		{{Kind: "knowledge", Actor: "甲", Key: "木箱", Value: "井底"}}, {{Kind: "goal", Key: "不存在", Value: ""}},
		{{Kind: "inventory", Key: "银铃", Value: "乙"}, {Kind: "inventory", Key: "银铃", Value: "丙"}},
	} {
		if err := validateStateChanges(state, changes); err == nil {
			t.Fatalf("accepted redundant delta: %+v", changes)
		}
	}
	if err := validateStateChanges(state, []storymemory.Change{{Kind: "inventory", Key: "银铃", Value: "乙"}}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentSourcesNeedOneContinuousWindow(t *testing.T) {
	change := storymemory.Change{Kind: "knowledge", Actor: "陈夏", Key: "罗盘", Value: "北岸渡口藏有罗盘"}
	for _, c := range []struct {
		prose string
		ok    bool
	}{
		{"陈夏得知北岸渡口藏有罗盘。", true},
		{"陈夏在渡口等待。", false},
		{"北岸渡口藏有罗盘。", false},
		{"陈夏" + strings.Repeat("🌙", 240) + "北岸渡口藏有罗盘。", false},
	} {
		if got := sourceConflict(c.prose, []storymemory.Change{change}) == nil; got != c.ok {
			t.Fatalf("source match=%v want=%v", got, c.ok)
		}
	}
	if err := sourceConflict("陈夏完成归还。", []storymemory.Change{{Kind: "goal", Key: "罗盘约定", Value: ""}}); err == nil {
		t.Fatal("deletion without source key accepted")
	}
}
