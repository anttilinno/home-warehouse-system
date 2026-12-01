package borrower

import (
	"context"

	"github.com/google/uuid"

	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/idempotency"

	"github.com/antti/home-warehouse/go-backend/internal/shared"
)

// ServiceInterface defines the borrower service operations.
type ServiceInterface interface {
	Create(ctx context.Context, input CreateInput) (*Borrower, error)
	GetByID(ctx context.Context, id, workspaceID uuid.UUID) (*Borrower, error)
	Update(ctx context.Context, id, workspaceID uuid.UUID, input UpdateInput) (*Borrower, error)
	Archive(ctx context.Context, id, workspaceID uuid.UUID) error
	Restore(ctx context.Context, id, workspaceID uuid.UUID) error
	Delete(ctx context.Context, id, workspaceID uuid.UUID) error
	List(ctx context.Context, workspaceID uuid.UUID, pagination shared.Pagination, includeArchived bool) ([]*Borrower, int, error)
	Search(ctx context.Context, workspaceID uuid.UUID, query string, limit int) ([]*Borrower, error)
}

type Service struct {
	idemStore idempotency.Store
	repo      Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

type CreateInput struct {
	WorkspaceID    uuid.UUID
	IdempotencyKey string // Optional - a repeated create with the same key returns the first entity
	Name           string
	Email          *string
	Phone          *string
	Notes          *string
}

// SetIdempotencyStore wires the shared Idempotency-Key dedup store. Optional:
// without it Create skips the check.
func (s *Service) SetIdempotencyStore(store idempotency.Store) {
	s.idemStore = store
}

// Create dedupes on input.IdempotencyKey (see idempotency.Create).
func (s *Service) Create(ctx context.Context, input CreateInput) (*Borrower, error) {
	return idempotency.Create(ctx, s.idemStore, input.WorkspaceID, input.IdempotencyKey, idempotency.TypeBorrower,
		func(id uuid.UUID) (*Borrower, error) { return s.repo.FindByID(ctx, id, input.WorkspaceID) },
		func() (*Borrower, error) { return s.create(ctx, input) },
	)
}

func (s *Service) create(ctx context.Context, input CreateInput) (*Borrower, error) {
	borrower, err := NewBorrower(input.WorkspaceID, input.Name, input.Email, input.Phone, input.Notes)
	if err != nil {
		return nil, err
	}

	if err := s.repo.Create(ctx, borrower); err != nil {
		return nil, err
	}

	return borrower, nil
}

func (s *Service) GetByID(ctx context.Context, id, workspaceID uuid.UUID) (*Borrower, error) {
	borrower, err := s.repo.FindByID(ctx, id, workspaceID)
	if err != nil {
		return nil, err
	}
	if borrower == nil {
		return nil, ErrBorrowerNotFound
	}
	return borrower, nil
}

func (s *Service) Update(ctx context.Context, id, workspaceID uuid.UUID, input UpdateInput) (*Borrower, error) {
	borrower, err := s.GetByID(ctx, id, workspaceID)
	if err != nil {
		return nil, err
	}

	if err := borrower.Update(input); err != nil {
		return nil, err
	}

	if err := s.repo.Save(ctx, borrower); err != nil {
		return nil, err
	}

	return borrower, nil
}

func (s *Service) Archive(ctx context.Context, id, workspaceID uuid.UUID) error {
	if _, err := s.GetByID(ctx, id, workspaceID); err != nil {
		return err
	}

	return s.repo.Archive(ctx, id, workspaceID)
}

func (s *Service) Restore(ctx context.Context, id, workspaceID uuid.UUID) error {
	if _, err := s.GetByID(ctx, id, workspaceID); err != nil {
		return err
	}

	return s.repo.Restore(ctx, id, workspaceID)
}

func (s *Service) Delete(ctx context.Context, id, workspaceID uuid.UUID) error {
	// Check if borrower exists
	_, err := s.GetByID(ctx, id, workspaceID)
	if err != nil {
		return err
	}

	// Check for active loans
	hasLoans, err := s.repo.HasActiveLoans(ctx, id)
	if err != nil {
		return err
	}
	if hasLoans {
		return ErrHasActiveLoans
	}

	return s.repo.Delete(ctx, id, workspaceID)
}

func (s *Service) List(ctx context.Context, workspaceID uuid.UUID, pagination shared.Pagination, includeArchived bool) ([]*Borrower, int, error) {
	return s.repo.FindByWorkspace(ctx, workspaceID, pagination, includeArchived)
}

// Search searches for borrowers by query string.
func (s *Service) Search(ctx context.Context, workspaceID uuid.UUID, query string, limit int) ([]*Borrower, error) {
	if limit <= 0 {
		limit = 50 // Default limit
	}
	return s.repo.Search(ctx, workspaceID, query, limit)
}
