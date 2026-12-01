package wishlist

import (
	"context"

	"github.com/google/uuid"

	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/idempotency"

	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/category"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/item"
	"github.com/antti/home-warehouse/go-backend/internal/shared"
)

// ServiceInterface defines the wishlist service operations.
type ServiceInterface interface {
	Create(ctx context.Context, input CreateInput) (*Item, error)
	GetByID(ctx context.Context, id, workspaceID uuid.UUID) (*Item, error)
	// Update applies a partial update. A status change in the input is
	// validated as a lifecycle transition (wanted ⇄ ordered, * → acquired);
	// setting status to acquired together with AcquiredItemID is the
	// "mark acquired / close the row" path used by the acquire flow.
	Update(ctx context.Context, id, workspaceID uuid.UUID, input UpdateInput) (*Item, error)
	Delete(ctx context.Context, id, workspaceID uuid.UUID) error
	List(ctx context.Context, workspaceID uuid.UUID, status *Status, pagination shared.Pagination) ([]*Item, int, error)
}

// Service implements wishlist business logic.
type Service struct {
	idemStore    idempotency.Store
	repo         Repository
	categoryRepo category.Repository
	itemRepo     item.Repository
}

// NewService creates a wishlist service. categoryRepo validates
// desired_category_id references; itemRepo validates acquired_item_id links.
func NewService(repo Repository, categoryRepo category.Repository, itemRepo item.Repository) *Service {
	return &Service{
		repo:         repo,
		categoryRepo: categoryRepo,
		itemRepo:     itemRepo,
	}
}

// CreateInput contains the data needed to create a wishlist item.
type CreateInput struct {
	WorkspaceID       uuid.UUID
	IdempotencyKey    string // Optional - a repeated create with the same key returns the first entity
	Name              string
	Notes             *string
	URL               *string
	PriceEstimate     *int // cents
	CurrencyCode      *string
	Priority          int
	DesiredCategoryID *uuid.UUID
	CreatedBy         *uuid.UUID
}

// UpdateInput contains the data for a partial wishlist update. Nil pointers
// mean "unchanged".
type UpdateInput struct {
	Name              *string
	Notes             *string
	URL               *string
	PriceEstimate     *int
	CurrencyCode      *string
	Priority          *int
	DesiredCategoryID *uuid.UUID
	Status            *Status
	AcquiredItemID    *uuid.UUID
}

// Create creates a new wishlist item after validating the desired category
// (if any) exists in the workspace.
// SetIdempotencyStore wires the shared Idempotency-Key dedup store. Optional:
// without it Create skips the check.
func (s *Service) SetIdempotencyStore(store idempotency.Store) {
	s.idemStore = store
}

// Create dedupes on input.IdempotencyKey (see idempotency.Create).
func (s *Service) Create(ctx context.Context, input CreateInput) (*Item, error) {
	return idempotency.Create(ctx, s.idemStore, input.WorkspaceID, input.IdempotencyKey, idempotency.TypeWishlist,
		func(id uuid.UUID) (*Item, error) { return s.repo.FindByID(ctx, id, input.WorkspaceID) },
		func() (*Item, error) { return s.create(ctx, input) },
	)
}

func (s *Service) create(ctx context.Context, input CreateInput) (*Item, error) {
	if input.DesiredCategoryID != nil {
		if _, err := s.categoryRepo.FindByID(ctx, *input.DesiredCategoryID, input.WorkspaceID); err != nil {
			return nil, err
		}
	}

	if input.Priority == 0 {
		input.Priority = PriorityDefault
	}

	wish, err := NewItem(
		input.WorkspaceID,
		input.Name,
		input.Notes,
		input.URL,
		input.PriceEstimate,
		input.CurrencyCode,
		input.Priority,
		input.DesiredCategoryID,
		input.CreatedBy,
	)
	if err != nil {
		return nil, err
	}

	if err := s.repo.Save(ctx, wish); err != nil {
		return nil, err
	}
	return wish, nil
}

// GetByID retrieves a wishlist item by ID.
func (s *Service) GetByID(ctx context.Context, id, workspaceID uuid.UUID) (*Item, error) {
	return s.repo.FindByID(ctx, id, workspaceID)
}

// Update applies a partial update to a wishlist item. Detail fields are
// applied first, then the status transition (so an invalid transition rejects
// the whole update before anything is persisted).
func (s *Service) Update(ctx context.Context, id, workspaceID uuid.UUID, input UpdateInput) (*Item, error) {
	wish, err := s.repo.FindByID(ctx, id, workspaceID)
	if err != nil {
		return nil, err
	}

	name := wish.Name()
	if input.Name != nil {
		name = *input.Name
	}
	notes := wish.Notes()
	if input.Notes != nil {
		notes = input.Notes
	}
	url := wish.URL()
	if input.URL != nil {
		url = input.URL
	}
	priceEstimate := wish.PriceEstimate()
	if input.PriceEstimate != nil {
		priceEstimate = input.PriceEstimate
	}
	currencyCode := wish.CurrencyCode()
	if input.CurrencyCode != nil {
		currencyCode = input.CurrencyCode
	}
	priority := wish.Priority()
	if input.Priority != nil {
		priority = *input.Priority
	}
	desiredCategoryID := wish.DesiredCategoryID()
	if input.DesiredCategoryID != nil {
		if _, err := s.categoryRepo.FindByID(ctx, *input.DesiredCategoryID, workspaceID); err != nil {
			return nil, err
		}
		desiredCategoryID = input.DesiredCategoryID
	}

	if err := wish.UpdateDetails(name, notes, url, priceEstimate, currencyCode, priority, desiredCategoryID); err != nil {
		return nil, err
	}

	if err := s.applyStatusTransition(ctx, wish, workspaceID, input); err != nil {
		return nil, err
	}

	if err := s.repo.Save(ctx, wish); err != nil {
		return nil, err
	}
	return wish, nil
}

// applyStatusTransition applies the optional status/acquired-item part of an
// update: an explicit acquired status (optionally linking the created item), any
// other explicit status transition, or — when no status is given — a late link
// of the acquired item (item created first, then PATCHed back).
func (s *Service) applyStatusTransition(ctx context.Context, wish *Item, workspaceID uuid.UUID, input UpdateInput) error {
	switch {
	case input.Status != nil && *input.Status == StatusAcquired:
		return s.linkAcquiredItem(ctx, wish, workspaceID, input.AcquiredItemID)
	case input.Status != nil:
		return wish.TransitionStatus(*input.Status)
	case input.AcquiredItemID != nil:
		return s.linkAcquiredItem(ctx, wish, workspaceID, input.AcquiredItemID)
	}
	return nil
}

// linkAcquiredItem validates the acquired item belongs to the workspace (when
// one is given) and marks the wishlist row acquired.
func (s *Service) linkAcquiredItem(ctx context.Context, wish *Item, workspaceID uuid.UUID, acquiredItemID *uuid.UUID) error {
	if acquiredItemID != nil {
		if _, err := s.itemRepo.FindByID(ctx, *acquiredItemID, workspaceID); err != nil {
			return err
		}
	}
	return wish.MarkAcquired(acquiredItemID)
}

// Delete removes a wishlist item.
func (s *Service) Delete(ctx context.Context, id, workspaceID uuid.UUID) error {
	if _, err := s.repo.FindByID(ctx, id, workspaceID); err != nil {
		return err
	}
	return s.repo.Delete(ctx, id, workspaceID)
}

// List returns wishlist items for a workspace with pagination, optionally
// filtered by status. Sorted by priority (1 = highest first).
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID, status *Status, pagination shared.Pagination) ([]*Item, int, error) {
	return s.repo.FindByWorkspace(ctx, workspaceID, status, pagination)
}
