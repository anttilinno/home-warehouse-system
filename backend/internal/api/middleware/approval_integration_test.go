package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Simple test implementation without external dependencies
type testPendingChangeCreator struct {
	createCalled      bool
	created           QueuedRequest
	createdEntityType string
	createdEntityID   *uuid.UUID
	createdAction     string
	returnChangeID    uuid.UUID
	returnError       error
}

func (m *testPendingChangeCreator) CreatePendingChange(ctx context.Context, q QueuedRequest) (uuid.UUID, error) {
	m.createCalled = true
	m.created = q
	m.createdEntityType = q.EntityType
	m.createdEntityID = q.EntityID
	m.createdAction = q.Action
	return m.returnChangeID, m.returnError
}

func TestApprovalMiddleware_Integration(t *testing.T) {
	t.Run("member creates item - creates pending change", func(t *testing.T) {
		changeID := uuid.New()
		mock := &testPendingChangeCreator{
			returnChangeID: changeID,
		}

		testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("handler should not be called - request should be intercepted")
			w.WriteHeader(http.StatusOK)
		})

		mw := ApprovalMiddleware(mock)

		r := chi.NewRouter()
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				workspaceID := uuid.New()
				userID := uuid.New()

				authUser := &AuthUser{
					ID:       userID,
					Email:    "member@example.com",
					FullName: "Member User",
				}

				ctx := context.WithValue(r.Context(), WorkspaceContextKey, workspaceID)
				ctx = context.WithValue(ctx, UserContextKey, authUser)
				ctx = context.WithValue(ctx, RoleContextKey, "member")

				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
		r.Use(mw)
		r.Post("/workspaces/{workspace_id}/items", testHandler)

		body := `{"name":"Test Item","sku":"TST-001"}`
		req := httptest.NewRequest(http.MethodPost, "/workspaces/550e8400-e29b-41d4-a716-446655440000/items", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")

		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, req)

		assert.Equal(t, http.StatusAccepted, rr.Code)
		assert.True(t, mock.createCalled)
		assert.Equal(t, "create", mock.createdAction)
		assert.Equal(t, "item", mock.createdEntityType)

		var response map[string]interface{}
		err := json.NewDecoder(rr.Body).Decode(&response)
		require.NoError(t, err)
		assert.Equal(t, "pending_approval", response["status"])
		assert.Equal(t, changeID.String(), response["pending_change_id"])
	})

	t.Run("owner creates item - bypasses approval", func(t *testing.T) {
		mock := &testPendingChangeCreator{}

		handlerCalled := false
		testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handlerCalled = true
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"id":"123","name":"Test Item"}`))
		})

		mw := ApprovalMiddleware(mock)

		r := chi.NewRouter()
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				workspaceID := uuid.New()
				userID := uuid.New()

				authUser := &AuthUser{
					ID:       userID,
					Email:    "owner@example.com",
					FullName: "Owner User",
				}

				ctx := context.WithValue(r.Context(), WorkspaceContextKey, workspaceID)
				ctx = context.WithValue(ctx, UserContextKey, authUser)
				ctx = context.WithValue(ctx, RoleContextKey, "owner")

				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
		r.Use(mw)
		r.Post("/workspaces/{workspace_id}/items", testHandler)

		body := `{"name":"Test Item","sku":"TST-001"}`
		req := httptest.NewRequest(http.MethodPost, "/workspaces/550e8400-e29b-41d4-a716-446655440000/items", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")

		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, req)

		assert.Equal(t, http.StatusCreated, rr.Code)
		assert.False(t, mock.createCalled)
		assert.True(t, handlerCalled)
	})

	t.Run("admin updates category - bypasses approval", func(t *testing.T) {
		mock := &testPendingChangeCreator{}

		handlerCalled := false
		testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handlerCalled = true
			w.WriteHeader(http.StatusOK)
		})

		mw := ApprovalMiddleware(mock)

		r := chi.NewRouter()
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				workspaceID := uuid.New()
				userID := uuid.New()

				authUser := &AuthUser{
					ID:       userID,
					Email:    "admin@example.com",
					FullName: "Admin User",
				}

				ctx := context.WithValue(r.Context(), WorkspaceContextKey, workspaceID)
				ctx = context.WithValue(ctx, UserContextKey, authUser)
				ctx = context.WithValue(ctx, RoleContextKey, "admin")

				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
		r.Use(mw)
		r.Route("/workspaces/{workspace_id}/categories/{id}", func(r chi.Router) {
			r.Put("/", testHandler)
		})

		body := `{"name":"Updated Category"}`
		categoryID := uuid.New()
		req := httptest.NewRequest(
			http.MethodPut,
			"/workspaces/550e8400-e29b-41d4-a716-446655440000/categories/"+categoryID.String(),
			bytes.NewBufferString(body),
		)
		req.Header.Set("Content-Type", "application/json")

		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, req)

		assert.Equal(t, http.StatusOK, rr.Code)
		assert.False(t, mock.createCalled)
		assert.True(t, handlerCalled)
	})

	t.Run("member GET request - not intercepted", func(t *testing.T) {
		mock := &testPendingChangeCreator{}

		handlerCalled := false
		testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handlerCalled = true
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"items":[]}`))
		})

		mw := ApprovalMiddleware(mock)

		r := chi.NewRouter()
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				workspaceID := uuid.New()
				userID := uuid.New()

				authUser := &AuthUser{
					ID:       userID,
					Email:    "member@example.com",
					FullName: "Member User",
				}

				ctx := context.WithValue(r.Context(), WorkspaceContextKey, workspaceID)
				ctx = context.WithValue(ctx, UserContextKey, authUser)
				ctx = context.WithValue(ctx, RoleContextKey, "member")

				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
		r.Use(mw)
		r.Get("/workspaces/{workspace_id}/items", testHandler)

		req := httptest.NewRequest(http.MethodGet, "/workspaces/550e8400-e29b-41d4-a716-446655440000/items", nil)

		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, req)

		assert.Equal(t, http.StatusOK, rr.Code)
		assert.False(t, mock.createCalled)
		assert.True(t, handlerCalled)
	})

	t.Run("member deletes location - creates pending change", func(t *testing.T) {
		changeID := uuid.New()
		mock := &testPendingChangeCreator{
			returnChangeID: changeID,
		}

		testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("handler should not be called - request should be intercepted")
			w.WriteHeader(http.StatusOK)
		})

		mw := ApprovalMiddleware(mock)

		r := chi.NewRouter()
		r.Route("/workspaces/{workspace_id}/locations/{id}", func(r chi.Router) {
			r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					workspaceID := uuid.New()
					userID := uuid.New()

					authUser := &AuthUser{
						ID:       userID,
						Email:    "member@example.com",
						FullName: "Member User",
					}

					ctx := context.WithValue(r.Context(), WorkspaceContextKey, workspaceID)
					ctx = context.WithValue(ctx, UserContextKey, authUser)
					ctx = context.WithValue(ctx, RoleContextKey, "member")

					next.ServeHTTP(w, r.WithContext(ctx))
				})
			})
			r.Use(mw)
			r.Delete("/", testHandler)
		})

		locationID := uuid.New()
		req := httptest.NewRequest(
			http.MethodDelete,
			"/workspaces/550e8400-e29b-41d4-a716-446655440000/locations/"+locationID.String(),
			nil,
		)

		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, req)

		assert.Equal(t, http.StatusAccepted, rr.Code)
		assert.True(t, mock.createCalled)
		assert.Equal(t, "delete", mock.createdAction)
		assert.Equal(t, "location", mock.createdEntityType)
		require.NotNil(t, mock.createdEntityID)
		assert.Equal(t, locationID, *mock.createdEntityID)
	})
}

func TestExtractEntityType(t *testing.T) {
	tests := []struct {
		path            string
		expectedEntity  string
		shouldIntercept bool
	}{
		{"/workspaces/550e8400-e29b-41d4-a716-446655440000/items", "item", true},
		{"/workspaces/550e8400-e29b-41d4-a716-446655440000/categories", "category", true},
		{"/workspaces/550e8400-e29b-41d4-a716-446655440000/locations", "location", true},
		{"/workspaces/550e8400-e29b-41d4-a716-446655440000/containers", "container", true},
		{"/workspaces/550e8400-e29b-41d4-a716-446655440000/inventory", "inventory", true},
		{"/workspaces/550e8400-e29b-41d4-a716-446655440000/borrowers", "borrower", true},
		{"/workspaces/550e8400-e29b-41d4-a716-446655440000/loans", "loan", true},
		{"/workspaces/550e8400-e29b-41d4-a716-446655440000/labels", "label", true},
		{"/workspaces/550e8400-e29b-41d4-a716-446655440000/unknown", "", false},
		{"/workspaces/550e8400-e29b-41d4-a716-446655440000/members", "", false},
		{"/workspaces/550e8400-e29b-41d4-a716-446655440000", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			changeID := uuid.New()
			mock := &testPendingChangeCreator{
				returnChangeID: changeID,
			}

			testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})

			mw := ApprovalMiddleware(mock)

			r := chi.NewRouter()
			r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					workspaceID := uuid.New()
					userID := uuid.New()

					authUser := &AuthUser{
						ID:       userID,
						Email:    "member@example.com",
						FullName: "Member User",
					}

					ctx := context.WithValue(r.Context(), WorkspaceContextKey, workspaceID)
					ctx = context.WithValue(ctx, UserContextKey, authUser)
					ctx = context.WithValue(ctx, RoleContextKey, "member")

					next.ServeHTTP(w, r.WithContext(ctx))
				})
			})
			r.Use(mw)
			r.Mount("/", testHandler)

			req := httptest.NewRequest(http.MethodPost, tt.path, bytes.NewBufferString(`{"test":"data"}`))
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()
			r.ServeHTTP(rr, req)

			if tt.shouldIntercept {
				assert.True(t, mock.createCalled, "expected interception for entity type: "+tt.expectedEntity)
				assert.Equal(t, tt.expectedEntity, mock.createdEntityType)
				assert.Equal(t, http.StatusAccepted, rr.Code)
			} else {
				assert.False(t, mock.createCalled, "expected no interception for path: "+tt.path)
				assert.Equal(t, http.StatusOK, rr.Code)
			}
		})
	}
}

// TestApprovalMiddleware_RouteShapes pins which member writes are queued (and as
// what stored request), passed through un-gated, or refused.
func TestApprovalMiddleware_RouteShapes(t *testing.T) {
	const ws = "/workspaces/550e8400-e29b-41d4-a716-446655440000"
	id := uuid.New().String()
	tests := []struct {
		name        string
		role        string
		method      string
		path        string
		contentType string
		body        string
		wantCode    int
		wantQueued  bool
		wantAction  string
		wantEntity  string
		wantPath    string
	}{
		{"member create item", "member", http.MethodPost, ws + "/items", "application/json", `{"name":"x"}`, http.StatusAccepted, true, "create", "item", "/items"},
		{"member create item keeps query", "member", http.MethodPost, ws + "/items?x=1", "application/json", `{"name":"x"}`, http.StatusAccepted, true, "create", "item", "/items?x=1"},
		{"member patch item", "member", http.MethodPatch, ws + "/items/" + id, "application/json", `{"needs_review":false}`, http.StatusAccepted, true, "update", "item", "/items/" + id},
		{"member delete item", "member", http.MethodDelete, ws + "/items/" + id, "", "", http.StatusAccepted, true, "delete", "item", "/items/" + id},
		{"member multipart photo upload", "member", http.MethodPost, ws + "/items/" + id + "/photos", "multipart/form-data; boundary=x", "--x--", http.StatusOK, false, "", "", ""},
		{"member detach item label", "member", http.MethodDelete, ws + "/items/" + id + "/labels/" + uuid.New().String(), "", "", http.StatusOK, false, "", "", ""},
		{"member archive item queued", "member", http.MethodPost, ws + "/items/" + id + "/archive", "", "", http.StatusAccepted, true, "update", "item", "/items/" + id + "/archive"},
		{"member return loan queued", "member", http.MethodPost, ws + "/loans/" + id + "/return", "", "", http.StatusAccepted, true, "update", "loan", "/loans/" + id + "/return"},
		{"member inventory quantity queued", "member", http.MethodPatch, ws + "/inventory/" + id + "/quantity", "application/json", `{"quantity":2}`, http.StatusAccepted, true, "update", "inventory", "/inventory/" + id + "/quantity"},
		{"member move inventory", "member", http.MethodPost, ws + "/inventory/" + id + "/move", "application/json", `{}`, http.StatusOK, false, "", "", ""},
		{"member delete inventory not queued", "member", http.MethodDelete, ws + "/inventory/" + id, "", "", http.StatusOK, false, "", "", ""},
		{"member delete loan not queued", "member", http.MethodDelete, ws + "/loans/" + id, "", "", http.StatusOK, false, "", "", ""},
		{"member patch non-uuid id", "member", http.MethodPatch, ws + "/items/nope", "application/json", `{}`, http.StatusForbidden, false, "", "", ""},
		{"member archive non-uuid id", "member", http.MethodPost, ws + "/items/nope/archive", "", "", http.StatusForbidden, false, "", "", ""},
		{"member post on entity id", "member", http.MethodPost, ws + "/items/" + id, "application/json", `{}`, http.StatusForbidden, false, "", "", ""},
		{"member deep unknown path", "member", http.MethodPost, ws + "/items/" + id + "/a/b", "", "", http.StatusForbidden, false, "", "", ""},
		{"admin archive item", "admin", http.MethodPost, ws + "/items/" + id + "/archive", "", "", http.StatusOK, false, "", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &testPendingChangeCreator{returnChangeID: uuid.New()}
			handlerCalled := false
			r := chi.NewRouter()
			r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					ctx := context.WithValue(r.Context(), WorkspaceContextKey, uuid.New())
					ctx = context.WithValue(ctx, UserContextKey, &AuthUser{ID: uuid.New()})
					ctx = context.WithValue(ctx, RoleContextKey, tt.role)
					next.ServeHTTP(w, r.WithContext(ctx))
				})
			})
			r.Use(ApprovalMiddleware(mock))
			r.Mount("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				handlerCalled = true
				w.WriteHeader(http.StatusOK)
			}))

			req := httptest.NewRequest(tt.method, tt.path, bytes.NewBufferString(tt.body))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			req.Header.Set("Idempotency-Key", "k-1")
			rr := httptest.NewRecorder()
			r.ServeHTTP(rr, req)

			assert.Equal(t, tt.wantCode, rr.Code)
			assert.Equal(t, tt.wantQueued, mock.createCalled)
			assert.Equal(t, tt.wantCode == http.StatusOK, handlerCalled)
			if tt.wantQueued {
				assert.Equal(t, tt.wantAction, mock.createdAction)
				assert.Equal(t, tt.wantEntity, mock.createdEntityType)
				assert.Equal(t, tt.method, mock.created.Method)
				assert.Equal(t, tt.wantPath, mock.created.Path)
				assert.Equal(t, "k-1", mock.created.IdempotencyKey)
				assert.Equal(t, tt.wantAction == "create", mock.createdEntityID == nil)
			}
		})
	}
}

// An approval replays the member's request with the approved-replay flag; the
// middleware must hand it to the router instead of queueing it again.
func TestApprovalMiddleware_ApprovedReplayPassesThrough(t *testing.T) {
	mock := &testPendingChangeCreator{returnChangeID: uuid.New()}
	handlerCalled := false
	h := ApprovalMiddleware(mock)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerCalled = true
		w.WriteHeader(http.StatusCreated)
	}))

	ctx := context.WithValue(context.Background(), WorkspaceContextKey, uuid.New())
	ctx = context.WithValue(ctx, UserContextKey, &AuthUser{ID: uuid.New()})
	ctx = context.WithValue(ctx, RoleContextKey, "member")
	ctx = WithApprovedReplay(ctx)
	req := httptest.NewRequest(http.MethodPost, "/workspaces/550e8400-e29b-41d4-a716-446655440000/items", bytes.NewBufferString(`{"name":"x"}`)).WithContext(ctx)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusCreated, rr.Code)
	assert.True(t, handlerCalled)
	assert.False(t, mock.createCalled)
}
