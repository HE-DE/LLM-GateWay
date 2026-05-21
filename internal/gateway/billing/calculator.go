package billing

import (
	"fmt"
	"math/big"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/provider"
)

type Result struct {
	UpstreamCost string
	InternalCost string
	CostMicros   int64
	Currency     string
}

func Calculate(usage provider.ChatUsage, price db.ModelPrice) (Result, error) {
	inputPrice, err := numericRat(price.InputPricePer1k)
	if err != nil {
		return Result{}, err
	}
	outputPrice, err := numericRat(price.OutputPricePer1k)
	if err != nil {
		return Result{}, err
	}
	cacheHitPrice, err := nullablePrice(price.CacheHitPricePer1k, inputPrice)
	if err != nil {
		return Result{}, err
	}
	cacheMissPrice, err := nullablePrice(price.CacheMissPricePer1k, inputPrice)
	if err != nil {
		return Result{}, err
	}

	total := new(big.Rat)
	total.Add(total, tokenCost(usage.PromptTokens, inputPrice))
	total.Add(total, tokenCost(usage.CompletionTokens, outputPrice))
	total.Add(total, tokenCost(usage.CacheHitInputTokens, cacheHitPrice))
	total.Add(total, tokenCost(usage.CacheMissInputTokens, cacheMissPrice))

	currency := price.Currency
	if currency == "" {
		currency = "CNY"
	}
	return Result{
		UpstreamCost: total.FloatString(6),
		InternalCost: total.FloatString(6),
		CostMicros:   roundMicros(total),
		Currency:     currency,
	}, nil
}

func tokenCost(tokens int, pricePer1k *big.Rat) *big.Rat {
	cost := new(big.Rat).Mul(big.NewRat(int64(tokens), 1), pricePer1k)
	return cost.Quo(cost, big.NewRat(1000, 1))
}

func nullablePrice(value pgtype.Numeric, fallback *big.Rat) (*big.Rat, error) {
	if !value.Valid {
		return new(big.Rat).Set(fallback), nil
	}
	return numericRat(value)
}

func numericRat(value pgtype.Numeric) (*big.Rat, error) {
	if !value.Valid {
		return big.NewRat(0, 1), nil
	}
	text, err := value.Value()
	if err != nil {
		return nil, err
	}
	rat := new(big.Rat)
	if _, ok := rat.SetString(fmt.Sprint(text)); !ok {
		return nil, fmt.Errorf("parse numeric %q", text)
	}
	return rat, nil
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
