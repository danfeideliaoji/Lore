package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrLLMNotConfigured is returned when the model API is not properly configured.
var ErrLLMNotConfigured = errors.New("LLM 未配置：请设置 LLM_API_BASE, LLM_MODEL, LLM_API_KEY 环境变量")

var errCompletionTruncated = errors.New("模型达到输出上限，候选结果不完整，本轮未保存")

// ChatCompletionRequest represents the standard OpenAI chat completion JSON body.
type ChatCompletionRequest struct {
	Stream              bool              `json:"stream,omitempty"`
	Model               string            `json:"model"`
	Messages            []ChatMessage     `json:"messages"`
	Temperature         float64           `json:"temperature,omitempty"`
	MaxTokens           int               `json:"max_tokens,omitempty"`
	MaxCompletionTokens int               `json:"max_completion_tokens,omitempty"`
	ReasoningEffort     string            `json:"reasoning_effort,omitempty"`
	Thinking            *CompletionFormat `json:"thinking,omitempty"`
	Tools               []CompletionTool  `json:"tools,omitempty"`
	ToolChoice          string            `json:"tool_choice,omitempty"`
	ParallelToolCalls   *bool             `json:"parallel_tool_calls,omitempty"`
}

type CompletionFormat struct {
	Type string `json:"type"`
}

// ChatCompletionResponse represents the minimal OpenAI chat completion JSON response.
type ChatCompletionResponse struct {
	Choices []struct {
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

// LLMClient provides methods to call an OpenAI-compatible completion endpoint.
type LLMClient struct {
	HTTPClient *http.Client
}

// NewLLMClient constructs an LLMClient with safe timeout defaults.
func NewLLMClient() *LLMClient {
	return &LLMClient{
		HTTPClient: &http.Client{
			Timeout: 120 * time.Second,
		},
	}
}

// CallCompletion invokes the OpenAI-compatible chat completion endpoint.
func (c *LLMClient) CallCompletion(ctx context.Context, config LLMConfig, messages []ChatMessage) (string, error) {
	return c.callTextCompletion(ctx, config, messages, 1024)
}

func (c *LLMClient) callTextCompletion(ctx context.Context, config LLMConfig, messages []ChatMessage, maxTokens int) (string, error) {
	reqBody := ChatCompletionRequest{Model: config.Model, Messages: messages, Temperature: 0.7, MaxTokens: maxTokens}
	bodyBytes, err := c.requestCompletion(ctx, config, reqBody)
	if err != nil {
		return "", err
	}
	var chatResp ChatCompletionResponse
	if err := json.Unmarshal(bodyBytes, &chatResp); err != nil {
		return "", fmt.Errorf("parse response JSON: %w", err)
	}
	if traceFrom(ctx) != nil {
		var observed struct {
			Choices []struct {
				Message ChatMessage `json:"message"`
			} `json:"choices"`
		}
		if json.Unmarshal(bodyBytes, &observed) == nil && len(observed.Choices) > 0 {
			recordTraceResponse(ctx, observed.Choices[0].Message)
		}
	}
	if len(chatResp.Choices) > 0 && chatResp.Choices[0].FinishReason == "length" {
		return "", errCompletionTruncated
	}
	if len(chatResp.Choices) == 0 || chatResp.Choices[0].Message.Content == "" {
		return "", errors.New("API 返回内容为空")
	}
	message := chatResp.Choices[0].Message
	return strings.TrimSpace(message.Content), nil
}

// requestCompletion shares HTTP/cancellation/error handling between text and tool calls.
func (c *LLMClient) requestCompletion(ctx context.Context, config LLMConfig, reqBody ChatCompletionRequest) ([]byte, error) {
	resp, err := c.openCompletion(ctx, config, reqBody)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return readModelBody(resp.Body)
}

func readModelBody(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, 1024*1024+1))
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	if len(data) > 1024*1024 {
		return nil, errors.New("模型响应超过容量，本轮未保存")
	}
	return data, nil
}

func (c *LLMClient) openCompletion(ctx context.Context, config LLMConfig, reqBody ChatCompletionRequest) (*http.Response, error) {
	if !config.IsConfigured() {
		return nil, ErrLLMNotConfigured
	}
	if config.ThinkingMode != "" && config.ThinkingMode != "disabled" && config.ThinkingMode != "enabled" {
		return nil, errors.New("thinking模式只允许enabled或disabled")
	}
	if config.ThinkingMode != "" {
		reqBody.Thinking = &CompletionFormat{Type: config.ThinkingMode}
	}
	if isOpenAIReasoningModel(config.APIBase, config.Model) {
		reqBody.MaxCompletionTokens = reqBody.MaxTokens
		reqBody.MaxTokens = 0
		reqBody.Temperature = 0
		model := strings.ToLower(strings.TrimSpace(config.Model))
		if len(reqBody.Tools) > 0 && (model == "gpt-6.1-terra" || strings.HasPrefix(model, "gpt-6.1-terra-")) {
			reqBody.ReasoningEffort = "none"
		}
	}
	endpoint := strings.TrimRight(config.APIBase, "/") + "/chat/completions"
	data, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal chat request: %w", err)
	}
	recordTraceRequest(ctx, data)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	if config.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+config.APIKey)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HTTP request failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		bodyBytes, err := readModelBody(resp.Body)
		if err != nil {
			return nil, err
		}
		var errResp ChatCompletionResponse
		message := fmt.Sprintf("API 返回异常状态码: %d", resp.StatusCode)
		if err := json.Unmarshal(bodyBytes, &errResp); err == nil && errResp.Error != nil && errResp.Error.Message != "" {
			message = fmt.Sprintf("API 错误 (%d): %s", resp.StatusCode, errResp.Error.Message)
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, &modelRateLimit{message: message, delay: modelRetryDelay(resp.Header.Get("Retry-After"), time.Now())}
		}
		return nil, errors.New(message)
	}

	return resp, nil
}

func isOpenAIReasoningModel(apiBase, model string) bool {
	u, err := url.Parse(apiBase)
	if err != nil || !strings.EqualFold(u.Hostname(), "api.openai.com") {
		return false
	}
	model = strings.ToLower(strings.TrimSpace(model))
	for _, family := range []string{"gpt-5", "gpt-6", "o1", "o3", "o4"} {
		if model == family || strings.HasPrefix(model, family+"-") || strings.HasPrefix(model, family+".") {
			return true
		}
	}
	return false
}
