-- name: CreateModel :one
INSERT INTO models (provider_id, platform_name, upstream_name, is_enabled, max_context_tokens, max_output_tokens)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetModelByPlatformName :one
SELECT * FROM models WHERE platform_name = $1;

-- name: GetModelByID :one
SELECT * FROM models WHERE id = $1;

-- name: ListEnabledModels :many
SELECT * FROM models WHERE is_enabled = true ORDER BY platform_name ASC;

-- name: ListDisabledModels :many
SELECT * FROM models WHERE is_enabled = false ORDER BY platform_name ASC;

-- name: ListModels :many
SELECT * FROM models ORDER BY platform_name ASC;

-- name: UpdateModel :one
UPDATE models
SET provider_id = $2,
    platform_name = $3,
    upstream_name = $4,
    is_enabled = $5,
    max_context_tokens = $6,
    max_output_tokens = $7,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteModelPricesByModelID :exec
DELETE FROM model_prices WHERE model_id = $1;

-- name: DeleteModel :exec
DELETE FROM models WHERE id = $1;

-- name: ListAllowedModelsForKey :many
SELECT m.*
FROM models m
LEFT JOIN key_allowed_models kam ON kam.model_id = m.id AND kam.key_id = $1
WHERE m.is_enabled = true
  AND (
      NOT EXISTS (SELECT 1 FROM key_allowed_models WHERE key_id = $1)
      OR kam.key_id IS NOT NULL
  )
ORDER BY m.platform_name ASC;
