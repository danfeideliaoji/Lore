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

func TestStateRepairRoundTripCannotDropReturnAndPersistsCorrectedState(t *testing.T) {
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire struct {
			Messages []struct{ Role, Content string }
		}
		_ = json.NewDecoder(r.Body).Decode(&wire)
		switch calls.Add(1) {
		case 1:
			agentReply(w, "林舟拿着黄铜壳的普通检修灯，须在今晚完成归还检修灯。", `{"state_changes":[{"kind":"inventory","key":"黄铜壳的普通检修灯","value":"林舟"},{"kind":"goal","key":"归还检修灯","value":"今晚完成归还检修灯"}]}`)
		case 2:
			agentReply(w, "林舟把检修灯交给秦禾。秦禾接过灯说：“收到了，今晚借灯的约定已经履行。”", `{"state_changes":[{"kind":"inventory","key":"黄铜壳的普通检修灯","value":"秦禾"},{"kind":"goal","key":"归还检修灯","value":""}]}`)
		case 3:
			if !strings.Contains(wire.Messages[len(wire.Messages)-1].Content, "pending_state_changes") {
				t.Error("repair receipt did not identify retained addresses")
			}
			agentReply(w, "", `{"state_changes":[]}`)
		case 4:
			last := wire.Messages[len(wire.Messages)-1].Content
			if !strings.Contains(last, `"ready":false`) || !strings.Contains(last, "归还检修灯") {
				t.Error("empty repair dropped pending goal")
			}
			agentReply(w, "", `{"state_changes":[{"kind":"inventory","key":"黄铜壳的普通检修灯","value":"秦禾","evidence":"林舟把检修灯交给秦禾。"},{"kind":"goal","key":"归还检修灯","value":"","evidence":"秦禾接过灯说：“收到了，今晚借灯的约定已经履行。”"}]}`)
		default:
			t.Error("unexpected extra model request")
		}
	}))
	defer model.Close()
	root := t.TempDir()
	s := agentService(t, root, model.URL)
	off := false
	if err := s.ConfigureModelAndTurn(model.URL, "mock", "", false, &off, nil); err != nil {
		t.Fatal(err)
	}
	_, _ = s.LoadCard("synthetic.json", []byte(memoryCard))
	if _, err := s.SendActionRequest(context.Background(), request(s, "borrow", "借灯")); err != nil {
		t.Fatal(err)
	}
	req := request(s, "return", "还灯")
	turn, err := s.SendActionRequest(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 4 || turn.Execution.ModelCalls != 3 || s.Memory().State.Inventory["黄铜壳的普通检修灯"] != "秦禾" || s.Memory().State.Goals["归还检修灯"] != "" {
		t.Fatal("return state differs from prose")
	}
	if turn.Trace == nil || !strings.Contains(turn.Trace.Calls[1].Tools[0].Result, `"ready":false`) {
		t.Fatal("omission was not rejected in the real loop")
	}
	s.Close()
	s = agentService(t, root, model.URL)
	if _, err = s.SendActionRequest(context.Background(), req); err != nil || calls.Load() != 4 {
		t.Fatal("restart/idempotency regenerated return", err)
	}
	if s.Memory().State.Inventory["黄铜壳的普通检修灯"] != "秦禾" || s.Memory().State.Goals["归还检修灯"] != "" {
		t.Fatal("correct return state did not survive restart")
	}
}
