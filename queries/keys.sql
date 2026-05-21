-- name: GetKeyByHash :one
SELECT * FROM virtual_keys WHERE key_hash = $1;

-- name: GetKeyByID :one
SELECT * FROM virtual_keys WHERE id = $1;

-- name: GetKeyByIDForUpdate :one
SELECT * FROM virtual_keys WHERE id = $1 FOR UPDATE;

-- name: CreateKey :one
INSERT INTO virtual_keys (user_id, key_hash, key_prefix, name, status, expires_at) VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: ListKeys :many
SELECT * FROM virtual_keys
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: ListKeysByUser :many
SELECT * FROM virtual_keys
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: UpdateKeyStatus :exec
UPDATE virtual_keys SET status = $2, updated_at = now() WHERE id = $1;

-- name: GetKeyPermission :one
SELECT * FROM key_permissions WHERE key_id = $1;

-- name: GetKeyPermissionForUpdate :one
SELECT * FROM key_permissions WHERE key_id = $1 FOR UPDATE;

-- name: CreateKeyPermission :one
INSERT INTO key_permissions (key_id, rpm_limit, tpm_limit, max_concurrent, max_output_tokens, allow_streaming) VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: UpdateKeyPermission :one
UPDATE key_permissions
SET rpm_limit = $2,
    tpm_limit = $3,
    max_concurrent = $4,
    max_output_tokens = $5,
    allow_streaming = $6,
    updated_at = now()
WHERE key_id = $1
RETURNING *;

-- name: ReplaceKeyAllowedModels :exec
DELETE FROM key_allowed_models WHERE key_id = $1;

-- name: AddKeyAllowedModel :exec
INSERT INTO key_allowed_models (key_id, model_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: ListExplicitAllowedModelsForKey :many
SELECT model_id FROM key_allowed_models WHERE key_id = $1 ORDER BY created_at ASC;
