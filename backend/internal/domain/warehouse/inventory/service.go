package inventory

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/container"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/idempotency"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/item"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/location"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/movement"
	"github.com/antti/home-warehouse/go-backend/internal/shared"
)

// ServiceInterface defines the inventory service operations.
type ServiceInterface interface {
	Create(ctx context.Context, input CreateInput) (*Inventory, error)
	GetByID(ctx context.Context, id, workspaceID uuid.UUID) (*Inventory, error)
	Update(ctx context.Context, id, workspaceID uuid.UUID, input UpdateInput) (*Inventory, error)
	UpdateStatus(ctx context.Context, id, workspaceID uuid.UUID, status Status) (*Inventory, error)
	UpdateQuantity(ctx context.Context, id, workspaceID uuid.UUID, quantity int) (*Inventory, error)
	Move(ctx context.Context, id, workspaceID, locationID uuid.UUID, containerID *uuid.UUID) (*Inventory, error)
	Archive(ctx context.Context, id, workspaceID uuid.UUID) error
	Restore(ctx context.Context, id, workspaceID uuid.UUID) error
	List(ctx context.Context, workspaceID uuid.UUID, pagination shared.Pagination, includeArchived bool, search string) ([]ListedInventory, int, error)
	ListByItem(ctx context.Context, workspaceID, itemID uuid.UUID) ([]*Inventory, error)
	ListByLocation(ctx context.Context, workspaceID, locationID uuid.UUID) ([]ListedInventory, error)
	ListByContainer(ctx context.Context, workspaceID, containerID uuid.UUID) ([]*Inventory, error)
	GetAvailable(ctx context.Context, workspaceID, itemID uuid.UUID) ([]*Inventory, error)
	GetTotalQuantity(ctx context.Context, workspaceID, itemID uuid.UUID) (int, error)
	ListExpiring(ctx context.Context, workspaceID uuid.UUID, withinDays int) ([]ExpiringInventory, error)
}

type Service struct {
	repo          Repository
	movementSvc   movement.ServiceInterface
	itemRepo      item.Repository
	locationRepo  location.Repository
	containerRepo container.Repository
	idemStore     idempotency.Store
}

func NewService(repo Repository, movementSvc movement.ServiceInterface, itemRepo item.Repository, locationRepo location.Repository, containerRepo container.Repository) *Service {
	return &Service{
		repo:          repo,
		movementSvc:   movementSvc,
		itemRepo:      itemRepo,
		locationRepo:  locationRepo,
		containerRepo: containerRepo,
	}
}

// SetIdempotencyStore wires the shared idempotency dedup store used by Create.
// Optional — if not set (e.g. in unit tests), Create skips the idempotency
// check, same shape as the item/container/location services.
func (s *Service) SetIdempotencyStore(store idempotency.Store) {
	s.idemStore = store
}

type CreateInput struct {
	WorkspaceID     uuid.UUID
	ItemID          uuid.UUID
	LocationID      uuid.UUID
	ContainerID     *uuid.UUID
	Quantity        int
	Condition       Condition
	Status          Status
	DateAcquired    *time.Time
	PurchasePrice   *int
	CurrencyCode    *string
	WarrantyExpires *time.Time
	ExpirationDate  *time.Time
	Notes           *string
	IdempotencyKey  string // Optional - offline-queued creates dedupe on this (see idempotency package)
}

func (s *Service) Create(ctx context.Context, input CreateInput) (*Inventory, error) {
	// Replay check: a queued offline create resent on reconnect returns the
	// original entry instead of a duplicate.
	if existing, ok, err := s.findByIdempotencyKey(ctx, input.WorkspaceID, input.IdempotencyKey); err != nil {
		return nil, err
	} else if ok {
		return existing, nil
	}

	// Validate item belongs to the same workspace
	if _, err := s.itemRepo.FindByID(ctx, input.ItemID, input.WorkspaceID); err != nil {
		if shared.IsNotFound(err) {
			return nil, shared.NewFieldError(shared.ErrNotFound, "item_id", fmt.Sprintf("item %s not found in this workspace", input.ItemID))
		}
		return nil, err
	}

	// Validate location belongs to the same workspace
	if _, err := s.locationRepo.FindByID(ctx, input.LocationID, input.WorkspaceID); err != nil {
		if shared.IsNotFound(err) {
			return nil, shared.NewFieldError(shared.ErrNotFound, "location_id", fmt.Sprintf("location %s not found in this workspace", input.LocationID))
		}
		return nil, err
	}

	// Validate container belongs to the same workspace (if provided)
	if input.ContainerID != nil {
		if _, err := s.containerRepo.FindByID(ctx, *input.ContainerID, input.WorkspaceID); err != nil {
			if shared.IsNotFound(err) {
				return nil, shared.NewFieldError(shared.ErrNotFound, "container_id", fmt.Sprintf("container %s not found in this workspace", *input.ContainerID))
			}
			return nil, err
		}
	}

	inv, err := NewInventory(
		input.WorkspaceID,
		input.ItemID,
		input.LocationID,
		input.ContainerID,
		input.Quantity,
		input.Condition,
		input.Status,
		input.CurrencyCode,
	)
	if err != nil {
		return nil, err
	}

	// Set optional fields
	inv.dateAcquired = input.DateAcquired
	inv.purchasePrice = input.PurchasePrice
	inv.warrantyExpires = input.WarrantyExpires
	inv.expirationDate = input.ExpirationDate
	inv.notes = input.Notes

	if err := s.repo.Save(ctx, inv); err != nil {
		return nil, err
	}

	if err := s.saveIdempotencyKey(ctx, input.WorkspaceID, input.IdempotencyKey, inv.ID()); err != nil {
		return nil, err
	}

	return inv, nil
}

// findByIdempotencyKey is the replay check at the top of Create: an empty key
// or no store configured means "proceed with a normal create" (ok=false). A
// stored key whose entry has since disappeared falls through to a normal
// create too (ok=false, err=nil) rather than erroring.
func (s *Service) findByIdempotencyKey(ctx context.Context, workspaceID uuid.UUID, key string) (*Inventory, bool, error) {
	if key == "" || s.idemStore == nil {
		return nil, false, nil
	}
	entityID, found, err := s.idemStore.FindByIdempotencyKey(ctx, workspaceID, key)
	if err != nil {
		return nil, false, err
	}
	if !found {
		return nil, false, nil
	}
	existing, err := s.repo.FindByID(ctx, entityID, workspaceID)
	if err != nil {
		if shared.IsNotFound(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return existing, true, nil
}

// saveIdempotencyKey records the (workspace, key) -> entry mapping right after
// a successful create so a replay of the same key returns this entry. No-op
// when idempotency isn't in play for this request.
func (s *Service) saveIdempotencyKey(ctx context.Context, workspaceID uuid.UUID, key string, entityID uuid.UUID) error {
	if key == "" || s.idemStore == nil {
		return nil
	}
	return s.idemStore.SaveIdempotencyKey(ctx, workspaceID, key, idempotency.TypeInventory, entityID)
}

func (s *Service) GetByID(ctx context.Context, id, workspaceID uuid.UUID) (*Inventory, error) {
	inv, err := s.repo.FindByID(ctx, id, workspaceID)
	if err != nil {
		// Repository now returns shared.ErrNotFound instead of nil, nil
		return nil, err
	}
	return inv, nil
}

func (s *Service) Update(ctx context.Context, id, workspaceID uuid.UUID, input UpdateInput) (*Inventory, error) {
	inv, err := s.GetByID(ctx, id, workspaceID)
	if err != nil {
		return nil, err
	}

	if err := inv.Update(input); err != nil {
		return nil, err
	}

	if err := s.repo.Save(ctx, inv); err != nil {
		return nil, err
	}

	return inv, nil
}

func (s *Service) UpdateStatus(ctx context.Context, id, workspaceID uuid.UUID, status Status) (*Inventory, error) {
	inv, err := s.GetByID(ctx, id, workspaceID)
	if err != nil {
		return nil, err
	}

	if err := inv.UpdateStatus(status); err != nil {
		return nil, err
	}

	if err := s.repo.Save(ctx, inv); err != nil {
		return nil, err
	}

	return inv, nil
}

func (s *Service) UpdateQuantity(ctx context.Context, id, workspaceID uuid.UUID, quantity int) (*Inventory, error) {
	inv, err := s.GetByID(ctx, id, workspaceID)
	if err != nil {
		return nil, err
	}

	if err := inv.UpdateQuantity(quantity); err != nil {
		return nil, err
	}

	if err := s.repo.Save(ctx, inv); err != nil {
		return nil, err
	}

	return inv, nil
}

func (s *Service) Move(ctx context.Context, id, workspaceID, locationID uuid.UUID, containerID *uuid.UUID) (*Inventory, error) {
	inv, err := s.GetByID(ctx, id, workspaceID)
	if err != nil {
		return nil, err
	}

	// Validate target location belongs to the same workspace
	if _, err := s.locationRepo.FindByID(ctx, locationID, workspaceID); err != nil {
		if shared.IsNotFound(err) {
			return nil, shared.NewFieldError(shared.ErrNotFound, "location_id", fmt.Sprintf("location %s not found in this workspace", locationID))
		}
		return nil, err
	}

	// Validate target container belongs to the same workspace (if provided)
	if containerID != nil {
		if _, err := s.containerRepo.FindByID(ctx, *containerID, workspaceID); err != nil {
			if shared.IsNotFound(err) {
				return nil, shared.NewFieldError(shared.ErrNotFound, "container_id", fmt.Sprintf("container %s not found in this workspace", *containerID))
			}
			return nil, err
		}
	}

	// Capture old location/container for movement record
	oldLocationID := inv.LocationID()
	oldContainerID := inv.ContainerID()

	if err := inv.Move(locationID, containerID); err != nil {
		return nil, err
	}

	if err := s.repo.Save(ctx, inv); err != nil {
		return nil, err
	}

	// Record the movement if movementSvc is available
	if s.movementSvc != nil {
		_, err := s.movementSvc.RecordMovement(ctx, movement.RecordMovementInput{
			WorkspaceID:     workspaceID,
			InventoryID:     id,
			FromLocationID:  &oldLocationID,
			FromContainerID: oldContainerID,
			ToLocationID:    &locationID,
			ToContainerID:   containerID,
			Quantity:        inv.Quantity(),
			MovedBy:         nil, // NOTE: deferred - Inventory Movement Audit Trail (tracked in the backend backlog doc)
			Reason:          nil,
		})
		if err != nil {
			// Movement tracking is supplementary: log but don't fail the move.
			// Service has no injected logger, so use the process default.
			slog.Warn("recording inventory movement failed; move succeeded",
				"inventory_id", id,
				"workspace_id", workspaceID,
				"error", err)
		}
	}

	return inv, nil
}

func (s *Service) Archive(ctx context.Context, id, workspaceID uuid.UUID) error {
	inv, err := s.GetByID(ctx, id, workspaceID)
	if err != nil {
		return err
	}

	inv.Archive()
	return s.repo.Save(ctx, inv)
}

func (s *Service) Restore(ctx context.Context, id, workspaceID uuid.UUID) error {
	inv, err := s.GetByID(ctx, id, workspaceID)
	if err != nil {
		return err
	}

	inv.Restore()
	return s.repo.Save(ctx, inv)
}

func (s *Service) List(ctx context.Context, workspaceID uuid.UUID, pagination shared.Pagination, includeArchived bool, search string) ([]ListedInventory, int, error) {
	return s.repo.List(ctx, workspaceID, pagination, includeArchived, search)
}

func (s *Service) ListByItem(ctx context.Context, workspaceID, itemID uuid.UUID) ([]*Inventory, error) {
	return s.repo.FindByItem(ctx, workspaceID, itemID)
}

func (s *Service) ListByLocation(ctx context.Context, workspaceID, locationID uuid.UUID) ([]ListedInventory, error) {
	return s.repo.FindByLocation(ctx, workspaceID, locationID)
}

func (s *Service) ListByContainer(ctx context.Context, workspaceID, containerID uuid.UUID) ([]*Inventory, error) {
	return s.repo.FindByContainer(ctx, workspaceID, containerID)
}

func (s *Service) GetAvailable(ctx context.Context, workspaceID, itemID uuid.UUID) ([]*Inventory, error) {
	return s.repo.FindAvailable(ctx, workspaceID, itemID)
}

func (s *Service) GetTotalQuantity(ctx context.Context, workspaceID, itemID uuid.UUID) (int, error) {
	return s.repo.GetTotalQuantity(ctx, workspaceID, itemID)
}

// ListExpiring returns inventory entries whose expiration date or warranty
// end date falls within the next withinDays days (lifetime-warranty items
// excluded from warranty entries).
func (s *Service) ListExpiring(ctx context.Context, workspaceID uuid.UUID, withinDays int) ([]ExpiringInventory, error) {
	return s.repo.FindExpiring(ctx, workspaceID, withinDays)
}
