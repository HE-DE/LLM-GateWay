package billing

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/provider"
)

func TestCalculateCostUsesInputOutputAndCachePrices(t *testing.T) {
	result, err := Calculate(provider.ChatUsage{
		PromptTokens:         1000,
		CompletionTokens:     500,
		CacheHitInputTokens:  200,
		CacheMissInputTokens: 300,
	}, price("0.002", "0.004", "0.0002", "0.001", "CNY"))

	require.NoError(t, err)
	assert.Equal(t, "0.004340", result.UpstreamCost)
	assert.Equal(t, "0.004340", result.InternalCost)
	assert.EqualValues(t, 4340, result.CostMicros)
	assert.Equal(t, "CNY", result.Currency)
}

func TestCalculateCostFallsBackToInputPriceForMissingCachePrices(t *testing.T) {
	result, err := Calculate(provider.ChatUsage{
		PromptTokens:         1000,
		CompletionTokens:     1000,
		CacheHitInputTokens:  250,
		CacheMissInputTokens: 250,
	}, price("0.001", "0.002", "", "", "USD"))

	require.NoError(t, err)
	assert.Equal(t, "0.003500", result.UpstreamCost)
	assert.EqualValues(t, 3500, result.CostMicros)
	assert.Equal(t, "USD", result.Currency)
}

func price(input, output, cacheHit, cacheMiss, currency string) db.ModelPrice {
	return db.ModelPrice{
		InputPricePer1k:     numeric(input),
		OutputPricePer1k:    numeric(output),
		CacheHitPricePer1k:  numeric(cacheHit),
		CacheMissPricePer1k: numeric(cacheMiss),
		Currency:            currency,
	}
}

func numeric(value string) pgtype.Numeric {
	var n pgtype.Numeric
	if value == "" {
		return n
	}
	if err := n.Scan(value); err != nil {
		panic(err)
	}
	return n
}
