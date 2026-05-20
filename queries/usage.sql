-- name: InsertUsageEvent :one
INSERT INTO usage_events (request_id, user_id, key_id, provider_id, model_id, request_status, error_type, input_tokens, output_tokens, total_tokens, cache_hit_input_tokens, cache_miss_input_tokens, upstream_cost, internal_cost, currency, latency_ms, first_token_latency_ms, usage_source, is_estimated, reconciliation_status, is_streaming, stream_interrupted) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22) RETURNING *;

-- name: GetPendingReconciliation :many
SELECT * FROM usage_events WHERE reconciliation_status = 'pending' AND created_at > $1 AND created_at < $2 LIMIT $3;
