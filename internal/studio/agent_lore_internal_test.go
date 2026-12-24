package studio

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
)

func TestAgentLoreSnapshotBoundaries(t *testing.T) {
	off := false
	entries := []sillytavern.BookEntry{{Name: "同名", Content: "甲"}, {Name: "同名", Content: "乙"}, {Name: "禁用", Content: "秘密", Enabled: &off}, {Name: "尾页", Keys: []string{"海风"}, Content: "只在正文出现的线索"}}
	l := newAgentLore(entries)
	check := func(name, args string) loreToolResult { t.Helper(); return l.execute(context.Background(), name, args) }
	if r := check("read_lore_items", `{"names":["同名"]}`); r.OK || len(r.Ambiguous) != 1 || len(r.Items) != 0 {
		t.Fatalf("ambiguous name silently selected: %+v", r)
	}
	if r := check("read_lore_items", `{"ids":["entry-000003"]}`); r.OK || len(r.Items) != 0 {
		t.Fatal("disabled entry readable")
	}
	r := check("list_lore_items", `{"limit":1,"offset":1}`)
	if !r.OK || r.Total != 3 || len(r.Items) != 1 || r.Items[0].Content != "" || r.NextOffset == nil || *r.NextOffset != 2 {
		t.Fatalf("catalog paging broken: %+v", r)
	}
	r = check("read_lore_items", `{"ids":["entry-000001","missing"]}`)
	if !r.OK || len(r.Items) != 1 || len(r.Missing) != 1 || r.Items[0].Content != "甲" {
		t.Fatalf("partial read broken: %+v", r)
	}
	r = check("list_lore_items", `{"keywords":["海风","线索"],"match":"all","detail":"full"}`)
	if !r.OK || len(r.Items) != 1 || r.Items[0].Name != "尾页" {
		t.Fatalf("key/body search broken: %+v", r)
	}
	for _, args := range []string{`{"detail":"full"}`, `{"offset":-1}`, `{"limit":21}`, `{"keywords":[""]}`, `{"match":"other"}`, `{"keywords":["线索"],"detail":"bad"}`} {
		if r := check("list_lore_items", args); r.OK {
			t.Fatalf("accepted invalid list: %s", args)
		}
	}
	for _, args := range []string{`{}`, `null`, `{"ids":["entry-000001"],"names":["同名"]}`, `{"ids":["entry-000001"],"offset":-1}`, `{"names":["同名"],"length":6001}`} {
		if r := check("read_lore_items", args); r.OK {
			t.Fatalf("accepted invalid read: %s", args)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if l.execute(ctx, "list_lore_items", `{}`).OK {
		t.Fatal("cancelled read executed")
	}
}

func TestAgentLoreLongBodyPagesAndBoundedResults(t *testing.T) {
	content := strings.Repeat("文\"\n<", 4000) + "尾部"
	l := newAgentLore([]sillytavern.BookEntry{{Name: "长篇", Content: content}})
	offset := 0
	var body strings.Builder
	for i := 0; i < 8; i++ {
		args, _ := json.Marshal(map[string]any{"names": []string{"长篇"}, "offset": offset})
		r := l.execute(context.Background(), "read_lore_items", string(args))
		if !r.OK || len(r.Items) != 1 {
			t.Fatalf("paging failed: %+v", r)
		}
		wire, _ := json.Marshal(r)
		if utf8.RuneCount(wire) > 12000 || !utf8.Valid(wire) || !json.Valid(wire) {
			t.Fatal("tool projection exceeds limit or corrupts JSON")
		}
		item := r.Items[0]
		body.WriteString(item.Content)
		if item.Offset != offset || item.TotalRunes != utf8.RuneCountInString(content) {
			t.Fatal("incorrect Unicode range")
		}
		if item.NextOffset == nil {
			break
		}
		if !item.Truncated || *item.NextOffset <= offset {
			t.Fatal("paging made no progress")
		}
		offset = *item.NextOffset
	}
	if body.String() != content {
		t.Fatal("full body cannot be read via pages")
	}
	for i := 0; i < 10; i++ {
		r := l.execute(context.Background(), "read_lore_items", `{"names":["长篇"]}`)
		if !r.OK {
			if l.bodyRunes != 20000 {
				t.Fatalf("budget failed early: %d", l.bodyRunes)
			}
			return
		}
	}
	t.Fatal("total body budget can be exceeded")
}

func TestAgentLoreCatalogIsBoundedAndDoesNotLoadBodies(t *testing.T) {
	entries := make([]sillytavern.BookEntry, 60)
	for i := range entries {
		entries[i] = sillytavern.BookEntry{Name: strings.Repeat("名", 200), Content: "body-secret"}
	}
	l := newAgentLore(entries)
	catalog := l.catalog()
	if utf8.RuneCountInString(catalog) > 4000 || strings.Contains(catalog, "body-secret") || len(l.reads) != 0 || !strings.Contains(catalog, "list_lore_items") {
		t.Fatal("catalog budget/grounding boundary broken")
	}
}

func TestAgentLoreSnapshotOwnsKeysAndCatalogCanAlwaysAdvance(t *testing.T) {
	entries := []sillytavern.BookEntry{{Name: " 独特名称 ", Keys: []string{"original-key"}, Content: "完整正文"}}
	l := newAgentLore(entries)
	entries[0].Keys[0] = "mutated-key"
	if strings.Contains(l.catalog(), "mutated-key") {
		t.Fatal("snapshot aliases mutable source keys")
	}
	r := l.execute(context.Background(), "read_lore_items", `{"names":["独特名称"]}`)
	if !r.OK {
		t.Fatalf("trimmed unique name not readable: %+v", r)
	}
	for _, args := range []string{`{"ids":["entry-000001"],"offset":100}`, `{"ids":["entry-000001"],"offset":9223372036854775807}`} {
		if r := l.execute(context.Background(), "read_lore_items", args); r.OK {
			t.Fatal("invalid rune offset accepted")
		}
	}
}

func TestAgentLoreEmptyBodyAndEndOffsetAreDistinct(t *testing.T) {
	l := newAgentLore([]sillytavern.BookEntry{{Name: "空条目"}, {Name: "正文", Content: "完整"}})
	empty := l.execute(context.Background(), "read_lore_items", `{"names":["空条目"]}`)
	if !empty.OK || empty.Items[0].TotalRunes != 0 || empty.Items[0].Truncated {
		t.Fatal("empty body not represented accurately")
	}
	if r := l.execute(context.Background(), "read_lore_items", `{"names":["正文"],"offset":2}`); r.OK {
		t.Fatal("end offset was misrepresented as an empty body")
	}
}
