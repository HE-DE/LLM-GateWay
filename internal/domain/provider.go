package domain

import (
	"time"

	"github.com/google/uuid"
)

type ProviderType string

const (
	ProviderTypeDeepSeek ProviderType = "deepseek"
)

type CircuitState string

const (
	CircuitClosed   CircuitState = "closed"
	CircuitOpen     CircuitState = "open"
	CircuitHalfOpen CircuitState = "half_open"
)

type Provider struct {
	ID              uuid.UUID    `json:"id"`
	Name            string       `json:"name"`
	ProviderType    ProviderType `json:"provider_type"`
	BaseURL         string       `json:"base_url"`
	APIKeyEncrypted string       `json:"-"`
	IsEnabled       bool         `json:"is_enabled"`
	CircuitState    CircuitState `json:"circuit_state"`
	CreatedAt       time.Time    `json:"created_at"`
	UpdatedAt       time.Time    `json:"updated_at"`
}

type Model struct {
	ID               uuid.UUID `json:"id"`
	ProviderID       uuid.UUID `json:"provider_id"`
	PlatformName     string    `json:"platform_name"`
	UpstreamName     string    `json:"upstream_name"`
	IsEnabled        bool      `json:"is_enabled"`
	MaxContextTokens int       `json:"max_context_tokens"`
	MaxOutputTokens  int       `json:"max_output_tokens"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type ModelPrice struct {
	ID                  uuid.UUID  `json:"id"`
	ModelID             uuid.UUID  `json:"model_id"`
	InputPricePer1K     float64    `json:"input_price_per_1k"`
	OutputPricePer1K    float64    `json:"output_price_per_1k"`
	CacheHitPricePer1K  *float64   `json:"cache_hit_price_per_1k"`
	CacheMissPricePer1K *float64   `json:"cache_miss_price_per_1k"`
	Currency            string     `json:"currency"`
	EffectiveFrom       time.Time  `json:"effective_from"`
	EffectiveUntil      *time.Time `json:"effective_until"`
	Version             int        `json:"version"`
}
