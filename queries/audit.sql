-- name: InsertAuditLog :one
INSERT INTO audit_logs (actor_id, action, target_type, target_id, detail, ip_address) VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: ListAuditLogs :many
SELECT *
FROM audit_logs
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;
