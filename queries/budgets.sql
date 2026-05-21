-- name: CreateBudgetPolicy :one
INSERT INTO budget_policies (
    name, target_type, target_id, budget_type,
    limit_currency, limit_tokens, action_on_exceed, is_active
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: ListActiveBudgetPoliciesForTargets :many
SELECT * FROM budget_policies
WHERE is_active = true
  AND (
      target_type = 'global'
      OR (target_type = 'key' AND target_id = $1)
      OR (target_type = 'user' AND target_id = $2)
      OR (target_type = 'model' AND target_id = $3)
  )
ORDER BY target_type ASC, created_at ASC;

-- name: ListBudgetPolicies :many
SELECT * FROM budget_policies ORDER BY created_at DESC LIMIT $1 OFFSET $2;

-- name: ListBudgetPoliciesFiltered :many
SELECT * FROM budget_policies
WHERE (sqlc.narg(target_type)::text IS NULL OR target_type = sqlc.narg(target_type)::text)
  AND (sqlc.narg(target_id)::uuid IS NULL OR target_id = sqlc.narg(target_id)::uuid)
  AND (sqlc.narg(is_active)::boolean IS NULL OR is_active = sqlc.narg(is_active)::boolean)
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: UpdateBudgetPolicyActive :one
UPDATE budget_policies SET is_active = $2, updated_at = now()
WHERE id = $1
RETURNING *;
