package storymemory

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The old signed bytes must stay identical: replay hashes decoded records again.
func TestAgentMetadataPreservesLegacyRecordHash(t *testing.T) {
	const legacy = `{"version":1,"sequence":2,"previous":"old-hash","event":{"kind":"turn","turn":{"id":1,"request_id":"legacy","player_input":"等待","model_output":"旅人等待。","matched_lore":null,"budget":{"system_prompt_runes":0,"character_runes":0,"character_truncated":false,"first_message_runes":0,"first_message_total_runes":0,"first_message_truncated":false,"lore_runes":0,"lore_entries_matched":0,"lore_entries_used":0,"lore_omitted_count":0,"history_turns":0,"history_runes":0,"action_runes":0,"total_runes":0}}}}`
	var old signedRecord
	if err := decodeStrict([]byte(legacy), &old); err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(old)
	if err != nil || string(wire) != legacy {
		t.Fatalf("legacy signed bytes changed: %s, %v", wire, err)
	}
	want := sha256.Sum256([]byte(legacy))
	if digest(old) != hex.EncodeToString(want[:]) {
		t.Fatal("optional agent metadata changed a legacy record hash")
	}
}

func TestAgentPreservesDirectorRecordSignedBytes(t *testing.T) {
	const legacy = `{"version":1,"sequence":2,"previous":"old-hash","event":{"kind":"turn","turn":{"id":1,"request_id":"legacy","player_input":"等待","model_output":"旅人等待。","matched_lore":null,"budget":{"system_prompt_runes":0,"character_runes":0,"character_truncated":false,"first_message_runes":0,"first_message_total_runes":0,"first_message_truncated":false,"lore_runes":0,"lore_entries_matched":0,"lore_entries_used":0,"lore_omitted_count":0,"history_turns":0,"history_runes":0,"director_plan_runes":27,"director_check_runes":39,"action_runes":0,"total_runes":0},"director":{"intent":"等待","goal":"回应","threads":["后山"],"checked":true,"revisions":0}}}}`
	var old signedRecord
	if err := decodeStrict([]byte(legacy), &old); err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(old)
	if err != nil || string(wire) != legacy {
		t.Fatalf("director archive bytes changed: %s, %v", wire, err)
	}
	want := sha256.Sum256([]byte(legacy))
	if digest(old) != hex.EncodeToString(want[:]) {
		t.Fatal("director archive hash changed")
	}
}

func TestAgentPlanSharesTurnCommitAndRecovery(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	startTestStory(t, s)
	path := filepath.Join(root, "story.db")
	before, _ := os.ReadFile(path)
	plan := "## 近期安排\n调查城门。"
	turn := Turn{ID: 1, RequestID: "agent", PlayerInput: "前进", ModelOutput: "来到城门。", Plan: &plan, Execution: &TurnExecution{Mode: "agent", ModelCalls: 1}, StateChanges: []Change{{Kind: "location", Value: "城门"}}}
	bad := turn
	large := strings.Repeat("字", MaxPlanBytes)
	bad.Plan = &large
	if err = s.Commit(s.Snapshot().Revision, bad); err == nil {
		t.Fatal("oversized plan accepted")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) || s.Snapshot().State.Location != "" {
		t.Fatal("invalid plan partially committed")
	}
	if err = s.Commit(s.Snapshot().Revision, turn); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Snapshot().Plan != plan || s.Snapshot().State.Location != "城门" {
		t.Fatal("plan/turn recovery diverged")
	}
	startTestStory(t, s)
	if s.Snapshot().Plan != "" {
		t.Fatal("new story retained plan")
	}
}
