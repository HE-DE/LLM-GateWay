package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/gateway/billing"
	"github.com/company/llm-gateway/internal/gateway/budget"
	"github.com/company/llm-gateway/internal/gateway/circuitbreaker"
	"github.com/company/llm-gateway/internal/gateway/middleware"
	"github.com/company/llm-gateway/internal/gateway/ratelimit"
	"github.com/company/llm-gateway/internal/gateway/stats"
	usageest "github.com/company/llm-gateway/internal/gateway/usage"
	"github.com/company/llm-gateway/internal/provider"
	"github.com/company/llm-gateway/internal/repo"
)

type Store interface {
	middleware.KeyStore
	middleware.ModelStore
	budget.ReservationStore
	circuitbreaker.Store
	ListAllowedModelsForKey(ctx context.Context, keyID pgtype.UUID) ([]db.Model, error)
	GetActiveModelPrice(ctx context.Context, arg db.GetActiveModelPriceParams) (db.ModelPrice, error)
	ListActiveBudgetPoliciesForTargets(ctx context.Context, arg db.ListActiveBudgetPoliciesForTargetsParams) ([]db.BudgetPolicy, error)
	InsertUsageEvent(ctx context.Context, arg db.InsertUsageEventParams) (db.UsageEvent, error)
	InsertGatewayRequestLog(ctx context.Context, arg db.InsertGatewayRequestLogParams) (db.GatewayRequestLog, error)
}

type ProviderClient interface {
	provider.LLMProvider
}

type ProviderFactory func(row db.Provider) (ProviderClient, error)

type Dependencies struct {
	Store                  Store
	ProviderFactory        ProviderFactory
	RateLimiter            *ratelimit.Limiter
	BudgetService          *budget.Service
	Breaker                *circuitbreaker.Breaker
	StatsWriter            StatsWriter
	DefaultMaxOutputTokens int
}

type StatsWriter interface {
	Record(ctx context.Context, stats stats.UsageStats) error
}

type Handler struct {
	deps Dependencies
}

type proxyMode string

const (
	proxyModeOpenAI    proxyMode = "openai"
	proxyModeAnthropic proxyMode = "anthropic"
)

type proxyRequest struct {
	Mode      proxyMode
	StartedAt time.Time
	AuthCtx   middleware.AuthContext
	ChatReq   provider.ChatRequest
	Resolved  middleware.ResolvedModel
	Price     db.ModelPrice
}

func NewHandler(deps Dependencies) *Handler {
	return &Handler{deps: deps}
}

func (h *Handler) ListModels(c *gin.Context) {
	authCtx, ok := middleware.GetAuthContext(c)
	if !ok {
		middleware.AbortJSON(c, http.StatusUnauthorized, "invalid_api_key")
		return
	}
	models, err := h.deps.Store.ListAllowedModelsForKey(c.Request.Context(), repo.ToPgUUID(authCtx.KeyID))
	if err != nil {
		middleware.AbortJSON(c, http.StatusInternalServerError, "internal_error")
		return
	}
	items := make([]gin.H, 0, len(models))
	for _, model := range models {
		items = append(items, gin.H{
			"id":       model.PlatformName,
			"object":   "model",
			"owned_by": "llm-gateway",
		})
	}
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": items})
}

func (h *Handler) ChatCompletions(c *gin.Context) {
	startedAt := time.Now()
	authCtx, ok := middleware.GetAuthContext(c)
	if !ok {
		middleware.AbortJSON(c, http.StatusUnauthorized, "invalid_api_key")
		return
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		middleware.AbortJSON(c, http.StatusBadRequest, "invalid_request")
		return
	}
	var chatReq provider.ChatRequest
	if err := json.Unmarshal(raw, &chatReq); err != nil {
		middleware.AbortJSON(c, http.StatusBadRequest, "invalid_request")
		return
	}
	chatReq.Raw = raw
	chatReq.RequestID = middleware.GetRequestID(c)

	resolved, price, ok := h.resolvePricedModel(c, authCtx, raw)
	if !ok {
		return
	}
	chatReq.Model = resolved.Model.UpstreamName
	chatReq.Raw = replaceModel(raw, resolved.Model.UpstreamName)

	h.handleProxiedChat(c, proxyRequest{
		Mode:      proxyModeOpenAI,
		StartedAt: startedAt,
		AuthCtx:   authCtx,
		ChatReq:   chatReq,
		Resolved:  resolved,
		Price:     price,
	})
}

func (h *Handler) AnthropicMessages(c *gin.Context) {
	startedAt := time.Now()
	authCtx, ok := middleware.GetAuthContext(c)
	if !ok {
		middleware.AbortJSON(c, http.StatusUnauthorized, "invalid_api_key")
		return
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		middleware.AbortJSON(c, http.StatusBadRequest, "invalid_request")
		return
	}
	var chatReq provider.ChatRequest
	if err := json.Unmarshal(raw, &chatReq); err != nil {
		middleware.AbortJSON(c, http.StatusBadRequest, "invalid_request")
		return
	}
	chatReq.Raw = raw
	chatReq.RequestID = middleware.GetRequestID(c)
	chatReq.Headers = forwardedAnthropicHeaders(c.Request.Header)

	resolved, price, ok := h.resolvePricedModel(c, authCtx, raw)
	if !ok {
		return
	}
	chatReq.Model = resolved.Model.UpstreamName
	chatReq.Raw = replaceModel(raw, resolved.Model.UpstreamName)

	h.handleProxiedChat(c, proxyRequest{
		Mode:      proxyModeAnthropic,
		StartedAt: startedAt,
		AuthCtx:   authCtx,
		ChatReq:   chatReq,
		Resolved:  resolved,
		Price:     price,
	})
}

func (h *Handler) AnthropicCountTokens(c *gin.Context) {
	authCtx, ok := middleware.GetAuthContext(c)
	if !ok {
		middleware.AbortJSON(c, http.StatusUnauthorized, "invalid_api_key")
		return
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		middleware.AbortJSON(c, http.StatusBadRequest, "invalid_request")
		return
	}
	var chatReq provider.ChatRequest
	if err := json.Unmarshal(raw, &chatReq); err != nil {
		middleware.AbortJSON(c, http.StatusBadRequest, "invalid_request")
		return
	}
	chatReq.Raw = raw
	chatReq.RequestID = middleware.GetRequestID(c)
	chatReq.Headers = forwardedAnthropicHeaders(c.Request.Header)

	resolved, ok := h.resolveModel(c, authCtx, raw)
	if !ok {
		return
	}
	chatReq.Model = resolved.Model.UpstreamName
	chatReq.Raw = replaceModel(raw, resolved.Model.UpstreamName)

	providerClient, err := h.deps.ProviderFactory(resolved.Provider)
	if err != nil {
		h.logRejected(c, authCtx, &resolved, http.StatusServiceUnavailable, "provider_secret_unavailable", "error")
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "provider_secret_unavailable")
		return
	}
	resp, err := providerClient.AnthropicCountTokens(c.Request.Context(), chatReq)
	if err != nil {
		_ = h.deps.Breaker.RecordFailure(context.Background(), repo.ToUUID(resolved.Provider.ID), providerErrorCode(err))
		middleware.AbortJSON(c, providerHTTPStatus(err), providerErrorCode(err))
		return
	}
	_ = h.deps.Breaker.RecordSuccess(context.Background(), repo.ToUUID(resolved.Provider.ID))
	c.Data(resp.StatusCode, "application/json", resp.Body)
}

func (h *Handler) handleProxiedChat(c *gin.Context, req proxyRequest) {
	authCtx := req.AuthCtx
	chatReq := req.ChatReq
	resolved := req.Resolved
	price := req.Price

	inputEstimate := usageest.EstimateInputTokens(anthropicInputForEstimate(chatReq))
	outputReserve := usageest.ReserveOutputTokens(chatReq.MaxTokens, int(authCtx.MaxOutputTokens), h.deps.DefaultMaxOutputTokens)
	reserveTokens := int64(inputEstimate + outputReserve)
	allowed, _, err := h.deps.RateLimiter.AllowRPM(c.Request.Context(), authCtx.KeyID.String(), authCtx.RPMLimit)
	if err != nil {
		h.logRejected(c, authCtx, &resolved, http.StatusServiceUnavailable, "rate_limit_unavailable", "error")
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "rate_limit_unavailable")
		return
	}
	if !allowed {
		h.logRejected(c, authCtx, &resolved, http.StatusTooManyRequests, "request_rate_limited", "rejected")
		middleware.AbortJSON(c, http.StatusTooManyRequests, "request_rate_limited")
		return
	}
	allowed, _, err = h.deps.RateLimiter.ReserveTPM(c.Request.Context(), authCtx.KeyID.String(), reserveTokens, authCtx.TPMLimit)
	if err != nil {
		h.logRejected(c, authCtx, &resolved, http.StatusServiceUnavailable, "rate_limit_unavailable", "error")
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "rate_limit_unavailable")
		return
	}
	if !allowed {
		h.logRejected(c, authCtx, &resolved, http.StatusTooManyRequests, "token_rate_limited", "rejected")
		middleware.AbortJSON(c, http.StatusTooManyRequests, "token_rate_limited")
		return
	}
	tpmReserved := authCtx.TPMLimit > 0 && reserveTokens > 0
	releaseTPM := func() {
		if tpmReserved {
			_ = h.deps.RateLimiter.AdjustTPM(context.Background(), authCtx.KeyID.String(), -reserveTokens)
			tpmReserved = false
		}
	}
	defer releaseTPM()
	allowed, release, err := h.deps.RateLimiter.AcquireConcurrency(c.Request.Context(), authCtx.KeyID.String(), authCtx.MaxConcurrent)
	if err != nil {
		h.logRejected(c, authCtx, &resolved, http.StatusServiceUnavailable, "rate_limit_unavailable", "error")
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "rate_limit_unavailable")
		return
	}
	if !allowed {
		h.logRejected(c, authCtx, &resolved, http.StatusTooManyRequests, "concurrency_limited", "rejected")
		middleware.AbortJSON(c, http.StatusTooManyRequests, "concurrency_limited")
		return
	}
	defer func() {
		if release != nil {
			_ = release(context.Background())
		}
	}()

	estimatedUsage := provider.ChatUsage{PromptTokens: inputEstimate, CompletionTokens: outputReserve, TotalTokens: inputEstimate + outputReserve}
	estimatedCostMicros := costMicros(estimatedUsage, price)
	policies, err := h.budgetPolicies(c.Request.Context(), authCtx, resolved.Model.ID, reserveTokens, estimatedCostMicros)
	if err != nil {
		h.logRejected(c, authCtx, &resolved, http.StatusInternalServerError, "budget_unavailable", "error")
		middleware.AbortJSON(c, http.StatusInternalServerError, "budget_unavailable")
		return
	}
	if _, err := h.deps.BudgetService.Reserve(c.Request.Context(), budget.ReserveInput{
		RequestID:           chatReq.RequestID,
		KeyID:               authCtx.KeyID,
		UserID:              authCtx.UserID,
		EstimatedTokens:     reserveTokens,
		EstimatedCostMicros: estimatedCostMicros,
		Policies:            policies,
	}); err != nil {
		if errors.Is(err, budget.ErrBudgetExceeded) {
			h.logRejected(c, authCtx, &resolved, http.StatusPaymentRequired, "budget_exceeded", "rejected")
			middleware.AbortJSON(c, http.StatusPaymentRequired, "budget_exceeded")
			return
		}
		h.logRejected(c, authCtx, &resolved, http.StatusServiceUnavailable, "budget_unavailable", "error")
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "budget_unavailable")
		return
	}
	reserved := true
	cancelReserve := func() {
		if reserved {
			_ = h.deps.BudgetService.Cancel(context.Background(), chatReq.RequestID)
			reserved = false
		}
	}
	defer cancelReserve()

	allowed, err = h.deps.Breaker.Allow(c.Request.Context(), repo.ToUUID(resolved.Provider.ID))
	if err != nil {
		h.logRejected(c, authCtx, &resolved, http.StatusServiceUnavailable, "provider_circuit_unavailable", "error")
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "provider_circuit_unavailable")
		return
	}
	if !allowed {
		h.logRejected(c, authCtx, &resolved, http.StatusServiceUnavailable, "provider_circuit_open", "rejected")
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "provider_circuit_open")
		return
	}

	if chatReq.Stream {
		h.handleStream(c, req.Mode, chatReq, authCtx, resolved, price, req.StartedAt, cancelReserve, &reserved, &tpmReserved, reserveTokens)
		return
	}
	h.handleNonStream(c, req.Mode, chatReq, authCtx, resolved, price, req.StartedAt, cancelReserve, &reserved, &tpmReserved, reserveTokens)
}

func (h *Handler) handleNonStream(c *gin.Context, mode proxyMode, req provider.ChatRequest, authCtx middleware.AuthContext, resolved middleware.ResolvedModel, price db.ModelPrice, startedAt time.Time, cancelReserve func(), reserved *bool, tpmReserved *bool, reservedTokens int64) {
	providerClient, err := h.deps.ProviderFactory(resolved.Provider)
	if err != nil {
		h.logRejected(c, authCtx, &resolved, http.StatusServiceUnavailable, "provider_secret_unavailable", "error")
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "provider_secret_unavailable")
		return
	}
	resp, err := h.callNonStreamProvider(c.Request.Context(), mode, providerClient, req)
	if err != nil {
		_ = h.deps.Breaker.RecordFailure(context.Background(), repo.ToUUID(resolved.Provider.ID), providerErrorCode(err))
		_ = h.writeUsage(c.Request.Context(), req.RequestID, authCtx, resolved, price, provider.ChatUsage{}, startedAt, "error", providerErrorCode(err), false, false, false, nil)
		middleware.AbortJSON(c, providerHTTPStatus(err), providerErrorCode(err))
		return
	}
	_ = h.deps.Breaker.RecordSuccess(context.Background(), repo.ToUUID(resolved.Provider.ID))

	usage := resp.Usage
	estimated := false
	if usage == nil {
		estimated = true
		input := usageest.EstimateInputTokens(anthropicInputForEstimate(req))
		usage = &provider.ChatUsage{
			PromptTokens:     input,
			CompletionTokens: 0,
			TotalTokens:      input,
		}
	}
	if err := h.writeUsage(c.Request.Context(), req.RequestID, authCtx, resolved, price, *usage, startedAt, "success", "", false, false, estimated, nil); err != nil {
		middleware.AbortJSON(c, http.StatusInternalServerError, "usage_write_failed")
		return
	}
	if err := h.deps.BudgetService.Finalize(c.Request.Context(), req.RequestID, int64(usage.TotalTokens), costMicros(*usage, price)); err != nil {
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "budget_finalize_failed")
		return
	}
	*reserved = false
	_ = h.deps.RateLimiter.AdjustTPM(context.Background(), authCtx.KeyID.String(), int64(usage.TotalTokens)-reservedTokens)
	*tpmReserved = false
	c.Data(resp.StatusCode, "application/json", resp.Body)
}

func (h *Handler) handleStream(c *gin.Context, mode proxyMode, req provider.ChatRequest, authCtx middleware.AuthContext, resolved middleware.ResolvedModel, price db.ModelPrice, startedAt time.Time, cancelReserve func(), reserved *bool, tpmReserved *bool, reservedTokens int64) {
	providerClient, err := h.deps.ProviderFactory(resolved.Provider)
	if err != nil {
		h.logRejected(c, authCtx, &resolved, http.StatusServiceUnavailable, "provider_secret_unavailable", "error")
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "provider_secret_unavailable")
		return
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	if mode == proxyModeOpenAI {
		req.Raw = ensureStreamOptions(req.Raw)
	}
	events, errs := h.callStreamProvider(ctx, mode, providerClient, req)

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	writer := c.Writer
	flusher, _ := writer.(http.Flusher)
	var text string
	var finalUsage *provider.ChatUsage
	var firstTokenLatency *int32
	status := "success"

	for event := range events {
		if event.Done && mode == proxyModeOpenAI {
			_, _ = writer.Write([]byte("data: [DONE]\n\n"))
			if flusher != nil {
				flusher.Flush()
			}
			break
		}
		if event.TextDelta != "" {
			if firstTokenLatency == nil {
				v := int32(time.Since(startedAt).Milliseconds())
				firstTokenLatency = &v
			}
			text += event.TextDelta
		}
		if event.Usage != nil {
			finalUsage = mergeStreamUsage(finalUsage, event.Usage)
		}
		if len(event.Data) > 0 {
			if mode == proxyModeAnthropic && event.Event != "" {
				_, _ = writer.Write([]byte("event: "))
				_, _ = writer.Write([]byte(event.Event))
				_, _ = writer.Write([]byte("\n"))
			}
			_, _ = writer.Write([]byte("data: "))
			_, _ = writer.Write(event.Data)
			_, _ = writer.Write([]byte("\n\n"))
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
	streamErr := <-errs
	if streamErr != nil {
		status = "interrupted"
		_ = h.deps.Breaker.RecordFailure(context.Background(), repo.ToUUID(resolved.Provider.ID), providerErrorCode(streamErr))
	} else {
		_ = h.deps.Breaker.RecordSuccess(context.Background(), repo.ToUUID(resolved.Provider.ID))
	}
	usage := finalUsage
	estimated := false
	if usage == nil {
		estimated = true
		output := usageest.EstimateOutputTokens(text)
		input := usageest.EstimateInputTokens(anthropicInputForEstimate(req))
		usage = &provider.ChatUsage{
			PromptTokens:     input,
			CompletionTokens: output,
			TotalTokens:      input + output,
		}
	}
	_ = h.writeUsage(context.Background(), req.RequestID, authCtx, resolved, price, *usage, startedAt, status, providerErrorCode(streamErr), true, status == "interrupted", estimated, firstTokenLatency)
	_ = h.deps.BudgetService.Finalize(context.Background(), req.RequestID, int64(usage.TotalTokens), costMicros(*usage, price))
	*reserved = false
	_ = h.deps.RateLimiter.AdjustTPM(context.Background(), authCtx.KeyID.String(), int64(usage.TotalTokens)-reservedTokens)
	*tpmReserved = false
}

func (h *Handler) resolvePricedModel(c *gin.Context, authCtx middleware.AuthContext, raw []byte) (middleware.ResolvedModel, db.ModelPrice, bool) {
	resolved, ok := h.resolveModel(c, authCtx, raw)
	if !ok {
		return middleware.ResolvedModel{}, db.ModelPrice{}, false
	}

	price, err := h.deps.Store.GetActiveModelPrice(c.Request.Context(), db.GetActiveModelPriceParams{
		ModelID:       resolved.Model.ID,
		EffectiveFrom: pgtype.Timestamptz{Time: time.Now(), Valid: true},
	})
	if err != nil {
		h.logRejected(c, authCtx, &resolved, http.StatusForbidden, "price_not_configured", "rejected")
		middleware.AbortJSON(c, http.StatusForbidden, "price_not_configured")
		return middleware.ResolvedModel{}, db.ModelPrice{}, false
	}
	return resolved, price, true
}

func (h *Handler) resolveModel(c *gin.Context, authCtx middleware.AuthContext, raw []byte) (middleware.ResolvedModel, bool) {
	resolved, err := middleware.ResolveModel(c.Request.Context(), h.deps.Store, repo.ToPgUUID(authCtx.KeyID), raw)
	if err != nil {
		status, code := resolverHTTPError(err)
		h.logRejected(c, authCtx, nil, status, code, "rejected")
		middleware.AbortJSON(c, status, code)
		return middleware.ResolvedModel{}, false
	}
	return resolved, true
}

func (h *Handler) callNonStreamProvider(ctx context.Context, mode proxyMode, client ProviderClient, req provider.ChatRequest) (*provider.ChatResponse, error) {
	if mode == proxyModeAnthropic {
		return client.AnthropicMessages(ctx, req)
	}
	return client.ChatCompletion(ctx, req)
}

func (h *Handler) callStreamProvider(ctx context.Context, mode proxyMode, client ProviderClient, req provider.ChatRequest) (<-chan provider.StreamEvent, <-chan error) {
	if mode == proxyModeAnthropic {
		return client.AnthropicMessagesStream(ctx, req)
	}
	return client.ChatCompletionStream(ctx, req)
}

func (h *Handler) budgetPolicies(ctx context.Context, authCtx middleware.AuthContext, modelID pgtype.UUID, estimatedTokens int64, estimatedCostMicros int64) ([]budget.PolicyReservation, error) {
	rows, err := h.deps.Store.ListActiveBudgetPoliciesForTargets(ctx, db.ListActiveBudgetPoliciesForTargetsParams{
		TargetID:   repo.ToPgUUID(authCtx.KeyID),
		TargetID_2: repo.ToPgUUID(authCtx.UserID),
		TargetID_3: modelID,
	})
	if err != nil {
		return nil, err
	}
	policies := make([]budget.PolicyReservation, 0, len(rows))
	for _, row := range rows {
		if row.ActionOnExceed == "alert_only" {
			continue
		}
		limitTokens := int64(0)
		if row.LimitTokens != nil {
			limitTokens = *row.LimitTokens
		}
		limitCostMicros, err := currencyLimitMicros(row.LimitCurrency)
		if err != nil {
			return nil, err
		}
		policies = append(policies, budget.PolicyReservation{
			PolicyID:            repo.ToUUID(row.ID),
			PeriodKey:           budget.PeriodKey(row.BudgetType, time.Now()),
			LimitTokens:         limitTokens,
			LimitCostMicros:     limitCostMicros,
			EstimatedTokens:     estimatedTokens,
			EstimatedCostMicros: estimatedCostMicros,
		})
	}
	return policies, nil
}

func (h *Handler) writeUsage(ctx context.Context, requestID string, authCtx middleware.AuthContext, resolved middleware.ResolvedModel, price db.ModelPrice, usage provider.ChatUsage, startedAt time.Time, status string, errorType string, streaming bool, interrupted bool, estimated bool, firstTokenLatency *int32) error {
	billingResult, err := billing.Calculate(usage, price)
	if err != nil {
		return err
	}
	upstreamCost := numeric(billingResult.UpstreamCost)
	internalCost := numeric(billingResult.InternalCost)
	if firstTokenLatency == nil && !streaming {
		firstTokenLatency = nil
	}
	source := "upstream"
	if estimated {
		source = "estimated"
	}
	var errorPtr *string
	if errorType != "" {
		errorPtr = &errorType
	}
	_, err = h.deps.Store.InsertUsageEvent(ctx, db.InsertUsageEventParams{
		RequestID:            requestID,
		UserID:               repo.ToPgUUID(authCtx.UserID),
		KeyID:                repo.ToPgUUID(authCtx.KeyID),
		ProviderID:           resolved.Provider.ID,
		ModelID:              resolved.Model.ID,
		RequestStatus:        status,
		ErrorType:            errorPtr,
		InputTokens:          int32(usage.PromptTokens),
		OutputTokens:         int32(usage.CompletionTokens),
		TotalTokens:          int32(usage.TotalTokens),
		CacheHitInputTokens:  int32(usage.CacheHitInputTokens),
		CacheMissInputTokens: int32(usage.CacheMissInputTokens),
		UpstreamCost:         upstreamCost,
		InternalCost:         internalCost,
		Currency:             billingResult.Currency,
		LatencyMs:            int32(time.Since(startedAt).Milliseconds()),
		FirstTokenLatencyMs:  firstTokenLatency,
		UsageSource:          source,
		IsEstimated:          estimated,
		ReconciliationStatus: "completed",
		IsStreaming:          streaming,
		StreamInterrupted:    interrupted,
	})
	if err != nil {
		return err
	}
	if h.deps.StatsWriter == nil {
		return nil
	}
	statsRow := stats.UsageStats{
		KeyID:              authCtx.KeyID,
		UserID:             authCtx.UserID,
		ModelID:            repo.ToUUID(resolved.Model.ID),
		RequestCount:       1,
		InputTokens:        int64(usage.PromptTokens),
		OutputTokens:       int64(usage.CompletionTokens),
		TotalTokens:        int64(usage.TotalTokens),
		InternalCostMicros: billingResult.CostMicros,
		UpstreamCostMicros: billingResult.CostMicros,
	}
	if status == "success" {
		statsRow.SuccessCount = 1
	} else {
		statsRow.ErrorCount = 1
	}
	if estimated {
		statsRow.EstimatedCount = 1
	}
	return h.deps.StatsWriter.Record(ctx, statsRow)
}

func costMicros(usage provider.ChatUsage, price db.ModelPrice) int64 {
	result, err := billing.Calculate(usage, price)
	if err != nil {
		return 0
	}
	return result.CostMicros
}

func providerErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var providerErr *provider.Error
	if errors.As(err, &providerErr) {
		return string(providerErr.Code)
	}
	return "provider_error"
}

func providerHTTPStatus(err error) int {
	var providerErr *provider.Error
	if errors.As(err, &providerErr) {
		return providerErr.StatusCode
	}
	return http.StatusBadGateway
}

func resolverHTTPError(err error) (int, string) {
	var resolverErr *middleware.ResolverError
	if errors.As(err, &resolverErr) {
		return resolverErr.StatusCode, resolverErr.Code
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return http.StatusForbidden, "model_not_available"
	}
	return http.StatusInternalServerError, "model_resolve_failed"
}

func (h *Handler) logRejected(c *gin.Context, authCtx middleware.AuthContext, resolved *middleware.ResolvedModel, httpStatus int, code string, status string) {
	if logged, ok := c.Get("gateway_rejection_logged"); ok {
		if loggedBool, ok := logged.(bool); ok && loggedBool {
			return
		}
	}
	c.Set("gateway_rejection_logged", true)
	params := db.InsertGatewayRequestLogParams{
		RequestID:  middleware.GetRequestID(c),
		UserID:     repo.ToPgUUID(authCtx.UserID),
		KeyID:      repo.ToPgUUID(authCtx.KeyID),
		Status:     status,
		ErrorCode:  code,
		HttpStatus: int32(httpStatus),
	}
	if resolved != nil {
		params.ProviderID = resolved.Provider.ID
		params.ModelID = resolved.Model.ID
	}
	_, _ = h.deps.Store.InsertGatewayRequestLog(c.Request.Context(), params)
}

func ensureStreamOptions(raw []byte) []byte {
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil {
		return raw
	}
	streamOptions := json.RawMessage(`{"include_usage":true}`)
	body["stream_options"] = streamOptions
	out, err := json.Marshal(body)
	if err != nil {
		return raw
	}
	return out
}

func replaceModel(raw []byte, upstreamName string) []byte {
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil {
		return raw
	}
	modelRaw, err := json.Marshal(upstreamName)
	if err != nil {
		return raw
	}
	body["model"] = modelRaw
	out, err := json.Marshal(body)
	if err != nil {
		return raw
	}
	return out
}

func forwardedAnthropicHeaders(header http.Header) map[string]string {
	out := make(map[string]string)
	for _, name := range []string{"Anthropic-Version", "Anthropic-Beta"} {
		if value := strings.TrimSpace(header.Get(name)); value != "" {
			out[name] = value
		}
	}
	return out
}

func anthropicInputForEstimate(req provider.ChatRequest) []byte {
	if len(req.System) == 0 {
		return req.Messages
	}
	return append(append([]byte{}, req.System...), req.Messages...)
}

func mergeStreamUsage(current *provider.ChatUsage, next *provider.ChatUsage) *provider.ChatUsage {
	if next == nil {
		return current
	}
	if current == nil {
		merged := *next
		if merged.TotalTokens == 0 {
			merged.TotalTokens = merged.PromptTokens + merged.CompletionTokens
		}
		return &merged
	}
	merged := *current
	if next.PromptTokens > 0 {
		merged.PromptTokens = next.PromptTokens
	}
	if next.CompletionTokens > 0 {
		merged.CompletionTokens = next.CompletionTokens
	}
	if next.CacheHitInputTokens > 0 {
		merged.CacheHitInputTokens = next.CacheHitInputTokens
	}
	if next.CacheMissInputTokens > 0 {
		merged.CacheMissInputTokens = next.CacheMissInputTokens
	}
	if next.TotalTokens > 0 && next.PromptTokens == 0 && next.CompletionTokens == 0 {
		merged.TotalTokens = next.TotalTokens
	} else {
		merged.TotalTokens = merged.PromptTokens + merged.CompletionTokens
	}
	return &merged
}

func numeric(value string) pgtype.Numeric {
	var n pgtype.Numeric
	_ = n.Scan(value)
	return n
}

func currencyLimitMicros(value pgtype.Numeric) (int64, error) {
	if !value.Valid {
		return 0, nil
	}
	raw, err := value.Value()
	if err != nil {
		return 0, err
	}
	rat := new(big.Rat)
	if _, ok := rat.SetString(fmtValue(raw)); !ok {
		return 0, errors.New("invalid limit_currency")
	}
	return roundMicros(rat), nil
}

func roundMicros(value *big.Rat) int64 {
	scaled := new(big.Rat).Mul(value, big.NewRat(1_000_000, 1))
	num := new(big.Int).Set(scaled.Num())
	den := scaled.Denom()
	quotient, remainder := new(big.Int).QuoRem(num, den, new(big.Int))
	if new(big.Int).Mul(remainder, big.NewInt(2)).Cmp(den) >= 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	return quotient.Int64()
}

func fmtValue(value any) string {
	if value == nil {
		return "0"
	}
	return fmt.Sprint(value)
}
