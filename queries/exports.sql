-- name: CreateExportTask :one
INSERT INTO export_tasks (creator_id, status, params, heartbeat_at)
VALUES ($1, 'pending', $2, now())
RETURNING *;

-- name: ListExportTasks :many
SELECT * FROM export_tasks
WHERE ($1::uuid IS NULL OR creator_id = $1)
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: GetExportTask :one
SELECT * FROM export_tasks WHERE id = $1;

-- name: CancelExportTask :one
UPDATE export_tasks
SET status = 'cancelled', updated_at = now()
WHERE id = $1 AND status IN ('pending', 'running')
RETURNING *;

-- name: ClaimNextExportTask :one
UPDATE export_tasks
SET status = 'running', heartbeat_at = now(), updated_at = now()
WHERE id = (
    SELECT id FROM export_tasks
    WHERE status = 'pending'
    ORDER BY created_at ASC
    FOR UPDATE SKIP LOCKED
    LIMIT 1
)
RETURNING *;

-- name: HeartbeatExportTask :exec
UPDATE export_tasks
SET heartbeat_at = now(), updated_at = now()
WHERE id = $1 AND status = 'running';

-- name: CompleteExportTask :one
UPDATE export_tasks
SET status = 'success',
    file_path = $2,
    file_size_bytes = $3,
    record_count = $4,
    error_message = NULL,
    heartbeat_at = now(),
    updated_at = now()
WHERE id = $1 AND status = 'running'
RETURNING *;

-- name: FailExportTask :one
UPDATE export_tasks
SET status = 'failed',
    error_message = $2,
    heartbeat_at = now(),
    updated_at = now()
WHERE id = $1 AND status = 'running'
RETURNING *;

-- name: FailTimedOutExportTasks :exec
UPDATE export_tasks
SET status = 'failed',
    error_message = 'export_timeout',
    updated_at = now()
WHERE status = 'running'
  AND heartbeat_at < $1;

-- name: CreateExportDownloadToken :one
INSERT INTO export_download_tokens (token_hash, export_task_id, expires_at)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetExportDownloadToken :one
SELECT * FROM export_download_tokens
WHERE token_hash = $1 AND expires_at > now();
