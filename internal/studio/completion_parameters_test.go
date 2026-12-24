package studio

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type parameterTransport func(*http.Request) (*http.Response, error)

func (f parameterTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCompletionParametersByProviderAndModel(t *testing.T) {
	for _, tc := range []struct {
		name, base, model string
		modern            bool
	}{
		{"openai reasoning", "https://api.openai.com/v1", "gpt-6.1-terra", true},
		{"openai o series", "https://api.openai.com/v1", "o4-mini", true},
		{"openai legacy", "https://api.openai.com/v1", "gpt-4o-mini", false},
		{"compatible provider", "https://example.invalid/v1", "gpt-6.1-terra", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			count := 0
			client := &LLMClient{HTTPClient: &http.Client{Transport: parameterTransport(func(r *http.Request) (*http.Response, error) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				budget := float64(4096)
				if count == 0 {
					budget = 1024
				}
				count++
				if tc.name == "openai reasoning" && count > 1 {
					if body["reasoning_effort"] != "none" {
						t.Errorf("tool requests need reasoning_effort none, got %v", body["reasoning_effort"])
					}
				} else if body["reasoning_effort"] != nil {
					t.Errorf("unexpected reasoning effort: %v", body["reasoning_effort"])
				}
				if tc.modern {
					if body["max_completion_tokens"] != budget || body["max_tokens"] != nil || body["temperature"] != nil {
						t.Errorf("wrong reasoning parameters: %#v", body)
					}
				} else if body["max_tokens"] != budget || body["max_completion_tokens"] != nil || body["temperature"] != 0.7 {
					t.Errorf("wrong legacy parameters: %#v", body)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))}, nil
			})}}
			cfg := LLMConfig{APIBase: tc.base, Model: tc.model, APIKey: "test"}
			messages := []ChatMessage{{Role: "user", Content: "test"}}
			if _, err := client.CallCompletion(context.Background(), cfg, messages); err != nil {
				t.Fatal(err)
			}
			if _, err := client.callToolCompletion(context.Background(), cfg, messages); err != nil {
				t.Fatal(err)
			}
			if _, err := client.callToolStream(context.Background(), cfg, messages, func(ModelDelta) error { return nil }); err != nil {
				t.Fatal(err)
			}
			if count != 3 {
				t.Fatalf("got %d requests", count)
			}
		})
	}
}
