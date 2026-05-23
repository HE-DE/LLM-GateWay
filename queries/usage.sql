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
    avg_latency_ms = (
        (
            daily_aggregates.avg_latency_ms::bigint * daily_aggregates.request_count::bigint
        ) + (
            EXCLUDED.avg_latency_ms::bigint * EXCLUDED.request_count::bigint
        )
    ) / NULLIF(daily_aggregates.request_count + EXCLUDED.request_count, 0),
    estimated_count = daily_aggregates.estimated_count + EXCLUDED.estimated_count,
    updated_at = now();

-- name: UsageSummary :one
SELECT
    count(*)::bigint AS request_count,
    count(*) FILTER (WHERE request_status = 'success')::bigint AS success_count,
    count(*) FILTER (WHERE request_status <> 'success')::bigint AS error_count,
    coalesce(sum(input_tokens), 0)::bigint AS input_tokens,
    coalesce(sum(output_tokens), 0)::bigint AS output_tokens,
    coalesce(sum(total_tokens), 0)::bigint AS total_tokens,
    coalesce(sum(upstream_cost), 0)::numeric AS upstream_cost,
    coalesce(sum(internal_cost), 0)::numeric AS internal_cost,
    count(*) FILTER (WHERE is_estimated = true)::bigint AS estimated_count
FROM usage_events
WHERE created_at >= $1 AND created_at < $2
  AND ($3::uuid IS NULL OR user_id = $3)
  AND ($4::uuid IS NULL OR key_id = $4)
  AND ($5::uuid IS NULL OR provider_id = $5)
  AND ($6::uuid IS NULL OR model_id = $6)
  AND (NULLIF($7::text, '') IS NULL OR request_status = $7)
  AND (NULLIF($8::text, '') IS NULL OR usage_source = $8);

-- name: UsageDaily :many
SELECT
    date_trunc('day', created_at)::date AS date,
    count(*)::bigint AS request_count,
    count(*) FILTER (WHERE request_status = 'success')::bigint AS success_count,
    count(*) FILTER (WHERE request_status <> 'success')::bigint AS error_count,
    coalesce(sum(input_tokens), 0)::bigint AS input_tokens,
    coalesce(sum(output_tokens), 0)::bigint AS output_tokens,
    coalesce(sum(total_tokens), 0)::bigint AS total_tokens,
    coalesce(sum(upstream_cost), 0)::numeric AS upstream_cost,
    coalesce(sum(internal_cost), 0)::numeric AS internal_cost,
    count(*) FILTER (WHERE is_estimated = true)::bigint AS estimated_count
FROM usage_events
WHERE created_at >= $1 AND created_at < $2
  AND ($3::uuid IS NULL OR user_id = $3)
  AND ($4::uuid IS NULL OR key_id = $4)
  AND ($5::uuid IS NULL OR provider_id = $5)
  AND ($6::uuid IS NULL OR model_id = $6)
  AND (NULLIF($7::text, '') IS NULL OR request_status = $7)
  AND (NULLIF($8::text, '') IS NULL OR usage_source = $8)
GROUP BY 1
ORDER BY 1 ASC;

-- name: UsageBreakdown :many
SELECT
    CASE
        WHEN sqlc.arg(group_by)::text = 'user' THEN usage_events.user_id::text
        WHEN sqlc.arg(group_by)::text = 'key' THEN usage_events.key_id::text
        WHEN sqlc.arg(group_by)::text = 'provider' THEN usage_events.provider_id::text
        WHEN sqlc.arg(group_by)::text = 'model' THEN usage_events.model_id::text
        WHEN sqlc.arg(group_by)::text = 'status' THEN usage_events.request_status
    END AS group_id,
    CASE
        WHEN sqlc.arg(group_by)::text = 'user' THEN users.username
        WHEN sqlc.arg(group_by)::text = 'key' THEN virtual_keys.name
        WHEN sqlc.arg(group_by)::text = 'provider' THEN providers.name
        WHEN sqlc.arg(group_by)::text = 'model' THEN models.platform_name
        WHEN sqlc.arg(group_by)::text = 'status' THEN usage_events.request_status
    END AS group_name,
    count(*)::bigint AS request_count,
    count(*) FILTER (WHERE usage_events.request_status = 'success')::bigint AS success_count,
    count(*) FILTER (WHERE usage_events.request_status <> 'success')::bigint AS error_count,
    coalesce(sum(usage_events.input_tokens), 0)::bigint AS input_tokens,
    coalesce(sum(usage_events.output_tokens), 0)::bigint AS output_tokens,
    coalesce(sum(usage_events.total_tokens), 0)::bigint AS total_tokens,
    coalesce(sum(usage_events.upstream_cost), 0)::numeric AS upstream_cost,
    coalesce(sum(usage_events.internal_cost), 0)::numeric AS internal_cost,
    count(*) FILTER (WHERE usage_events.is_estimated = true)::bigint AS estimated_count
FROM usage_events
JOIN users ON users.id = usage_events.user_id
JOIN virtual_keys ON virtual_keys.id = usage_events.key_id
JOIN providers ON providers.id = usage_events.provider_id
JOIN models ON models.id = usage_events.model_id
WHERE usage_events.created_at >= sqlc.arg(start_at) AND usage_events.created_at < sqlc.arg(end_at)
  AND (sqlc.narg(user_id)::uuid IS NULL OR usage_events.user_id = sqlc.narg(user_id))
  AND (sqlc.narg(key_id)::uuid IS NULL OR usage_events.key_id = sqlc.narg(key_id))
  AND (sqlc.narg(provider_id)::uuid IS NULL OR usage_events.provider_id = sqlc.narg(provider_id))
  AND (sqlc.narg(model_id)::uuid IS NULL OR usage_events.model_id = sqlc.narg(model_id))
  AND (sqlc.narg(status)::text IS NULL OR usage_events.request_status = sqlc.narg(status)::text)
  AND (sqlc.narg(usage_source)::text IS NULL OR usage_events.usage_source = sqlc.narg(usage_source)::text)
GROUP BY 1, 2
ORDER BY request_count DESC, group_name ASC
LIMIT sqlc.arg(limit_rows) OFFSET sqlc.arg(offset_rows);

-- name: ListUsageEventsFiltered :many
SELECT
    id,
    request_id,
    user_id,
    key_id,
    provider_id,
    model_id,
    request_status,
    error_type,
    input_tokens,
    output_tokens,
    total_tokens,
    cache_hit_input_tokens,
    cache_miss_input_tokens,
    upstream_cost,
    internal_cost,
    currency,
    latency_ms,
    first_token_latency_ms,
    usage_source,
    is_estimated,
    reconciliation_status,
    is_streaming,
    stream_interrupted,
    created_at
FROM usage_events
WHERE created_at >= $1 AND created_at < $2
  AND ($3::uuid IS NULL OR user_id = $3)
  AND ($4::uuid IS NULL OR key_id = $4)
  AND ($5::uuid IS NULL OR provider_id = $5)
  AND ($6::uuid IS NULL OR model_id = $6)
  AND (NULLIF($7::text, '') IS NULL OR request_status = $7)
  AND (NULLIF($8::text, '') IS NULL OR usage_source = $8)
ORDER BY created_at DESC
LIMIT $9 OFFSET $10;

-- name: UsageTrend :many
SELECT
    date_trunc(sqlc.arg(bucket)::text, usage_events.created_at)::timestamptz AS bucket_at,
    CASE
        WHEN sqlc.arg(group_by)::text = 'user' THEN usage_events.user_id::text
        WHEN sqlc.arg(group_by)::text = 'key' THEN usage_events.key_id::text
        WHEN sqlc.arg(group_by)::text = 'model' THEN usage_events.model_id::text
    END AS group_id,
    CASE
        WHEN sqlc.arg(group_by)::text = 'user' THEN users.username
        WHEN sqlc.arg(group_by)::text = 'key' THEN virtual_keys.name
        WHEN sqlc.arg(group_by)::text = 'model' THEN models.platform_name
    END AS group_name,
    coalesce(sum(usage_events.input_tokens), 0)::bigint AS input_tokens,
    coalesce(sum(usage_events.output_tokens), 0)::bigint AS output_tokens,
    coalesce(sum(usage_events.total_tokens), 0)::bigint AS total_tokens
FROM usage_events
JOIN users ON users.id = usage_events.user_id
JOIN virtual_keys ON virtual_keys.id = usage_events.key_id
JOIN models ON models.id = usage_events.model_id
WHERE usage_events.created_at >= sqlc.arg(start_at)
  AND usage_events.created_at < sqlc.arg(end_at)
  AND (sqlc.narg(user_id)::uuid IS NULL OR usage_events.user_id = sqlc.narg(user_id))
  AND (sqlc.narg(key_id)::uuid IS NULL OR usage_events.key_id = sqlc.narg(key_id))
  AND (sqlc.narg(model_id)::uuid IS NULL OR usage_events.model_id = sqlc.narg(model_id))
GROUP BY 1, 2, 3
ORDER BY 1 ASC, total_tokens DESC, group_name ASC;
