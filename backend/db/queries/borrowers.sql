-- name: GetBorrower :one
SELECT * FROM warehouse.borrowers
WHERE id = $1 AND workspace_id = $2;

-- name: CreateBorrower :one
INSERT INTO warehouse.borrowers (id, workspace_id, name, email, phone, notes)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: UpdateBorrower :one
UPDATE warehouse.borrowers
SET name = $3, email = $4, phone = $5, notes = $6, updated_at = now()
WHERE id = $1 AND workspace_id = $2
RETURNING *;

-- name: ArchiveBorrower :exec
UPDATE warehouse.borrowers
SET is_archived = true, updated_at = now()
WHERE id = $1 AND workspace_id = $2;

-- name: RestoreBorrower :exec
UPDATE warehouse.borrowers
SET is_archived = false, updated_at = now()
WHERE id = $1 AND workspace_id = $2;

-- name: ListBorrowers :many
SELECT * FROM warehouse.borrowers
WHERE workspace_id = $1
  AND (sqlc.narg('archived')::bool IS NULL OR sqlc.narg('archived')::bool = true OR is_archived = false)
ORDER BY name
LIMIT $2 OFFSET $3;

-- name: HasActiveLoans :one
SELECT EXISTS(
    SELECT 1 FROM warehouse.loans
    WHERE borrower_id = $1 AND returned_at IS NULL
);

-- name: SearchBorrowers :many
-- Typeahead, same shape as SearchItems: whole words OR the
-- postgres.prefixTSQuery prefix form, so a partly typed name matches.
SELECT * FROM warehouse.borrowers
WHERE workspace_id = sqlc.arg('workspace_id')
  AND is_archived = false
  AND (search_vector @@ plainto_tsquery('english', sqlc.arg('query')::text)
       OR search_vector @@ to_tsquery('english', sqlc.arg('prefix_query')::text))
ORDER BY ts_rank(search_vector, to_tsquery('english', sqlc.arg('prefix_query')::text)) DESC
LIMIT sqlc.arg('row_limit');

-- name: DeleteBorrower :exec
DELETE FROM warehouse.borrowers WHERE id = $1 AND workspace_id = $2;
