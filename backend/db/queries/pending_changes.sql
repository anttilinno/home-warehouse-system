-- name: CreatePendingChange :one
INSERT INTO warehouse.pending_changes (
    id,
    workspace_id,
    requester_id,
    entity_type,
    entity_id,
    action,
    payload,
    status,
    method,
    path,
    idempotency_key
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: GetPendingChangeByID :one
SELECT * FROM warehouse.pending_changes
WHERE id = $1 AND workspace_id = $2;

-- name: GetPendingChangeByIDForUpdate :one
SELECT * FROM warehouse.pending_changes
WHERE id = $1 AND workspace_id = $2
FOR UPDATE;

-- name: ListPendingChangesByWorkspace :many
SELECT * FROM warehouse.pending_changes
WHERE workspace_id = $1
  AND (sqlc.narg('status')::warehouse.pending_change_status_enum IS NULL OR status = sqlc.narg('status'))
ORDER BY created_at DESC;

-- name: ListPendingChangesByRequester :many
SELECT * FROM warehouse.pending_changes
WHERE requester_id = $1
  AND (sqlc.narg('status')::warehouse.pending_change_status_enum IS NULL OR status = sqlc.narg('status'))
ORDER BY created_at DESC;

-- name: ListPendingChangesByEntity :many
SELECT * FROM warehouse.pending_changes
WHERE workspace_id = $1 AND entity_type = $2 AND entity_id = $3
ORDER BY created_at DESC;

-- name: UpdatePendingChangeStatus :one
UPDATE warehouse.pending_changes
SET
    status = $2,
    reviewed_by = $3,
    reviewed_at = $4,
    rejection_reason = $5,
    entity_id = $7,
    updated_at = now()
WHERE id = $1 AND workspace_id = $6
RETURNING *;

-- name: DeletePendingChange :exec
DELETE FROM warehouse.pending_changes
WHERE id = $1 AND workspace_id = $2;

-- name: CountPendingChangesByWorkspace :one
SELECT COUNT(*) FROM warehouse.pending_changes
WHERE workspace_id = $1 AND status = 'pending';

-- name: ListPendingChangeEntityNames :many
-- Display name per change: the target row's current name (each join pinned to
-- the change's own workspace), else the queued payload's name/title (creates).
-- inventory/loans have no own name column: they show their item's. '' = none.
SELECT
    pc.id,
    COALESCE(
        i.name, c.name, l.name, ct.name, b.name, lb.name, w.name, ms.title,
        inv_item.name, loan_item.name,
        pc.payload->>'name', pc.payload->>'title', ''
    )::text AS entity_name
FROM warehouse.pending_changes pc
LEFT JOIN warehouse.items i ON pc.entity_type = 'item' AND i.id = pc.entity_id AND i.workspace_id = pc.workspace_id
LEFT JOIN warehouse.categories c ON pc.entity_type = 'category' AND c.id = pc.entity_id AND c.workspace_id = pc.workspace_id
LEFT JOIN warehouse.locations l ON pc.entity_type = 'location' AND l.id = pc.entity_id AND l.workspace_id = pc.workspace_id
LEFT JOIN warehouse.containers ct ON pc.entity_type = 'container' AND ct.id = pc.entity_id AND ct.workspace_id = pc.workspace_id
LEFT JOIN warehouse.borrowers b ON pc.entity_type = 'borrower' AND b.id = pc.entity_id AND b.workspace_id = pc.workspace_id
LEFT JOIN warehouse.labels lb ON pc.entity_type = 'label' AND lb.id = pc.entity_id AND lb.workspace_id = pc.workspace_id
LEFT JOIN warehouse.wishlist_items w ON pc.entity_type = 'wishlist' AND w.id = pc.entity_id AND w.workspace_id = pc.workspace_id
LEFT JOIN warehouse.maintenance_schedules ms ON pc.entity_type = 'maintenance' AND ms.id = pc.entity_id AND ms.workspace_id = pc.workspace_id
LEFT JOIN warehouse.inventory inv ON pc.entity_type = 'inventory' AND inv.id = pc.entity_id AND inv.workspace_id = pc.workspace_id
LEFT JOIN warehouse.items inv_item ON inv_item.id = inv.item_id
LEFT JOIN warehouse.loans lo ON pc.entity_type = 'loan' AND lo.id = pc.entity_id AND lo.workspace_id = pc.workspace_id
LEFT JOIN warehouse.inventory lo_inv ON lo_inv.id = lo.inventory_id
LEFT JOIN warehouse.items loan_item ON loan_item.id = lo_inv.item_id
WHERE pc.id = ANY(sqlc.arg('ids')::uuid[]);
