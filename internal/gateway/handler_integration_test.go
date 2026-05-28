//go:build integration

package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/gateway/budget"
	"github.com/company/llm-gateway/internal/gateway/circuitbreaker"
	"github.com/company/llm-gateway/internal/gateway/middleware"
	"github.com/company/llm-gateway/internal/gateway/ratelimit"
	"github.com/company/llm-gateway/internal/gateway/stats"
	keycrypto "github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/provider/deepseek"
	"github.com/company/llm-gateway/internal/repo"
	"github.com/company/llm-gateway/internal/testutil"
)

func TestNonStreamingSuccess(t *testing.T) {
	router, ctx := setupGatewayRouter(t, testutil.DeepSeekScenarioNonStreamingSuccess)

	w := performGatewayChat(router, ctx.PlaintextKey, "req-nonstream", false, nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "chatcmpl-mock")
	assert.Equal(t, 1, ctx.Mock.Calls())
	assert.Equal(t, "Bearer test-upstream-key", ctx.Mock.LastAuthorization())

	usage := getUsageByRequestID(t, ctx, "req-nonstream")
	assert.Equal(t, "success", usage.RequestStatus)
	assert.EqualValues(t, 3, usage.InputTokens)
	assert.EqualValues(t, 5, usage.OutputTokens)
	assert.EqualValues(t, 8, usage.TotalTokens)
	assert.Equal(t, "completed", usage.ReconciliationStatus)

	reservation, err := ctx.Repo.GetBudgetReservation(context.Background(), "req-nonstream")
	require.NoError(t, err)
	assert.Equal(t, "finalized", reservation.Status)
	require.NotNil(t, reservation.ActualTokens)
	assert.EqualValues(t, 8, *reservation.ActualTokens)
}

func TestOpenAIChatForwardsUpstreamModelName(t *testing.T) {
	router, ctx := setupGatewayRouterWithOptions(t, testutil.DeepSeekScenarioNonStreamingSuccess, gatewaySetupOptions{
		PlatformName: "isolated-chat",
		UpstreamName: "deepseek-chat",
	})

	w := performGatewayChatWithModel(router, ctx.PlaintextKey, "req-upstream-model", "isolated-chat", false, nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "deepseek-chat", ctx.Mock.LastModel())
}

func TestStreamingSuccess(t *testing.T) {
	router, ctx := setupGatewayRouter(t, testutil.DeepSeekScenarioStreamingSuccess)

	w := performGatewayChat(router, ctx.PlaintextKey, "req-stream", true, nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Header().Get("Content-Type"), "text/event-stream")
	assert.Contains(t, w.Body.String(), "data:")
	assert.Contains(t, w.Body.String(), "[DONE]")

	usage := getUsageByRequestID(t, ctx, "req-stream")
	assert.Equal(t, "success", usage.RequestStatus)
	assert.True(t, usage.IsStreaming)
	assert.False(t, usage.IsEstimated)
	assert.EqualValues(t, 10, usage.TotalTokens)
	assert.NotNil(t, usage.FirstTokenLatencyMs)
}

func TestAnthropicMessagesSuccessForClaudeCode(t *testing.T) {
	router, ctx := setupGatewayRouter(t, testutil.DeepSeekScenarioAnthropicSuccess)

	w := performGatewayAnthropicMessages(router, ctx.PlaintextKey, "req-anthropic", false)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "msg-mock")
	assert.Equal(t, 1, ctx.Mock.Calls())
	assert.Equal(t, "Bearer test-upstream-key", ctx.Mock.LastAuthorization())
	assert.Equal(t, "test-upstream-key", ctx.Mock.LastAPIKey())
	assert.Equal(t, "2023-06-01", ctx.Mock.LastAnthropicVersion())
	assert.Equal(t, "prompt-caching-2024-07-31", ctx.Mock.LastAnthropicBeta())

	usage := getUsageByRequestID(t, ctx, "req-anthropic")
	assert.Equal(t, "success", usage.RequestStatus)
	assert.EqualValues(t, 3, usage.InputTokens)
	assert.EqualValues(t, 5, usage.OutputTokens)
	assert.EqualValues(t, 8, usage.TotalTokens)

	reservation, err := ctx.Repo.GetBudgetReservation(context.Background(), "req-anthropic")
	require.NoError(t, err)
	assert.Equal(t, "finalized", reservation.Status)
}

func TestAnthropicMessagesStreamingSuccess(t *testing.T) {
	router, ctx := setupGatewayRouter(t, testutil.DeepSeekScenarioAnthropicStreaming)

	w := performGatewayAnthropicMessages(router, ctx.PlaintextKey, "req-anthropic-stream", true)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Header().Get("Content-Type"), "text/event-stream")
	assert.Contains(t, w.Body.String(), "event: content_block_delta")
	assert.Contains(t, w.Body.String(), "event: message_stop")

	usage := getUsageByRequestID(t, ctx, "req-anthropic-stream")
	assert.Equal(t, "success", usage.RequestStatus)
	assert.True(t, usage.IsStreaming)
	assert.False(t, usage.IsEstimated)
	assert.EqualValues(t, 8, usage.TotalTokens)
}

func TestAnthropicCountTokensForClaudeCode(t *testing.T) {
	router, ctx := setupGatewayRouter(t, testutil.DeepSeekScenarioAnthropicCountTokens)

	body := map[string]any{
		"model":    "deepseek-chat",
		"messages": []map[string]string{{"role": "user", "content": "hello"}},
	}
	data, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages/count_tokens", bytes.NewReader(data))
	req.Header.Set("X-Api-Key", ctx.PlaintextKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Anthropic-Version", "2023-06-01")
	req.Header.Set("X-Request-ID", "req-anthropic-count")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"input_tokens":42}`, w.Body.String())
	assert.Equal(t, 1, ctx.Mock.Calls())
	assert.Equal(t, "2023-06-01", ctx.Mock.LastAnthropicVersion())
}

func TestStreamingInterrupted(t *testing.T) {
	router, ctx := setupGatewayRouter(t, testutil.DeepSeekScenarioStreamingInterrupted)
	reqCtx, cancel := context.WithCancel(context.Background())
	done := make(chan *httptest.ResponseRecorder, 1)

	go func() {
		done <- performGatewayChat(router, ctx.PlaintextKey, "req-interrupted", true, cancel, reqCtx)
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done

	usage := getUsageByRequestID(t, ctx, "req-interrupted")
	assert.Equal(t, "interrupted", usage.RequestStatus)
	assert.True(t, usage.IsStreaming)
	assert.True(t, usage.IsEstimated)
	assert.True(t, usage.StreamInterrupted)
	assert.Greater(t, usage.TotalTokens, int32(0))
}

type gatewayTestContext struct {
	Repo         *repo.Queries
	Pool         db.DBTX
	Redis        *redis.Client
	Mock         *testutil.DeepSeekMock
	PlaintextKey string
}

func setupGatewayRouter(t *testing.T, scenario string) (*gin.Engine, gatewayTestContext) {
	return setupGatewayRouterWithOptions(t, scenario, gatewaySetupOptions{})
}

type gatewaySetupOptions struct {
	TokenLimit       int64
	TPMLimit         int32
	CurrencyLimit    string
	ActionOnExceed   string
	FailureThreshold int64
	OpenDuration     time.Duration
	PlatformName     string
	UpstreamName     string
}

func setupGatewayRouterWithOptions(t *testing.T, scenario string, opts gatewaySetupOptions) (*gin.Engine, gatewayTestContext) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)
	mock := testutil.NewDeepSeekMock(t)
	mock.SetScenario(scenario)
	mock.ExpectAuthorization("Bearer test-upstream-key")

	q := repo.New(containers.Pool)
	secretCodec := keycrypto.NewSecretCodec("test-secret-material")
	user := testutil.SeedUser(t, q.Queries, "gateway-user", "password123", "user")
	plaintextKey := "sk-gateway-test"
	key, err := q.CreateKey(context.Background(), db.CreateKeyParams{
		UserID:    user.ID,
		KeyHash:   keycrypto.HashKey(plaintextKey),
		KeyPrefix: keycrypto.PrefixKey(plaintextKey),
		Name:      "gateway",
		Status:    "active",
	})
	require.NoError(t, err)
	_, err = q.CreateKeyPermission(context.Background(), db.CreateKeyPermissionParams{
		KeyID:           key.ID,
		RpmLimit:        100,
		TpmLimit:        defaultInt32(opts.TPMLimit, 100000),
		MaxConcurrent:   2,
		MaxOutputTokens: 128,
		AllowStreaming:  true,
	})
	require.NoError(t, err)
	providerRow, err := q.CreateProvider(context.Background(), db.CreateProviderParams{
		Name:            "deepseek",
		ProviderType:    "deepseek",
		BaseUrl:         mock.URL,
		ApiKeyEncrypted: mustEncryptProviderSecret(t, secretCodec, "test-upstream-key"),
		IsEnabled:       true,
		CircuitState:    "closed",
	})
	require.NoError(t, err)
	model, err := q.CreateModel(context.Background(), db.CreateModelParams{
		ProviderID:       providerRow.ID,
		PlatformName:     defaultString(opts.PlatformName, "deepseek-chat"),
		UpstreamName:     defaultString(opts.UpstreamName, "deepseek-chat"),
		IsEnabled:        true,
		MaxContextTokens: 4096,
		MaxOutputTokens:  128,
	})
	require.NoError(t, err)
	_, err = q.CreateModelPrice(context.Background(), db.CreateModelPriceParams{
		ModelID:          model.ID,
		InputPricePer1k:  testNumeric("0.001"),
		OutputPricePer1k: testNumeric("0.002"),
		Currency:         "CNY",
		EffectiveFrom:    pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true},
		Version:          1,
	})
	require.NoError(t, err)
	tokenLimit := opts.TokenLimit
	if tokenLimit == 0 {
		tokenLimit = 1000
	}
	_, err = q.CreateBudgetPolicy(context.Background(), db.CreateBudgetPolicyParams{
		Name:           "key budget",
		TargetType:     "key",
		TargetID:       key.ID,
		BudgetType:     "daily",
		LimitCurrency:  testNumeric(opts.CurrencyLimit),
		LimitTokens:    &tokenLimit,
		ActionOnExceed: defaultString(opts.ActionOnExceed, "block"),
		IsActive:       true,
	})
	require.NoError(t, err)

	failureThreshold := opts.FailureThreshold
	if failureThreshold == 0 {
		failureThreshold = 5
	}
	openDuration := opts.OpenDuration
	if openDuration == 0 {
		openDuration = 30 * time.Second
	}
	handler := NewHandler(Dependencies{
		Store: q,
		ProviderFactory: func(row db.Provider) (ProviderClient, error) {
			apiKey, err := secretCodec.Decrypt(row.ApiKeyEncrypted)
			if err != nil {
				return nil, err
			}
			return deepseek.NewClient(row.BaseUrl, apiKey, time.Second), nil
		},
		RateLimiter:   ratelimit.NewRuntimeLimiter(containers.Redis),
		BudgetService: budget.NewRuntimeService(q, containers.Redis),
		Breaker: circuitbreaker.NewRuntimeBreaker(containers.Redis, q, circuitbreaker.Config{
			FailureThreshold:  failureThreshold,
			FailureWindow:     30 * time.Second,
			OpenDuration:      openDuration,
			HalfOpenSuccesses: 2,
		}),
		StatsWriter:            stats.NewRuntimeWriter(containers.Redis),
		DefaultMaxOutputTokens: 128,
	})

	router := gin.New()
	router.Use(middleware.RequestID())
	router.Use(middleware.KeyAuth(q, middleware.NewRedisKeyAuthCache(containers.Redis)))
	v1 := router.Group("/v1")
	v1.GET("/models", handler.ListModels)
	v1.POST("/chat/completions", handler.ChatCompletions)
	v1.POST("/messages", handler.AnthropicMessages)
	v1.POST("/messages/count_tokens", handler.AnthropicCountTokens)
	anthropic := router.Group("/anthropic/v1")
	anthropic.POST("/messages", handler.AnthropicMessages)
	anthropic.POST("/messages/count_tokens", handler.AnthropicCountTokens)

	return router, gatewayTestContext{Repo: q, Pool: containers.Pool, Redis: containers.Redis, Mock: mock, PlaintextKey: plaintextKey}
}

func defaultInt32(value, fallback int32) int32 {
	if value == 0 {
		return fallback
	}
	return value
}

func defaultString(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func mustEncryptProviderSecret(t *testing.T, codec *keycrypto.SecretCodec, plaintext string) string {
	t.Helper()
	ciphertext, err := codec.Encrypt(plaintext)
	require.NoError(t, err)
	return ciphertext
}

func performGatewayChat(router http.Handler, key, requestID string, stream bool, cancel ...any) *httptest.ResponseRecorder {
	return performGatewayChatWithModel(router, key, requestID, "deepseek-chat", stream, cancel...)
}

func performGatewayChatWithModel(router http.Handler, key, requestID string, model string, stream bool, cancel ...any) *httptest.ResponseRecorder {
	body := map[string]any{
		"model":    model,
		"messages": []map[string]string{{"role": "user", "content": "hello"}},
		"stream":   stream,
	}
	data, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(data))
	if len(cancel) == 2 {
		req = req.WithContext(cancel[1].(context.Context))
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", requestID)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if len(cancel) == 2 {
		_ = cancel[0].(context.CancelFunc)
	}
	return w
}

func performGatewayAnthropicMessages(router http.Handler, key, requestID string, stream bool) *httptest.ResponseRecorder {
	body := map[string]any{
		"model":      "deepseek-chat",
		"max_tokens": 128,
		"messages":   []map[string]string{{"role": "user", "content": "hello"}},
		"stream":     stream,
	}
	data, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", bytes.NewReader(data))
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Anthropic-Version", "2023-06-01")
	req.Header.Set("Anthropic-Beta", "prompt-caching-2024-07-31")
	req.Header.Set("X-Request-ID", requestID)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func getUsageByRequestID(t *testing.T, ctx gatewayTestContext, requestID string) db.UsageEvent {
	t.Helper()
	var usage db.UsageEvent
	err := ctx.Pool.QueryRow(context.Background(), `
		SELECT id, request_id, user_id, key_id, provider_id, model_id,
		       request_status, error_type, input_tokens, output_tokens, total_tokens,
		       cache_hit_input_tokens, cache_miss_input_tokens, upstream_cost, internal_cost,
		       currency, latency_ms, first_token_latency_ms, usage_source, is_estimated,
		       reconciliation_status, is_streaming, stream_interrupted, prompt_content, created_at
		FROM usage_events WHERE request_id = $1
	`, requestID).Scan(
		&usage.ID, &usage.RequestID, &usage.UserID, &usage.KeyID,
		&usage.ProviderID, &usage.ModelID, &usage.RequestStatus, &usage.ErrorType,
		&usage.InputTokens, &usage.OutputTokens, &usage.TotalTokens,
		&usage.CacheHitInputTokens, &usage.CacheMissInputTokens,
		&usage.UpstreamCost, &usage.InternalCost, &usage.Currency, &usage.LatencyMs,
		&usage.FirstTokenLatencyMs, &usage.UsageSource, &usage.IsEstimated,
		&usage.ReconciliationStatus, &usage.IsStreaming, &usage.StreamInterrupted,
		&usage.PromptContent, &usage.CreatedAt,
	)
	require.NoError(t, err)
	return usage
}

func testNumeric(value string) pgtype.Numeric {
	var n pgtype.Numeric
	if value == "" {
		return n
	}
	if err := n.Scan(value); err != nil {
		panic(err)
	}
	return n
}
