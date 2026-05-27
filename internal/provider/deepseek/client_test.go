package deepseek

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/provider"
)

func TestChatCompletionSuccessParsesUsage(t *testing.T) {
	var gotAuth string
	var gotStream bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/chat/completions", r.URL.Path)
		gotAuth = r.Header.Get("Authorization")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&struct {
			Stream *bool `json:"stream"`
		}{Stream: &gotStream}))

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-test","usage":{"prompt_tokens":7,"completion_tokens":11,"total_tokens":18}}`))
	}))
	defer server.Close()

	client := NewClient(server.URL, "upstream-key", time.Second)
	resp, err := client.ChatCompletion(context.Background(), provider.ChatRequest{
		Raw: []byte(`{"model":"deepseek-chat","messages":[{"role":"user","content":"hi"}],"stream":true}`),
	})

	require.NoError(t, err)
	require.NotNil(t, resp.Usage)
	assert.Equal(t, "Bearer upstream-key", gotAuth)
	assert.False(t, gotStream)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, 7, resp.Usage.PromptTokens)
	assert.Equal(t, 11, resp.Usage.CompletionTokens)
	assert.Equal(t, 18, resp.Usage.TotalTokens)
	assert.JSONEq(t, `{"id":"chatcmpl-test","usage":{"prompt_tokens":7,"completion_tokens":11,"total_tokens":18}}`, string(resp.Body))
}

func TestAnthropicMessagesSuccessParsesUsageAndForwardsHeaders(t *testing.T) {
	var gotAuth string
	var gotAPIKey string
	var gotVersion string
	var gotBeta string
	var gotStream bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/anthropic/v1/messages", r.URL.Path)
		gotAuth = r.Header.Get("Authorization")
		gotAPIKey = r.Header.Get("X-Api-Key")
		gotVersion = r.Header.Get("Anthropic-Version")
		gotBeta = r.Header.Get("Anthropic-Beta")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&struct {
			Stream *bool `json:"stream"`
		}{Stream: &gotStream}))

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg-test","usage":{"input_tokens":7,"output_tokens":11,"cache_read_input_tokens":2,"cache_creation_input_tokens":3}}`))
	}))
	defer server.Close()

	client := NewClient(server.URL, "upstream-key", time.Second)
	resp, err := client.AnthropicMessages(context.Background(), provider.ChatRequest{
		Raw: []byte(`{"model":"deepseek-chat","messages":[{"role":"user","content":"hi"}],"stream":true}`),
		Headers: map[string]string{
			"Anthropic-Version": "2023-06-01",
			"Anthropic-Beta":    "prompt-caching-2024-07-31",
		},
	})

	require.NoError(t, err)
	require.NotNil(t, resp.Usage)
	assert.Equal(t, "Bearer upstream-key", gotAuth)
	assert.Equal(t, "upstream-key", gotAPIKey)
	assert.Equal(t, "2023-06-01", gotVersion)
	assert.Equal(t, "prompt-caching-2024-07-31", gotBeta)
	assert.False(t, gotStream)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, 7, resp.Usage.PromptTokens)
	assert.Equal(t, 11, resp.Usage.CompletionTokens)
	assert.Equal(t, 18, resp.Usage.TotalTokens)
	assert.Equal(t, 2, resp.Usage.CacheHitInputTokens)
	assert.Equal(t, 3, resp.Usage.CacheMissInputTokens)
	assert.JSONEq(t, `{"id":"msg-test","usage":{"input_tokens":7,"output_tokens":11,"cache_read_input_tokens":2,"cache_creation_input_tokens":3}}`, string(resp.Body))
}

func TestAnthropicCountTokensForwardsRequest(t *testing.T) {
	var gotPath string
	var gotAuth string
	var gotVersion string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotVersion = r.Header.Get("Anthropic-Version")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"input_tokens":42}`))
	}))
	defer server.Close()

	client := NewClient(server.URL, "upstream-key", time.Second)
	resp, err := client.AnthropicCountTokens(context.Background(), provider.ChatRequest{
		Raw:     []byte(`{"model":"deepseek-chat","messages":[{"role":"user","content":"hi"}]}`),
		Headers: map[string]string{"Anthropic-Version": "2023-06-01"},
	})

	require.NoError(t, err)
	assert.Equal(t, "/anthropic/v1/messages/count_tokens", gotPath)
	assert.Equal(t, "Bearer upstream-key", gotAuth)
	assert.Equal(t, "2023-06-01", gotVersion)
	assert.JSONEq(t, `{"input_tokens":42}`, string(resp.Body))
}

func TestChatCompletionRateLimitMapsProviderError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer server.Close()

	client := NewClient(server.URL, "upstream-key", time.Second)
	_, err := client.ChatCompletion(context.Background(), provider.ChatRequest{
		Raw: []byte(`{"model":"deepseek-chat","messages":[]}`),
	})

	var providerErr *provider.Error
	require.ErrorAs(t, err, &providerErr)
	assert.Equal(t, provider.ErrProviderRateLimited, providerErr.Code)
	assert.Equal(t, http.StatusServiceUnavailable, providerErr.StatusCode)
}

func TestChatCompletionTimeoutMapsProviderError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
	}))
	defer server.Close()

	client := NewClient(server.URL, "upstream-key", 5*time.Millisecond)
	_, err := client.ChatCompletion(context.Background(), provider.ChatRequest{
		Raw: []byte(`{"model":"deepseek-chat","messages":[]}`),
	})

	var providerErr *provider.Error
	require.ErrorAs(t, err, &providerErr)
	assert.Equal(t, provider.ErrProviderTimeout, providerErr.Code)
	assert.Equal(t, http.StatusGatewayTimeout, providerErr.StatusCode)
}

func TestChatCompletionStreamForwardsChunksAndDone(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "text/event-stream", r.Header.Get("Accept"))
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hel\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"lo\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()

	client := NewClient(server.URL, "upstream-key", time.Second)
	events, errs := client.ChatCompletionStream(context.Background(), provider.ChatRequest{
		Raw: []byte(`{"model":"deepseek-chat","messages":[],"stream":false}`),
	})

	var got []provider.StreamEvent
	for event := range events {
		got = append(got, event)
	}
	require.NoError(t, <-errs)
	require.Len(t, got, 3)
	assert.Equal(t, []byte(`{"choices":[{"delta":{"content":"hel"}}]}`), got[0].Data)
	assert.Equal(t, "hel", got[0].TextDelta)
	assert.Equal(t, "lo", got[1].TextDelta)
	assert.True(t, got[2].Done)
}

func TestChatCompletionStreamCapturesFinalUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{}}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":5,\"total_tokens\":8}}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()

	client := NewClient(server.URL, "upstream-key", time.Second)
	events, errs := client.ChatCompletionStream(context.Background(), provider.ChatRequest{
		Raw: []byte(`{"model":"deepseek-chat","messages":[]}`),
	})

	var usage *provider.ChatUsage
	for event := range events {
		if event.Usage != nil {
			usage = event.Usage
		}
	}
	require.NoError(t, <-errs)
	require.NotNil(t, usage)
	assert.Equal(t, 3, usage.PromptTokens)
	assert.Equal(t, 5, usage.CompletionTokens)
	assert.Equal(t, 8, usage.TotalTokens)
}

func TestAnthropicMessagesStreamForwardsEventsAndUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/anthropic/v1/messages", r.URL.Path)
		assert.Equal(t, "text/event-stream", r.Header.Get("Accept"))
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: message_start\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":3,\"output_tokens\":0}}}\n\n"))
		_, _ = w.Write([]byte("event: content_block_delta\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hel\"}}\n\n"))
		_, _ = w.Write([]byte("event: message_delta\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":5}}\n\n"))
		_, _ = w.Write([]byte("event: message_stop\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	client := NewClient(server.URL, "upstream-key", time.Second)
	events, errs := client.AnthropicMessagesStream(context.Background(), provider.ChatRequest{
		Raw: []byte(`{"model":"deepseek-chat","messages":[],"stream":false}`),
	})

	var got []provider.StreamEvent
	for event := range events {
		got = append(got, event)
	}
	require.NoError(t, <-errs)
	require.Len(t, got, 4)
	require.NotNil(t, got[0].Usage)
	assert.Equal(t, 3, got[0].Usage.PromptTokens)
	assert.Equal(t, "content_block_delta", got[1].Event)
	assert.Equal(t, "hel", got[1].TextDelta)
	assert.Equal(t, []byte(`{"type":"content_block_delta","delta":{"type":"text_delta","text":"hel"}}`), got[1].Data)
	require.NotNil(t, got[2].Usage)
	assert.Equal(t, 5, got[2].Usage.CompletionTokens)
	assert.True(t, got[3].Done)
}

func TestChatCompletionStreamTimeoutMapsProviderError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
	}))
	defer server.Close()

	client := NewClient(server.URL, "upstream-key", 5*time.Millisecond)
	events, errs := client.ChatCompletionStream(context.Background(), provider.ChatRequest{
		Raw: []byte(`{"model":"deepseek-chat","messages":[]}`),
	})
	for range events {
	}
	var providerErr *provider.Error
	require.ErrorAs(t, <-errs, &providerErr)
	assert.Equal(t, provider.ErrProviderTimeout, providerErr.Code)
	assert.True(t, errors.Is(context.DeadlineExceeded, context.DeadlineExceeded))
}
