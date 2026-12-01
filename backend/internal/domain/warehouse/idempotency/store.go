// Package idempotency dedupes replayed CREATE requests from the offline-first
// PWA. The frontend mints a stable Idempotency-Key per mutation (persisted in
// the paused-mutation queue) and resends it on reconnect if the original
// response never arrived; without a server-side dedup, that replay would
// create a duplicate item/container/location.
//
// Every create route takes the key: item/container/location/inventory check it
// in their own Create; category, borrower, label, maintenance, wishlist and
// loan go through the shared Create helper below. The approval pipeline relies
// on it too — an approved change is replayed with a stable key.
package idempotency

import (
	"context"

	"github.com/google/uuid"

	"github.com/antti/home-warehouse/go-backend/internal/shared"
)

// EntityType identifies which warehouse entity table an idempotency record
// points at. Mirrors warehouse.favorite_type_enum (reused by the
// idempotency_keys table, migration 008) — same convention as
// favorite.FavoriteType.
type EntityType string

const (
	TypeItem      EntityType = "ITEM"
	TypeLocation  EntityType = "LOCATION"
	TypeContainer EntityType = "CONTAINER"
	TypeInventory EntityType = "INVENTORY"
	// Migration 012: the remaining creates, so an approved pending change
	// replayed twice (crash between replay and commit) cannot duplicate.
	TypeCategory    EntityType = "CATEGORY"
	TypeBorrower    EntityType = "BORROWER"
	TypeLabel       EntityType = "LABEL"
	TypeMaintenance EntityType = "MAINTENANCE"
	TypeWishlist    EntityType = "WISHLIST"
	TypeLoan        EntityType = "LOAN"
)

// Store is a tiny shared dependency injected into the item/container/location
// services (one instance, one Postgres-backed impl — not worth three
// copy-pasted repo methods for two queries).
type Store interface {
	// FindByIdempotencyKey looks up a previously stored idempotency key for
	// the workspace. found=false means no replay has happened yet — the
	// caller should proceed with a normal create.
	FindByIdempotencyKey(ctx context.Context, workspaceID uuid.UUID, key string) (entityID uuid.UUID, found bool, err error)
	// SaveIdempotencyKey records the mapping from (workspaceID, key) to the
	// just-created entity. ON CONFLICT DO NOTHING: the per-entity short_code
	// unique constraint is the backstop against a racing double-create, this
	// insert just needs to not error when that race is lost.
	SaveIdempotencyKey(ctx context.Context, workspaceID uuid.UUID, key string, entityType EntityType, entityID uuid.UUID) error
}

// Entity is what a deduped create returns.
type Entity interface{ ID() uuid.UUID }

// Create runs create at most once per (workspace, key): a repeated key returns
// the entity the first call produced, loaded with find. An empty key or a nil
// store just creates. A stored key whose entity has since gone (find answers
// not-found) creates again.
//
// ponytail: check-then-create, not atomic. Two concurrent requests with one key
// can both create, and a crash between the entity insert and the key insert
// leaves no mapping. Closing that needs the create and the key insert in one tx.
func Create[T Entity](
	ctx context.Context,
	store Store,
	workspaceID uuid.UUID,
	key string,
	entityType EntityType,
	find func(id uuid.UUID) (T, error),
	create func() (T, error),
) (T, error) {
	if key == "" || store == nil {
		return create()
	}
	id, found, err := store.FindByIdempotencyKey(ctx, workspaceID, key)
	if err != nil {
		var zero T
		return zero, err
	}
	if found {
		existing, err := find(id)
		if err == nil || !shared.IsNotFound(err) {
			return existing, err
		}
	}
	created, err := create()
	if err != nil {
		return created, err
	}
	return created, store.SaveIdempotencyKey(ctx, workspaceID, key, entityType, created.ID())
}
