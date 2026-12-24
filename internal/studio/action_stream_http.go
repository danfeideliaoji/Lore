package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const streamMaxEvent = 64 * 1024
const streamQueueBytes = 256 * 1024

func wantsActionStream(accept string) bool {
	for _, part := range strings.Split(accept, ",") {
		media, params, err := mime.ParseMediaType(strings.TrimSpace(part))
		if err != nil || media != "text/event-stream" {
			continue
		}
		q := 1.0
		if v, ok := params["q"]; ok {
			q, err = strconv.ParseFloat(v, 64)
			if err != nil {
				continue
			}
		}
		if q > 0 && q <= 1 {
			return true
		}
	}
	return false
}

type queuedEvent struct {
	event streamEvent
	bytes int
}
type streamQueue struct {
	events  chan queuedEvent
	changed chan struct{}
	mu      sync.Mutex
	bytes   int
}

func newStreamQueue() *streamQueue {
	return &streamQueue{events: make(chan queuedEvent, 64), changed: make(chan struct{}, 1)}
}
func (q *streamQueue) push(ctx context.Context, e streamEvent) error {
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	// Reserve the eventual request/execution identity and SSE framing, including
	// worst-case escaping of a bounded request ID.
	n := len(data) + 1024
	if n > streamMaxEvent {
		return fmt.Errorf("流事件超过容量")
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		q.mu.Lock()
		if q.bytes+n <= streamQueueBytes {
			select {
			case q.events <- queuedEvent{e, n}:
				q.bytes += n
				q.mu.Unlock()
				return nil
			default:
			}
		}
		q.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return fmt.Errorf("流客户端读取过慢")
		case <-q.changed:
		}
	}
}
func (q *streamQueue) consumed(e queuedEvent) {
	q.mu.Lock()
	q.bytes -= e.bytes
	q.mu.Unlock()
	select {
	case q.changed <- struct{}{}:
	default:
	}
}

func actionFailure(err error) (int, map[string]any) {
	status := 500
	unknown := errors.Is(err, storymemory.ErrCommitUnknown) || errors.Is(err, project.ErrUnknown)
	switch {
	case errors.Is(err, errTurnContextBudget):
		status = 422
	case errors.Is(err, ErrNoCardLoaded) || errors.Is(err, ErrInvalidActionRequest):
		status = 400
	case errors.Is(err, ErrBusy) || errors.Is(err, ErrSessionChanged) || errors.Is(err, storymemory.ErrConflict):
		status = 409
	case unknown || errors.Is(err, ErrLLMNotConfigured) || errors.Is(err, storymemory.ErrClosed) || errors.Is(err, project.ErrClosed):
		status = 503
	case errors.Is(err, storymemory.ErrFull) || errors.Is(err, project.ErrFull):
		status = 507
	}
	return status, map[string]any{"success": false, "error": truncateRunes(err.Error(), 4096), "status": status, "commit_unknown": unknown, "recovery_required": unknown}
}

// Large valid plans/lore can exceed the transport event budget after JSON
// escaping. Confirmation remains small; GET session carries canonical content.
func committedData(turn *Turn, replayed bool) map[string]any {
	data := map[string]any{"turn": turn, "turn_id": turn.ID, "replayed": replayed}
	wire, _ := json.Marshal(data)
	if len(wire) > 60*1024 {
		data["turn"] = map[string]any{"id": turn.ID, "request_id": turn.RequestID}
		data["turn_compact"] = true
	}
	return data
}

func (s *Server) handleActionStream(w http.ResponseWriter, r *http.Request, req ActionRequest) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	s.serveActionStream(w, r, req, ticker.C, 5*time.Second)
}

func writeStreamFrame(w http.ResponseWriter, data []byte, kind string, timeout time.Duration) error {
	controller := http.NewResponseController(w)
	if err := controller.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	// The five-second deadline covers only Write/Flush, not the ten-second
	// heartbeat wait. Some HTTP transports cannot revive an expired deadline.
	defer func() { _ = controller.SetWriteDeadline(time.Time{}) }()
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, data); err != nil {
		return err
	}
	return controller.Flush()
}

// One producer and the handler writer, bounded by the same request context.
// A supplied heartbeat trigger and write timeout make timing tests deterministic.
func (s *Server) serveActionStream(w http.ResponseWriter, r *http.Request, req ActionRequest, ticks <-chan time.Time, writeTimeout time.Duration) {
	execution, err := newStoryID()
	if err != nil {
		s.writeJSONError(w, 500, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 360*time.Second)
	defer cancel()
	q := newStreamQueue()
	type result struct {
		turn *Turn
		err  error
	}
	done := make(chan result, 1)
	observer := &turnObserver{sink: func(e streamEvent) error { return q.push(ctx, e) }}
	go func() { turn, err := s.service.sendActionObserved(ctx, req, observer); done <- result{turn, err} }()
	// Never leave the producer using a dead writer/request after this handler.
	joined := false
	defer func() {
		cancel()
		if !joined {
			<-done
		}
	}()
	started := false
	seq := 0
	phase := "preparing"
	call := 0
	replayed := false
	controller := http.NewResponseController(w)
	write := func(e streamEvent) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		e.StoryID = req.StoryID
		e.RequestID = req.RequestID
		e.ExecutionID = execution
		seq++
		e.Seq = seq
		data, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if len(data)+len(e.Type)+16 > streamMaxEvent {
			return fmt.Errorf("流事件超过容量")
		}
		if !started {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("X-Accel-Buffering", "no")
			started = true
		}
		return writeStreamFrame(w, data, e.Type, writeTimeout)
	}
	consume := func(item queuedEvent) error {
		q.consumed(item)
		e := item.event
		call = e.ModelCall
		if m, ok := e.Data.(map[string]any); ok {
			if e.Type == "phase" {
				phase, _ = m["name"].(string)
			}
			if e.Type == "accepted" {
				replayed, _ = m["replayed"].(bool)
			}
		}
		return write(e)
	}
	defer func() {
		if started {
			_ = controller.SetWriteDeadline(time.Time{})
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case item := <-q.events:
			if consume(item) != nil {
				return
			}
		case <-ticks:
			if started {
				if write(streamEvent{Type: "heartbeat", ModelCall: call, Data: map[string]any{"phase": phase}}) != nil {
					return
				}
			}
		case outcome := <-done:
			joined = true
			// The producer is finished; drain its ordered observations before terminal.
			for len(q.events) > 0 {
				if consume(<-q.events) != nil {
					return
				}
			}
			if outcome.err != nil {
				status, data := actionFailure(outcome.err)
				if !started {
					s.writeJSON(w, status, data)
				} else {
					_ = write(streamEvent{Type: "failed", ModelCall: call, Data: data})
				}
				return
			}
			_ = write(streamEvent{Type: "committed", ModelCall: call, Data: committedData(outcome.turn, replayed)})
			return
		}
	}
}
