package pendingchange

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	appMiddleware "github.com/antti/home-warehouse/go-backend/internal/api/middleware"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/member"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/user"
	"github.com/antti/home-warehouse/go-backend/internal/shared"
)

// ---------------------------------------------------------------------------
// Mocks: pending-change repository, member/user repositories
// ---------------------------------------------------------------------------

type MockPendingChangeRepository struct{ mock.Mock }

func (m *MockPendingChangeRepository) Save(ctx context.Context, change *PendingChange) error {
	return m.Called(ctx, change).Error(0)
}

func (m *MockPendingChangeRepository) FindByID(ctx context.Context, id, workspaceID uuid.UUID) (*PendingChange, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*PendingChange), args.Error(1)
}

func (m *MockPendingChangeRepository) FindByIDForUpdate(ctx context.Context, id, workspaceID uuid.UUID) (*PendingChange, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*PendingChange), args.Error(1)
}

func (m *MockPendingChangeRepository) FindByWorkspace(ctx context.Context, workspaceID uuid.UUID, status *Status) ([]*PendingChange, error) {
	args := m.Called(ctx, workspaceID, status)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*PendingChange), args.Error(1)
}

func (m *MockPendingChangeRepository) FindByRequester(ctx context.Context, requesterID uuid.UUID, status *Status) ([]*PendingChange, error) {
	args := m.Called(ctx, requesterID, status)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*PendingChange), args.Error(1)
}

func (m *MockPendingChangeRepository) FindByEntity(ctx context.Context, workspaceID uuid.UUID, entityType string, entityID uuid.UUID) ([]*PendingChange, error) {
	args := m.Called(ctx, entityType, entityID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*PendingChange), args.Error(1)
}

func (m *MockPendingChangeRepository) EntityNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	args := m.Called(ctx, ids)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(map[uuid.UUID]string), args.Error(1)
}

func (m *MockPendingChangeRepository) Delete(ctx context.Context, id, workspaceID uuid.UUID) error {
	return m.Called(ctx, id).Error(0)
}

type MockMemberRepository struct{ mock.Mock }

func (m *MockMemberRepository) Save(ctx context.Context, mem *member.Member) error {
	return m.Called(ctx, mem).Error(0)
}

func (m *MockMemberRepository) FindByWorkspaceAndUser(ctx context.Context, workspaceID, userID uuid.UUID) (*member.Member, error) {
	args := m.Called(ctx, workspaceID, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*member.Member), args.Error(1)
}

func (m *MockMemberRepository) ListByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*member.Member, error) {
	args := m.Called(ctx, workspaceID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*member.Member), args.Error(1)
}

func (m *MockMemberRepository) Delete(ctx context.Context, workspaceID, userID uuid.UUID) error {
	return m.Called(ctx, workspaceID, userID).Error(0)
}

func (m *MockMemberRepository) CountOwners(ctx context.Context, workspaceID uuid.UUID) (int64, error) {
	args := m.Called(ctx, workspaceID)
	return args.Get(0).(int64), args.Error(1)
}

func (m *MockMemberRepository) Exists(ctx context.Context, workspaceID, userID uuid.UUID) (bool, error) {
	args := m.Called(ctx, workspaceID, userID)
	return args.Bool(0), args.Error(1)
}

type MockUserRepository struct{ mock.Mock }

func (m *MockUserRepository) Save(ctx context.Context, u *user.User) error {
	return m.Called(ctx, u).Error(0)
}

func (m *MockUserRepository) FindByID(ctx context.Context, id uuid.UUID) (*user.User, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*user.User), args.Error(1)
}

func (m *MockUserRepository) FindByEmail(ctx context.Context, email string) (*user.User, error) {
	args := m.Called(ctx, email)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*user.User), args.Error(1)
}

func (m *MockUserRepository) List(ctx context.Context, pagination shared.Pagination) ([]*user.User, int, error) {
	args := m.Called(ctx, pagination)
	if args.Get(0) == nil {
		return nil, 0, args.Error(2)
	}
	return args.Get(0).([]*user.User), args.Int(1), args.Error(2)
}

func (m *MockUserRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return m.Called(ctx, id).Error(0)
}

func (m *MockUserRepository) ExistsByEmail(ctx context.Context, email string) (bool, error) {
	args := m.Called(ctx, email)
	return args.Bool(0), args.Error(1)
}

func (m *MockUserRepository) UpdateAvatar(ctx context.Context, id uuid.UUID, path *string) (*user.User, error) {
	args := m.Called(ctx, id, path)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*user.User), args.Error(1)
}

func (m *MockUserRepository) UpdateEmail(ctx context.Context, id uuid.UUID, email string) (*user.User, error) {
	args := m.Called(ctx, id, email)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*user.User), args.Error(1)
}

func (m *MockUserRepository) GetSoleOwnerWorkspaces(ctx context.Context, userID uuid.UUID) ([]user.BlockingWorkspace, error) {
	args := m.Called(ctx, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]user.BlockingWorkspace), args.Error(1)
}

// ---------------------------------------------------------------------------
// Mocks: per-entity domain service interfaces
//
// Only the methods used by the approval pipeline (Create / Update / Delete)
// carry mock.Called bodies; the remaining interface methods are stubs so the
// mocks satisfy the full ServiceInterface.
// ---------------------------------------------------------------------------

type testMocks struct {
	repo       *MockPendingChangeRepository
	memberRepo *MockMemberRepository
	userRepo   *MockUserRepository
}

func newMocks() *testMocks {
	return &testMocks{
		repo:       new(MockPendingChangeRepository),
		memberRepo: new(MockMemberRepository),
		userRepo:   new(MockUserRepository),
	}
}

// service builds the service with replay as its workspace router. replay is
// wrapped the way the real sub-router wraps routes: a stand-in for Workspace
// that sets the role to member, then the real ApprovalMiddleware with a
// creator that fails — so a replay missing the approved flag is queued again
// (202) instead of reaching replay.
func (tm *testMocks) service(replay http.HandlerFunc) *Service {
	svc := NewService(tm.repo, tm.memberRepo, tm.userRepo, nil, nil)
	if replay != nil {
		h := appMiddleware.ApprovalMiddleware(failingCreator{})(replay)
		svc.SetReplayHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), appMiddleware.RoleContextKey, "member")
			ctx = context.WithValue(ctx, appMiddleware.WorkspaceContextKey, uuid.New())
			h.ServeHTTP(w, r.WithContext(ctx))
		}))
	}
	return svc
}

type failingCreator struct{}

func (failingCreator) CreatePendingChange(context.Context, appMiddleware.QueuedRequest) (uuid.UUID, error) {
	return uuid.New(), nil
}

func ownerMember(workspaceID, userID uuid.UUID) *member.Member {
	return member.Reconstruct(uuid.New(), workspaceID, userID, member.RoleOwner, nil, time.Now(), time.Now())
}

func memberMember(workspaceID, userID uuid.UUID) *member.Member {
	return member.Reconstruct(uuid.New(), workspaceID, userID, member.RoleMember, nil, time.Now(), time.Now())
}

func pendingChangeWith(id, workspaceID, requesterID uuid.UUID, entityID *uuid.UUID, action Action, req Request, payload string) *PendingChange {
	return Reconstruct(id, workspaceID, requesterID, "item", entityID, action, json.RawMessage(payload), req, StatusPending, nil, nil, nil, time.Now(), time.Now())
}

// ---------------------------------------------------------------------------
// CreatePendingChange
// ---------------------------------------------------------------------------

func TestCreatePendingChange(t *testing.T) {
	ctx := context.Background()
	workspaceID := uuid.New()
	requesterID := uuid.New()
	req := Request{Method: http.MethodPost, Path: "/items", IdempotencyKey: "k"}

	t.Run("creates and saves the queued request", func(t *testing.T) {
		tm := newMocks()
		tm.repo.On("Save", ctx, mock.MatchedBy(func(c *PendingChange) bool {
			return c.Request() == req && c.Status() == StatusPending
		})).Return(nil)

		change, err := tm.service(nil).CreatePendingChange(ctx, workspaceID, requesterID, "item", nil, ActionCreate, json.RawMessage(`{"name":"x"}`), req)

		require.NoError(t, err)
		assert.Equal(t, StatusPending, change.Status())
		tm.repo.AssertExpectations(t)
	})

	t.Run("propagates repository save error", func(t *testing.T) {
		tm := newMocks()
		tm.repo.On("Save", ctx, mock.Anything).Return(errors.New("db down"))
		_, err := tm.service(nil).CreatePendingChange(ctx, workspaceID, requesterID, "item", nil, ActionCreate, json.RawMessage(`{"name":"x"}`), req)
		assert.Error(t, err)
	})
}

// ---------------------------------------------------------------------------
// ApproveChange (replay)
// ---------------------------------------------------------------------------

type replayed struct {
	method, path, body, idemKey, contentType, wsParam string
	user                                              *appMiddleware.AuthUser
}

// recordReplay answers every replay with status/body and records the request.
func recordReplay(got *replayed, status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.method, got.path, got.body = r.Method, r.URL.Path, string(b)
		got.idemKey = r.Header.Get("Idempotency-Key")
		got.contentType = r.Header.Get("Content-Type")
		got.wsParam = chi.URLParam(r, "workspace_id")
		got.user, _ = appMiddleware.GetAuthUser(r.Context())
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestApproveChange(t *testing.T) {
	ctx := context.Background()
	workspaceID := uuid.New()
	requesterID := uuid.New()
	reviewerID := uuid.New()
	changeID := uuid.New()
	requester, _ := user.NewUser("requester@test.com", "Requester User", "password123")

	// setup wires a reviewable pending change; FindByID serves the permission
	// check, FindByIDForUpdate the locked in-tx read.
	setup := func(pc *PendingChange) *testMocks {
		tm := newMocks()
		tm.repo.On("FindByID", ctx, changeID).Return(pc, nil)
		tm.repo.On("FindByIDForUpdate", ctx, changeID).Return(pc, nil)
		tm.memberRepo.On("FindByWorkspaceAndUser", ctx, workspaceID, reviewerID).Return(ownerMember(workspaceID, reviewerID), nil)
		tm.userRepo.On("FindByID", ctx, mock.Anything).Return(requester, nil)
		return tm
	}

	t.Run("create replays the stored request as the requester and records the new id", func(t *testing.T) {
		pc := pendingChangeWith(changeID, workspaceID, requesterID, nil, ActionCreate, Request{Method: http.MethodPost, Path: "/items"}, `{"name":"Drill"}`)
		tm := setup(pc)
		createdID := uuid.New()
		tm.repo.On("Save", ctx, mock.MatchedBy(func(c *PendingChange) bool {
			return c.Status() == StatusApproved && *c.ReviewedBy() == reviewerID && c.EntityID() != nil && *c.EntityID() == createdID
		})).Return(nil)

		var got replayed
		err := tm.service(recordReplay(&got, http.StatusOK, `{"id":"`+createdID.String()+`","name":"Drill"}`)).ApproveChange(ctx, changeID, workspaceID, reviewerID)

		require.NoError(t, err)
		assert.Equal(t, http.MethodPost, got.method)
		assert.Equal(t, "/workspaces/"+workspaceID.String()+"/items", got.path)
		assert.Equal(t, workspaceID.String(), got.wsParam)
		assert.Equal(t, `{"name":"Drill"}`, got.body)
		assert.Equal(t, "application/json", got.contentType)
		assert.Equal(t, changeID.String(), got.idemKey, "idempotency key defaults to the change id")
		require.NotNil(t, got.user)
		assert.Equal(t, "requester@test.com", got.user.Email, "replay runs as the requester")
		tm.repo.AssertExpectations(t)
	})

	t.Run("lifecycle route replays its own path with the member's idempotency key", func(t *testing.T) {
		entityID := uuid.New()
		pc := pendingChangeWith(changeID, workspaceID, requesterID, &entityID, ActionUpdate,
			Request{Method: http.MethodPost, Path: "/items/" + entityID.String() + "/archive", IdempotencyKey: "member-key"}, `{}`)
		tm := setup(pc)
		tm.repo.On("Save", ctx, mock.MatchedBy(func(c *PendingChange) bool {
			return c.Status() == StatusApproved && *c.EntityID() == entityID
		})).Return(nil)

		var got replayed
		err := tm.service(recordReplay(&got, http.StatusNoContent, "")).ApproveChange(ctx, changeID, workspaceID, reviewerID)

		require.NoError(t, err)
		assert.Equal(t, "/workspaces/"+workspaceID.String()+"/items/"+entityID.String()+"/archive", got.path)
		assert.Equal(t, "member-key", got.idemKey)
	})

	t.Run("delete answered 404 counts as applied", func(t *testing.T) {
		entityID := uuid.New()
		pc := pendingChangeWith(changeID, workspaceID, requesterID, &entityID, ActionDelete, Request{Method: http.MethodDelete, Path: "/items/" + entityID.String()}, `{}`)
		tm := setup(pc)
		tm.repo.On("Save", ctx, mock.Anything).Return(nil)

		var got replayed
		err := tm.service(recordReplay(&got, http.StatusNotFound, `{"detail":"item not found"}`)).ApproveChange(ctx, changeID, workspaceID, reviewerID)
		require.NoError(t, err)
		tm.repo.AssertCalled(t, "Save", ctx, mock.Anything)
	})

	t.Run("4xx leaves the change pending and returns the handler's error", func(t *testing.T) {
		pc := pendingChangeWith(changeID, workspaceID, requesterID, nil, ActionCreate, Request{Method: http.MethodPost, Path: "/items"}, `{}`)
		tm := setup(pc)

		var got replayed
		err := tm.service(recordReplay(&got, http.StatusUnprocessableEntity, `{"detail":"validation failed","errors":[{"message":"name is required","location":"body.name"}]}`)).ApproveChange(ctx, changeID, workspaceID, reviewerID)

		var replayErr *ReplayError
		require.ErrorAs(t, err, &replayErr)
		assert.Equal(t, http.StatusUnprocessableEntity, replayErr.Status)
		assert.Equal(t, "validation failed; body.name name is required", replayErr.Detail())
		assert.Equal(t, StatusPending, pc.Status())
		tm.repo.AssertNotCalled(t, "Save", mock.Anything, mock.Anything)
	})

	t.Run("5xx is an error and the change stays pending", func(t *testing.T) {
		pc := pendingChangeWith(changeID, workspaceID, requesterID, nil, ActionCreate, Request{Method: http.MethodPost, Path: "/items"}, `{}`)
		tm := setup(pc)

		var got replayed
		err := tm.service(recordReplay(&got, http.StatusInternalServerError, "boom")).ApproveChange(ctx, changeID, workspaceID, reviewerID)
		require.Error(t, err)
		var replayErr *ReplayError
		assert.False(t, errors.As(err, &replayErr))
		tm.repo.AssertNotCalled(t, "Save", mock.Anything, mock.Anything)
	})

	t.Run("a replay without the approved flag would be queued again, and is refused", func(t *testing.T) {
		pc := pendingChangeWith(changeID, workspaceID, requesterID, nil, ActionCreate, Request{Method: http.MethodPost, Path: "/items"}, `{}`)
		tm := setup(pc)
		svc := NewService(tm.repo, tm.memberRepo, tm.userRepo, nil, nil)
		svc.SetReplayHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusAccepted)
		}))

		err := svc.ApproveChange(ctx, changeID, workspaceID, reviewerID)
		require.Error(t, err)
		tm.repo.AssertNotCalled(t, "Save", mock.Anything, mock.Anything)
	})

	t.Run("already-reviewed change is a no-op (no replay)", func(t *testing.T) {
		pendingPC := pendingChangeWith(changeID, workspaceID, requesterID, nil, ActionCreate, Request{Method: http.MethodPost, Path: "/items"}, `{}`)
		reviewed := uuid.New()
		now := time.Now()
		approvedPC := Reconstruct(changeID, workspaceID, requesterID, "item", nil, ActionCreate, json.RawMessage(`{}`), Request{Method: http.MethodPost, Path: "/items"}, StatusApproved, &reviewed, &now, nil, now, now)
		tm := newMocks()
		tm.repo.On("FindByID", ctx, changeID).Return(pendingPC, nil)
		tm.repo.On("FindByIDForUpdate", ctx, changeID).Return(approvedPC, nil)
		tm.memberRepo.On("FindByWorkspaceAndUser", ctx, workspaceID, reviewerID).Return(ownerMember(workspaceID, reviewerID), nil)

		called := false
		err := tm.service(func(w http.ResponseWriter, _ *http.Request) { called = true }).ApproveChange(ctx, changeID, workspaceID, reviewerID)

		require.NoError(t, err)
		assert.False(t, called, "must not replay twice")
		tm.repo.AssertNotCalled(t, "Save", mock.Anything, mock.Anything)
	})

	t.Run("non-reviewer is refused before any replay", func(t *testing.T) {
		pc := pendingChangeWith(changeID, workspaceID, requesterID, nil, ActionCreate, Request{Method: http.MethodPost, Path: "/items"}, `{}`)
		tm := newMocks()
		tm.repo.On("FindByID", ctx, changeID).Return(pc, nil)
		tm.memberRepo.On("FindByWorkspaceAndUser", ctx, workspaceID, reviewerID).Return(memberMember(workspaceID, reviewerID), nil)

		called := false
		err := tm.service(func(w http.ResponseWriter, _ *http.Request) { called = true }).ApproveChange(ctx, changeID, workspaceID, reviewerID)
		assert.ErrorIs(t, err, ErrUnauthorized)
		assert.False(t, called)
	})

	t.Run("returns error when change not found", func(t *testing.T) {
		tm := newMocks()
		tm.repo.On("FindByID", ctx, changeID).Return(nil, errors.New("not found"))
		err := tm.service(nil).ApproveChange(ctx, changeID, workspaceID, reviewerID)
		assert.Error(t, err)
	})
}

// ---------------------------------------------------------------------------
// RejectChange
// ---------------------------------------------------------------------------

func TestRejectChange(t *testing.T) {
	ctx := context.Background()
	workspaceID := uuid.New()
	requesterID := uuid.New()
	reviewerID := uuid.New()
	changeID := uuid.New()
	req := Request{Method: http.MethodPost, Path: "/items"}
	reviewerUser, _ := user.NewUser("reviewer@test.com", "Reviewer User", "password123")

	t.Run("rejects with reason under the row lock", func(t *testing.T) {
		tm := newMocks()
		pc := pendingChangeWith(changeID, workspaceID, requesterID, nil, ActionCreate, req, `{"name":"x"}`)
		tm.repo.On("FindByID", ctx, changeID).Return(pc, nil)
		tm.repo.On("FindByIDForUpdate", ctx, changeID).Return(pc, nil)
		tm.memberRepo.On("FindByWorkspaceAndUser", ctx, workspaceID, reviewerID).Return(ownerMember(workspaceID, reviewerID), nil)
		tm.userRepo.On("FindByID", ctx, mock.Anything).Return(reviewerUser, nil)
		tm.repo.On("Save", ctx, mock.MatchedBy(func(c *PendingChange) bool {
			return c.Status() == StatusRejected
		})).Return(nil)

		err := tm.service(nil).RejectChange(ctx, changeID, workspaceID, reviewerID, "duplicate")
		require.NoError(t, err)
		tm.repo.AssertExpectations(t)
	})

	t.Run("refuses a change approved meanwhile", func(t *testing.T) {
		tm := newMocks()
		pc := pendingChangeWith(changeID, workspaceID, requesterID, nil, ActionCreate, req, `{"name":"x"}`)
		now := time.Now()
		approved := Reconstruct(changeID, workspaceID, requesterID, "item", nil, ActionCreate, json.RawMessage(`{}`), req, StatusApproved, &reviewerID, &now, nil, now, now)
		tm.repo.On("FindByID", ctx, changeID).Return(pc, nil)
		tm.repo.On("FindByIDForUpdate", ctx, changeID).Return(approved, nil)
		tm.memberRepo.On("FindByWorkspaceAndUser", ctx, workspaceID, reviewerID).Return(ownerMember(workspaceID, reviewerID), nil)
		tm.userRepo.On("FindByID", ctx, mock.Anything).Return(reviewerUser, nil)

		err := tm.service(nil).RejectChange(ctx, changeID, workspaceID, reviewerID, "late")
		assert.ErrorIs(t, err, ErrChangeAlreadyReviewed)
		tm.repo.AssertNotCalled(t, "Save", mock.Anything, mock.Anything)
	})

	t.Run("requires a non-empty reason", func(t *testing.T) {
		tm := newMocks()
		pc := pendingChangeWith(changeID, workspaceID, requesterID, nil, ActionCreate, req, `{"name":"x"}`)
		tm.repo.On("FindByID", ctx, changeID).Return(pc, nil)
		tm.repo.On("FindByIDForUpdate", ctx, changeID).Return(pc, nil)
		tm.memberRepo.On("FindByWorkspaceAndUser", ctx, workspaceID, reviewerID).Return(ownerMember(workspaceID, reviewerID), nil)
		tm.userRepo.On("FindByID", ctx, mock.Anything).Return(reviewerUser, nil)

		err := tm.service(nil).RejectChange(ctx, changeID, workspaceID, reviewerID, "")
		assert.Error(t, err)
	})

	t.Run("rejects non-reviewer", func(t *testing.T) {
		tm := newMocks()
		pc := pendingChangeWith(changeID, workspaceID, requesterID, nil, ActionCreate, req, `{"name":"x"}`)
		tm.repo.On("FindByID", ctx, changeID).Return(pc, nil)
		tm.memberRepo.On("FindByWorkspaceAndUser", ctx, workspaceID, reviewerID).Return(memberMember(workspaceID, reviewerID), nil)

		err := tm.service(nil).RejectChange(ctx, changeID, workspaceID, reviewerID, "no")
		assert.ErrorIs(t, err, ErrUnauthorized)
	})
}

// ---------------------------------------------------------------------------
// ListPendingForWorkspace / NewService / ReplayError
// ---------------------------------------------------------------------------

func TestListPendingForWorkspace(t *testing.T) {
	ctx := context.Background()
	workspaceID := uuid.New()

	t.Run("lists pending changes", func(t *testing.T) {
		tm := newMocks()
		status := StatusPending
		tm.repo.On("FindByWorkspace", ctx, workspaceID, &status).Return([]*PendingChange{}, nil)
		out, err := tm.service(nil).ListPendingForWorkspace(ctx, workspaceID)
		assert.NoError(t, err)
		assert.NotNil(t, out)
	})

	t.Run("propagates error", func(t *testing.T) {
		tm := newMocks()
		status := StatusPending
		tm.repo.On("FindByWorkspace", ctx, workspaceID, &status).Return(nil, errors.New("boom"))
		_, err := tm.service(nil).ListPendingForWorkspace(ctx, workspaceID)
		assert.Error(t, err)
	})
}

func TestNewService(t *testing.T) {
	svc := newMocks().service(nil)
	assert.NotNil(t, svc.tx, "tx defaults to noopTransactor when nil is passed")
}

func TestReplayErrorDetail(t *testing.T) {
	for body, want := range map[string]string{
		`{"detail":"name taken"}`:                        "name taken",
		`{"error":"forbidden","message":"not a member"}`: "not a member",
		"plain text\n":                                   "plain text",
	} {
		assert.Equal(t, want, (&ReplayError{Status: 400, Body: []byte(body)}).Detail())
	}
}
