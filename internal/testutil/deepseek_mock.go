package testutil

import (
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
)

type DeepSeekMock struct {
	Server *httptest.Server
	URL    string

	mu            sync.Mutex
	scenario      string
	calls         int
	lastAuth      string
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

func (m *DeepSeekMock) ResetCalls() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = 0
}

func (m *DeepSeekMock) handle(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.calls++
	scenario := m.scenario
	m.lastAuth = r.Header.Get("Authorization")
	expectedAuth := m.expectedAuth
	rejectBadAuth := m.rejectBadAuth
	m.mu.Unlock()

	if r.URL.Path != "/v1/chat/completions" {
		http.NotFound(w, r)
		return
	}
	if rejectBadAuth && r.Header.Get("Authorization") != expectedAuth {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	switch scenario {
	case DeepSeekScenarioNonStreamingSuccess:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-mock","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":3,"completion_tokens":5,"total_tokens":8}}`))
	case DeepSeekScenarioStreamingSuccess:
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"he\"}}]}\n\n"))
		if flusher != nil {
			flusher.Flush()
		}
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"llo\"}}],\"usage\":{\"prompt_tokens\":4,\"completion_tokens\":6,\"total_tokens\":10}}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	case DeepSeekScenarioStreamingNoUsage:
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	case DeepSeekScenarioStreamingInterrupted:
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"))
		if flusher != nil {
			flusher.Flush()
		}
		<-r.Context().Done()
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
