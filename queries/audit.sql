-- name: InsertAuditLog :one
INSERT INTO audit_logs (actor_id, action, target_type, target_id, detail, ip_address) VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: ListAuditLogs :many
SELECT *
FROM audit_logs
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: ListAuditLogsFiltered :many
SELECT *
FROM audit_logs
WHERE (sqlc.narg('actor_id')::uuid IS NULL OR actor_id = sqlc.narg('actor_id')::uuid)
  AND (sqlc.narg('action')::text IS NULL OR action = sqlc.narg('action')::text)
  AND (sqlc.narg('target_type')::text IS NULL OR target_type = sqlc.narg('target_type')::text)
  AND (sqlc.narg('start_at')::timestamptz IS NULL OR created_at >= sqlc.narg('start_at')::timestamptz)
  AND (sqlc.narg('end_at')::timestamptz IS NULL OR created_at < sqlc.narg('end_at')::timestamptz)
ORDER BY created_at DESC
LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset');
