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

// PendingChangeCreator defines the interface for creating pending changes in the approval pipeline.
// This interface avoids import cycles by not directly importing the pendingchange package.
// Implementations are responsible for storing the change request and publishing appropriate events.
type PendingChangeCreator interface {
	CreatePendingChange(
		ctx context.Context,
		workspaceID uuid.UUID,
		requesterID uuid.UUID,
		entityType string,
		entityID *uuid.UUID,
		action string,
		payload json.RawMessage,
	) (changeID uuid.UUID, err error)
}

// ApprovalMiddleware intercepts CRUD operations from workspace members and routes them through the approval pipeline.
//
// This middleware enforces role-based change control:
//   - Owner/Admin: Changes are applied immediately (bypass approval)
//   - Member: Create/update/delete operations return 202 Accepted and create a pending change
//   - Viewer: Read-only; writes are rejected upstream by ViewerReadOnly (this
//     middleware never sees them), so a viewer falling through here can only be a GET
//
// The middleware:
//  1. Checks the user's role from the request context (set by Workspace middleware)
//  2. Identifies the operation type (create, update, delete) from HTTP method
//  3. Extracts entity type and ID from the URL path
//  4. Captures the request payload (JSON body)
//  5. Creates a pending change instead of executing the operation
//  6. Returns 202 Accepted with pending change details
//
// Gated entity types: item, category, location, container, inventory, borrower,
// loan, label, maintenance, wishlist. These are the first-class, member-mutable
// resources routed through approval.
//
// r.URL.Path is the full path (routes are mounted at the root, no /api prefix —
// the Vite proxy strips it), so a member write on a gated entity is handled by
// its shape, because pendingchange.applyChange only understands plain CRUD:
//
//   - POST   /workspaces/{ws}/{entity}         → queued as create
//   - PATCH|PUT|DELETE /workspaces/{ws}/{entity}/{uuid} → queued as update/delete
//     (DELETE on inventory/loans is passed through un-queued: no DELETE route
//     exists for anyone, so the router answers it — approving it would hard-delete)
//   - /workspaces/{ws}/{entity}/{id}/{sub}/…  where {sub} is one of photos,
//     attachments, repairs, labels, move → passed through UN-GATED
//   - any other shape (archive, restore, return, extend, complete, status,
//     quantity, mark-used, unknown) → 403: it would otherwise be queued as a
//     bogus create/update/delete of the parent entity
//
// The pass-through sub-resources are DELIBERATELY EXCLUDED from approval (photos,
// attachments, repair logs, movements, item label links; favorites and activity
// are not gated entity paths at all). They are sub-resources or audit/view-state
// records applied atomically with — or derived from — their parent entity, which
// is itself gated. See docs/APPROVAL_PIPELINE.md ("Entity coverage and deliberate
// exclusions") for the full rationale. The entity set MUST stay in sync with
// pendingchange.Service.isValidEntityType.
//
// See docs/APPROVAL_PIPELINE.md for complete documentation.
func ApprovalMiddleware(pendingChangeCreator PendingChangeCreator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Get the user's role from context (set by Workspace middleware)
			role, ok := GetRole(r.Context())
			if !ok {
				// No role in context, let the request proceed (will be caught by other middleware)
				next.ServeHTTP(w, r)
				return
			}

			// Only intercept operations from members
			// Owners, admins, and viewers bypass approval pipeline
			if role != "member" {
				next.ServeHTTP(w, r)
				return
			}

			// Extract operation details
			action := extractAction(r.Method)
			if action == "" {
				// Non-CRUD operation (GET requests), let it proceed
				next.ServeHTTP(w, r)
				return
			}

			// Extract entity type from URL path
			parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
			entityType := extractEntityType(parts)
			if entityType == "" {
				// Not a supported entity endpoint, let it proceed
				next.ServeHTTP(w, r)
				return
			}

			var entityID *uuid.UUID
			switch {
			case len(parts) >= 5 && passThroughSubResources[parts[4]]:
				next.ServeHTTP(w, r)
				return
			case len(parts) == 4 && action == actionDelete && undeletableEntities[entityType]:
				next.ServeHTTP(w, r)
				return
			case len(parts) == 3 && action == actionCreate:
				// plain create, no entity id
			case len(parts) == 4 && action != actionCreate:
				id, err := uuid.Parse(parts[3])
				if err != nil {
					http.Error(w, msgAdminRequired, http.StatusForbidden)
					return
				}
				entityID = &id
			default:
				http.Error(w, msgAdminRequired, http.StatusForbidden)
				return
			}

			// Extract and buffer the request payload
			payload, err := extractPayload(r)
			if err != nil {
				slog.Warn("approval middleware: failed to read request body", "error", err, "path", r.URL.Path)
				http.Error(w, `{"error":"bad_request","message":"invalid request body"}`, http.StatusBadRequest)
				return
			}

			// Get workspace ID and user ID from context
			workspaceID, _ := GetWorkspaceID(r.Context())
			authUser, _ := GetAuthUser(r.Context())

			// Create pending change instead of executing operation
			changeID, err := pendingChangeCreator.CreatePendingChange(
				r.Context(),
				workspaceID,
				authUser.ID,
				entityType,
				entityID,
				action,
				payload,
			)
			if err != nil {
				slog.Error("approval middleware: failed to create pending change",
					"error", err, "entity_type", entityType, "action", action, "workspace_id", workspaceID)
				http.Error(w, `{"error":"internal_error","message":"failed to create pending change"}`, http.StatusInternalServerError)
				return
			}

			// Return 202 Accepted with pending change details
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			response := map[string]interface{}{
				"pending_change_id": changeID,
				"status":            "pending_approval",
				"message":           "Your change is pending approval from workspace admin",
				"entity_type":       entityType,
				"action":            action,
			}
			json.NewEncoder(w).Encode(response)
		})
	}
}

// msgAdminRequired is the 403 body for member writes the approval pipeline cannot
// represent (archive, restore, return, …).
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
// be queued (approving it would hard-delete through no reviewed path).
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

// extractAction determines the action type (create, update, delete) from the HTTP method.
// Returns an empty string for GET requests and other non-CRUD methods.
func extractAction(method string) string {
	switch method {
	case http.MethodPost:
		return actionCreate
	case http.MethodPut, http.MethodPatch:
		return actionUpdate
	case http.MethodDelete:
		return actionDelete
	default:
		return "" // GET, OPTIONS, etc. are not CRUD operations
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
// favorites, activity) bypass the pipeline. See docs/APPROVAL_PIPELINE.md.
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
