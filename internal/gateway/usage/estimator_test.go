package usage

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEstimateInputTokensUsesCeilLenOverThreeWithMinimumOne(t *testing.T) {
	assert.Equal(t, 1, EstimateInputTokens(nil))
	assert.Equal(t, 1, EstimateInputTokens([]byte("a")))
	assert.Equal(t, 1, EstimateInputTokens([]byte("abc")))
	assert.Equal(t, 2, EstimateInputTokens([]byte("abcd")))
}

func TestEstimateOutputTokensUsesCeilLenOverThreeWithMinimumZero(t *testing.T) {
	assert.Equal(t, 0, EstimateOutputTokens(""))
	assert.Equal(t, 1, EstimateOutputTokens("a"))
	assert.Equal(t, 1, EstimateOutputTokens("abc"))
	assert.Equal(t, 2, EstimateOutputTokens("abcd"))
}

func TestReserveOutputTokensPicksFirstPositiveValue(t *testing.T) {
	maxTokens := 128

	assert.Equal(t, 128, ReserveOutputTokens(&maxTokens, 256, 512))
	assert.Equal(t, 256, ReserveOutputTokens(nil, 256, 512))
	assert.Equal(t, 512, ReserveOutputTokens(nil, 0, 512))
	assert.Equal(t, 0, ReserveOutputTokens(nil, 0, 0))
}
