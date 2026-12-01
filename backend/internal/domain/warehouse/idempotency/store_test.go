package idempotency

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/antti/home-warehouse/go-backend/internal/shared"
)

type fakeStore map[string]uuid.UUID

func (f fakeStore) FindByIdempotencyKey(_ context.Context, _ uuid.UUID, key string) (uuid.UUID, bool, error) {
	id, ok := f[key]
	return id, ok, nil
}

func (f fakeStore) SaveIdempotencyKey(_ context.Context, _ uuid.UUID, key string, _ EntityType, id uuid.UUID) error {
	if _, ok := f[key]; !ok {
		f[key] = id
	}
	return nil
}

type ent struct{ id uuid.UUID }

func (e *ent) ID() uuid.UUID { return e.id }

func TestCreate(t *testing.T) {
	ctx := context.Background()
	ws := uuid.New()
	rows := map[uuid.UUID]*ent{}
	creates := 0
	create := func() (*ent, error) {
		creates++
		e := &ent{id: uuid.New()}
		rows[e.id] = e
		return e, nil
	}
	find := func(id uuid.UUID) (*ent, error) {
		if e, ok := rows[id]; ok {
			return e, nil
		}
		return nil, shared.ErrNotFound
	}

	t.Run("same key creates once", func(t *testing.T) {
		store := fakeStore{}
		a, err := Create(ctx, store, ws, "k", TypeLabel, find, create)
		require.NoError(t, err)
		b, err := Create(ctx, store, ws, "k", TypeLabel, find, create)
		require.NoError(t, err)
		assert.Same(t, a, b)
		assert.Equal(t, 1, creates)
	})

	t.Run("no key or no store always creates", func(t *testing.T) {
		creates = 0
		_, _ = Create(ctx, fakeStore{}, ws, "", TypeLabel, find, create)
		_, _ = Create(ctx, fakeStore{}, ws, "", TypeLabel, find, create)
		_, _ = Create[*ent](ctx, nil, ws, "k", TypeLabel, find, create)
		assert.Equal(t, 3, creates)
	})

	t.Run("entity gone since: creates again", func(t *testing.T) {
		store := fakeStore{"gone": uuid.New()}
		creates = 0
		_, err := Create(ctx, store, ws, "gone", TypeLabel, find, create)
		require.NoError(t, err)
		assert.Equal(t, 1, creates)
	})

	t.Run("find error other than not-found is returned", func(t *testing.T) {
		store := fakeStore{"k": uuid.New()}
		boom := errors.New("boom")
		_, err := Create(ctx, store, ws, "k", TypeLabel,
			func(uuid.UUID) (*ent, error) { return nil, boom }, create)
		assert.ErrorIs(t, err, boom)
	})
}
