package studio_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danfeideliaoji/Lore/internal/studio"
)

func TestServer_HTTPRoutes(t *testing.T) {
	t.Parallel()

	// 1. Mock LLM Server
	llmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
				Content: "收到指令，故事正在推进。",
			},
			FinishReason: "stop",
		})
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer llmServer.Close()

	cfg := studio.LLMConfig{
		APIBase: llmServer.URL,
		Model:   "test-model",
		APIKey:  "test-key",
	}

	svc := studio.NewService(cfg, studio.NewLLMClient())
	server := studio.NewServer(svc)

	// 2. Test GET / (index page)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	server.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on /, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Denova") {
		t.Errorf("expected HTML containing Denova")
	}

	// 3. Test GET /api/session (empty initial state)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/session", nil)
	server.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/session, got %d", w.Code)
	}
	var sessMap map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &sessMap)
	if sessMap["has_card"] != false {
		t.Errorf("expected has_card = false")
	}

	// 4. Test POST /api/card/upload with multipart form
	cardJSON := `{"data":{"name":"测试掌门","first_mes":"你好呀，徒儿。"}}`
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("card", "test.json")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = part.Write([]byte(cardJSON))
	_ = writer.Close()

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/card/upload", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	server.Handler().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on upload, got %d: %s", w.Code, w.Body.String())
	}

	// 5. Test POST /api/action
	actionBody := bytes.NewReader([]byte(`{"action":"弟子拜见师尊！"}`))
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/action", actionBody)
	req.Header.Set("Content-Type", "application/json")
	server.Handler().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on action, got %d: %s", w.Code, w.Body.String())
	}
	var actionResp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &actionResp)
	if actionResp["success"] != true {
		t.Errorf("action not successful")
	}

	// 6. Test POST /api/restart
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/restart", nil)
	server.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on restart, got %d", w.Code)
	}

	// 7. Test POST /api/config
	cfgBody := bytes.NewReader([]byte(`{"api_base":"http://new-base:8000/v1","model":"qwen-turbo","api_key":"new-key"}`))
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/config", cfgBody)
	req.Header.Set("Content-Type", "application/json")
	server.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on config update, got %d", w.Code)
	}

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/session", nil)
	server.Handler().ServeHTTP(w, req)
	_ = json.Unmarshal(w.Body.Bytes(), &sessMap)
	llmInfo := sessMap["llm"].(map[string]interface{})
	if llmInfo["api_base"] != "http://new-base:8000/v1" || llmInfo["model"] != "qwen-turbo" {
		t.Errorf("expected updated llm config, got %v", llmInfo)
	}
}
