package pendingchange

import (
	"context"

	"github.com/google/uuid"

	appMiddleware "github.com/antti/home-warehouse/go-backend/internal/api/middleware"
)

// MiddlewareAdapter adapts the Service to the middleware's PendingChangeCreator.
type MiddlewareAdapter struct {
	service *Service
}

// NewMiddlewareAdapter creates a new adapter for the middleware
func NewMiddlewareAdapter(service *Service) *MiddlewareAdapter {
	return &MiddlewareAdapter{service: service}
}

// CreatePendingChange implements appMiddleware.PendingChangeCreator.
func (a *MiddlewareAdapter) CreatePendingChange(ctx context.Context, q appMiddleware.QueuedRequest) (uuid.UUID, error) {
	action, err := ParseAction(q.Action)
	if err != nil {
		return uuid.Nil, err
	}

	change, err := a.service.CreatePendingChange(
		ctx, q.WorkspaceID, q.RequesterID, q.EntityType, q.EntityID, action, q.Payload,
		Request{Method: q.Method, Path: q.Path, IdempotencyKey: q.IdempotencyKey},
	)
	if err != nil {
		return uuid.Nil, err
	}
	return change.ID(), nil
}
