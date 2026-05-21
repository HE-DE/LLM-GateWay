package deepseek

import (
	"bufio"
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

	"github.com/company/llm-gateway/internal/provider"
)

type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

func NewClient(baseURL, apiKey string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

func (c *Client) ChatCompletion(ctx context.Context, req provider.ChatRequest) (*provider.ChatResponse, error) {
	body, err := forceStream(req.Raw, false)
	if err != nil {
		return nil, err
	}
	httpReq, err := c.newRequest(ctx, body)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, mapHTTPError(err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, &provider.Error{
			Code:       provider.ErrProviderBadResponse,
			StatusCode: http.StatusBadGateway,
			Message:    "read provider response",
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, mapStatus(resp.StatusCode)
	}

	usage, err := parseUsage(respBody)
	if err != nil {
		return nil, err
	}
	return &provider.ChatResponse{
		StatusCode: resp.StatusCode,
		Body:       respBody,
		Usage:      usage,
	}, nil
}

func (c *Client) ChatCompletionStream(ctx context.Context, req provider.ChatRequest) (<-chan provider.StreamEvent, <-chan error) {
	events := make(chan provider.StreamEvent)
	errs := make(chan error, 1)

	go func() {
		defer close(events)
		defer close(errs)

		body, err := forceStream(req.Raw, true)
		if err != nil {
			errs <- err
			return
		}
		httpReq, err := c.newRequest(ctx, body)
		if err != nil {
			errs <- err
			return
		}
		httpReq.Header.Set("Accept", "text/event-stream")

		resp, err := c.httpClient.Do(httpReq)
		if err != nil {
			errs <- mapHTTPError(err)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			errs <- mapStatus(resp.StatusCode)
			return
		}

		errs <- readStream(ctx, resp.Body, events)
	}()

	return events, errs
}

func (c *Client) newRequest(ctx context.Context, body []byte) (*http.Request, error) {
	endpoint, err := url.JoinPath(c.baseURL, "/v1/chat/completions")
	if err != nil {
		return nil, &provider.Error{
			Code:       provider.ErrProviderBadResponse,
			StatusCode: http.StatusBadGateway,
			Message:    "invalid provider base url",
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

func forceStream(raw []byte, stream bool) ([]byte, error) {
	if len(raw) == 0 {
		return nil, &provider.Error{
			Code:       provider.ErrProviderBadResponse,
			StatusCode: http.StatusBadGateway,
			Message:    "empty provider request",
		}
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, &provider.Error{
			Code:       provider.ErrProviderBadResponse,
			StatusCode: http.StatusBadGateway,
			Message:    "invalid provider request json",
		}
	}
	streamRaw, err := json.Marshal(stream)
	if err != nil {
		return nil, err
	}
	body["stream"] = streamRaw
	out, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func parseUsage(body []byte) (*provider.ChatUsage, error) {
	var payload struct {
		Usage *provider.ChatUsage `json:"usage"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, &provider.Error{
			Code:       provider.ErrProviderBadResponse,
			StatusCode: http.StatusBadGateway,
			Message:    "invalid provider response json",
		}
	}
	return payload.Usage, nil
}

func readStream(ctx context.Context, body io.Reader, events chan<- provider.StreamEvent) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return mapHTTPError(ctx.Err())
		default:
		}

		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			events <- provider.StreamEvent{Done: true}
			return nil
		}

		event := provider.StreamEvent{Data: []byte(data)}
		if usage, text, err := parseStreamPayload([]byte(data)); err == nil {
			event.Usage = usage
			event.TextDelta = text
		}
		select {
		case <-ctx.Done():
			return mapHTTPError(ctx.Err())
		case events <- event:
		}
	}
	if err := scanner.Err(); err != nil {
		return mapHTTPError(err)
	}
	return nil
}

func parseStreamPayload(data []byte) (*provider.ChatUsage, string, error) {
	var payload struct {
		Usage   *provider.ChatUsage `json:"usage"`
		Choices []struct {
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, "", err
	}
	var text string
	if len(payload.Choices) > 0 {
		text = payload.Choices[0].Delta.Content
	}
	return payload.Usage, text, nil
}

func mapHTTPError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return &provider.Error{
			Code:       provider.ErrProviderTimeout,
			StatusCode: http.StatusGatewayTimeout,
			Message:    "provider request timeout",
		}
	}
	var netErr interface{ Timeout() bool }
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &provider.Error{
			Code:       provider.ErrProviderTimeout,
			StatusCode: http.StatusGatewayTimeout,
			Message:    "provider request timeout",
		}
	}
	return &provider.Error{
		Code:       provider.ErrProviderError,
		StatusCode: http.StatusBadGateway,
		Message:    "provider request failed",
	}
}

func mapStatus(status int) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return &provider.Error{
			Code:       provider.ErrProviderAuth,
			StatusCode: http.StatusBadGateway,
			Message:    "provider authentication failed",
		}
	case status == http.StatusTooManyRequests:
		return &provider.Error{
			Code:       provider.ErrProviderRateLimited,
			StatusCode: http.StatusServiceUnavailable,
			Message:    "provider rate limited",
		}
	case status >= 500:
		return &provider.Error{
			Code:       provider.ErrProviderError,
			StatusCode: http.StatusBadGateway,
			Message:    "provider returned error",
		}
	default:
		return &provider.Error{
			Code:       provider.ErrProviderBadResponse,
			StatusCode: http.StatusBadGateway,
			Message:    fmt.Sprintf("provider returned status %d", status),
		}
	}
}
