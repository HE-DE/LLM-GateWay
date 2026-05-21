-- name: UpsertWorkerWatermark :exec
INSERT INTO worker_watermarks (task_name, last_processed_key, last_heartbeat_at)
VALUES ($1, $2, now())
ON CONFLICT (task_name)
DO UPDATE SET
    last_processed_key = EXCLUDED.last_processed_key,
    last_heartbeat_at = now(),
    updated_at = now();
