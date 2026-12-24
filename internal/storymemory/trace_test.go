package storymemory

import (
	"strings"
	"testing"
)

func TestTraceCommitRecoveryAndIsolation(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	startTestStory(t, s)
	trace := &TurnTrace{Version: 1, Model: "mock", Calls: []TraceCall{{Kind: "turn", Index: 1, Request: `{"model":"mock"}`, Thinking: "公开字段", Outcome: "校验通过", Tools: []TraceTool{{ID: "x", Name: "submit_interactive_turn", Result: `{"ready":true}`}}}}}
	turn := Turn{ID: 1, RequestID: "trace", PlayerInput: "等待", ModelOutput: "旅人等待。", Trace: trace, Execution: &TurnExecution{Mode: "agent", ModelCalls: 1}}
	bad := turn
	badTrace := *trace
	badTrace.Calls = append([]TraceCall(nil), trace.Calls...)
	badTrace.Calls[0].Thinking = strings.Repeat("x", 64*1024+1)
	bad.Trace = &badTrace
	if err = s.Commit(s.Snapshot().Revision, bad); err == nil {
		t.Fatal("oversized diagnostic accepted")
	}
	if len(s.Snapshot().Turns) != 0 {
		t.Fatal("invalid trace partially committed")
	}
	if err = s.Commit(s.Snapshot().Revision, turn); err != nil {
		t.Fatal(err)
	}
	trace.Calls[0].Thinking = "mutated"
	snap := s.Snapshot()
	snap.Turns[0].Trace.Calls[0].Tools[0].Result = "mutated"
	if s.Snapshot().Turns[0].Trace.Calls[0].Thinking != "公开字段" || s.Snapshot().Turns[0].Trace.Calls[0].Tools[0].Result == "mutated" {
		t.Fatal("trace shared mutable data")
	}
	s.Close()
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Snapshot().Turns[0].Trace.Calls[0].Thinking != "公开字段" {
		t.Fatal("trace did not recover")
	}
	if s.Snapshot().State.Location != "" {
		t.Fatal("trace changed story facts")
	}
}
