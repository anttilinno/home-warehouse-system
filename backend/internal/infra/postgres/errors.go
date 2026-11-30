package postgres

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/antti/home-warehouse/go-backend/internal/shared"
)

// HandleNotFound converts pgx.ErrNoRows to shared.ErrNotFound.
// This provides consistent error handling across all repositories.
//
// Usage:
//
//	row := pool.QueryRow(ctx, query, id)
//	entity, err := r.scanEntity(row)
//	if err != nil {
//	    return nil, postgres.HandleNotFound(err)
//	}
func HandleNotFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.ErrNotFound
	}
	return err
}

// shortCodesPKey is the global short-code registry's primary key
// (db/migrations/005_short_codes_registry.sql). An entity INSERT whose short code
// another create claimed first fails on it from the short_codes_sync trigger.
const shortCodesPKey = "short_codes_pkey"

// MapShortCodeTaken converts a short_codes_pkey unique violation into taken (the
// calling domain's ErrShortCodeTaken), so the race between the service's
// availability check and the INSERT gets the same 400 as the check itself.
func MapShortCodeTaken(err, taken error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == shortCodesPKey {
		return taken
	}
	return err
}

// WrapNotFound is a convenience function that wraps entity retrieval
// and automatically converts pgx.ErrNoRows to shared.ErrNotFound.
//
// Usage:
//
//	return postgres.WrapNotFound(r.scanEntity(row))
func WrapNotFound[T any](entity T, err error) (T, error) {
	if err != nil {
		var zero T
		return zero, HandleNotFound(err)
	}
	return entity, nil
}
