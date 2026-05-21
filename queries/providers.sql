-- name: CreateProvider :one
INSERT INTO providers (name, provider_type, base_url, api_key_encrypted, is_enabled, circuit_state)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetProviderByID :one
SELECT * FROM providers WHERE id = $1;

-- name: GetEnabledProviderByType :one
SELECT * FROM providers
WHERE provider_type = $1 AND is_enabled = true
ORDER BY created_at ASC
LIMIT 1;

-- name: ListProviders :many
SELECT * FROM providers ORDER BY created_at DESC LIMIT $1 OFFSET $2;

-- name: UpdateProviderCircuitState :exec
UPDATE providers SET circuit_state = $2, updated_at = now()
WHERE id = $1;

-- name: UpdateProvider :one
UPDATE providers
SET name = $2,
    provider_type = $3,
    base_url = $4,
    api_key_encrypted = $5,
    is_enabled = $6,
    circuit_state = $7,
    updated_at = now()
WHERE id = $1
RETURNING *;
