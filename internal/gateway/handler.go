package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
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

	resolved, err := middleware.ResolveModel(c.Request.Context(), h.deps.Store, repo.ToPgUUID(authCtx.KeyID), raw)
	if err != nil {
		writeResolverError(c, err)
		return
	}
	chatReq.Model = resolved.Model.UpstreamName

	price, err := h.deps.Store.GetActiveModelPrice(c.Request.Context(), db.GetActiveModelPriceParams{
		ModelID:       resolved.Model.ID,
		EffectiveFrom: pgtype.Timestamptz{Time: time.Now(), Valid: true},
	})
	if err != nil {
		middleware.AbortJSON(c, http.StatusForbidden, "price_not_configured")
		return
	}
	allowed, _, err := h.deps.RateLimiter.AllowRPM(c.Request.Context(), authCtx.KeyID.String(), authCtx.RPMLimit)
	if err != nil {
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "rate_limit_unavailable")
		return
	}
	if !allowed {
		middleware.AbortJSON(c, http.StatusTooManyRequests, "request_rate_limited")
		return
	}
	allowed, release, err := h.deps.RateLimiter.AcquireConcurrency(c.Request.Context(), authCtx.KeyID.String(), authCtx.MaxConcurrent)
	if err != nil {
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "rate_limit_unavailable")
		return
	}
	if !allowed {
		middleware.AbortJSON(c, http.StatusTooManyRequests, "concurrency_limited")
		return
	}
	defer func() {
		if release != nil {
			_ = release(context.Background())
		}
	}()

	inputEstimate := usageest.EstimateInputTokens(chatReq.Messages)
	outputReserve := usageest.ReserveOutputTokens(chatReq.MaxTokens, int(authCtx.MaxOutputTokens), h.deps.DefaultMaxOutputTokens)
	reserveTokens := int64(inputEstimate + outputReserve)
	policies, err := h.budgetPolicies(c.Request.Context(), authCtx, resolved.Model.ID, reserveTokens)
	if err != nil {
		middleware.AbortJSON(c, http.StatusInternalServerError, "budget_unavailable")
		return
	}
	if _, err := h.deps.BudgetService.Reserve(c.Request.Context(), budget.ReserveInput{
		RequestID:           chatReq.RequestID,
		KeyID:               authCtx.KeyID,
		UserID:              authCtx.UserID,
		EstimatedTokens:     reserveTokens,
		EstimatedCostMicros: 0,
		Policies:            policies,
	}); err != nil {
		if errors.Is(err, budget.ErrBudgetExceeded) {
			middleware.AbortJSON(c, http.StatusPaymentRequired, "budget_exceeded")
			return
		}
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
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "provider_circuit_unavailable")
		return
	}
	if !allowed {
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "provider_circuit_open")
		return
	}

	if chatReq.Stream {
		h.handleStream(c, chatReq, authCtx, resolved, price, startedAt, cancelReserve, &reserved)
		return
	}
	h.handleNonStream(c, chatReq, authCtx, resolved, price, startedAt, cancelReserve, &reserved)
}

func (h *Handler) handleNonStream(c *gin.Context, req provider.ChatRequest, authCtx middleware.AuthContext, resolved middleware.ResolvedModel, price db.ModelPrice, startedAt time.Time, cancelReserve func(), reserved *bool) {
	providerClient, err := h.deps.ProviderFactory(resolved.Provider)
	if err != nil {
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "provider_secret_unavailable")
		return
	}
	resp, err := providerClient.ChatCompletion(c.Request.Context(), req)
	if err != nil {
		_ = h.deps.Breaker.RecordFailure(context.Background(), repo.ToUUID(resolved.Provider.ID), providerErrorCode(err))
		h.writeUsage(c.Request.Context(), req.RequestID, authCtx, resolved, price, provider.ChatUsage{}, startedAt, "error", providerErrorCode(err), false, false, false, nil)
		middleware.AbortJSON(c, providerHTTPStatus(err), providerErrorCode(err))
		return
	}
	_ = h.deps.Breaker.RecordSuccess(context.Background(), repo.ToUUID(resolved.Provider.ID))

	usage := resp.Usage
	estimated := false
	if usage == nil {
		estimated = true
		usage = &provider.ChatUsage{
			PromptTokens:     usageest.EstimateInputTokens(req.Messages),
			CompletionTokens: 0,
			TotalTokens:      usageest.EstimateInputTokens(req.Messages),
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
	_, _, _ = h.deps.RateLimiter.RecordTPM(context.Background(), authCtx.KeyID.String(), int64(usage.TotalTokens), authCtx.TPMLimit)
	c.Data(resp.StatusCode, "application/json", resp.Body)
}

func (h *Handler) handleStream(c *gin.Context, req provider.ChatRequest, authCtx middleware.AuthContext, resolved middleware.ResolvedModel, price db.ModelPrice, startedAt time.Time, cancelReserve func(), reserved *bool) {
	providerClient, err := h.deps.ProviderFactory(resolved.Provider)
	if err != nil {
		middleware.AbortJSON(c, http.StatusServiceUnavailable, "provider_secret_unavailable")
		return
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	req.Raw = ensureStreamOptions(req.Raw)
	events, errs := providerClient.ChatCompletionStream(ctx, req)

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	writer := c.Writer
	flusher, _ := writer.(http.Flusher)
	var text string
	var finalUsage *provider.ChatUsage
	var firstTokenLatency *int32
	status := "success"

	for event := range events {
		if event.Done {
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
			finalUsage = event.Usage
		}
		if len(event.Data) > 0 {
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
		input := usageest.EstimateInputTokens(req.Messages)
		usage = &provider.ChatUsage{
			PromptTokens:     input,
			CompletionTokens: output,
			TotalTokens:      input + output,
		}
	}
	_ = h.writeUsage(context.Background(), req.RequestID, authCtx, resolved, price, *usage, startedAt, status, providerErrorCode(streamErr), true, status == "interrupted", estimated, firstTokenLatency)
	_ = h.deps.BudgetService.Finalize(context.Background(), req.RequestID, int64(usage.TotalTokens), costMicros(*usage, price))
	*reserved = false
	_, _, _ = h.deps.RateLimiter.RecordTPM(context.Background(), authCtx.KeyID.String(), int64(usage.TotalTokens), authCtx.TPMLimit)
}

func (h *Handler) budgetPolicies(ctx context.Context, authCtx middleware.AuthContext, modelID pgtype.UUID, estimatedTokens int64) ([]budget.PolicyReservation, error) {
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
		limitTokens := int64(0)
		if row.LimitTokens != nil {
			limitTokens = *row.LimitTokens
		}
		policies = append(policies, budget.PolicyReservation{
			PolicyID:        repo.ToUUID(row.ID),
			PeriodKey:       budget.PeriodKey(row.BudgetType, time.Now()),
			LimitTokens:     limitTokens,
			EstimatedTokens: estimatedTokens,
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

func writeResolverError(c *gin.Context, err error) {
	var resolverErr *middleware.ResolverError
	if errors.As(err, &resolverErr) {
		middleware.AbortJSON(c, resolverErr.StatusCode, resolverErr.Code)
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		middleware.AbortJSON(c, http.StatusForbidden, "model_not_available")
		return
	}
	middleware.AbortJSON(c, http.StatusInternalServerError, "model_resolve_failed")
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

func numeric(value string) pgtype.Numeric {
	var n pgtype.Numeric
	_ = n.Scan(value)
	return n
}
