package provider

import (
	"context"
	"encoding/json"
	"errors"
)

type ChatRequest struct {
	Model       string            `json:"model"`
	Messages    json.RawMessage   `json:"messages"`
	System      json.RawMessage   `json:"system,omitempty"`
	Stream      bool              `json:"stream,omitempty"`
	MaxTokens   *int              `json:"max_tokens,omitempty"`
	Raw         json.RawMessage   `json:"-"`
	RequestID   string            `json:"-"`
	UpstreamURL string            `json:"-"`
	Headers     map[string]string `json:"-"`
}

type ChatUsage struct {
	PromptTokens         int `json:"prompt_tokens"`
	CompletionTokens     int `json:"completion_tokens"`
	TotalTokens          int `json:"total_tokens"`
	CacheHitInputTokens  int `json:"cache_hit_input_tokens"`
	CacheMissInputTokens int `json:"cache_miss_input_tokens"`
}

type ChatResponse struct {
	StatusCode int             `json:"-"`
	Body       json.RawMessage `json:"-"`
	Usage      *ChatUsage      `json:"usage,omitempty"`
}

type StreamEvent struct {
	Event     string
	Data      []byte
	Done      bool
	Usage     *ChatUsage
	TextDelta string
}

type ErrorCode string

const (
	ErrProviderAuth        ErrorCode = "provider_auth_error"
	ErrProviderRateLimited ErrorCode = "provider_rate_limited"
	ErrProviderError       ErrorCode = "provider_error"
	ErrProviderTimeout     ErrorCode = "provider_timeout"
	ErrProviderBadResponse ErrorCode = "provider_bad_response"
)

type Error struct {
	Code       ErrorCode
	StatusCode int
	Message    string
}

func (e *Error) Error() string { return e.Message }

func IsProviderError(err error) bool {
	var providerErr *Error
	return errors.As(err, &providerErr)
}

type LLMProvider interface {
	ChatCompletion(ctx context.Context, req ChatRequest) (*ChatResponse, error)
	ChatCompletionStream(ctx context.Context, req ChatRequest) (<-chan StreamEvent, <-chan error)
	AnthropicMessages(ctx context.Context, req ChatRequest) (*ChatResponse, error)
	AnthropicMessagesStream(ctx context.Context, req ChatRequest) (<-chan StreamEvent, <-chan error)
	AnthropicCountTokens(ctx context.Context, req ChatRequest) (*ChatResponse, error)
}
