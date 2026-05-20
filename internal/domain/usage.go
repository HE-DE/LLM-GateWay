package domain

import (
	"time"

	"github.com/google/uuid"
)

type RequestStatus string

const (
	RequestStatusSuccess     RequestStatus = "success"
	RequestStatusError       RequestStatus = "error"
	RequestStatusInterrupted RequestStatus = "interrupted"
	RequestStatusTimeout     RequestStatus = "timeout"
	RequestStatusRejected    RequestStatus = "rejected"
)

type UsageSource string

const (
	UsageSourceUpstream  UsageSource = "upstream"
	UsageSourceEstimated UsageSource = "estimated"
	UsageSourceManual    UsageSource = "manual"
)

type ReconciliationStatus string

const (
	ReconciliationPending   ReconciliationStatus = "pending"
	ReconciliationCompleted ReconciliationStatus = "completed"
	ReconciliationSkipped   ReconciliationStatus = "skipped"
)

type UsageEvent struct {
	ID                   uuid.UUID            `json:"id"`
	RequestID            string               `json:"request_id"`
	UserID               uuid.UUID            `json:"user_id"`
	KeyID                uuid.UUID            `json:"key_id"`
	ProviderID           uuid.UUID            `json:"provider_id"`
	ModelID              uuid.UUID            `json:"model_id"`
	RequestStatus        RequestStatus        `json:"request_status"`
	ErrorType            *string              `json:"error_type"`
	InputTokens          int                  `json:"input_tokens"`
	OutputTokens         int                  `json:"output_tokens"`
	TotalTokens          int                  `json:"total_tokens"`
	CacheHitInputTokens  int                  `json:"cache_hit_input_tokens"`
	CacheMissInputTokens int                  `json:"cache_miss_input_tokens"`
	UpstreamCost         float64              `json:"upstream_cost"`
	InternalCost         float64              `json:"internal_cost"`
	Currency             string               `json:"currency"`
	LatencyMs            int                  `json:"latency_ms"`
	FirstTokenLatencyMs  *int                 `json:"first_token_latency_ms"`
	UsageSource          UsageSource          `json:"usage_source"`
	IsEstimated          bool                 `json:"is_estimated"`
	ReconciliationStatus ReconciliationStatus `json:"reconciliation_status"`
	IsStreaming          bool                 `json:"is_streaming"`
	StreamInterrupted    bool                 `json:"stream_interrupted"`
	CreatedAt            time.Time            `json:"created_at"`
}
