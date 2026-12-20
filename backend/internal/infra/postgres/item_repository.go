package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/item"
	"github.com/antti/home-warehouse/go-backend/internal/infra/queries"
	"github.com/antti/home-warehouse/go-backend/internal/shared"
)

type ItemRepository struct {
	pool    *pgxpool.Pool
	queries *queries.Queries
}

func NewItemRepository(pool *pgxpool.Pool) *ItemRepository {
	return &ItemRepository{
		pool:    pool,
		queries: queries.New(pool),
	}
}

func (r *ItemRepository) Save(ctx context.Context, i *item.Item) error {
	// Check if item already exists
	existing, err := r.queries.GetItem(ctx, queries.GetItemParams{
		ID:          i.ID(),
		WorkspaceID: i.WorkspaceID(),
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	var categoryID, purchasedFrom pgtype.UUID
	if i.CategoryID() != nil {
		categoryID = pgtype.UUID{Bytes: *i.CategoryID(), Valid: true}
	}
	if i.PurchasedFrom() != nil {
		purchasedFrom = pgtype.UUID{Bytes: *i.PurchasedFrom(), Valid: true}
	}

	// If item exists, check what kind of update to make
	if existing.ID != uuid.Nil {
		existingArchived := existing.IsArchived
		itemArchived := i.IsArchived() != nil && *i.IsArchived()

		// If item is being archived (active → archived)
		if itemArchived && !existingArchived {
			return r.queries.ArchiveItem(ctx, queries.ArchiveItemParams{
				ID:          i.ID(),
				WorkspaceID: i.WorkspaceID(),
			})
		}
		// If item is being restored (archived → active)
		if !itemArchived && existingArchived {
			return r.queries.RestoreItem(ctx, queries.RestoreItemParams{
				ID:          i.ID(),
				WorkspaceID: i.WorkspaceID(),
			})
		}

		// Otherwise, update the item
		_, err = r.queries.UpdateItem(ctx, queries.UpdateItemParams{
			ID:                i.ID(),
			WorkspaceID:       i.WorkspaceID(),
			Name:              i.Name(),
			Description:       i.Description(),
			CategoryID:        categoryID,
			Brand:             i.Brand(),
			Model:             i.Model(),
			ImageUrl:          i.ImageURL(),
			SerialNumber:      i.SerialNumber(),
			Manufacturer:      i.Manufacturer(),
			Barcode:           i.Barcode(),
			IsInsured:         boolValue(i.IsInsured()),
			LifetimeWarranty:  i.LifetimeWarranty(),
			WarrantyDetails:   i.WarrantyDetails(),
			PurchasedFrom:     purchasedFrom,
			MinStockLevel:     int32(i.MinStockLevel()),
			ObsidianVaultPath: i.ObsidianVaultPath(),
			ObsidianNotePath:  i.ObsidianNotePath(),
			NeedsReview:       i.NeedsReview(),
		})
		return err
	}

	// Create new item
	_, err = r.queries.CreateItem(ctx, queries.CreateItemParams{
		ID:                i.ID(),
		WorkspaceID:       i.WorkspaceID(),
		Sku:               i.SKU(),
		Name:              i.Name(),
		Description:       i.Description(),
		CategoryID:        categoryID,
		Brand:             i.Brand(),
		Model:             i.Model(),
		ImageUrl:          i.ImageURL(),
		SerialNumber:      i.SerialNumber(),
		Manufacturer:      i.Manufacturer(),
		Barcode:           i.Barcode(),
		IsInsured:         boolValue(i.IsInsured()),
		LifetimeWarranty:  i.LifetimeWarranty(),
		WarrantyDetails:   i.WarrantyDetails(),
		PurchasedFrom:     purchasedFrom,
		MinStockLevel:     int32(i.MinStockLevel()),
		ShortCode:         i.ShortCode(),
		ObsidianVaultPath: i.ObsidianVaultPath(),
		ObsidianNotePath:  i.ObsidianNotePath(),
		NeedsReview:       i.NeedsReview(),
	})
	return MapShortCodeTaken(err, item.ErrShortCodeTaken)
}

func (r *ItemRepository) FindByID(ctx context.Context, id, workspaceID uuid.UUID) (*item.Item, error) {
	row, err := r.queries.GetItem(ctx, queries.GetItemParams{
		ID:          id,
		WorkspaceID: workspaceID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.ErrNotFound
		}
		return nil, err
	}

	return r.rowToItem(row), nil
}

func (r *ItemRepository) FindBySKU(ctx context.Context, workspaceID uuid.UUID, sku string) (*item.Item, error) {
	row, err := r.queries.GetItemBySKU(ctx, queries.GetItemBySKUParams{
		WorkspaceID: workspaceID,
		Sku:         sku,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.ErrNotFound
		}
		return nil, err
	}

	return r.rowToItem(row), nil
}

func (r *ItemRepository) FindByShortCode(ctx context.Context, workspaceID uuid.UUID, shortCode string) (*item.Item, error) {
	row, err := r.queries.GetItemByShortCode(ctx, queries.GetItemByShortCodeParams{
		WorkspaceID: workspaceID,
		ShortCode:   shortCode,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.ErrNotFound
		}
		return nil, err
	}

	return r.rowToItem(row), nil
}

func (r *ItemRepository) FindByBarcode(ctx context.Context, workspaceID uuid.UUID, barcode string) (*item.Item, error) {
	row, err := r.queries.GetItemByBarcode(ctx, queries.GetItemByBarcodeParams{
		WorkspaceID: workspaceID,
		Barcode:     &barcode,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.ErrNotFound
		}
		return nil, err
	}

	return r.rowToItem(row), nil
}

func (r *ItemRepository) FindByWorkspace(ctx context.Context, workspaceID uuid.UUID, pagination shared.Pagination) ([]*item.Item, int, error) {
	rows, err := r.queries.ListItems(ctx, queries.ListItemsParams{
		WorkspaceID: workspaceID,
		Limit:       int32(pagination.Limit()),
		Offset:      int32(pagination.Offset()),
	})
	if err != nil {
		return nil, 0, err
	}

	items := make([]*item.Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, r.rowToItem(row))
	}

	// NOTE: returns len(items) (page size), not a true COUNT(*). This violates
	// the documented int-total contract for large datasets. The public handler
	// routes all list requests through FindByWorkspaceFiltered which uses a
	// real COUNT(*), so this path is only hit by internal/legacy callers.
	// NOTE: replace with a CountItems query if this method is ever exposed
	// directly to user-facing request paths.
	return items, len(items), nil
}

func (r *ItemRepository) FindNeedingReview(ctx context.Context, workspaceID uuid.UUID, pagination shared.Pagination) ([]*item.Item, int, error) {
	rows, err := r.queries.ListItemsNeedingReview(ctx, queries.ListItemsNeedingReviewParams{
		WorkspaceID: workspaceID,
		Limit:       int32(pagination.Limit()),
		Offset:      int32(pagination.Offset()),
	})
	if err != nil {
		return nil, 0, err
	}

	count, err := r.queries.CountItemsNeedingReview(ctx, workspaceID)
	if err != nil {
		return nil, 0, err
	}

	items := make([]*item.Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, r.rowToItem(row))
	}

	return items, int(count), nil
}

func (r *ItemRepository) FindByCategory(ctx context.Context, workspaceID, categoryID uuid.UUID, pagination shared.Pagination) ([]*item.Item, error) {
	rows, err := r.queries.ListItemsByCategory(ctx, queries.ListItemsByCategoryParams{
		WorkspaceID: workspaceID,
		CategoryID:  pgtype.UUID{Bytes: categoryID, Valid: true},
		Limit:       int32(pagination.Limit()),
		Offset:      int32(pagination.Offset()),
	})
	if err != nil {
		return nil, err
	}

	items := make([]*item.Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, r.rowToItem(row))
	}

	return items, nil
}

func (r *ItemRepository) Search(ctx context.Context, workspaceID uuid.UUID, query string, limit int) ([]*item.Item, error) {
	rows, err := r.queries.SearchItems(ctx, queries.SearchItemsParams{
		WorkspaceID: workspaceID,
		Query:       query,
		PrefixQuery: prefixTSQuery(query),
		RowLimit:    int32(limit),
	})
	if err != nil {
		return nil, err
	}

	items := make([]*item.Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, r.rowToItem(row))
	}

	return items, nil
}

// Delete hard-deletes an item by ID, scoped to the workspace.
// This is the authoritative hard-delete path. Soft-archive is a separate operation
// that runs through Save when the entity's is_archived flag flips. Previous
// implementation wrongly called ArchiveItem — fixed per Phase 60 Pitfall 3
// (mirrors the Phase 59 borrower fix).
func (r *ItemRepository) Delete(ctx context.Context, id, workspaceID uuid.UUID) error {
	return r.queries.DeleteItem(ctx, queries.DeleteItemParams{
		ID:          id,
		WorkspaceID: workspaceID,
	})
}

// FindByWorkspaceFiltered returns items matching the filter/sort/pagination params
// plus the true COUNT(*) total (independent of LIMIT/OFFSET). Filters are
// parameterized via sqlc.narg; sort is CASE-whitelisted by sort_field + sort_dir.
// Empty search string is normalized to "no filter" in BOTH the SQL (defense in
// depth) and the handler (Pitfall 2).
func (r *ItemRepository) FindByWorkspaceFiltered(
	ctx context.Context,
	workspaceID uuid.UUID,
	filters item.ListFilters,
	pagination shared.Pagination,
) ([]*item.Item, int, error) {
	// Archived: nil pointer → SQL "IS NULL" branch → include all (same as true).
	// Explicit false → active only. Explicit true → include archived.
	var archivedParam *bool
	if !filters.IncludeArchived {
		v := false
		archivedParam = &v
	} else {
		v := true
		archivedParam = &v
	}

	var searchParam *string
	if filters.Search != "" {
		s := filters.Search
		searchParam = &s
	}

	var categoryParam pgtype.UUID
	if filters.CategoryID != nil {
		categoryParam = pgtype.UUID{Bytes: *filters.CategoryID, Valid: true}
	}

	sortField := filters.Sort
	if sortField == "" {
		sortField = "name"
	}
	sortDir := filters.SortDir
	if sortDir == "" {
		sortDir = "asc"
	}

	rows, err := r.queries.ListItemsFiltered(ctx, queries.ListItemsFilteredParams{
		WorkspaceID: workspaceID,
		Archived:    archivedParam,
		Search:      searchParam,
		CategoryID:  categoryParam,
		IsInsured:   filters.IsInsured,
		NeedsReview: filters.NeedsReview,
		SortField:   sortField,
		SortDir:     sortDir,
		Limit:       int32(pagination.Limit()),
		Offset:      int32(pagination.Offset()),
	})
	if err != nil {
		return nil, 0, err
	}

	total, err := r.queries.CountItemsFiltered(ctx, queries.CountItemsFilteredParams{
		WorkspaceID: workspaceID,
		Archived:    archivedParam,
		Search:      searchParam,
		CategoryID:  categoryParam,
		IsInsured:   filters.IsInsured,
		NeedsReview: filters.NeedsReview,
	})
	if err != nil {
		return nil, 0, err
	}

	items := make([]*item.Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, r.rowToItem(row))
	}
	return items, int(total), nil
}

func (r *ItemRepository) SKUExists(ctx context.Context, workspaceID uuid.UUID, sku string) (bool, error) {
	return r.queries.ItemSKUExists(ctx, queries.ItemSKUExistsParams{
		WorkspaceID: workspaceID,
		Sku:         sku,
	})
}

// ShortCodeExists checks the global warehouse.short_codes registry
// (migration 005): short codes are globally unique, not per-workspace.
func (r *ItemRepository) ShortCodeExists(ctx context.Context, shortCode string) (bool, error) {
	return r.queries.ShortCodeExists(ctx, shortCode)
}

func (r *ItemRepository) AttachLabel(ctx context.Context, itemID, labelID uuid.UUID) error {
	return r.queries.AttachLabel(ctx, queries.AttachLabelParams{
		ItemID:  itemID,
		LabelID: labelID,
	})
}

func (r *ItemRepository) DetachLabel(ctx context.Context, itemID, labelID uuid.UUID) error {
	return r.queries.DetachLabel(ctx, queries.DetachLabelParams{
		ItemID:  itemID,
		LabelID: labelID,
	})
}

func (r *ItemRepository) GetItemLabels(ctx context.Context, itemID uuid.UUID) ([]uuid.UUID, error) {
	labels, err := r.queries.GetItemLabels(ctx, itemID)
	if err != nil {
		return nil, err
	}

	labelIDs := make([]uuid.UUID, len(labels))
	for i, label := range labels {
		labelIDs[i] = label.ID
	}
	return labelIDs, nil
}

func (r *ItemRepository) rowToItem(row queries.WarehouseItem) *item.Item {
	var categoryID, purchasedFrom *uuid.UUID
	if row.CategoryID.Valid {
		id := uuid.UUID(row.CategoryID.Bytes)
		categoryID = &id
	}
	if row.PurchasedFrom.Valid {
		id := uuid.UUID(row.PurchasedFrom.Bytes)
		purchasedFrom = &id
	}

	isInsured := row.IsInsured
	isArchived := row.IsArchived

	return item.Reconstruct(
		row.ID,
		row.WorkspaceID,
		row.Sku,
		row.Name,
		row.Description,
		categoryID,
		row.Brand,
		row.Model,
		row.ImageUrl,
		row.SerialNumber,
		row.Manufacturer,
		row.Barcode,
		&isInsured,
		&isArchived,
		row.LifetimeWarranty,
		row.WarrantyDetails,
		purchasedFrom,
		int(row.MinStockLevel),
		row.ShortCode,
		row.ObsidianVaultPath,
		row.ObsidianNotePath,
		row.NeedsReview,
		row.CreatedAt.Time,
		row.UpdatedAt.Time,
	)
}
