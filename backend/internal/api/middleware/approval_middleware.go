// Package middleware provides HTTP middleware for the Home Warehouse System API,
// including the approval pipeline middleware for role-based change control.
package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// QueuedRequest is a member write the approval middleware turns into a pending
// change: the request itself (Method, Path, Payload, IdempotencyKey), which an
// approval replays, plus the entity/action it is shown as.
type QueuedRequest struct {
	WorkspaceID uuid.UUID
	RequesterID uuid.UUID
	EntityType  string
	EntityID    *uuid.UUID
	Action      string // create, update (incl. lifecycle routes) or delete
	Method      string
	Path        string // workspace-relative, e.g. /items/{id}/archive
	Payload     json.RawMessage
	// IdempotencyKey is the member's Idempotency-Key header, "" when absent.
	IdempotencyKey string
}

// PendingChangeCreator stores a queued member write. Defined here, not in the
// pendingchange package, to avoid an import cycle.
type PendingChangeCreator interface {
	CreatePendingChange(ctx context.Context, req QueuedRequest) (changeID uuid.UUID, err error)
}

type approvedReplayKey struct{}

// WithApprovedReplay marks ctx as an approval replaying a member's stored
// request (pendingchange.Service.ApproveChange). ApprovalMiddleware lets such a
// request through instead of queueing it a second time. It is a context value,
// never a header, so a client cannot set it.
func WithApprovedReplay(ctx context.Context) context.Context {
	return context.WithValue(ctx, approvedReplayKey{}, true)
}

func isApprovedReplay(ctx context.Context) bool {
	ok, _ := ctx.Value(approvedReplayKey{}).(bool)
	return ok
}

// ApprovalMiddleware intercepts writes from workspace members and queues them as
// pending changes for an owner/admin to approve.
//
//   - Owner/Admin: requests pass through
//   - Member: writes on a gated entity return 202 Accepted and create a pending change
//   - Viewer: writes are rejected upstream by ViewerReadOnly
//
// Gated entity types: item, category, location, container, inventory, borrower,
// loan, label, maintenance, wishlist.
//
// r.URL.Path is the full path (routes are mounted at the root, no /api prefix —
// the Vite proxy strips it). A member write on a gated entity is handled by its
// shape:
//
//   - POST   /workspaces/{ws}/{entity}                 → queued as create
//   - PATCH|PUT /workspaces/{ws}/{entity}/{uuid}       → queued as update
//   - DELETE /workspaces/{ws}/{entity}/{uuid}          → queued as delete
//     (DELETE on inventory/loans is passed through un-queued: no DELETE route
//     exists for anyone, so the router answers it)
//   - any method on /workspaces/{ws}/{entity}/{uuid}/{action} (archive, restore,
//     return, extend, complete, status, quantity, mark-used) → queued as update
//   - /workspaces/{ws}/{entity}/{id}/{sub}/… where {sub} is one of photos,
//     attachments, repairs, labels, move → passed through UN-GATED
//   - any other shape → 403
//
// The stored request is the change: approving it replays the same method, path
// and body through the workspace router as the requester (see
// pendingchange.Service.ApproveChange and docs/APPROVAL_PIPELINE.md), so every
// route a member can queue is applied by the handler an admin would hit.
//
// The pass-through sub-resources are DELIBERATELY EXCLUDED from approval (photos,
// attachments, repair logs, movements, item label links; favorites and activity
// are not gated entity paths at all). They are sub-resources or audit/view-state
// records applied atomically with — or derived from — their parent entity, which
// is itself gated.
func ApprovalMiddleware(pendingChangeCreator PendingChangeCreator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			role, ok := GetRole(r.Context())
			if !ok || role != "member" || isApprovedReplay(r.Context()) {
				next.ServeHTTP(w, r)
				return
			}

			parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
			entityType := extractEntityType(parts)
			if !isWrite(r.Method) || entityType == "" {
				next.ServeHTTP(w, r)
				return
			}

			action, passThrough := classify(r.Method, parts, entityType)
			if passThrough {
				next.ServeHTTP(w, r)
				return
			}
			if action == "" {
				http.Error(w, msgAdminRequired, http.StatusForbidden)
				return
			}

			var entityID *uuid.UUID
			if action != actionCreate {
				id, err := uuid.Parse(parts[3])
				if err != nil {
					http.Error(w, msgAdminRequired, http.StatusForbidden)
					return
				}
				entityID = &id
			}

			payload, err := extractPayload(r)
			if err != nil {
				slog.Warn("approval middleware: failed to read request body", "error", err, "path", r.URL.Path)
				http.Error(w, `{"error":"bad_request","message":"invalid request body"}`, http.StatusBadRequest)
				return
			}

			workspaceID, _ := GetWorkspaceID(r.Context())
			authUser, _ := GetAuthUser(r.Context())

			path := "/" + strings.Join(parts[2:], "/")
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}

			changeID, err := pendingChangeCreator.CreatePendingChange(r.Context(), QueuedRequest{
				WorkspaceID:    workspaceID,
				RequesterID:    authUser.ID,
				EntityType:     entityType,
				EntityID:       entityID,
				Action:         action,
				Method:         r.Method,
				Path:           path,
				Payload:        payload,
				IdempotencyKey: r.Header.Get("Idempotency-Key"),
			})
			if err != nil {
				slog.Error("approval middleware: failed to create pending change",
					"error", err, "entity_type", entityType, "action", action, "workspace_id", workspaceID)
				http.Error(w, `{"error":"internal_error","message":"failed to create pending change"}`, http.StatusInternalServerError)
				return
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"pending_change_id": changeID,
				"status":            "pending_approval",
				"message":           "Your change is pending approval from workspace admin",
				"entity_type":       entityType,
				"action":            action,
			})
		})
	}
}

// classify maps a member write on a gated entity to the pending-change action it
// is queued as. passThrough means the request goes to the router un-queued; an
// empty action (and no passThrough) means 403. parts is the slash-split path
// starting at "workspaces".
func classify(method string, parts []string, entityType string) (action string, passThrough bool) {
	switch {
	case len(parts) >= 5 && passThroughSubResources[parts[4]]:
		return "", true
	case len(parts) == 4 && method == http.MethodDelete && undeletableEntities[entityType]:
		return "", true
	case len(parts) == 3 && method == http.MethodPost:
		return actionCreate, false
	case len(parts) == 4 && method == http.MethodDelete:
		return actionDelete, false
	case len(parts) == 4 && method != http.MethodPost, len(parts) == 5:
		// PATCH/PUT on the entity, or a lifecycle route (archive, restore, return,
		// extend, complete, status, quantity, mark-used).
		return actionUpdate, false
	default:
		return "", false
	}
}

// msgAdminRequired is the 403 body for member writes the approval pipeline cannot
// represent.
const msgAdminRequired = `{"error":"forbidden","message":"this action requires an admin or owner"}`

// passThroughSubResources are the parts[4] segments of member writes that proceed
// un-gated (see ApprovalMiddleware).
var passThroughSubResources = map[string]bool{
	"photos":      true,
	"attachments": true,
	"repairs":     true,
	"labels":      true,
	"move":        true,
}

// undeletableEntities have no DELETE route for anyone, so a member DELETE must not
// be queued (the router answers it).
var undeletableEntities = map[string]bool{
	entityInventory: true,
	entityLoan:      true,
}

const (
	actionCreate    = "create"
	actionUpdate    = "update"
	actionDelete    = "delete"
	entityInventory = "inventory"
	entityLoan      = "loan"
)

func isWrite(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

// extractEntityType extracts and normalizes the entity type from the URL path.
//
// Supported URL patterns:
//   - /workspaces/{workspace_id}/items[/{id}]
//   - /workspaces/{workspace_id}/categories[/{id}]
//   - /workspaces/{workspace_id}/locations[/{id}]
//   - /workspaces/{workspace_id}/containers[/{id}]
//   - /workspaces/{workspace_id}/inventory[/{id}]
//   - /workspaces/{workspace_id}/borrowers[/{id}]
//   - /workspaces/{workspace_id}/loans[/{id}]
//   - /workspaces/{workspace_id}/labels[/{id}]
//   - /workspaces/{workspace_id}/maintenance[/{id}]
//   - /workspaces/{workspace_id}/wishlist[/{id}]
//
// Returns the singular form (e.g., "item" for "/items") or empty string if the
// entity type is not gated. Returning "" for an un-gated type means the request
// proceeds without going through approval — this is the mechanism by which the
// deliberately-excluded sub-resources (photos, attachments, repairs, movements,
// favorites, activity) bypass the pipeline.
// parts is the slash-split, trimmed URL path.
func extractEntityType(parts []string) string {
	// Pattern: workspaces/{workspace_id}/{entity_type}[/{entity_id}][/sub-resource]
	// Need at least: ["workspaces", "{workspace_id}", "{entity_type}"]
	if len(parts) < 3 {
		return ""
	}

	// The entity type is the 3rd part (index 2)
	entityType := parts[2]

	// Normalize entity types
	switch entityType {
	case "items":
		return "item"
	case "categories":
		return "category"
	case "locations":
		return "location"
	case "containers":
		return "container"
	case "inventory":
		return "inventory"
	case "borrowers":
		return "borrower"
	case "loans":
		return "loan"
	case "labels":
		return "label"
	case "maintenance":
		return "maintenance"
	case "wishlist":
		return "wishlist"
	default:
		return "" // Unsupported entity type
	}
}

// extractPayload reads and buffers the request body, validating it as JSON.
// The body is restored after reading so downstream handlers can still access it if needed.
// Returns empty JSON object "{}" if the body is nil or empty.
// Returns an error if the body is not valid JSON.
func extractPayload(r *http.Request) (json.RawMessage, error) {
	if r.Body == nil {
		return json.RawMessage("{}"), nil
	}

	// Read the entire body
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()

	// Restore the body so downstream handlers can read it if needed
	r.Body = io.NopCloser(bytes.NewBuffer(body))

	// If body is empty, return empty JSON object
	if len(body) == 0 {
		return json.RawMessage("{}"), nil
	}

	// Validate that it's valid JSON
	if !json.Valid(body) {
		return nil, fmt.Errorf("invalid JSON payload")
	}

	return json.RawMessage(body), nil
}
