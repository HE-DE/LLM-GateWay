-- name: ListSystemSettings :many
SELECT * FROM system_settings ORDER BY config_key ASC;

-- name: GetSystemSetting :one
SELECT * FROM system_settings WHERE config_key = $1;

-- name: UpdateSystemSetting :one
UPDATE system_settings
SET config_value = $2,
    version = version + 1,
    updated_by = $3,
    updated_at = now()
WHERE config_key = $1 AND version = $4
RETURNING *;

-- name: InsertConfigChange :one
INSERT INTO config_changes (actor_id, config_key, old_value, new_value, reason)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;
