package storymemory

import (
	"context"
	"database/sql"
	"errors"
	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"strings"
	"testing"
)

func startTestStory(t *testing.T, s *Store) {
	t.Helper()
	if err := s.Start(s.Snapshot().Revision, Session{StoryID: "story-1", FileName: "card.json", Card: sillytavern.ParseResult{Character: sillytavern.Character{Name: "柳寒衣"}, RawCard: []byte(`{"name":"柳寒衣"}`)}}); err != nil {
		t.Fatal(err)
	}
}

func TestJournalRecoveryIdempotencyAndState(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	startTestStory(t, s)
	turn := Turn{ID: 1, RequestID: "action-1", PlayerInput: "交钥匙", ModelOutput: "柳寒衣收下钥匙。", StateChanges: []Change{{Kind: "inventory", Key: "钥匙", Value: "柳寒衣"}}}
	rev := s.Snapshot().Revision
	if err = s.Commit(rev, turn); err != nil {
		t.Fatal(err)
	}
	if err = s.Commit(rev, turn); err != nil {
		t.Fatalf("exact retry: %v", err)
	}
	other := turn
	other.PlayerInput = "不同的行动"
	if err = s.Commit(s.Snapshot().Revision, other); !errors.Is(err, ErrConflict) {
		t.Fatalf("request conflict: %v", err)
	}
	if err = s.Summarize(s.Snapshot().Revision, 1, "已经把钥匙交给柳寒衣。"); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	snap := s.Snapshot()
	if len(snap.Turns) != 1 || snap.State.Inventory["钥匙"] != "柳寒衣" || snap.Summary.CoveredTurn != 1 || snap.Session.Card.Character.Name != "柳寒衣" {
		t.Fatalf("recovery: %+v", snap)
	}
	snap.State.Inventory["钥匙"] = "外部修改"
	if s.Snapshot().State.Inventory["钥匙"] != "柳寒衣" {
		t.Fatal("snapshot aliases internal state")
	}
	if err = s.Summarize(s.Snapshot().Revision, 2, "不存在的回合"); err == nil {
		t.Fatal("accepted coverage past history")
	}
}

func TestJournalLockAndRollback(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	startTestStory(t, s)
	if second, err := Open(root); err == nil {
		second.Close()
		t.Fatal("second writer accepted")
	}
	defer s.Close()
	if _, err = s.db.Exec("CREATE TEMP TRIGGER stop_write BEFORE INSERT ON story_events BEGIN SELECT RAISE(ABORT,'injected failure'); END"); err != nil {
		t.Fatal(err)
	}
	turn := Turn{ID: 1, RequestID: "retry", PlayerInput: "wait", ModelOutput: "done"}
	if err = s.Commit(1, turn); err == nil || s.Snapshot().Revision != 1 {
		t.Fatal("failed write was published")
	}
	if _, err = s.db.Exec("DROP TRIGGER stop_write"); err != nil {
		t.Fatal(err)
	}
	if err = s.Commit(1, turn); err != nil {
		t.Fatal("rollback did not restore head", err)
	}
	s.Close()
	snap, err := ReadSnapshot(root)
	if err != nil || len(snap.Turns) != 1 {
		t.Fatal("rollback and retry", err)
	}
}

func TestJournalRejectsCompleteCorruptionAndInvalidChanges(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	startTestStory(t, s)
	data := firstRecord(t, s)
	data = []byte(strings.Replace(string(data), "柳寒衣", "伪造人物", 1))
	if _, err = s.db.Exec("UPDATE story_events SET record=? WHERE sequence=1", data); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if reopened, err := Open(root); err == nil {
		reopened.Close()
		t.Fatal("accepted damaged record")
	}
	for _, change := range []Change{{Kind: "unknown", Value: "x"}, {Kind: "inventory", Value: "无键"}, {Kind: "knowledge", Key: "秘密", Value: "知道", Actor: ""}} {
		if _, err := ApplyChanges(State{}, []Change{change}); err == nil {
			t.Fatalf("accepted change %+v", change)
		}
	}
	state, err := ApplyChanges(State{}, []Change{{Kind: "knowledge", Actor: "主角", Key: "密道", Value: "入口在后山"}})
	if err != nil || state.Knowledge["主角"]["密道"] == "" || len(state.Knowledge["柳寒衣"]) != 0 {
		t.Fatal("knowledge leaked")
	}
}

func firstRecord(t *testing.T, s *Store) []byte {
	t.Helper()
	var data []byte
	if err := s.db.QueryRow("SELECT record FROM story_events WHERE sequence=1").Scan(&data); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestJournalLostCommitAcknowledgementIsUnknownAndReplayed(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	startTestStory(t, s)
	s.commit = func(tx *sql.Tx) error {
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return errors.New("lost commit acknowledgement")
	}
	turn := Turn{ID: 1, RequestID: "a", PlayerInput: "行动", ModelOutput: "完成"}
	if err = s.Commit(s.Snapshot().Revision, turn); !errors.Is(err, ErrCommitUnknown) {
		t.Fatalf("unknown result: %v", err)
	}
	if err = s.Commit(s.Snapshot().Revision, turn); !errors.Is(err, ErrCommitUnknown) {
		t.Fatalf("writer did not stop: %v", err)
	}
	if err = s.CheckWritable(context.Background()); !errors.Is(err, ErrCommitUnknown) {
		t.Fatalf("unknown writer health: %v", err)
	}
	s.Close()
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if len(s.Snapshot().Turns) != 1 {
		t.Fatal("did not reconcile complete written event")
	}
}

func TestJournalRejectsCancelledCommit(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	startTestStory(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = s.CommitContext(ctx, s.Snapshot().Revision, Turn{ID: 1, RequestID: "a", PlayerInput: "a", ModelOutput: "b"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(s.Snapshot().Turns) != 0 {
		t.Fatal("cancelled turn saved")
	}
}
