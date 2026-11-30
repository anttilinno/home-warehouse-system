package item

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	appMiddleware "github.com/antti/home-warehouse/go-backend/internal/api/middleware"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/itemphoto"
	"github.com/antti/home-warehouse/go-backend/internal/infra/events"
	"github.com/antti/home-warehouse/go-backend/internal/shared"
)

const (
	msgItemNotFound             = "item not found"
	msgWorkspaceContextRequired = "workspace context required"
	routeItemByID               = "/items/{id}"
)

// PrimaryPhotoLookup is the narrow interface the item handler needs from the
// itemphoto service to decorate ItemResponse with thumbnail URLs. Defined here
// so RegisterRoutes can accept nil (degrades gracefully) and tests don't need
// to mock the full itemphoto.ServiceInterface.
type PrimaryPhotoLookup interface {
	GetPrimary(ctx context.Context, itemID, workspaceID uuid.UUID) (*itemphoto.ItemPhoto, error)
	ListPrimaryByItemIDs(ctx context.Context, workspaceID uuid.UUID, itemIDs []uuid.UUID) (map[uuid.UUID]*itemphoto.ItemPhoto, error)
}

// PrimaryPhotoURLGenerator mirrors itemphoto.PhotoURLGenerator so the item
// handler can emit the same URL shape when decorating ItemResponse.
type PrimaryPhotoURLGenerator func(workspaceID, itemID, photoID uuid.UUID, isThumbnail bool) string

// stringPtrOrNil returns a pointer to s, or nil if s is empty.
func stringPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func derefInt(p *int, fallback int) int {
	if p != nil {
		return *p
	}
	return fallback
}

// patchString resolves a PATCH body value for a nullable string field:
// nil means the field was omitted from the request — keep the current value;
// "" is an explicit clear — store NULL; anything else overwrites.
func patchString(patch, current *string) *string {
	if patch == nil {
		return current
	}
	if *patch == "" {
		return nil
	}
	return patch
}

// patchOrCurrent keeps the current value when the PATCH body omitted the
// field (nil pointer), otherwise returns the new value. Used for field types
// without an ""-style clear sentinel (*bool, *uuid.UUID): PATCH cannot clear
// these, only overwrite them.
func patchOrCurrent[T any](patch, current *T) *T {
	if patch != nil {
		return patch
	}
	return current
}

// RegisterRoutes registers item routes.
//
// photos (PrimaryPhotoLookup) is optional — when non-nil, list/detail handlers
// decorate ItemResponse with primary photo thumbnail/URL fields. Pass nil to
// skip decoration (e.g., in tests that don't exercise photo integration).
//
// photoURLGen is optional — required only when photos is non-nil. Generates the
// same URL shape as itemphoto.RegisterRoutes for consistent URLs across endpoints.
func RegisterRoutes(api huma.API, svc ServiceInterface, broadcaster *events.Broadcaster, photos PrimaryPhotoLookup, photoURLGen PrimaryPhotoURLGenerator) {
	huma.Get(api, "/items", listItems(svc, photos, photoURLGen))
	huma.Get(api, "/items/search", searchItems(svc, photoURLGen))
	huma.Get(api, "/items/by-barcode/{code}", lookupItemByBarcode(svc, photos, photoURLGen))
	huma.Get(api, routeItemByID, getItem(svc, photos, photoURLGen))
	huma.Get(api, "/items/by-category/{category_id}", listItemsByCategory(svc, photos, photoURLGen))
	huma.Post(api, "/items", createItem(svc, broadcaster, photoURLGen))
	huma.Patch(api, routeItemByID, updateItem(svc, broadcaster, photos, photoURLGen))
	huma.Post(api, "/items/{id}/archive", archiveItem(svc, broadcaster))
	huma.Post(api, "/items/{id}/restore", restoreItem(svc, broadcaster))
	huma.Delete(api, routeItemByID, deleteItem(svc, broadcaster))
	huma.Get(api, "/items/{id}/labels", getItemLabels(svc))
	huma.Post(api, "/items/{id}/labels/{label_id}", attachItemLabel(svc))
	huma.Delete(api, "/items/{id}/labels/{label_id}", detachItemLabel(svc))
}

// lookupSinglePrimary fetches the primary photo for one item, best-effort: a
// nil photos source or a lookup error degrades to a nil primary (logged with
// the supplied context label) rather than failing the request.
func lookupSinglePrimary(ctx context.Context, photos PrimaryPhotoLookup, itemID, workspaceID uuid.UUID, logLabel string) *itemphoto.ItemPhoto {
	if photos == nil {
		return nil
	}
	p, perr := photos.GetPrimary(ctx, itemID, workspaceID)
	if perr != nil {
		log.Printf("%s: primary photo lookup failed for item %s: %v", logLabel, itemID, perr)
		return nil
	}
	return p
}

// trueOrNil maps a boolean facet query param to a filter pointer: true → filter
// to the true set; false (param absent) → nil → no filter on this dimension.
func trueOrNil(v bool) *bool {
	if v {
		return &v
	}
	return nil
}

// listItems returns the handler for GET /items.
func listItems(svc ServiceInterface, photos PrimaryPhotoLookup, photoURLGen PrimaryPhotoURLGenerator) func(context.Context, *ListItemsInput) (*ListItemsOutput, error) {
	return func(ctx context.Context, input *ListItemsInput) (*ListItemsOutput, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		pagination := shared.Pagination{Page: input.Page, PageSize: input.Limit}

		// Parse CategoryID — malformed UUID is silently treated as no filter
		// (Pitfall 10 adjacent — defense in depth against malformed input).
		var categoryID *uuid.UUID
		if input.CategoryID != "" {
			if id, perr := uuid.Parse(input.CategoryID); perr == nil {
				categoryID = &id
			}
		}

		// Boolean facets filter to the TRUE set only (a false query value means
		// "no filter", matching the frontend toggle semantics). needs_review is a
		// composing filter here, NOT a short-circuit — it stacks with search,
		// category, and sort.
		filters := ListFilters{
			// Empty search normalized to "no filter" by both SQL and repo
			// (Pitfall 2 — defense in depth).
			Search:          input.Search,
			CategoryID:      categoryID,
			IsInsured:       trueOrNil(input.IsInsured),
			NeedsReview:     trueOrNil(input.NeedsReview),
			IncludeArchived: input.Archived,
			Sort:            input.Sort,
			SortDir:         input.SortDir,
		}

		items, total, err := svc.ListFiltered(ctx, workspaceID, filters, pagination)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to list items")
		}

		primaryByItem := lookupPrimaryPhotos(ctx, photos, workspaceID, items)

		responses := make([]ItemResponse, len(items))
		for i, item := range items {
			responses[i] = toItemResponse(item, primaryByItem[item.ID()], photoURLGen)
		}

		totalPages := 1
		if total > 0 && input.Limit > 0 {
			totalPages = (total + input.Limit - 1) / input.Limit
		}

		return &ListItemsOutput{
			Body: ItemListResponse{
				Items:      responses,
				Total:      total,
				Page:       input.Page,
				TotalPages: totalPages,
			},
		}, nil
	}
}

// searchItems returns the handler for GET /items/search.
func searchItems(svc ServiceInterface, photoURLGen PrimaryPhotoURLGenerator) func(context.Context, *SearchItemsInput) (*SearchItemsOutput, error) {
	return func(ctx context.Context, input *SearchItemsInput) (*SearchItemsOutput, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		items, err := svc.Search(ctx, workspaceID, input.Query, input.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to search items")
		}

		// Search results omit primary-photo decoration — autocomplete/search
		// callers don't render thumbnails.
		responses := make([]ItemResponse, len(items))
		for i, item := range items {
			responses[i] = toItemResponse(item, nil, photoURLGen)
		}

		// svc.Search exposes no total-count query (limit-capped autocomplete
		// endpoint), so Total reflects the returned page only and the
		// envelope always reports a single page.
		return &SearchItemsOutput{
			Body: ItemListResponse{
				Items:      responses,
				Total:      len(responses),
				Page:       1,
				TotalPages: 1,
			},
		}, nil
	}
}

// lookupItemByBarcode returns the handler for GET /items/by-barcode/{code}
// (G-65-01 gap closure).
//
// Dedicated endpoint because the /items list FTS search_vector column
// covers name/brand/model/description ONLY — barcode + sku are NOT
// indexed by the generated tsvector (see
// backend/db/migrations/001_initial_schema.sql:495-500). This handler
// uses repo.FindByBarcode which hits the ix_items_barcode btree index.
//
// Case-sensitivity: Postgres text = operator is byte-wise, so upstream
// callers (frontend itemsApi.lookupByBarcode) inherit D-07 case-sensitive
// exact-match without any extra guard at this layer.
//
// Workspace scoping (D-08): FindByBarcode's WHERE clause includes
// workspace_id = $1 and the appMiddleware.GetWorkspaceID(ctx) value
// comes from the route-mounting workspace-context middleware — so a
// call for workspace A never leaks a match from workspace B.
func lookupItemByBarcode(svc ServiceInterface, photos PrimaryPhotoLookup, photoURLGen PrimaryPhotoURLGenerator) func(context.Context, *LookupItemByBarcodeInput) (*LookupItemByBarcodeOutput, error) {
	return func(ctx context.Context, input *LookupItemByBarcodeInput) (*LookupItemByBarcodeOutput, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		itm, err := svc.LookupByBarcode(ctx, workspaceID, input.Code)
		if err != nil {
			if errors.Is(err, ErrItemNotFound) {
				return nil, huma.Error404NotFound(msgItemNotFound)
			}
			return nil, huma.Error500InternalServerError("failed to lookup item by barcode")
		}

		// Decorate with primary photo (best-effort — mirrors the GetByID
		// handler convention so the frontend MATCH banner can render a
		// thumbnail if one exists).
		primary := lookupSinglePrimary(ctx, photos, itm.ID(), workspaceID, "item lookup-by-barcode")

		return &LookupItemByBarcodeOutput{
			Body: toItemResponse(itm, primary, photoURLGen),
		}, nil
	}
}

// getItem returns the handler for GET /items/{id}.
func getItem(svc ServiceInterface, photos PrimaryPhotoLookup, photoURLGen PrimaryPhotoURLGenerator) func(context.Context, *GetItemInput) (*GetItemOutput, error) {
	return func(ctx context.Context, input *GetItemInput) (*GetItemOutput, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		item, err := svc.GetByID(ctx, input.ID, workspaceID)
		if err != nil {
			if errors.Is(err, ErrItemNotFound) {
				return nil, huma.Error404NotFound(msgItemNotFound)
			}
			return nil, huma.Error500InternalServerError("failed to get item")
		}

		// Decorate detail view with primary photo (best-effort — failures log and
		// degrade to no thumbnail rather than failing the whole request).
		primary := lookupSinglePrimary(ctx, photos, input.ID, workspaceID, "item detail")

		return &GetItemOutput{
			Body: toItemResponse(item, primary, photoURLGen),
		}, nil
	}
}

// listItemsByCategory returns the handler for GET /items/by-category/{category_id}.
func listItemsByCategory(svc ServiceInterface, photos PrimaryPhotoLookup, photoURLGen PrimaryPhotoURLGenerator) func(context.Context, *ListItemsByCategoryInput) (*ListItemsOutput, error) {
	return func(ctx context.Context, input *ListItemsByCategoryInput) (*ListItemsOutput, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		pagination := shared.Pagination{Page: input.Page, PageSize: input.Limit}
		items, err := svc.ListByCategory(ctx, workspaceID, input.CategoryID, pagination)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to list items by category")
		}

		primaryByItem := lookupPrimaryPhotos(ctx, photos, workspaceID, items)

		responses := make([]ItemResponse, len(items))
		for i, item := range items {
			responses[i] = toItemResponse(item, primaryByItem[item.ID()], photoURLGen)
		}

		// svc.ListByCategory exposes no total-count query, so Total reflects
		// the returned page only; Page echoes the request and TotalPages is
		// reported as 1 (true total is unknown without extra SQL).
		return &ListItemsOutput{
			Body: ItemListResponse{
				Items:      responses,
				Total:      len(responses),
				Page:       input.Page,
				TotalPages: 1,
			},
		}, nil
	}
}

// createItem returns the handler for POST /items.
func createItem(svc ServiceInterface, broadcaster *events.Broadcaster, photoURLGen PrimaryPhotoURLGenerator) func(context.Context, *CreateItemInput) (*CreateItemOutput, error) {
	return func(ctx context.Context, input *CreateItemInput) (*CreateItemOutput, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		authUser, _ := appMiddleware.GetAuthUser(ctx)

		shortCode := ""
		if input.Body.ShortCode != nil {
			shortCode = *input.Body.ShortCode
		}

		item, err := svc.Create(ctx, CreateInput{
			WorkspaceID:       workspaceID,
			SKU:               input.Body.SKU,
			Name:              input.Body.Name,
			Description:       input.Body.Description,
			CategoryID:        input.Body.CategoryID,
			Brand:             input.Body.Brand,
			Model:             input.Body.Model,
			ImageURL:          input.Body.ImageURL,
			SerialNumber:      input.Body.SerialNumber,
			Manufacturer:      input.Body.Manufacturer,
			Barcode:           input.Body.Barcode,
			IsInsured:         input.Body.IsInsured,
			LifetimeWarranty:  input.Body.LifetimeWarranty,
			WarrantyDetails:   input.Body.WarrantyDetails,
			PurchasedFrom:     input.Body.PurchasedFrom,
			MinStockLevel:     derefInt(input.Body.MinStockLevel, 0),
			ShortCode:         shortCode,
			ObsidianVaultPath: input.Body.ObsidianVaultPath,
			ObsidianNotePath:  input.Body.ObsidianNotePath,
			NeedsReview:       input.Body.NeedsReview,
			IdempotencyKey:    input.IdempotencyKey,
		})
		if err != nil {
			if errors.Is(err, ErrSKUTaken) {
				return nil, huma.Error400BadRequest("SKU already exists in workspace")
			}
			if errors.Is(err, ErrShortCodeTaken) {
				return nil, huma.Error400BadRequest("short code already exists in workspace")
			}
			if errors.Is(err, ErrInvalidMinStock) {
				return nil, huma.Error400BadRequest("minimum stock level must be non-negative")
			}
			return nil, appMiddleware.MapDomainError(err)
		}

		// Publish event
		if broadcaster != nil && authUser != nil {
			userName := appMiddleware.GetUserDisplayName(ctx)
			broadcaster.Publish(workspaceID, events.Event{
				Type:       "item.created",
				EntityID:   item.ID().String(),
				EntityType: "item",
				UserID:     authUser.ID,
				Data: map[string]any{
					"id":        item.ID(),
					"sku":       item.SKU(),
					"name":      item.Name(),
					"user_name": userName,
				},
			})
		}

		// Newly-created items have no photos yet — pass nil primary.
		return &CreateItemOutput{
			Body: toItemResponse(item, nil, photoURLGen),
		}, nil
	}
}

// updateItem returns the handler for PATCH /items/{id}.
//
// PATCH merge semantics (svc.Update / entity Update() are full-state
// replacements, so the handler is responsible for merging the request
// body over the current item):
//
//   - Field absent from the body (nil pointer after decode) = UNCHANGED:
//     the current value is carried over. This protects partial updates
//     like {"needs_review": false} (item detail "mark as reviewed") from
//     nulling every omitted field.
//   - Explicit empty string ("") on a nullable *string field = CLEAR:
//     the field is stored as NULL.
//   - *bool, *uuid.UUID (category_id, purchased_from) and min_stock_level
//     have NO clear mechanism via PATCH: nil keeps the current value,
//     non-nil overwrites. Explicit JSON null also decodes to nil and
//     therefore means "unchanged", not "clear".
//
// Frontend note: the edit wizard (edit-item-wizard.tsx) sends cleared
// inputs as omitted (`value || undefined`), which under these semantics
// is a no-op — to clear a string field a client must send "" explicitly.
// That trade-off is deliberate: a partial PATCH must never silently
// destroy data it did not mention.
func updateItem(svc ServiceInterface, broadcaster *events.Broadcaster, photos PrimaryPhotoLookup, photoURLGen PrimaryPhotoURLGenerator) func(context.Context, *UpdateItemInput) (*UpdateItemOutput, error) {
	return func(ctx context.Context, input *UpdateItemInput) (*UpdateItemOutput, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		authUser, _ := appMiddleware.GetAuthUser(ctx)

		// Get the current item to use defaults for fields not provided
		currentItem, err := svc.GetByID(ctx, input.ID, workspaceID)
		if err != nil {
			if errors.Is(err, ErrItemNotFound) {
				return nil, huma.Error404NotFound(msgItemNotFound)
			}
			return nil, huma.Error500InternalServerError("failed to get item")
		}

		// Build the full-state UpdateInput by merging the PATCH body over the
		// current item (see merge semantics on the handler comment above).
		updateInput := input.Body.Merge(currentItem)

		item, err := svc.Update(ctx, input.ID, workspaceID, updateInput)
		if err != nil {
			if errors.Is(err, ErrInvalidMinStock) {
				return nil, huma.Error400BadRequest("minimum stock level must be non-negative")
			}
			return nil, appMiddleware.MapDomainError(err)
		}

		// Publish event
		if broadcaster != nil && authUser != nil {
			userName := appMiddleware.GetUserDisplayName(ctx)
			broadcaster.Publish(workspaceID, events.Event{
				Type:       "item.updated",
				EntityID:   item.ID().String(),
				EntityType: "item",
				UserID:     authUser.ID,
				Data: map[string]any{
					"id":        item.ID(),
					"name":      item.Name(),
					"user_name": userName,
				},
			})
		}

		// Update response: look up primary photo to keep thumbnail URL fresh for
		// callers that re-render the detail view after PATCH.
		primary := lookupSinglePrimary(ctx, photos, input.ID, workspaceID, "item update")

		return &UpdateItemOutput{
			Body: toItemResponse(item, primary, photoURLGen),
		}, nil
	}
}

// archiveItem returns the handler for POST /items/{id}/archive.
func archiveItem(svc ServiceInterface, broadcaster *events.Broadcaster) func(context.Context, *GetItemInput) (*struct{}, error) {
	return func(ctx context.Context, input *GetItemInput) (*struct{}, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		authUser, _ := appMiddleware.GetAuthUser(ctx)

		err := svc.Archive(ctx, input.ID, workspaceID)
		if err != nil {
			if errors.Is(err, ErrItemNotFound) {
				return nil, huma.Error404NotFound(msgItemNotFound)
			}
			return nil, appMiddleware.MapDomainError(err)
		}

		// Publish event (treat archive as delete event)
		publishItemLifecycleEvent(ctx, broadcaster, authUser, workspaceID, "item.deleted", input.ID)

		return nil, nil
	}
}

// restoreItem returns the handler for POST /items/{id}/restore.
func restoreItem(svc ServiceInterface, broadcaster *events.Broadcaster) func(context.Context, *GetItemInput) (*struct{}, error) {
	return func(ctx context.Context, input *GetItemInput) (*struct{}, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		authUser, _ := appMiddleware.GetAuthUser(ctx)

		err := svc.Restore(ctx, input.ID, workspaceID)
		if err != nil {
			if errors.Is(err, ErrItemNotFound) {
				return nil, huma.Error404NotFound(msgItemNotFound)
			}
			return nil, appMiddleware.MapDomainError(err)
		}

		// Publish event (treat restore as create event)
		publishItemLifecycleEvent(ctx, broadcaster, authUser, workspaceID, "item.created", input.ID)

		return nil, nil
	}
}

// deleteItem returns the handler for DELETE /items/{id} (hard delete; archive
// endpoint is separate).
func deleteItem(svc ServiceInterface, broadcaster *events.Broadcaster) func(context.Context, *GetItemInput) (*struct{}, error) {
	return func(ctx context.Context, input *GetItemInput) (*struct{}, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		authUser, _ := appMiddleware.GetAuthUser(ctx)

		if err := svc.Delete(ctx, input.ID, workspaceID); err != nil {
			if errors.Is(err, ErrItemNotFound) {
				return nil, huma.Error404NotFound(msgItemNotFound)
			}
			return nil, appMiddleware.MapDomainError(err)
		}

		publishItemLifecycleEvent(ctx, broadcaster, authUser, workspaceID, "item.deleted", input.ID)
		return nil, nil
	}
}

// publishItemLifecycleEvent emits the minimal item SSE event used by the
// archive/restore/delete handlers (carrying only the user display name in the
// payload). No-op when the broadcaster or authenticated user is absent.
func publishItemLifecycleEvent(ctx context.Context, broadcaster *events.Broadcaster, authUser *appMiddleware.AuthUser, workspaceID uuid.UUID, eventType string, itemID uuid.UUID) {
	if broadcaster == nil || authUser == nil {
		return
	}
	userName := appMiddleware.GetUserDisplayName(ctx)
	broadcaster.Publish(workspaceID, events.Event{
		Type:       eventType,
		EntityID:   itemID.String(),
		EntityType: "item",
		UserID:     authUser.ID,
		Data: map[string]any{
			"user_name": userName,
		},
	})
}

// getItemLabels returns the handler for GET /items/{id}/labels.
func getItemLabels(svc ServiceInterface) func(context.Context, *GetItemInput) (*GetItemLabelsOutput, error) {
	return func(ctx context.Context, input *GetItemInput) (*GetItemLabelsOutput, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		labelIDs, err := svc.GetItemLabels(ctx, input.ID, workspaceID)
		if err != nil {
			if errors.Is(err, ErrItemNotFound) {
				return nil, huma.Error404NotFound(msgItemNotFound)
			}
			return nil, huma.Error500InternalServerError("failed to get item labels")
		}

		return &GetItemLabelsOutput{
			Body: ItemLabelsResponse{LabelIDs: labelIDs},
		}, nil
	}
}

// attachItemLabel returns the handler for POST /items/{id}/labels/{label_id}.
func attachItemLabel(svc ServiceInterface) func(context.Context, *ItemLabelInput) (*struct{}, error) {
	return func(ctx context.Context, input *ItemLabelInput) (*struct{}, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		err := svc.AttachLabel(ctx, input.ID, input.LabelID, workspaceID)
		if err != nil {
			if errors.Is(err, ErrItemNotFound) {
				return nil, huma.Error404NotFound(msgItemNotFound)
			}
			return nil, appMiddleware.MapDomainError(err)
		}

		return nil, nil
	}
}

// detachItemLabel returns the handler for DELETE /items/{id}/labels/{label_id}.
func detachItemLabel(svc ServiceInterface) func(context.Context, *ItemLabelInput) (*struct{}, error) {
	return func(ctx context.Context, input *ItemLabelInput) (*struct{}, error) {
		workspaceID, ok := appMiddleware.GetWorkspaceID(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized(msgWorkspaceContextRequired)
		}

		err := svc.DetachLabel(ctx, input.ID, input.LabelID, workspaceID)
		if err != nil {
			if errors.Is(err, ErrItemNotFound) {
				return nil, huma.Error404NotFound(msgItemNotFound)
			}
			return nil, appMiddleware.MapDomainError(err)
		}

		return nil, nil
	}
}

// lookupPrimaryPhotos wraps the batched primary-photo fetch with graceful
// degradation: nil photos source or zero items returns empty map; errors log
// but do not fail the caller (primary photos are decorative on list pages).
func lookupPrimaryPhotos(ctx context.Context, photos PrimaryPhotoLookup, workspaceID uuid.UUID, items []*Item) map[uuid.UUID]*itemphoto.ItemPhoto {
	if photos == nil || len(items) == 0 {
		return nil
	}
	itemIDs := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		itemIDs = append(itemIDs, it.ID())
	}
	primaryByItem, err := photos.ListPrimaryByItemIDs(ctx, workspaceID, itemIDs)
	if err != nil {
		log.Printf("item list: primary photo batch lookup failed for workspace %s: %v", workspaceID, err)
		return nil
	}
	return primaryByItem
}

func toItemResponse(i *Item, primary *itemphoto.ItemPhoto, photoURLGen PrimaryPhotoURLGenerator) ItemResponse {
	resp := ItemResponse{
		ID:                i.ID(),
		WorkspaceID:       i.WorkspaceID(),
		SKU:               i.SKU(),
		Name:              i.Name(),
		Description:       i.Description(),
		CategoryID:        i.CategoryID(),
		Brand:             i.Brand(),
		Model:             i.Model(),
		ImageURL:          i.ImageURL(),
		SerialNumber:      i.SerialNumber(),
		Manufacturer:      i.Manufacturer(),
		Barcode:           i.Barcode(),
		IsInsured:         i.IsInsured(),
		IsArchived:        i.IsArchived(),
		LifetimeWarranty:  i.LifetimeWarranty(),
		NeedsReview:       i.NeedsReview(),
		WarrantyDetails:   i.WarrantyDetails(),
		PurchasedFrom:     i.PurchasedFrom(),
		MinStockLevel:     i.MinStockLevel(),
		ShortCode:         i.ShortCode(),
		ObsidianVaultPath: i.ObsidianVaultPath(),
		ObsidianNotePath:  i.ObsidianNotePath(),
		ObsidianURI:       i.ObsidianURI(),
		CreatedAt:         i.CreatedAt(),
		UpdatedAt:         i.UpdatedAt(),
	}

	if primary != nil && photoURLGen != nil {
		thumbnailURL := photoURLGen(primary.WorkspaceID, primary.ItemID, primary.ID, true)
		fullURL := photoURLGen(primary.WorkspaceID, primary.ItemID, primary.ID, false)
		resp.PrimaryPhotoThumbnailURL = stringPtrOrNil(thumbnailURL)
		resp.PrimaryPhotoURL = stringPtrOrNil(fullURL)
	}

	return resp
}

// Request/Response types

type ListItemsInput struct {
	Page        int    `query:"page" default:"1" minimum:"1"`
	Limit       int    `query:"limit" default:"25" minimum:"1" maximum:"100"`
	Search      string `query:"search,omitempty" maxLength:"200" doc:"Full-text search over name, brand, model, and description"`
	CategoryID  string `query:"category_id,omitempty" doc:"Filter by category UUID"`
	IsInsured   bool   `query:"is_insured,omitempty" doc:"When true, only insured items"`
	Archived    bool   `query:"archived" default:"false" doc:"When true, include archived items in the list"`
	Sort        string `query:"sort" default:"name" enum:"name,sku,created_at,updated_at" doc:"Sort field"`
	SortDir     string `query:"sort_dir" default:"asc" enum:"asc,desc" doc:"Sort direction"`
	NeedsReview bool   `query:"needs_review,omitempty" doc:"When true, only items flagged needs_review"`
}

type ListItemsOutput struct {
	Body ItemListResponse
}

type ItemListResponse struct {
	Items      []ItemResponse `json:"items"`
	Total      int            `json:"total"`
	Page       int            `json:"page"`
	TotalPages int            `json:"total_pages"`
}

type SearchItemsInput struct {
	Query string `query:"q" minLength:"1" doc:"Search query"`
	Limit int    `query:"limit" default:"50" minimum:"1" maximum:"100"`
}

type SearchItemsOutput struct {
	Body ItemListResponse
}

type GetItemInput struct {
	ID uuid.UUID `path:"id"`
}

type GetItemOutput struct {
	Body ItemResponse
}

// LookupItemByBarcodeInput carries the path param for the dedicated barcode
// lookup endpoint. Per G-65-01 (Phase 65 gap closure): the FTS search_vector
// column does NOT cover barcode, so this endpoint uses FindByBarcode
// (ix_items_barcode btree index) directly.
//
// minLength:1 rejects empty codes; maxLength:64 matches the frontend
// itemCreateSchema.barcode cap (D-24) and is well below the Postgres column
// length — anything longer is guaranteed-miss and should 400/422 rather than
// hit the DB.
type LookupItemByBarcodeInput struct {
	Code string `path:"code" minLength:"1" maxLength:"64" doc:"Exact barcode to look up (case-sensitive). Use /items/search for FTS-style partial search over name/brand/model/description."`
}

type LookupItemByBarcodeOutput struct {
	Body ItemResponse
}

type ListItemsByCategoryInput struct {
	CategoryID uuid.UUID `path:"category_id"`
	Page       int       `query:"page" default:"1" minimum:"1"`
	Limit      int       `query:"limit" default:"50" minimum:"1" maximum:"100"`
}

type CreateItemInput struct {
	// IdempotencyKey lets a replayed create (offline-queued PWA write whose
	// original response was lost) return the ORIGINAL item instead of a
	// duplicate. Optional — a request without it always creates.
	IdempotencyKey string `header:"Idempotency-Key" doc:"Client-generated key; a repeated create with the same key returns the original entity instead of creating a duplicate"`
	Body           struct {
		SKU               string     `json:"sku" minLength:"1" maxLength:"255" doc:"Stock Keeping Unit"`
		Name              string     `json:"name" minLength:"1" maxLength:"255" doc:"Item name"`
		Description       *string    `json:"description,omitempty" doc:"Item description"`
		CategoryID        *uuid.UUID `json:"category_id,omitempty" doc:"Category ID"`
		Brand             *string    `json:"brand,omitempty" maxLength:"255" doc:"Brand name"`
		Model             *string    `json:"model,omitempty" maxLength:"255" doc:"Model name or number"`
		ImageURL          *string    `json:"image_url,omitempty" format:"uri" doc:"Image URL"`
		SerialNumber      *string    `json:"serial_number,omitempty" maxLength:"255" doc:"Serial number"`
		Manufacturer      *string    `json:"manufacturer,omitempty" maxLength:"255" doc:"Manufacturer name"`
		Barcode           *string    `json:"barcode,omitempty" maxLength:"255" doc:"Barcode or UPC"`
		IsInsured         *bool      `json:"is_insured,omitempty" doc:"Whether the item is insured"`
		LifetimeWarranty  *bool      `json:"lifetime_warranty,omitempty" doc:"Whether the item has lifetime warranty"`
		WarrantyDetails   *string    `json:"warranty_details,omitempty" doc:"Warranty details"`
		PurchasedFrom     *uuid.UUID `json:"purchased_from,omitempty" doc:"Company ID where purchased from"`
		MinStockLevel     *int       `json:"min_stock_level,omitempty" default:"0" minimum:"0" doc:"Minimum stock level"`
		ShortCode         *string    `json:"short_code,omitempty" minLength:"4" maxLength:"8" pattern:"^[A-Za-z0-9]+$" doc:"Short code for QR labels (alphanumeric; globally unique; auto-generated if empty)"`
		ObsidianVaultPath *string    `json:"obsidian_vault_path,omitempty" doc:"Obsidian vault path"`
		ObsidianNotePath  *string    `json:"obsidian_note_path,omitempty" doc:"Obsidian note path"`
		NeedsReview       *bool      `json:"needs_review,omitempty" doc:"Whether the item needs review"`
	}
}

type CreateItemOutput struct {
	Body ItemResponse
}

type UpdateItemInput struct {
	ID   uuid.UUID `path:"id"`
	Body ItemPatch
}

// ItemPatch is the PATCH /items/{id} body. It is also how an approved member
// update (pendingchange) is decoded, so both paths share Merge's semantics.
type ItemPatch struct {
	Name              *string    `json:"name,omitempty" minLength:"1" maxLength:"255" doc:"Item name"`
	Description       *string    `json:"description,omitempty" doc:"Item description"`
	CategoryID        *uuid.UUID `json:"category_id,omitempty" doc:"Category ID"`
	Brand             *string    `json:"brand,omitempty" maxLength:"255" doc:"Brand name"`
	Model             *string    `json:"model,omitempty" maxLength:"255" doc:"Model name or number"`
	ImageURL          *string    `json:"image_url,omitempty" format:"uri" doc:"Image URL"`
	SerialNumber      *string    `json:"serial_number,omitempty" maxLength:"255" doc:"Serial number"`
	Manufacturer      *string    `json:"manufacturer,omitempty" maxLength:"255" doc:"Manufacturer name"`
	Barcode           *string    `json:"barcode,omitempty" maxLength:"255" doc:"Barcode or UPC"`
	IsInsured         *bool      `json:"is_insured,omitempty" doc:"Whether the item is insured"`
	LifetimeWarranty  *bool      `json:"lifetime_warranty,omitempty" doc:"Whether the item has lifetime warranty"`
	WarrantyDetails   *string    `json:"warranty_details,omitempty" doc:"Warranty details"`
	PurchasedFrom     *uuid.UUID `json:"purchased_from,omitempty" doc:"Company ID where purchased from"`
	MinStockLevel     *int       `json:"min_stock_level,omitempty" minimum:"0" doc:"Minimum stock level"`
	ObsidianVaultPath *string    `json:"obsidian_vault_path,omitempty" doc:"Obsidian vault path"`
	ObsidianNotePath  *string    `json:"obsidian_note_path,omitempty" doc:"Obsidian note path"`
	NeedsReview       *bool      `json:"needs_review,omitempty" doc:"Whether the item needs review"`
}

// Merge builds the full-state UpdateInput by laying the patch over current
// (see the merge semantics documented on updateItem).
func (p ItemPatch) Merge(current *Item) UpdateInput {
	in := UpdateInput{
		Name:              current.Name(),
		Description:       patchString(p.Description, current.Description()),
		CategoryID:        patchOrCurrent(p.CategoryID, current.CategoryID()),
		Brand:             patchString(p.Brand, current.Brand()),
		Model:             patchString(p.Model, current.Model()),
		ImageURL:          patchString(p.ImageURL, current.ImageURL()),
		SerialNumber:      patchString(p.SerialNumber, current.SerialNumber()),
		Manufacturer:      patchString(p.Manufacturer, current.Manufacturer()),
		Barcode:           patchString(p.Barcode, current.Barcode()),
		IsInsured:         patchOrCurrent(p.IsInsured, current.IsInsured()),
		LifetimeWarranty:  patchOrCurrent(p.LifetimeWarranty, current.LifetimeWarranty()),
		WarrantyDetails:   patchString(p.WarrantyDetails, current.WarrantyDetails()),
		PurchasedFrom:     patchOrCurrent(p.PurchasedFrom, current.PurchasedFrom()),
		MinStockLevel:     derefInt(p.MinStockLevel, current.MinStockLevel()),
		ObsidianVaultPath: patchString(p.ObsidianVaultPath, current.ObsidianVaultPath()),
		ObsidianNotePath:  patchString(p.ObsidianNotePath, current.ObsidianNotePath()),
		NeedsReview:       patchOrCurrent(p.NeedsReview, current.NeedsReview()),
	}
	if p.Name != nil {
		in.Name = *p.Name
	}
	return in
}

type UpdateItemOutput struct {
	Body ItemResponse
}

type ItemResponse struct {
	ID                       uuid.UUID  `json:"id"`
	WorkspaceID              uuid.UUID  `json:"workspace_id"`
	SKU                      string     `json:"sku"`
	Name                     string     `json:"name"`
	Description              *string    `json:"description,omitempty"`
	CategoryID               *uuid.UUID `json:"category_id,omitempty"`
	Brand                    *string    `json:"brand,omitempty"`
	Model                    *string    `json:"model,omitempty"`
	ImageURL                 *string    `json:"image_url,omitempty"`
	SerialNumber             *string    `json:"serial_number,omitempty"`
	Manufacturer             *string    `json:"manufacturer,omitempty"`
	Barcode                  *string    `json:"barcode,omitempty"`
	IsInsured                *bool      `json:"is_insured,omitempty"`
	IsArchived               *bool      `json:"is_archived,omitempty"`
	LifetimeWarranty         *bool      `json:"lifetime_warranty,omitempty"`
	NeedsReview              *bool      `json:"needs_review,omitempty"`
	WarrantyDetails          *string    `json:"warranty_details,omitempty"`
	PurchasedFrom            *uuid.UUID `json:"purchased_from,omitempty"`
	MinStockLevel            int        `json:"min_stock_level"`
	ShortCode                string     `json:"short_code"`
	ObsidianVaultPath        *string    `json:"obsidian_vault_path,omitempty"`
	ObsidianNotePath         *string    `json:"obsidian_note_path,omitempty"`
	ObsidianURI              *string    `json:"obsidian_uri,omitempty" doc:"Generated Obsidian deep link URI"`
	PrimaryPhotoThumbnailURL *string    `json:"primary_photo_thumbnail_url,omitempty" doc:"Thumbnail URL of the primary photo (omitted when no primary exists)"`
	PrimaryPhotoURL          *string    `json:"primary_photo_url,omitempty" doc:"Full-size URL of the primary photo (omitted when no primary exists)"`
	CreatedAt                time.Time  `json:"created_at"`
	UpdatedAt                time.Time  `json:"updated_at"`
}

// Label management types

type ItemLabelInput struct {
	ID      uuid.UUID `path:"id"`
	LabelID uuid.UUID `path:"label_id"`
}

type GetItemLabelsOutput struct {
	Body ItemLabelsResponse
}

type ItemLabelsResponse struct {
	LabelIDs []uuid.UUID `json:"label_ids"`
}
