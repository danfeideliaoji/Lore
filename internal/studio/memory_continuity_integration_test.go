package studio_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMemoryReturnUpdatesExistingKnowledgeAndPreservesAbsentWitness(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if !strings.Contains(req.Messages[0].Content, "不要提交 knowledge 状态") || !strings.Contains(req.Messages[0].Content, "人物只能依据实际获知的信息行动") {
			t.Error("normal generation entry point omitted knowledge update guidance")
		}
		if calls.Add(1) == 1 {
			agentReply(w, "林舟与沈砚在秦禾面前借到检修灯，约定今晚归还。沈砚拿着检修灯离开，秦禾留在棚内。", `{"state_changes":[{"kind":"inventory","key":"检修灯","value":"沈砚"}],"plan_update":{"mode":"replace_document","markdown":"## 后续\n调查后归还。"}}`)
			return
		}
		agentReply(w, "林舟与沈砚回到棚外，把检修灯交给代班的阿青。阿青确认收到，今晚的归还约定已履行。秦禾仍在远处忙碌，没有听见。", `{"state_changes":[{"kind":"inventory","key":"检修灯","value":"","evidence":"把检修灯交给代班的阿青。阿青确认收到，今晚的归还约定已履行。"}]}`)
	}))
	defer model.Close()
	root := t.TempDir()
	s := agentService(t, root, model.URL)
	if _, err := s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendActionRequest(context.Background(), request(s, "borrow", "借灯")); err != nil {
		t.Fatal(err)
	}
	returnRequest := request(s, "return", "归还")
	if _, err := s.SendActionRequest(context.Background(), returnRequest); err != nil {
		t.Fatal(err)
	}
	state := s.Memory().State
	if state.Inventory["检修灯"] != "" || len(state.Knowledge) != 0 {
		t.Fatal("return state is incorrect", state)
	}
	s.Close()
	s = agentService(t, root, model.URL)
	if _, err := s.SendActionRequest(context.Background(), returnRequest); err != nil || calls.Load() != 2 {
		t.Fatal("restart or confirmed retry regenerated the turn", err)
	}
	if len(s.Memory().State.Knowledge) != 0 {
		t.Fatal("knowledge unexpectedly returned after restart")
	}
}

func TestMemoryPlanRepairKeepsAcceptedStateWithEmptyAcknowledgement(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			agentReply(w, "旅人来到桥头等待。", `{"state_changes":[{"kind":"location","value":"桥头"}],"plan_update":{"mode":"unknown"}}`)
			return
		}
		agentReply(w, "", `{"state_changes": [ ],"plan_update":{"mode":"replace_document","markdown":"## 后续\n继续等待。"}}`)
	}))
	defer model.Close()
	root := t.TempDir()
	s := agentService(t, root, model.URL)
	if _, err := s.LoadCard("card.json", []byte(memoryCard)); err != nil {
		t.Fatal(err)
	}
	req := request(s, "repair-empty-state", "前往桥头")
	turn, err := s.SendActionRequest(context.Background(), req)
	if err != nil || calls.Load() != 2 || turn.Execution.ModelCalls != 2 || s.Memory().State.Location != "桥头" {
		t.Fatalf("valid plan repair failed or discarded accepted state: %v", err)
	}
	s.Close()
	s = agentService(t, root, model.URL)
	if _, err := s.SendActionRequest(context.Background(), req); err != nil || calls.Load() != 2 || s.Memory().State.Location != "桥头" {
		t.Fatal("repair restart or retry changed saved state", err)
	}
}
