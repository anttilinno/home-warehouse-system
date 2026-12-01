package loan

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/idempotency"

	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/inventory"
	"github.com/antti/home-warehouse/go-backend/internal/shared"
)

// ServiceInterface defines the loan service operations.
type ServiceInterface interface {
	Create(ctx context.Context, input CreateInput) (*Loan, error)
	GetByID(ctx context.Context, id, workspaceID uuid.UUID) (*Loan, error)
	Return(ctx context.Context, id, workspaceID uuid.UUID) (*Loan, error)
	ExtendDueDate(ctx context.Context, id, workspaceID uuid.UUID, newDueDate time.Time) (*Loan, error)
	// Update applies a partial update (due_date and/or notes) to a non-returned
	// loan. Nil pointers mean "unchanged"; non-nil pointers overwrite. Returns
	// ErrLoanNotFound / ErrAlreadyReturned / ErrInvalidDueDate as appropriate.
	Update(ctx context.Context, id, workspaceID uuid.UUID, dueDate *time.Time, notes *string) (*Loan, error)
	List(ctx context.Context, workspaceID uuid.UUID, pagination shared.Pagination) ([]*Loan, int, error)
	ListByBorrower(ctx context.Context, workspaceID, borrowerID uuid.UUID, pagination shared.Pagination) ([]*Loan, error)
	ListByInventory(ctx context.Context, workspaceID, inventoryID uuid.UUID) ([]*Loan, error)
	ListByItem(ctx context.Context, workspaceID, itemID uuid.UUID) ([]*Loan, error)
	GetActiveLoans(ctx context.Context, workspaceID uuid.UUID) ([]*Loan, error)
	GetOverdueLoans(ctx context.Context, workspaceID uuid.UUID) ([]*Loan, error)
}

// Transactor runs a function inside a single database transaction. It is a
// port implemented by infra/postgres.TxManager. Defining it here (rather than
// importing the infra package directly) keeps the domain free of
// infrastructure imports — the same convention used by pendingchange. The
// function receives a context carrying the active transaction; repositories
// detect it via the infra layer and route their writes through it.
type Transactor interface {
	WithTx(ctx context.Context, fn func(context.Context) error) error
}

// noopTransactor executes the function without a surrounding transaction. It
// is the fallback when no Transactor is wired (e.g. unit tests with mocked
// repositories), preserving non-transactional behaviour there.
type noopTransactor struct{}

func (noopTransactor) WithTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type Service struct {
	idemStore     idempotency.Store
	repo          Repository
	inventoryRepo inventory.Repository
	tx            Transactor
}

// NewService creates a loan service. tx may be nil (falls back to a
// non-transactional no-op — acceptable only for unit tests with mocks).
func NewService(repo Repository, inventoryRepo inventory.Repository, tx Transactor) *Service {
	if tx == nil {
		tx = noopTransactor{}
	}
	return &Service{
		repo:          repo,
		inventoryRepo: inventoryRepo,
		tx:            tx,
	}
}

type CreateInput struct {
	WorkspaceID    uuid.UUID
	IdempotencyKey string // Optional - a repeated create with the same key returns the first entity
	InventoryID    uuid.UUID
	BorrowerID     uuid.UUID
	Quantity       int
	LoanedAt       time.Time
	DueDate        *time.Time
	Notes          *string
}

// SetIdempotencyStore wires the shared Idempotency-Key dedup store. Optional:
// without it Create skips the check.
func (s *Service) SetIdempotencyStore(store idempotency.Store) {
	s.idemStore = store
}

// Create dedupes on input.IdempotencyKey (see idempotency.Create).
func (s *Service) Create(ctx context.Context, input CreateInput) (*Loan, error) {
	return idempotency.Create(ctx, s.idemStore, input.WorkspaceID, input.IdempotencyKey, idempotency.TypeLoan,
		func(id uuid.UUID) (*Loan, error) { return s.repo.FindByID(ctx, id, input.WorkspaceID) },
		func() (*Loan, error) { return s.create(ctx, input) },
	)
}

func (s *Service) create(ctx context.Context, input CreateInput) (*Loan, error) {
	// Validate inventory exists and is available
	inv, err := s.inventoryRepo.FindByID(ctx, input.InventoryID, input.WorkspaceID)
	if err != nil {
		// Repository now returns shared.ErrNotFound instead of nil, nil
		return nil, err
	}

	// Check if inventory is available
	if inv.Status() != inventory.StatusAvailable {
		return nil, ErrInventoryNotAvailable
	}

	// Check if requested quantity is available
	if input.Quantity > inv.Quantity() {
		return nil, ErrQuantityExceedsAvailable
	}

	// Check if there's already an active loan for this inventory
	activeLoan, err := s.repo.FindActiveLoanForInventory(ctx, input.InventoryID)
	if err != nil {
		return nil, err
	}
	if activeLoan != nil {
		return nil, ErrInventoryOnLoan
	}

	// Create the loan
	loan, err := NewLoan(
		input.WorkspaceID,
		input.InventoryID,
		input.BorrowerID,
		input.Quantity,
		input.LoanedAt,
		input.DueDate,
		input.Notes,
	)
	if err != nil {
		return nil, err
	}

	// Update inventory status to ON_LOAN
	if err := inv.UpdateStatus(inventory.StatusOnLoan); err != nil {
		return nil, err
	}

	// WR-01: inventory status flip and loan insert are atomic — a failed loan
	// save rolls back the ON_LOAN status instead of stranding the inventory.
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.inventoryRepo.Save(ctx, inv); err != nil {
			return err
		}
		return s.repo.Save(ctx, loan)
	})
	if err != nil {
		return nil, err
	}

	return loan, nil
}

func (s *Service) GetByID(ctx context.Context, id, workspaceID uuid.UUID) (*Loan, error) {
	loan, err := s.repo.FindByID(ctx, id, workspaceID)
	if err != nil {
		// Repository now returns shared.ErrNotFound instead of nil, nil
		return nil, err
	}
	return loan, nil
}

func (s *Service) Return(ctx context.Context, id, workspaceID uuid.UUID) (*Loan, error) {
	loan, err := s.GetByID(ctx, id, workspaceID)
	if err != nil {
		return nil, err
	}

	if err := loan.Return(); err != nil {
		return nil, err
	}

	// Update inventory status back to AVAILABLE.
	inv, err := s.inventoryRepo.FindByID(ctx, loan.InventoryID(), workspaceID)
	if err != nil {
		if !errors.Is(err, shared.ErrNotFound) {
			return nil, err
		}
		// Inventory was deleted; still persist the return — the loan record
		// is authoritative. Skip the inventory status update.
		inv = nil
	} else {
		if err := inv.UpdateStatus(inventory.StatusAvailable); err != nil {
			return nil, err
		}
	}

	// WR-01: the AVAILABLE flip and the returned-loan save are atomic — a
	// failed loan save rolls back the inventory status instead of leaving the
	// loan ON_LOAN with inventory already AVAILABLE (or vice versa).
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if inv != nil {
			if err := s.inventoryRepo.Save(ctx, inv); err != nil {
				return err
			}
		}
		return s.repo.Save(ctx, loan)
	})
	if err != nil {
		return nil, err
	}

	return loan, nil
}

func (s *Service) ExtendDueDate(ctx context.Context, id, workspaceID uuid.UUID, newDueDate time.Time) (*Loan, error) {
	loan, err := s.GetByID(ctx, id, workspaceID)
	if err != nil {
		return nil, err
	}

	if err := loan.ExtendDueDate(newDueDate); err != nil {
		return nil, err
	}

	if err := s.repo.Save(ctx, loan); err != nil {
		return nil, err
	}

	return loan, nil
}

// Update applies an optional new due date and/or new notes to a non-returned
// loan, workspace-scoped. Nil pointers mean "unchanged"; non-nil pointers
// overwrite (pass pointer-to-empty-string to clear notes).
func (s *Service) Update(ctx context.Context, id, workspaceID uuid.UUID, dueDate *time.Time, notes *string) (*Loan, error) {
	// Defence in depth: GetByID enforces workspace scoping and translates
	// shared.ErrNotFound → not-found semantics for the handler.
	loan, err := s.GetByID(ctx, id, workspaceID)
	if err != nil {
		if errors.Is(err, shared.ErrNotFound) {
			return nil, ErrLoanNotFound
		}
		return nil, err
	}

	// Domain invariants (returned, due-date-vs-loaned-at) enforced by entity.
	if err := loan.Update(dueDate, notes); err != nil {
		return nil, err
	}

	// Persist via workspace-scoped SQL (belt + suspenders).
	setDueDate := dueDate != nil
	setNotes := notes != nil
	updated, err := s.repo.Update(ctx, id, workspaceID, setDueDate, dueDate, setNotes, notes)
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *Service) List(ctx context.Context, workspaceID uuid.UUID, pagination shared.Pagination) ([]*Loan, int, error) {
	return s.repo.FindByWorkspace(ctx, workspaceID, pagination)
}

func (s *Service) ListByBorrower(ctx context.Context, workspaceID, borrowerID uuid.UUID, pagination shared.Pagination) ([]*Loan, error) {
	return s.repo.FindByBorrower(ctx, workspaceID, borrowerID, pagination)
}

func (s *Service) ListByInventory(ctx context.Context, workspaceID, inventoryID uuid.UUID) ([]*Loan, error) {
	return s.repo.FindByInventory(ctx, workspaceID, inventoryID)
}

func (s *Service) ListByItem(ctx context.Context, workspaceID, itemID uuid.UUID) ([]*Loan, error) {
	return s.repo.FindByItem(ctx, workspaceID, itemID)
}

func (s *Service) GetActiveLoans(ctx context.Context, workspaceID uuid.UUID) ([]*Loan, error) {
	return s.repo.FindActiveLoans(ctx, workspaceID)
}

func (s *Service) GetOverdueLoans(ctx context.Context, workspaceID uuid.UUID) ([]*Loan, error) {
	return s.repo.FindOverdueLoans(ctx, workspaceID)
}
