-- migrate:up

-- Approval replay: an approved pending change is applied by re-sending the
-- member's stored request through the workspace router as the requester, so
-- the row now stores that request (method + workspace-relative path) rather
-- than only an entity/action description. entity_type, entity_id, action and
-- payload stay for display.
--
-- idempotency_key is the member's own Idempotency-Key header when one was
-- sent; NULL means the pending change id is used at replay time.
ALTER TABLE warehouse.pending_changes
    ADD COLUMN method varchar(10),
    ADD COLUMN path text,
    ADD COLUMN idempotency_key text;

-- Backfill rows queued before replay existed. Every gated entity updates via
-- PATCH /{plural}/{id}; update/delete rows always carry entity_id.
UPDATE warehouse.pending_changes
SET
    method = CASE action
        WHEN 'create' THEN 'POST'
        WHEN 'update' THEN 'PATCH'
        WHEN 'delete' THEN 'DELETE'
    END,
    path = '/' || CASE entity_type
        WHEN 'item' THEN 'items'
        WHEN 'category' THEN 'categories'
        WHEN 'location' THEN 'locations'
        WHEN 'container' THEN 'containers'
        WHEN 'inventory' THEN 'inventory'
        WHEN 'borrower' THEN 'borrowers'
        WHEN 'loan' THEN 'loans'
        WHEN 'label' THEN 'labels'
        WHEN 'maintenance' THEN 'maintenance'
        WHEN 'wishlist' THEN 'wishlist'
    END || CASE WHEN action = 'create' THEN '' ELSE '/' || entity_id::text END;

ALTER TABLE warehouse.pending_changes
    ALTER COLUMN method SET NOT NULL,
    ALTER COLUMN path SET NOT NULL;

-- migrate:down

ALTER TABLE warehouse.pending_changes
    DROP COLUMN idempotency_key,
    DROP COLUMN path,
    DROP COLUMN method;
