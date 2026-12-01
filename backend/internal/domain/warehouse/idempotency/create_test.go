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
		store := newInMemoryStore()
		a, err := Create(ctx, store, ws, "k", TypeLabel, find, create)
		require.NoError(t, err)
		b, err := Create(ctx, store, ws, "k", TypeLabel, find, create)
		require.NoError(t, err)
		assert.Same(t, a, b)
		assert.Equal(t, 1, creates)
	})

	t.Run("no key or no store always creates", func(t *testing.T) {
		creates = 0
		_, _ = Create(ctx, newInMemoryStore(), ws, "", TypeLabel, find, create)
		_, _ = Create(ctx, newInMemoryStore(), ws, "", TypeLabel, find, create)
		_, _ = Create[*ent](ctx, nil, ws, "k", TypeLabel, find, create)
		assert.Equal(t, 3, creates)
	})

	t.Run("entity gone since: creates again", func(t *testing.T) {
		store := seeded(ws, "gone")
		creates = 0
		_, err := Create(ctx, store, ws, "gone", TypeLabel, find, create)
		require.NoError(t, err)
		assert.Equal(t, 1, creates)
	})

	t.Run("find error other than not-found is returned", func(t *testing.T) {
		store := seeded(ws, "k")
		boom := errors.New("boom")
		_, err := Create(ctx, store, ws, "k", TypeLabel,
			func(uuid.UUID) (*ent, error) { return nil, boom }, create)
		assert.ErrorIs(t, err, boom)
	})
}

// seeded returns a store holding key -> an entity id nothing can find.
func seeded(ws uuid.UUID, key string) *inMemoryStore {
	s := newInMemoryStore()
	_ = s.SaveIdempotencyKey(context.Background(), ws, key, TypeLabel, uuid.New())
	return s
}
