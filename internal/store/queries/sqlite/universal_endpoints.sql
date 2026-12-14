-- name: ListUniversalEndpoints :many
SELECT id, name, enabled, plugin_name, plugin_version, transform, verifier, settings, secrets, created_by, created_at, updated_at
FROM universal_endpoints
ORDER BY name;

-- name: GetUniversalEndpoint :one
SELECT id, name, enabled, plugin_name, plugin_version, transform, verifier, settings, secrets, created_by, created_at, updated_at
FROM universal_endpoints
WHERE id = ?;

-- name: GetUniversalEndpointByName :one
SELECT id, name, enabled, plugin_name, plugin_version, transform, verifier, settings, secrets, created_by, created_at, updated_at
FROM universal_endpoints
WHERE name = ?;

-- name: CreateUniversalEndpoint :exec
INSERT INTO universal_endpoints (id, name, enabled, plugin_name, plugin_version, transform, verifier, settings, secrets, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateUniversalEndpoint :execrows
UPDATE universal_endpoints
SET enabled = ?, plugin_name = ?, plugin_version = ?, transform = ?, verifier = ?, settings = ?, secrets = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteUniversalEndpoint :execrows
DELETE FROM universal_endpoints WHERE id = ?;
