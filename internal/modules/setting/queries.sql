-- Queries of the setting module. Generated Go: ./queries (task sqlc).
-- Every query orders explicitly, so pages are stable.

-- name: ListSettings :many
SELECT key, value, description, created_at, updated_at
FROM settings
ORDER BY key
LIMIT $1 OFFSET $2;

-- name: CountSettings :one
SELECT count(*) FROM settings;

-- name: GetSetting :one
SELECT key, value, description, created_at, updated_at
FROM settings
WHERE key = $1;

-- name: CreateSetting :one
-- No "check, then insert": the primary key decides, and the repository maps 23505.
INSERT INTO settings (key, value, description)
VALUES ($1, $2, $3)
RETURNING key, value, description, created_at, updated_at;

-- name: UpdateSetting :one
UPDATE settings
SET value = $2, description = $3, updated_at = now()
WHERE key = $1
RETURNING key, value, description, created_at, updated_at;

-- name: DeleteSetting :execrows
DELETE FROM settings WHERE key = $1;
