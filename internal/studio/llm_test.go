package studio_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestLLMClient(t *testing.T) {
	t.Parallel()

	client := studio.NewLLMClient()

	t.Run("unconfigured returns ErrLLMNotConfigured", func(t *testing.T) {
		cfg := studio.LLMConfig{}
		_, err := client.CallCompletion(context.Background(), cfg, []studio.ChatMessage{
			{Role: "user", Content: "hello"},
		})
		if !errors.Is(err, studio.ErrLLMNotConfigured) {
			t.Errorf("expected ErrLLMNotConfigured, got %v", err)
		}
	})

	t.Run("successful completion via mock server", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
				http.NotFound(w, r)
				return
			}
			if r.Header.Get("Authorization") != "Bearer test-key" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

			resp := studio.ChatCompletionResponse{}
			resp.Choices = append(resp.Choices, struct {
				Message struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"message"`
				FinishReason string `json:"finish_reason"`
			}{
				Message: struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				}{
					Role:    "assistant",
					Content: "青云山间灵气涌动，师尊微微颔首。",
				},
				FinishReason: "stop",
			})

			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		}))
		defer server.Close()

		cfg := studio.LLMConfig{
			APIBase: server.URL,
			Model:   "mock-model",
			APIKey:  "test-key",
		}

		reply, err := client.CallCompletion(context.Background(), cfg, []studio.ChatMessage{
			{Role: "user", Content: "弟子愿下山历练。"},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if reply != "青云山间灵气涌动，师尊微微颔首。" {
			t.Errorf("unexpected reply: %q", reply)
		}
	})
}
