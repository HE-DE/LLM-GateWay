-- name: CreateModelPrice :one
INSERT INTO model_prices (
    model_id, input_price_per_1k, output_price_per_1k,
    cache_hit_price_per_1k, cache_miss_price_per_1k,
    currency, effective_from, effective_until, version
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetActiveModelPrice :one
SELECT * FROM model_prices
WHERE model_id = $1
  AND effective_from <= $2
  AND (effective_until IS NULL OR effective_until > $2)
ORDER BY effective_from DESC, version DESC
LIMIT 1;

-- name: ListModelPrices :many
SELECT * FROM model_prices ORDER BY created_at DESC LIMIT $1 OFFSET $2;
