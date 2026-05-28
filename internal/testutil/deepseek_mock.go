package testutil

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

const (
	DeepSeekScenarioNonStreamingSuccess  = "non_streaming_success"
	DeepSeekScenarioStreamingSuccess     = "streaming_success"
	DeepSeekScenarioStreamingNoUsage     = "streaming_no_usage"
	DeepSeekScenarioTimeout              = "timeout"
	DeepSeekScenario500                  = "500"
	DeepSeekScenario429                  = "429"
	DeepSeekScenarioStreamingInterrupted = "streaming_interrupted"
	DeepSeekScenarioAnthropicSuccess     = "anthropic_success"
	DeepSeekScenarioAnthropicStreaming   = "anthropic_streaming"
	DeepSeekScenarioAnthropicCountTokens = "anthropic_count_tokens"
)

type DeepSeekMock struct {
	Server *httptest.Server
	URL    string

	mu            sync.Mutex
	scenario      string
	calls         int
	lastAuth      string
	lastAPIKey    string
	lastVersion   string
	lastBeta      string
	lastModel     string
	expectedAuth  string
	rejectBadAuth bool
}

func NewDeepSeekMock(t *testing.T) *DeepSeekMock {
	t.Helper()
	mock := &DeepSeekMock{scenario: DeepSeekScenarioNonStreamingSuccess}
	mock.Server = httptest.NewServer(http.HandlerFunc(mock.handle))
	mock.URL = mock.Server.URL
	t.Cleanup(mock.Server.Close)
	return mock
}

func (m *DeepSeekMock) SetScenario(scenario string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scenario = scenario
}

func (m *DeepSeekMock) Calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func (m *DeepSeekMock) ExpectAuthorization(value string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expectedAuth = value
	m.rejectBadAuth = true
}

func (m *DeepSeekMock) LastAuthorization() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastAuth
}

func (m *DeepSeekMock) LastAPIKey() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastAPIKey
}

func (m *DeepSeekMock) LastAnthropicVersion() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastVersion
}

func (m *DeepSeekMock) LastAnthropicBeta() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastBeta
}

func (m *DeepSeekMock) LastModel() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastModel
}

func (m *DeepSeekMock) ResetCalls() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = 0
}

func (m *DeepSeekMock) handle(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	m.mu.Lock()
	m.calls++
	scenario := m.scenario
	m.lastAuth = r.Header.Get("Authorization")
	m.lastAPIKey = r.Header.Get("X-Api-Key")
	m.lastVersion = r.Header.Get("Anthropic-Version")
	m.lastBeta = r.Header.Get("Anthropic-Beta")
	m.lastModel = requestModel(raw)
	expectedAuth := m.expectedAuth
	rejectBadAuth := m.rejectBadAuth
	m.mu.Unlock()

	if rejectBadAuth && r.Header.Get("Authorization") != expectedAuth {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	switch scenario {
	case DeepSeekScenarioNonStreamingSuccess:
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-mock","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":3,"completion_tokens":5,"total_tokens":8}}`))
	case DeepSeekScenarioStreamingSuccess:
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"he\"}}]}\n\n"))
		if flusher != nil {
			flusher.Flush()
		}
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"llo\"}}],\"usage\":{\"prompt_tokens\":4,\"completion_tokens\":6,\"total_tokens\":10}}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	case DeepSeekScenarioStreamingNoUsage:
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	case DeepSeekScenarioStreamingInterrupted:
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"))
		if flusher != nil {
			flusher.Flush()
		}
		<-r.Context().Done()
	case DeepSeekScenarioAnthropicSuccess:
		if r.URL.Path != "/anthropic/v1/messages" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg-mock","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":3,"output_tokens":5}}`))
	case DeepSeekScenarioAnthropicStreaming:
		if r.URL.Path != "/anthropic/v1/messages" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: message_start\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":3,\"output_tokens\":0}}}\n\n"))
		_, _ = w.Write([]byte("event: content_block_delta\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\n"))
		_, _ = w.Write([]byte("event: message_delta\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":5}}\n\n"))
		_, _ = w.Write([]byte("event: message_stop\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	case DeepSeekScenarioAnthropicCountTokens:
		if r.URL.Path != "/anthropic/v1/messages/count_tokens" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"input_tokens":42}`))
	case DeepSeekScenarioTimeout:
		time.Sleep(time.Second)
	case DeepSeekScenario500:
		http.Error(w, "provider error", http.StatusInternalServerError)
	case DeepSeekScenario429:
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	default:
		http.Error(w, "unknown scenario", http.StatusInternalServerError)
	}
}

func requestModel(raw []byte) string {
	var payload struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(raw, &payload)
	return payload.Model
}
