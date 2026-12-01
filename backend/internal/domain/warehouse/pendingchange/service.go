package pendingchange

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	appMiddleware "github.com/antti/home-warehouse/go-backend/internal/api/middleware"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/member"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/user"
	"github.com/antti/home-warehouse/go-backend/internal/infra/events"
	"github.com/antti/home-warehouse/go-backend/internal/infra/webpush"
)

// Transactor runs a function inside a single database transaction. It is a port
// implemented by infra/postgres.TxManager. Defining it here (rather than importing
// the infra package directly) keeps the domain free of infrastructure imports —
// the same convention used throughout this codebase. The function receives a
// context carrying the active transaction; repositories detect it via the
// infra layer and route their writes through the transaction automatically.
type Transactor interface {
	WithTx(ctx context.Context, fn func(context.Context) error) error
}

// noopTransactor executes the function without a surrounding transaction. It is
// used as a safe fallback when no Transactor is wired (e.g. in unit tests that
// mock repositories).
type noopTransactor struct{}

func (noopTransactor) WithTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

// Service handles business logic for pending changes in the approval pipeline.
//
// A pending change is the member's write as it reached the workspace router
// (method, path, body). Approving it replays that request through the same
// router, as the requester, so it is applied by exactly the handler an admin's
// direct write would hit — there is no second, per-entity apply path to keep in
// sync with the handlers.
type Service struct {
	repo        Repository
	memberRepo  member.Repository
	userRepo    user.Repository
	tx          Transactor
	broadcaster *events.Broadcaster
	pushSender  *webpush.Sender
	replay      http.Handler

	// approveMu serialises approvals. Each one holds a pool connection (the
	// locked pending row) while its replay needs more connections; unserialised,
	// a bulk approve of >= MaxConns changes would hold every connection and
	// wait forever for one to replay on.
	// ponytail: process-wide lock, so approvals run one at a time per server.
	// Approving is a rare admin action; move the replay out of the tx (claim the
	// row first) if that ever matters.
	approveMu sync.Mutex
}

// NewService creates a new pending change service.
//
// tx is the transaction port (see Transactor). If nil, approvals run without a
// transaction, so the row lock that makes approval idempotent is lost — the
// production wiring must supply a real Transactor.
//
// Approving needs the workspace router too; it is handed over after the router
// is built with SetReplayHandler.
func NewService(
	repo Repository,
	memberRepo member.Repository,
	userRepo user.Repository,
	tx Transactor,
	broadcaster *events.Broadcaster,
) *Service {
	if tx == nil {
		tx = noopTransactor{}
	}
	return &Service{
		repo:        repo,
		memberRepo:  memberRepo,
		userRepo:    userRepo,
		tx:          tx,
		broadcaster: broadcaster,
	}
}

// SetPushSender sets the push notification sender (optional).
func (s *Service) SetPushSender(sender *webpush.Sender) {
	s.pushSender = sender
}

// SetReplayHandler sets the handler approvals replay member requests through:
// the /workspaces/{workspace_id} sub-router (Workspace → ViewerReadOnly →
// ApprovalMiddleware → routes). It is set after construction because the
// router's ApprovalMiddleware needs this service first.
func (s *Service) SetReplayHandler(h http.Handler) {
	s.replay = h
}

// CreatePendingChange stores a member's queued write and publishes an SSE event
// to notify admins. Called by the approval middleware, which decides which
// requests are queued.
func (s *Service) CreatePendingChange(
	ctx context.Context,
	workspaceID uuid.UUID,
	requesterID uuid.UUID,
	entityType string,
	entityID *uuid.UUID,
	action Action,
	payload json.RawMessage,
	req Request,
) (*PendingChange, error) {
	change, err := NewPendingChange(workspaceID, requesterID, entityType, entityID, action, payload, req)
	if err != nil {
		return nil, fmt.Errorf("failed to create pending change: %w", err)
	}

	if err := s.repo.Save(ctx, change); err != nil {
		return nil, fmt.Errorf("failed to save pending change: %w", err)
	}

	if s.broadcaster != nil {
		var requesterName, requesterEmail string
		if requesterUser, err := s.userRepo.FindByID(ctx, requesterID); err == nil {
			requesterName = requesterUser.FullName()
			requesterEmail = requesterUser.Email()
		}

		s.broadcaster.Publish(workspaceID, events.Event{
			Type:       "pendingchange.created",
			EntityID:   change.ID().String(),
			EntityType: "pendingchange",
			UserID:     requesterID,
			Data: map[string]any{
				"id":              change.ID().String(),
				"entity_type":     change.EntityType(),
				"entity_id":       change.EntityID(),
				"action":          string(change.Action()),
				"requester_id":    requesterID.String(),
				"requester_name":  requesterName,
				"requester_email": requesterEmail,
				"status":          string(change.Status()),
			},
		})
	}

	return change, nil
}

// ReplayError is a replay the handler refused with a 4xx. The change stays
// pending; the admin sees the handler's message and can reject the change.
type ReplayError struct {
	Status int
	Body   []byte
}

func (e *ReplayError) Error() string {
	return fmt.Sprintf("the change can no longer be applied (%d): %s", e.Status, e.Detail())
}

// Detail is the handler's error message: huma's "detail" (plus per-field
// messages), the middleware's "message", or the raw body.
func (e *ReplayError) Detail() string {
	var body struct {
		Detail  string `json:"detail"`
		Message string `json:"message"`
		Errors  []struct {
			Message  string `json:"message"`
			Location string `json:"location"`
		} `json:"errors"`
	}
	if json.Unmarshal(e.Body, &body) != nil {
		return strings.TrimSpace(string(e.Body))
	}
	msg := body.Detail
	if msg == "" {
		msg = body.Message
	}
	for _, fe := range body.Errors {
		msg += "; " + strings.TrimSpace(fe.Location+" "+fe.Message)
	}
	return msg
}

// ApproveChange approves a pending change by replaying it:
//  1. Verifies the reviewer is an owner/admin.
//  2. In a transaction, locks the pending row (SELECT … FOR UPDATE); a change
//     that is no longer pending is a no-op, so a double/retried approval cannot
//     replay twice.
//  3. Replays the stored request through the workspace router as the requester
//     (see replayRequest). The router's Workspace middleware re-checks the
//     requester's CURRENT membership, and ViewerReadOnly their current role, so
//     a requester who left or became a viewer gets a 403 and the change stays
//     pending.
//  4. On success marks the change approved (recording the created entity's id
//     for creates) and commits; on a 4xx returns a *ReplayError and the change
//     stays pending.
//
// The replay runs on the caller's ctx, not the transaction's: handler writes
// commit on their own, so a crash between the replay and the commit leaves the
// entity written and the change pending. Re-approving it then replays with the
// same Idempotency-Key, which item/location/container/inventory creates dedupe
// on; other creates can duplicate (accepted, see .planning/APPROVAL-REPLAY-DESIGN.md Q13).
func (s *Service) ApproveChange(ctx context.Context, changeID, workspaceID uuid.UUID, reviewerID uuid.UUID) error {
	// Workspace-scoped lookup (audit A3): a change ID from another workspace
	// resolves to not-found instead of being reviewable cross-tenant.
	change, err := s.repo.FindByID(ctx, changeID, workspaceID)
	if err != nil {
		return fmt.Errorf("failed to fetch pending change: %w", err)
	}

	canReview, err := s.canReviewChanges(ctx, reviewerID, change.WorkspaceID())
	if err != nil {
		return fmt.Errorf("failed to check reviewer permissions: %w", err)
	}
	if !canReview {
		return ErrUnauthorized
	}

	alreadyReviewed := false
	s.approveMu.Lock()
	defer s.approveMu.Unlock()
	err = s.tx.WithTx(ctx, func(txCtx context.Context) error {
		current, err := s.repo.FindByIDForUpdate(txCtx, changeID, workspaceID)
		if err != nil {
			return fmt.Errorf("failed to lock pending change: %w", err)
		}
		if current.Status() != StatusPending {
			alreadyReviewed = true
			return nil
		}

		createdID, err := s.replayRequest(ctx, current)
		if err != nil {
			return err
		}

		if err := current.Approve(reviewerID); err != nil {
			return fmt.Errorf("failed to approve change: %w", err)
		}
		if current.Action() == ActionCreate && createdID != uuid.Nil {
			current.entityID = &createdID
		}
		if err := s.repo.Save(txCtx, current); err != nil {
			return fmt.Errorf("failed to save approved change: %w", err)
		}
		change = current
		return nil
	})
	if err != nil {
		return err
	}
	if alreadyReviewed {
		return nil
	}

	s.notifyApproval(ctx, change, reviewerID)
	return nil
}

// replayRequest re-sends the change's stored request through the workspace
// router as the requester and returns the created entity's id for a 2xx create
// (uuid.Nil otherwise).
//
// The request carries the requester as the authenticated user, the change's
// Idempotency-Key and the approved-replay flag (so ApprovalMiddleware lets it
// through instead of queueing it again); no cookies or auth headers — JWT and
// session checks sit outside the sub-router. Workspace middleware sets the
// workspace and the requester's current role from the database.
func (s *Service) replayRequest(ctx context.Context, change *PendingChange) (uuid.UUID, error) {
	if s.replay == nil {
		return uuid.Nil, errors.New("approval replay handler not configured")
	}
	requester, err := s.userRepo.FindByID(ctx, change.RequesterID())
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to load requester: %w", err)
	}

	stored := change.Request()
	wsID := change.WorkspaceID().String()
	req, err := http.NewRequestWithContext(ctx, stored.Method, "/workspaces/"+wsID+stored.Path, bytes.NewReader(change.Payload()))
	if err != nil {
		return uuid.Nil, fmt.Errorf("invalid stored request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", change.ReplayIdempotencyKey())

	// Enter the sub-router as chi's Mount would: workspace_id already resolved,
	// the rest of the path left to route. A fresh route context also drops the
	// approve request's own routing state, which ctx carries.
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("workspace_id", wsID)
	rctx.RoutePath = strings.TrimPrefix(req.URL.Path, "/workspaces/"+wsID)

	rc := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	rc = context.WithValue(rc, appMiddleware.UserContextKey, &appMiddleware.AuthUser{
		ID:          requester.ID(),
		Email:       requester.Email(),
		FullName:    requester.FullName(),
		IsSuperuser: requester.IsSuperuser(),
	})
	rc = appMiddleware.WithApprovedReplay(rc)

	rec := httptest.NewRecorder()
	s.replay.ServeHTTP(rec, req.WithContext(rc))

	switch code := rec.Code; {
	case code == http.StatusAccepted:
		// Only ApprovalMiddleware answers 202; reaching it means the replay flag
		// was lost and the request was queued again.
		return uuid.Nil, errors.New("replay was queued for approval again")
	case code >= 200 && code < 300:
		var created struct {
			ID uuid.UUID `json:"id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &created)
		return created.ID, nil
	case code == http.StatusNotFound && stored.Method == http.MethodDelete:
		// Already gone: the delete's goal holds.
		return uuid.Nil, nil
	case code >= 400 && code < 500:
		return uuid.Nil, &ReplayError{Status: code, Body: rec.Body.Bytes()}
	default:
		return uuid.Nil, fmt.Errorf("replay failed with status %d: %s", code, strings.TrimSpace(rec.Body.String()))
	}
}

// notifyApproval emits the SSE events and a best-effort push notification for an
// approved change: the pendingchange.approved event. The entity event itself
// (item.created …) comes from the replayed handler, as the requester. Requester/reviewer display fields are looked up
// best-effort and left blank on error.
func (s *Service) notifyApproval(ctx context.Context, change *PendingChange, reviewerID uuid.UUID) {
	var requesterName, requesterEmail, reviewerName, reviewerEmail string
	if requesterUser, err := s.userRepo.FindByID(ctx, change.RequesterID()); err == nil {
		requesterName = requesterUser.FullName()
		requesterEmail = requesterUser.Email()
	}
	if reviewerUser, err := s.userRepo.FindByID(ctx, reviewerID); err == nil {
		reviewerName = reviewerUser.FullName()
		reviewerEmail = reviewerUser.Email()
	}

	// Publish SSE event for approval
	if s.broadcaster != nil {
		s.broadcaster.Publish(change.WorkspaceID(), events.Event{
			Type:       "pendingchange.approved",
			EntityID:   change.ID().String(),
			EntityType: "pendingchange",
			UserID:     reviewerID,
			Data: map[string]any{
				"id":              change.ID().String(),
				"entity_type":     change.EntityType(),
				"entity_id":       change.EntityID(),
				"action":          string(change.Action()),
				"requester_id":    change.RequesterID().String(),
				"requester_name":  requesterName,
				"requester_email": requesterEmail,
				"reviewer_id":     reviewerID.String(),
				"reviewer_name":   reviewerName,
				"reviewer_email":  reviewerEmail,
				"status":          string(change.Status()),
			},
		})
	}

	// Send push notification to the requester
	if s.pushSender != nil && s.pushSender.IsEnabled() {
		message := webpush.PushMessage{
			Title: "Change Approved",
			Body:  fmt.Sprintf("Your %s %s has been approved by %s", change.EntityType(), change.Action(), reviewerName),
			Icon:  "/icon-192.png",
			Badge: "/favicon-32x32.png",
			Tag:   "change-approved",
			URL:   "/dashboard/my-changes",
			Data: map[string]interface{}{
				"type":        "pending_change_approved",
				"change_id":   change.ID().String(),
				"entity_type": change.EntityType(),
				"action":      string(change.Action()),
			},
		}
		if err := s.pushSender.SendToUser(ctx, change.RequesterID(), message); err != nil {
			log.Printf("Failed to send push notification for approved change %s: %v", change.ID(), err)
		}
	}
}

// RejectChange rejects a pending change with a descriptive reason.
// This operation:
//  1. Verifies the reviewer has admin/owner permissions
//  2. Marks the change as rejected with the provided reason
//  3. Publishes an SSE event to notify the requester
//
// The rejection reason should be clear and actionable so the member understands why their change was declined.
// Returns an error if the reviewer lacks permissions, the change doesn't exist, has already been reviewed,
// or the reason is empty.
func (s *Service) RejectChange(ctx context.Context, changeID, workspaceID uuid.UUID, reviewerID uuid.UUID, reason string) error {
	// Fetch the pending change (workspace-scoped, audit A3)
	change, err := s.repo.FindByID(ctx, changeID, workspaceID)
	if err != nil {
		return fmt.Errorf("failed to fetch pending change: %w", err)
	}

	// Verify reviewer has permission (owner or admin)
	canReview, err := s.canReviewChanges(ctx, reviewerID, change.WorkspaceID())
	if err != nil {
		return fmt.Errorf("failed to check reviewer permissions: %w", err)
	}
	if !canReview {
		return ErrUnauthorized
	}

	// Get requester and reviewer info for SSE event
	var requesterName, requesterEmail, reviewerName, reviewerEmail string
	if requesterUser, err := s.userRepo.FindByID(ctx, change.RequesterID()); err == nil {
		requesterName = requesterUser.FullName()
		requesterEmail = requesterUser.Email()
	}
	if reviewerUser, err := s.userRepo.FindByID(ctx, reviewerID); err == nil {
		reviewerName = reviewerUser.FullName()
		reviewerEmail = reviewerUser.Email()
	}

	// Reject under the same row lock approval takes, so a concurrent approval
	// that already replayed cannot be overwritten with "rejected".
	err = s.tx.WithTx(ctx, func(txCtx context.Context) error {
		current, err := s.repo.FindByIDForUpdate(txCtx, changeID, workspaceID)
		if err != nil {
			return fmt.Errorf("failed to lock pending change: %w", err)
		}
		if err := current.Reject(reviewerID, reason); err != nil {
			return fmt.Errorf("failed to reject change: %w", err)
		}
		if err := s.repo.Save(txCtx, current); err != nil {
			return fmt.Errorf("failed to save rejected change: %w", err)
		}
		change = current
		return nil
	})
	if err != nil {
		return err
	}

	// Publish SSE event for rejection
	if s.broadcaster != nil {
		s.broadcaster.Publish(change.WorkspaceID(), events.Event{
			Type:       "pendingchange.rejected",
			EntityID:   change.ID().String(),
			EntityType: "pendingchange",
			UserID:     reviewerID,
			Data: map[string]any{
				"id":               change.ID().String(),
				"entity_type":      change.EntityType(),
				"entity_id":        change.EntityID(),
				"action":           string(change.Action()),
				"requester_id":     change.RequesterID().String(),
				"requester_name":   requesterName,
				"requester_email":  requesterEmail,
				"reviewer_id":      reviewerID.String(),
				"reviewer_name":    reviewerName,
				"reviewer_email":   reviewerEmail,
				"rejection_reason": reason,
				"status":           string(change.Status()),
			},
		})
	}

	// Send push notification to the requester
	if s.pushSender != nil && s.pushSender.IsEnabled() {
		message := webpush.PushMessage{
			Title: "Change Rejected",
			Body:  fmt.Sprintf("Your %s %s has been rejected by %s: %s", change.EntityType(), change.Action(), reviewerName, reason),
			Icon:  "/icon-192.png",
			Badge: "/favicon-32x32.png",
			Tag:   "change-rejected",
			URL:   "/dashboard/my-changes",
			Data: map[string]interface{}{
				"type":        "pending_change_rejected",
				"change_id":   change.ID().String(),
				"entity_type": change.EntityType(),
				"action":      string(change.Action()),
				"reason":      reason,
			},
		}
		if err := s.pushSender.SendToUser(ctx, change.RequesterID(), message); err != nil {
			log.Printf("Failed to send push notification for rejected change %s: %v", change.ID(), err)
		}
	}

	return nil
}

// ListPendingForWorkspace retrieves all pending (not yet reviewed) changes for a workspace.
// This is used to populate the approval queue for admins/owners.
// Returns a list of changes awaiting review or an error if the query fails.
func (s *Service) ListPendingForWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*PendingChange, error) {
	status := StatusPending
	changes, err := s.repo.FindByWorkspace(ctx, workspaceID, &status)
	if err != nil {
		return nil, fmt.Errorf("failed to list pending changes: %w", err)
	}
	return changes, nil
}

// canReviewChanges checks if a user has permission to review changes (owner or admin role)
func (s *Service) canReviewChanges(ctx context.Context, userID uuid.UUID, workspaceID uuid.UUID) (bool, error) {
	m, err := s.memberRepo.FindByWorkspaceAndUser(ctx, workspaceID, userID)
	if err != nil {
		return false, err
	}

	// Only owners and admins can review changes
	return m.CanManageMembers(), nil
}
