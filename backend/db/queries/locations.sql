-- name: GetLocation :one
SELECT * FROM warehouse.locations
WHERE id = $1 AND workspace_id = $2;

-- name: GetLocationByShortCode :one
SELECT * FROM warehouse.locations
WHERE workspace_id = $1 AND short_code = $2;

-- name: CreateLocation :one
INSERT INTO warehouse.locations (id, workspace_id, name, parent_location, description, short_code)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: UpdateLocation :one
UPDATE warehouse.locations
SET name = $3, parent_location = $4, description = $5, updated_at = now()
WHERE id = $1 AND workspace_id = $2
RETURNING *;

-- name: ArchiveLocation :exec
UPDATE warehouse.locations
SET is_archived = true, updated_at = now()
WHERE id = $1 AND workspace_id = $2;

-- name: RestoreLocation :exec
UPDATE warehouse.locations
SET is_archived = false, updated_at = now()
WHERE id = $1 AND workspace_id = $2;

-- name: ListLocations :many
SELECT * FROM warehouse.locations
WHERE workspace_id = $1 AND is_archived = false
ORDER BY name
LIMIT $2 OFFSET $3;

-- name: ListLocationsByParent :many
SELECT * FROM warehouse.locations
WHERE workspace_id = $1 AND parent_location = $2 AND is_archived = false
ORDER BY name;

-- name: ListRootLocations :many
SELECT * FROM warehouse.locations
WHERE workspace_id = $1 AND parent_location IS NULL AND is_archived = false
ORDER BY name;

-- name: SearchLocations :many
-- Typeahead: whole words (plainto_tsquery) OR the prefix form built by
-- postgres.prefixTSQuery ("dril" → 'dril':*), so a partly typed word matches.
SELECT * FROM warehouse.locations
WHERE workspace_id = sqlc.arg('workspace_id')
  AND is_archived = false
  AND (search_vector @@ plainto_tsquery('english', sqlc.arg('query')::text)
       OR search_vector @@ to_tsquery('english', sqlc.arg('prefix_query')::text))
ORDER BY ts_rank(search_vector, to_tsquery('english', sqlc.arg('prefix_query')::text)) DESC
LIMIT sqlc.arg('row_limit');

-- name: DeleteLocation :exec
DELETE FROM warehouse.locations WHERE id = $1 AND workspace_id = $2;
