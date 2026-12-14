-- Code generated from ../sqlite by internal/store/queries/gen. DO NOT EDIT.
--
-- The statements are the SQLite ones with ? replaced by $n. Edit the SQLite
-- file and run make generate.

-- name: ListUniversalEndpoints :many
SELECT id, name, enabled, plugin_name, plugin_version, transform, verifier, settings, secrets, created_by, created_at, updated_at
FROM universal_endpoints
ORDER BY name;

-- name: GetUniversalEndpoint :one
SELECT id, name, enabled, plugin_name, plugin_version, transform, verifier, settings, secrets, created_by, created_at, updated_at
FROM universal_endpoints
WHERE id = $1;

-- name: GetUniversalEndpointByName :one
SELECT id, name, enabled, plugin_name, plugin_version, transform, verifier, settings, secrets, created_by, created_at, updated_at
FROM universal_endpoints
WHERE name = $1;

-- name: CreateUniversalEndpoint :exec
INSERT INTO universal_endpoints (id, name, enabled, plugin_name, plugin_version, transform, verifier, settings, secrets, created_by, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: UpdateUniversalEndpoint :execrows
UPDATE universal_endpoints
SET enabled = $1, plugin_name = $2, plugin_version = $3, transform = $4, verifier = $5, settings = $6, secrets = $7, updated_at = $8
WHERE id = $9;

-- name: DeleteUniversalEndpoint :execrows
DELETE FROM universal_endpoints WHERE id = $1;
