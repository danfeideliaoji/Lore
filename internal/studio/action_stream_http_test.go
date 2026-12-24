package studio

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStreamHTTPLargeCommitConfirmation(t *testing.T) {
	plan := "## Plan\n" + strings.Repeat("<", 16000)
	data := committedData(&Turn{ID: 1, RequestID: "r", Plan: &plan}, false)
	wire, err := json.Marshal(data)
	if err != nil || len(wire) > 60*1024 || data["turn_compact"] != true {
		t.Fatal("unbounded terminal", err, len(wire))
	}
	_, failure := actionFailure(errors.New(strings.Repeat("<", 100000)))
	wire, _ = json.Marshal(failure)
	if len(wire) > streamMaxEvent {
		t.Fatal("unbounded failed event")
	}
}

func TestStreamHTTPAcceptAndErrors(t *testing.T) {
	for value, want := range map[string]bool{"": false, "application/json": false, "text/event-stream;q=0": false, "application/json, text/event-stream; q=0.8": true, "text/event-stream;q=no": false, "text/event-stream;q=2": false} {
		if got := wantsActionStream(value); got != want {
			t.Errorf("%s: %v", value, got)
		}
	}
	for _, c := range []struct {
		err     error
		status  int
		unknown bool
	}{{storymemory.ErrCommitUnknown, 503, true}, {storymemory.ErrFull, 507, false}, {storymemory.ErrClosed, 503, false}, {ErrBusy, 409, false}, {ErrInvalidActionRequest, 400, false}} {
		status, data := actionFailure(c.err)
		if status != c.status || data["commit_unknown"] != c.unknown || data["recovery_required"] != c.unknown {
			t.Fatal(status, data)
		}
	}
	svc := NewService(LLMConfig{}, nil)
	defer svc.Close()
	req := httptest.NewRequest("POST", "/api/action", strings.NewReader(`{"action":"a","request_id":"r","story_id":"s"}`))
	req.Header.Set("Accept", "text/event-stream")
	rec := httptest.NewRecorder()
	NewServer(svc).Handler().ServeHTTP(rec, req)
	if rec.Code != 400 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatal(rec.Code, rec.Body.String())
	}
}
func TestStreamHTTPBoundedQueueCancellation(t *testing.T) {
	for _, size := range []int{1, 30000} {
		t.Run(string(rune(size)), func(t *testing.T) {
			q := newStreamQueue()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			count := 64
			if size == 30000 {
				count = streamQueueBytes / (size + 600)
			}
			for i := 0; i < count; i++ {
				if err := q.push(ctx, streamEvent{Type: "text_delta", Data: map[string]string{"delta": strings.Repeat("x", size)}}); err != nil {
					t.Fatal(err)
				}
			}
			if len(q.events) > 64 || q.bytes > streamQueueBytes {
				t.Fatal("unbounded queue")
			}
			cancel()
			if !errors.Is(q.push(ctx, streamEvent{}), context.Canceled) {
				t.Fatal("queue ignored cancellation")
			}
		})
	}
	q := newStreamQueue()
	if q.push(context.Background(), streamEvent{Data: strings.Repeat("x", streamMaxEvent)}) == nil {
		t.Fatal("oversized event accepted")
	}
}

// ResponseController support models a socket that stops accepting bytes.
type blockedStreamWriter struct {
	header   http.Header
	deadline time.Time
	writes   int
	first    chan struct{}
}

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (w *deadlineRecorder) SetWriteDeadline(d time.Time) error { w.deadline = d; return nil }
func TestStreamHTTPWriteDeadlineDoesNotCoverIdleHeartbeatWait(t *testing.T) {
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	if err := writeStreamFrame(w, []byte(`{"type":"heartbeat"}`), "heartbeat", time.Second); err != nil {
		t.Fatal(err)
	}
	if !w.deadline.IsZero() {
		t.Fatal("per-write deadline must be cleared before waiting for the next event")
	}
}

func (w *blockedStreamWriter) Header() http.Header                { return w.header }
func (w *blockedStreamWriter) WriteHeader(int)                    {}
func (w *blockedStreamWriter) SetWriteDeadline(d time.Time) error { w.deadline = d; return nil }
func (w *blockedStreamWriter) FlushError() error                  { return nil }
func (w *blockedStreamWriter) Write(b []byte) (int, error) {
	w.writes++
	if w.writes == 1 {
		close(w.first)
		return len(b), nil
	}
	timer := time.NewTimer(time.Until(w.deadline))
	defer timer.Stop()
	<-timer.C
	return 0, context.DeadlineExceeded
}

func TestStreamHTTPSlowWriterCancelsUpstream(t *testing.T) {
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer llm.Close()
	planning := false
	svc, err := NewPersistentServiceWithWorldBooks(LLMConfig{APIBase: llm.URL, Model: "mock", APIKey: "synthetic", PlanningEnabled: &planning}, NewLLMClient(), t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	_, err = svc.LoadCard("c.json", []byte(`{"data":{"name":"合成","first_mes":"开场"}}`))
	if err != nil {
		t.Fatal(err)
	}
	req := ActionRequest{Action: "继续", RequestID: "r", StoryID: svc.Memory().StoryID}
	writer := &blockedStreamWriter{header: make(http.Header), first: make(chan struct{})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		NewServer(svc).serveActionStream(writer, httptest.NewRequest("POST", "/api/action", nil), req, nil, 5*time.Millisecond)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("slow client retained generation")
	}
	if svc.Memory().Busy || svc.Memory().TurnID != 0 {
		t.Fatal("generation leaked/published")
	}
}

func TestStreamHTTPHeartbeatAndShutdown(t *testing.T) {
	upstreamStarted := make(chan struct{})
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		close(upstreamStarted)
		<-r.Context().Done()
	}))
	defer llm.Close()
	planning := false
	svc, err := NewPersistentServiceWithWorldBooks(LLMConfig{APIBase: llm.URL, Model: "mock", APIKey: "synthetic", PlanningEnabled: &planning}, NewLLMClient(), t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	if _, err = svc.LoadCard("c.json", []byte(`{"data":{"name":"合成","first_mes":"开场"}}`)); err != nil {
		t.Fatal(err)
	}
	ticks := make(chan time.Time, 1)
	ended := make(chan struct{})
	req := ActionRequest{Action: "继续", RequestID: "r", StoryID: svc.Memory().StoryID}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(ended)
		NewServer(svc).serveActionStream(w, r, req, ticks, time.Second)
	}))
	defer server.Close()
	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	<-upstreamStarted
	ticks <- time.Now()
	scanner := bufio.NewScanner(response.Body)
	heartbeat := false
	for scanner.Scan() {
		if scanner.Text() == "event: heartbeat" {
			heartbeat = true
			break
		}
	}
	if !heartbeat {
		t.Fatal("missing triggered heartbeat", scanner.Err())
	}
	if svc.Memory().TurnID != 0 {
		t.Fatal("heartbeat changed story")
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	failed := 0
	for scanner.Scan() {
		if scanner.Text() == "event: failed" {
			failed++
		}
	}
	if failed != 1 {
		t.Fatal("shutdown did not send unique failed terminal", failed)
	}
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Fatal("shutdown did not join")
	}
}
