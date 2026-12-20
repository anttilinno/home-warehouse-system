package pendingchange

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/user"
)

func TestEnrichChanges_EntityNames(t *testing.T) {
	requester, err := user.NewUser("requester@test.com", "Requester User", "password123")
	require.NoError(t, err)
	itemID := uuid.New()
	named, err := NewPendingChange(uuid.New(), requester.ID(), "item", &itemID, ActionUpdate,
		json.RawMessage(`{"brand":"Bosch"}`), Request{Method: "PATCH", Path: "/items/" + itemID.String()})
	require.NoError(t, err)
	unnamed, err := NewPendingChange(uuid.New(), requester.ID(), "loan", nil, ActionCreate,
		json.RawMessage(`{}`), Request{Method: "POST", Path: "/loans"})
	require.NoError(t, err)

	users := new(MockUserRepository)
	users.On("FindByID", mock.Anything, requester.ID()).Return(requester, nil)

	t.Run("sets entity_name where the repo resolves one", func(t *testing.T) {
		repo := new(MockPendingChangeRepository)
		repo.On("EntityNames", mock.Anything, []uuid.UUID{named.ID(), unnamed.ID()}).
			Return(map[uuid.UUID]string{named.ID(): "Cordless drill"}, nil)

		out, err := enrichChanges(context.Background(), repo, users, []*PendingChange{named, unnamed})
		require.NoError(t, err)
		require.Len(t, out.Body.Changes, 2)
		require.NotNil(t, out.Body.Changes[0].EntityName)
		assert.Equal(t, "Cordless drill", *out.Body.Changes[0].EntityName)
		assert.Nil(t, out.Body.Changes[1].EntityName)
	})

	t.Run("a failed name lookup never fails the list", func(t *testing.T) {
		repo := new(MockPendingChangeRepository)
		repo.On("EntityNames", mock.Anything, mock.Anything).Return(nil, errors.New("db down"))

		out, err := enrichChanges(context.Background(), repo, users, []*PendingChange{named})
		require.NoError(t, err)
		require.Len(t, out.Body.Changes, 1)
		assert.Nil(t, out.Body.Changes[0].EntityName)
	})
}
