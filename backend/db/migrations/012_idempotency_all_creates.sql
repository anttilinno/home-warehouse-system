-- migrate:up

-- Every create route now dedupes on Idempotency-Key (migration 008 covered
-- items, locations and containers; 009 inventory). An approved pending change
-- is replayed with a stable key, so a replay repeated after a crash between the
-- replay and the approval commit returns the first entity instead of a
-- duplicate. idempotency_keys.entity_type reuses favorite_type_enum.
ALTER TYPE warehouse.favorite_type_enum ADD VALUE IF NOT EXISTS 'CATEGORY';
ALTER TYPE warehouse.favorite_type_enum ADD VALUE IF NOT EXISTS 'BORROWER';
ALTER TYPE warehouse.favorite_type_enum ADD VALUE IF NOT EXISTS 'LABEL';
ALTER TYPE warehouse.favorite_type_enum ADD VALUE IF NOT EXISTS 'MAINTENANCE';
ALTER TYPE warehouse.favorite_type_enum ADD VALUE IF NOT EXISTS 'WISHLIST';
ALTER TYPE warehouse.favorite_type_enum ADD VALUE IF NOT EXISTS 'LOAN';

-- migrate:down

-- PostgreSQL does not support removing enum values. The added values are
-- harmless if unused, so down is intentionally a no-op.
