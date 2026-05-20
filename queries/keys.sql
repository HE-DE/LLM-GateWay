-- name: GetKeyByHash :one
SELECT * FROM virtual_keys WHERE key_hash = $1;

-- name: CreateKey :one
INSERT INTO virtual_keys (user_id, key_hash, key_prefix, name, status, expires_at) VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: UpdateKeyStatus :exec
UPDATE virtual_keys SET status = $2, updated_at = now() WHERE id = $1;

-- name: GetKeyPermission :one
SELECT * FROM key_permissions WHERE key_id = $1;

-- name: CreateKeyPermission :one
INSERT INTO key_permissions (key_id, rpm_limit, tpm_limit, max_concurrent, max_output_tokens, allow_streaming) VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;
