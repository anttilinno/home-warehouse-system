-- name: GetContainer :one
SELECT * FROM warehouse.containers
WHERE id = $1 AND workspace_id = $2;

-- name: GetContainerByShortCode :one
SELECT * FROM warehouse.containers
WHERE workspace_id = $1 AND short_code = $2;

-- name: CreateContainer :one
INSERT INTO warehouse.containers (id, workspace_id, name, location_id, description, capacity, short_code)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: UpdateContainer :one
UPDATE warehouse.containers
SET name = $3, location_id = $4, description = $5, capacity = $6, updated_at = now()
WHERE id = $1 AND workspace_id = $2
RETURNING *;

-- name: ArchiveContainer :exec
UPDATE warehouse.containers
SET is_archived = true, updated_at = now()
WHERE id = $1 AND workspace_id = $2;

-- name: RestoreContainer :exec
UPDATE warehouse.containers
SET is_archived = false, updated_at = now()
WHERE id = $1 AND workspace_id = $2;

-- name: ListContainersByLocation :many
SELECT * FROM warehouse.containers
WHERE workspace_id = $1 AND location_id = $2 AND is_archived = false
ORDER BY name;

-- name: ListContainersByWorkspace :many
SELECT * FROM warehouse.containers
WHERE workspace_id = $1 AND is_archived = false
ORDER BY name
LIMIT $2 OFFSET $3;

-- name: SearchContainers :many
-- Typeahead: whole words (plainto_tsquery) OR the prefix form built by
-- postgres.prefixTSQuery ("dril" → 'dril':*), so a partly typed word matches.
SELECT * FROM warehouse.containers
WHERE workspace_id = sqlc.arg('workspace_id')
  AND is_archived = false
  AND (search_vector @@ plainto_tsquery('english', sqlc.arg('query')::text)
       OR search_vector @@ to_tsquery('english', sqlc.arg('prefix_query')::text))
ORDER BY ts_rank(search_vector, to_tsquery('english', sqlc.arg('prefix_query')::text)) DESC
LIMIT sqlc.arg('row_limit');

-- name: DeleteContainer :exec
DELETE FROM warehouse.containers WHERE id = $1 AND workspace_id = $2;
