package worldbook_test

import (
	"context"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
	"testing"
)

func TestClonePreservesEditedBookAndIsolatesProjects(t *testing.T) {
	ctx := context.Background()
	src, _ := worldbook.NewStore(t.TempDir())
	dst, _ := worldbook.NewStore(t.TempDir())
	imported, err := src.ImportJSON(ctx, "book.json", []byte(`{"name":"设定","entries":[{"name":"门","keys":["门"],"content":"旧正文"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	e, err := src.ReadEntry(ctx, imported.BookID, 0)
	if err != nil {
		t.Fatal(err)
	}
	e.Content = "人工修改后的正文"
	if _, err = src.UpdateEntry(ctx, imported.BookID, 0, e.Revision, e.EntryFields); err != nil {
		t.Fatal(err)
	}
	if _, err = src.CloneTo(ctx, dst, imported.BookID); err != nil {
		t.Fatal(err)
	}
	copied, err := dst.ReadEntry(ctx, imported.BookID, 0)
	if err != nil || copied.Content != e.Content {
		t.Fatal("edited copy lost", err)
	}
	copied.Content = "作品内修改"
	if _, err = dst.UpdateEntry(ctx, imported.BookID, 0, copied.Revision, copied.EntryFields); err != nil {
		t.Fatal(err)
	}
	if _, err = src.CloneTo(ctx, dst, imported.BookID); err != nil {
		t.Fatal("repeat copy", err)
	}
	original, _ := src.ReadEntry(ctx, imported.BookID, 0)
	copied, _ = dst.ReadEntry(ctx, imported.BookID, 0)
	if original.Content != "人工修改后的正文" || copied.Content != "作品内修改" {
		t.Fatal("copy overwrote independent edits")
	}
}
