-- name: CreateBudgetReservation :one
INSERT INTO budget_reservations (
    request_id, key_id, user_id, reservations,
    estimated_tokens, estimated_cost_micros, status
)
VALUES ($1, $2, $3, $4, $5, $6, 'reserved')
ON CONFLICT (request_id) DO UPDATE
SET updated_at = budget_reservations.updated_at
RETURNING *;

-- name: GetBudgetReservation :one
SELECT * FROM budget_reservations WHERE request_id = $1;

-- name: FinalizeBudgetReservation :exec
UPDATE budget_reservations
SET status = 'finalized',
    actual_tokens = $2,
    actual_cost_micros = $3,
    updated_at = now()
WHERE request_id = $1 AND status = 'reserved';

-- name: CancelBudgetReservation :exec
UPDATE budget_reservations
SET status = 'cancelled',
    updated_at = now()
WHERE request_id = $1 AND status = 'reserved';

-- name: InsertGatewayRequestLog :one
INSERT INTO gateway_request_logs (
    request_id, user_id, key_id, provider_id, model_id,
    status, error_code, http_status
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: InsertProviderHealthEvent :one
INSERT INTO provider_health_events (provider_id, old_state, new_state, reason)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: MarkUsageAggregated :exec
INSERT INTO usage_aggregation_marks (usage_id, usage_created_at, task_name)
VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;
