-- name: InsertUsageEvent :one
INSERT INTO usage_events (request_id, user_id, key_id, provider_id, model_id, request_status, error_type, input_tokens, output_tokens, total_tokens, cache_hit_input_tokens, cache_miss_input_tokens, upstream_cost, internal_cost, currency, latency_ms, first_token_latency_ms, usage_source, is_estimated, reconciliation_status, is_streaming, stream_interrupted) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22) RETURNING *;

-- name: GetPendingReconciliation :many
SELECT * FROM usage_events WHERE reconciliation_status = 'pending' AND created_at > $1 AND created_at < $2 LIMIT $3;

-- name: MarkUsageReconciled :exec
UPDATE usage_events
SET reconciliation_status = $3
WHERE id = $1 AND created_at = $2;

-- name: ListUnaggregatedUsageEvents :many
SELECT ue.*
FROM usage_events ue
LEFT JOIN usage_aggregation_marks mark
  ON mark.usage_id = ue.id
 AND mark.usage_created_at = ue.created_at
 AND mark.task_name = 'aggregator'
WHERE mark.usage_id IS NULL
  AND ue.created_at >= $1
  AND ue.created_at < $2
ORDER BY ue.created_at ASC, ue.id ASC
LIMIT $3;

-- name: UpsertDailyAggregate :exec
INSERT INTO daily_aggregates (
    date, user_id, key_id, model_id, provider_id,
    request_count, success_count, error_count,
    input_tokens, output_tokens, total_tokens,
    upstream_cost, internal_cost, avg_latency_ms, estimated_count
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT (date, user_id, key_id, model_id, provider_id)
DO UPDATE SET
    request_count = daily_aggregates.request_count + EXCLUDED.request_count,
    success_count = daily_aggregates.success_count + EXCLUDED.success_count,
    error_count = daily_aggregates.error_count + EXCLUDED.error_count,
    input_tokens = daily_aggregates.input_tokens + EXCLUDED.input_tokens,
    output_tokens = daily_aggregates.output_tokens + EXCLUDED.output_tokens,
    total_tokens = daily_aggregates.total_tokens + EXCLUDED.total_tokens,
    upstream_cost = daily_aggregates.upstream_cost + EXCLUDED.upstream_cost,
    internal_cost = daily_aggregates.internal_cost + EXCLUDED.internal_cost,
    avg_latency_ms = EXCLUDED.avg_latency_ms,
    estimated_count = daily_aggregates.estimated_count + EXCLUDED.estimated_count,
    updated_at = now();
