package studio

import (
	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"strings"
	"testing"
)

func TestNarrativeOpening(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"plain", "清晨，钟声穿过王城。", "清晨，钟声穿过王城。"},
		{"html", "<!doctype html><html><body>选择职业<button>骑士</button></body></html>", ""},
		{"script", "<script>boot()</script>选择职业", ""},
		{"custom", "<customized>请先选择职业</customized>", ""},
		{"title", "【首页】", ""},
		{"fenced", "```html\n<div>菜单</div>\n```", ""},
		{"mixed", "<gametxt>少女推开门。<b>你好 &amp; 再见</b></gametxt><UpdateVariable>{\"day\":1}</UpdateVariable><StatusPlaceHolderImpl/>", "少女推开门。\n你好 & 再见"},
		{"runtime", "<!--备注-->雪落在旧路上。<JSONPatch>[]</JSONPatch><% state.hp=10 %><state>HP:10</state>", "雪落在旧路上。"},
		{"multiple", "<gametxt>第一段。</gametxt><gametxt>第二段。</gametxt>", "第一段。\n第二段。"},
		{"entities", "<p>&lt;script&gt;boot()&lt;/script&gt;正文</p>", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := narrativeOpening(tc.input); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	if got := narrativeOpening(strings.Repeat("雪", 4100)); len([]rune(got)) != 4000 {
		t.Fatal("opening budget not enforced")
	}
}

func TestCardOpeningsPreserveSourceAndStableIDs(t *testing.T) {
	char := sillytavern.Character{FirstMessage: "<!doctype html><html>首页</html>", AlternateGreetings: []string{"<customized>职业</customized>", "<gametxt>海风吹过码头。</gametxt><JSONPatch>[]</JSONPatch>", "雪落在北境。"}}
	choices := cardOpenings(char)
	if len(choices) != 2 || choices[0].ID != "alt-2" || choices[0].Content != "海风吹过码头。" || choices[1].ID != "alt-3" {
		t.Fatalf("bad choices: %#v", choices)
	}
	if !strings.Contains(char.FirstMessage, "<html>") || !strings.Contains(char.AlternateGreetings[1], "JSONPatch") {
		t.Fatal("source card changed")
	}
	if got := openingCharacter(char, "").FirstMessage; got != "海风吹过码头。" {
		t.Fatal(got)
	}
	if got := openingCharacter(char, "alt-3").FirstMessage; got != "雪落在北境。" {
		t.Fatal(got)
	}
}
