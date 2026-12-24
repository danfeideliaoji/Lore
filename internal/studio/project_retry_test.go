package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

func TestConfirmedRetryDoesNotReadCurrentProjectMetadata(t *testing.T) {
	for _, damage := range []string{"invalid_json", "invalid_document", "missing_file"} {
		t.Run(damage, func(t *testing.T) {
			ctx := context.Background()
			base := t.TempDir()
			root := filepath.Join(base, "projects")
			legacy, books := filepath.Join(base, "stories"), filepath.Join(base, "books")
			modelCalls := 0
			client := modelClient(func(ChatCompletionRequest) string {
				return `{"narrative":"旅人站在桥头等待。","state_changes":[]}`
			})
			transport := client.HTTPClient.Transport
			client.HTTPClient.Transport = memoryRoundTripper(func(r *http.Request) (*http.Response, error) { modelCalls++; return transport.RoundTrip(r) })
			cfg := LLMConfig{APIBase: "http://model.invalid", Model: "mock", APIKey: "synthetic"}
			s, err := NewProjectService(cfg, client, root, legacy, books)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if _, err = s.LoadCard("traveler.json", []byte(`{"name":"旅人"}`)); err != nil {
				t.Fatal(err)
			}
			zero := 0
			req := ActionRequest{RequestID: "confirmed-action", StoryID: s.Memory().StoryID, Action: "静候回应", ExpectedTurnID: &zero}
			original, err := s.SendActionRequest(ctx, req)
			if err != nil || modelCalls != 1 {
				t.Fatalf("initial turn failed: calls=%d err=%v", modelCalls, err)
			}
			encoded, _ := json.Marshal(original)
			dir, err := s.projects.Dir(s.projectID)
			if err != nil {
				t.Fatal(err)
			}
			metadata := filepath.Join(dir, "project.json")
			healthy, err := os.ReadFile(metadata)
			if err != nil {
				t.Fatal(err)
			}
			journalPath := filepath.Join(dir, "stories", "story.db")
			before, err := os.ReadFile(journalPath)
			if err != nil {
				t.Fatal(err)
			}
			switch damage {
			case "invalid_json":
				err = os.WriteFile(metadata, []byte(`{"version":`), 0600)
			case "invalid_document":
				err = os.WriteFile(metadata, []byte(`{"version":999}`), 0600)
			case "missing_file":
				err = os.Remove(metadata)
			}
			if err != nil {
				t.Fatal(err)
			}
			// The old expected turn (0) must be ignored for this already saved ID.
			again, err := s.SendActionRequest(ctx, req)
			if err != nil {
				t.Errorf("confirmed retry was blocked by current project metadata: %v", err)
			} else {
				replayed, _ := json.Marshal(again)
				if !bytes.Equal(encoded, replayed) {
					t.Error("confirmed retry returned different history")
				}
			}
			conflict := req
			conflict.Action = "另一项行动"
			if _, err = s.SendActionRequest(ctx, conflict); !errors.Is(err, storymemory.ErrConflict) {
				t.Errorf("same ID with different action lost its conflict: %v", err)
			}
			stale := req
			stale.RequestID = "stale-new-action"
			if _, err = s.SendActionRequest(ctx, stale); !errors.Is(err, storymemory.ErrConflict) {
				t.Errorf("new stale request was not fenced before project read: %v", err)
			}
			wrongStory := req
			wrongStory.StoryID = "other-story"
			if _, err = s.SendActionRequest(ctx, wrongStory); !errors.Is(err, ErrSessionChanged) {
				t.Errorf("wrong story was not fenced: %v", err)
			}
			canceled, cancel := context.WithCancel(ctx)
			cancel()
			if _, err = s.SendActionRequest(canceled, req); !errors.Is(err, context.Canceled) {
				t.Errorf("canceled retry ignored cancellation: %v", err)
			}
			one := 1
			next := ActionRequest{RequestID: "new-action", StoryID: req.StoryID, Action: "继续等待", ExpectedTurnID: &one}
			if _, err = s.SendActionRequest(ctx, next); err == nil {
				t.Error("new action ignored broken project metadata")
			}
			after, err := os.ReadFile(journalPath)
			if err != nil || !bytes.Equal(before, after) || modelCalls != 1 || s.Memory().Busy || s.Memory().TurnID != 1 {
				t.Fatalf("retries or blocked requests changed state: calls=%d err=%v", modelCalls, err)
			}
			// Repairing only this test's metadata allows a new action again.
			if err = os.WriteFile(metadata, healthy, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = s.SendActionRequest(ctx, next); err != nil || modelCalls != 2 || s.Memory().TurnID != 2 {
				t.Fatalf("healthy project no longer advances: calls=%d err=%v", modelCalls, err)
			}
			if err = s.Close(); err != nil {
				t.Fatal(err)
			}
			restored, err := NewProjectService(cfg, client, root, legacy, books)
			if err != nil {
				t.Fatal(err)
			}
			defer restored.Close()
			again, err = restored.SendActionRequest(ctx, req)
			if err != nil || modelCalls != 2 {
				t.Fatalf("recovered retry generated again: calls=%d err=%v", modelCalls, err)
			}
			replayed, _ := json.Marshal(again)
			if !bytes.Equal(encoded, replayed) {
				t.Fatal("recovery changed original response")
			}
		})
	}
}
