package itemphoto

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"

	"github.com/antti/home-warehouse/go-backend/internal/jobs"
	"github.com/antti/home-warehouse/go-backend/internal/shared"
)

// sanitizeUploadFilename strips any path components from a client-supplied
// filename before it is persisted (zip-slip / path-traversal guard for the
// bulk-download zip and any future consumers of the stored name).
func sanitizeUploadFilename(filename string) string {
	// Normalize Windows separators, then keep only the base name.
	name := filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
	if name == "." || name == ".." || name == "/" {
		return "photo"
	}
	return name
}

// detectImageMimeType sniffs the actual content type of the (already
// image-validated) file so the serve handlers emit the detected format
// rather than echoing the client-supplied Content-Type header.
func detectImageMimeType(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	buf := make([]byte, 512)
	n, err := f.Read(buf)
	if err != nil && n == 0 {
		return ""
	}
	if ct := http.DetectContentType(buf[:n]); strings.HasPrefix(ct, "image/") {
		return ct
	}
	return ""
}

const (
	// MaxFileSize is the maximum allowed photo file size (10MB)
	MaxFileSize = 10 * 1024 * 1024
)

var (
	ErrPhotoNotFound       = errors.New("photo not found")
	ErrInvalidFileType     = errors.New("invalid file type: only JPEG, PNG, and WebP are allowed")
	ErrFileTooLarge        = errors.New("file too large: maximum size is 10MB")
	ErrItemNotFound        = errors.New("item not found")
	ErrInvalidDisplayOrder = errors.New("invalid display order")
)

// Storage defines the interface for file storage operations
type Storage interface {
	Save(ctx context.Context, workspaceID, itemID, filename string, reader io.Reader) (path string, err error)
	Get(ctx context.Context, path string) (io.ReadCloser, error)
	Delete(ctx context.Context, path string) error
	GetURL(ctx context.Context, path string) (string, error)
	Exists(ctx context.Context, path string) (bool, error)
}

// ImageProcessor defines the interface for image processing operations
type ImageProcessor interface {
	GenerateThumbnail(ctx context.Context, sourcePath, destPath string, maxWidth, maxHeight int) error
	GetDimensions(ctx context.Context, path string) (width, height int, err error)
	Validate(ctx context.Context, path string) error
}

// Hasher defines the interface for perceptual hashing operations
type Hasher interface {
	GenerateHash(ctx context.Context, imagePath string) (int64, error)
	CompareHashes(hash1, hash2 int64) (bool, int)
	IsSimilar(hash1, hash2 int64) bool
	GetDistance(hash1, hash2 int64) int
}

// ServiceInterface defines the public interface for item photo operations
type ServiceInterface interface {
	UploadPhoto(ctx context.Context, itemID, workspaceID, userID uuid.UUID, file multipart.File, header *multipart.FileHeader, caption *string) (*ItemPhoto, error)
	ListPhotos(ctx context.Context, itemID, workspaceID uuid.UUID) ([]*ItemPhoto, error)
	GetPhoto(ctx context.Context, id uuid.UUID) (*ItemPhoto, error)
	SetPrimaryPhoto(ctx context.Context, photoID, workspaceID uuid.UUID) error
	UpdateCaption(ctx context.Context, photoID, workspaceID uuid.UUID, caption *string) error
	ReorderPhotos(ctx context.Context, itemID, workspaceID uuid.UUID, photoIDs []uuid.UUID) error
	DeletePhoto(ctx context.Context, id, workspaceID uuid.UUID) error

	// Primary-photo lookups (used by item handlers to decorate ItemResponse)
	GetPrimary(ctx context.Context, itemID, workspaceID uuid.UUID) (*ItemPhoto, error)
	ListPrimaryByItemIDs(ctx context.Context, workspaceID uuid.UUID, itemIDs []uuid.UUID) (map[uuid.UUID]*ItemPhoto, error)

	// Bulk operations
	BulkDeletePhotos(ctx context.Context, itemID, workspaceID uuid.UUID, photoIDs []uuid.UUID) error
	BulkUpdateCaptions(ctx context.Context, workspaceID uuid.UUID, updates []CaptionUpdate) error
	GetPhotosForDownload(ctx context.Context, itemID, workspaceID uuid.UUID) ([]*ItemPhoto, error)
	GetPhotosByIDs(ctx context.Context, photoIDs []uuid.UUID, workspaceID uuid.UUID) ([]*ItemPhoto, error)
	CheckDuplicates(ctx context.Context, workspaceID uuid.UUID, hash int64) ([]DuplicateCandidate, error)
}

// CaptionUpdate represents a caption update for a single photo
type CaptionUpdate struct {
	PhotoID uuid.UUID
	Caption *string
}

// DuplicateCandidate represents a potentially duplicate photo
type DuplicateCandidate struct {
	PhotoID       uuid.UUID
	ItemID        uuid.UUID
	Filename      string
	Distance      int
	SimilarityPct float64
}

// Service implements the item photo business logic
type Service struct {
	repo        Repository
	storage     Storage
	processor   ImageProcessor
	hasher      Hasher
	asynqClient *asynq.Client
	uploadDir   string // Base directory for temporary uploads
}

// NewService creates a new item photo service
func NewService(repo Repository, storage Storage, processor ImageProcessor, uploadDir string) *Service {
	return &Service{
		repo:      repo,
		storage:   storage,
		processor: processor,
		uploadDir: uploadDir,
	}
}

// SetAsynqClient sets the asynq client for background job enqueuing.
// This is optional - if not set, thumbnails will not be generated in background.
func (s *Service) SetAsynqClient(client *asynq.Client) {
	s.asynqClient = client
}

// SetHasher sets the perceptual hasher for duplicate detection.
// This is optional - if not set, duplicate detection will not be available.
func (s *Service) SetHasher(hasher Hasher) {
	s.hasher = hasher
}

// UploadPhoto uploads a new photo for an item
func (s *Service) UploadPhoto(ctx context.Context, itemID, workspaceID, userID uuid.UUID, file multipart.File, header *multipart.FileHeader, caption *string) (*ItemPhoto, error) {
	// Validate file size
	if header.Size > MaxFileSize {
		return nil, ErrFileTooLarge
	}

	// Validate MIME type
	mimeType := header.Header.Get("Content-Type")
	if !isValidMimeType(mimeType) {
		return nil, ErrInvalidFileType
	}

	// Create temporary file for image processing
	tempFile, err := os.CreateTemp(s.uploadDir, "upload-*"+filepath.Ext(header.Filename))
	if err != nil {
		return nil, fmt.Errorf("failed to create temp file: %w", err)
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath) // Clean up temp file

	// Copy uploaded data to temp file
	if _, err := io.Copy(tempFile, file); err != nil {
		tempFile.Close()
		return nil, fmt.Errorf("failed to write temp file: %w", err)
	}
	tempFile.Close()

	// Validate image
	if err := s.processor.Validate(ctx, tempPath); err != nil {
		return nil, fmt.Errorf("invalid image: %w", err)
	}

	// Prefer the detected content type over the client-supplied header
	if detected := detectImageMimeType(tempPath); detected != "" {
		mimeType = detected
	}

	// Get image dimensions
	width, height, err := s.processor.GetDimensions(ctx, tempPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get image dimensions: %w", err)
	}

	// Save original file to storage
	fileReader, err := os.Open(tempPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open temp file: %w", err)
	}
	defer fileReader.Close()

	storagePath, err := s.storage.Save(ctx, workspaceID.String(), itemID.String(), header.Filename, fileReader)
	if err != nil {
		return nil, fmt.Errorf("failed to save file: %w", err)
	}

	// Get file size
	fileInfo, err := os.Stat(tempPath)
	if err != nil {
		s.storage.Delete(ctx, storagePath)
		return nil, fmt.Errorf("failed to get file info: %w", err)
	}

	// Get the next display order (append to end). COUNT instead of loading
	// full photo rows — only the count is needed here.
	existingCount, err := s.repo.CountByItem(ctx, itemID, workspaceID)
	if err != nil {
		s.storage.Delete(ctx, storagePath)
		return nil, fmt.Errorf("failed to count existing photos: %w", err)
	}

	displayOrder := int32(existingCount)
	isPrimary := existingCount == 0 // First photo is primary by default

	// Create photo record with pending thumbnail status
	// ThumbnailPath is empty - thumbnails will be generated asynchronously
	photo := &ItemPhoto{
		ID:              uuid.New(),
		ItemID:          itemID,
		WorkspaceID:     workspaceID,
		Filename:        sanitizeUploadFilename(header.Filename),
		StoragePath:     storagePath,
		ThumbnailPath:   "", // Legacy field - empty for async processing
		FileSize:        fileInfo.Size(),
		MimeType:        mimeType,
		Width:           int32(width),
		Height:          int32(height),
		DisplayOrder:    displayOrder,
		IsPrimary:       isPrimary,
		Caption:         caption,
		UploadedBy:      userID,
		ThumbnailStatus: ThumbnailStatusPending,
	}

	// Validate photo entity
	if err := photo.Validate(); err != nil {
		s.storage.Delete(ctx, storagePath)
		return nil, err
	}

	// Save to database
	createdPhoto, err := s.repo.Create(ctx, photo)
	if err != nil {
		s.storage.Delete(ctx, storagePath)
		return nil, fmt.Errorf("failed to save photo to database: %w", err)
	}

	// Compute the perceptual hash (sync, before temp cleanup) and enqueue async
	// thumbnail generation; both are best-effort and never fail the upload.
	s.generatePerceptualHash(ctx, createdPhoto, tempPath)
	s.enqueueThumbnailJob(createdPhoto, workspaceID, itemID, storagePath)

	return createdPhoto, nil
}

// generatePerceptualHash computes and stores the photo's perceptual hash for
// duplicate detection. Best-effort: failures are logged, not fatal.
func (s *Service) generatePerceptualHash(ctx context.Context, photo *ItemPhoto, tempPath string) {
	if s.hasher == nil {
		return
	}
	hash, err := s.hasher.GenerateHash(ctx, tempPath)
	if err != nil {
		log.Printf("Failed to generate perceptual hash for photo %s: %v", photo.ID, err)
		return
	}
	if err := s.repo.UpdatePerceptualHash(ctx, photo.ID, hash); err != nil {
		log.Printf("Failed to save perceptual hash for photo %s: %v", photo.ID, err)
		return
	}
	photo.PerceptualHash = &hash
}

// enqueueThumbnailJob schedules async thumbnail generation. Best-effort: a
// failure is logged but the photo is still usable, so the upload succeeds.
func (s *Service) enqueueThumbnailJob(photo *ItemPhoto, workspaceID, itemID uuid.UUID, storagePath string) {
	if s.asynqClient == nil {
		return
	}
	task := jobs.NewThumbnailGenerationTask(photo.ID, workspaceID, itemID, storagePath)
	if _, err := s.asynqClient.Enqueue(task); err != nil {
		log.Printf("Failed to enqueue thumbnail job for photo %s: %v", photo.ID, err)
	}
}

// ListPhotos returns all photos for an item
func (s *Service) ListPhotos(ctx context.Context, itemID, workspaceID uuid.UUID) ([]*ItemPhoto, error) {
	photos, err := s.repo.GetByItem(ctx, itemID, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("failed to list photos: %w", err)
	}
	return photos, nil
}

// fetchPhoto loads a photo by ID, translating the repository's generic not-found
// (shared.ErrNotFound, or a nil row) into the domain-level ErrPhotoNotFound the
// handlers map to 404. Without this translation the raw shared.ErrNotFound leaks
// to the handler, which matches only ErrPhotoNotFound and falls through to 500.
func (s *Service) fetchPhoto(ctx context.Context, id uuid.UUID) (*ItemPhoto, error) {
	photo, err := s.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, shared.ErrNotFound) {
			return nil, ErrPhotoNotFound
		}
		return nil, err
	}
	if photo == nil {
		return nil, ErrPhotoNotFound
	}
	return photo, nil
}

// GetPhoto returns a single photo by ID
func (s *Service) GetPhoto(ctx context.Context, id uuid.UUID) (*ItemPhoto, error) {
	return s.fetchPhoto(ctx, id)
}

// SetPrimaryPhoto sets a photo as the primary photo for its item
func (s *Service) SetPrimaryPhoto(ctx context.Context, photoID, workspaceID uuid.UUID) error {
	// Verify photo exists and belongs to workspace
	photo, err := s.fetchPhoto(ctx, photoID)
	if err != nil {
		return err
	}
	if photo.WorkspaceID != workspaceID {
		return ErrPhotoNotFound // 404, not 403: don't reveal it exists elsewhere
	}

	// Set as primary (this will unset all other primary photos for the item)
	if err := s.repo.SetPrimary(ctx, photoID); err != nil {
		return fmt.Errorf("failed to set primary photo: %w", err)
	}

	return nil
}

// UpdateCaption updates the caption of a photo
func (s *Service) UpdateCaption(ctx context.Context, photoID, workspaceID uuid.UUID, caption *string) error {
	// Get existing photo
	photo, err := s.fetchPhoto(ctx, photoID)
	if err != nil {
		return err
	}
	if photo.WorkspaceID != workspaceID {
		return ErrPhotoNotFound // 404, not 403: don't reveal it exists elsewhere
	}

	// Update caption
	photo.Caption = caption

	if err := s.repo.Update(ctx, photo); err != nil {
		return fmt.Errorf("failed to update caption: %w", err)
	}

	return nil
}

// ReorderPhotos updates the display order of photos for an item
func (s *Service) ReorderPhotos(ctx context.Context, itemID, workspaceID uuid.UUID, photoIDs []uuid.UUID) error {
	// Get all photos for the item
	existingPhotos, err := s.repo.GetByItem(ctx, itemID, workspaceID)
	if err != nil {
		return fmt.Errorf("failed to get existing photos: %w", err)
	}

	// Validate that all photo IDs exist and belong to this item
	photoMap := make(map[uuid.UUID]bool)
	for _, photo := range existingPhotos {
		photoMap[photo.ID] = true
	}

	for _, photoID := range photoIDs {
		if !photoMap[photoID] {
			return ErrInvalidDisplayOrder
		}
	}

	// Ensure all photos are included in the reorder
	if len(photoIDs) != len(existingPhotos) {
		return ErrInvalidDisplayOrder
	}

	// Update display order for each photo
	for i, photoID := range photoIDs {
		if err := s.repo.UpdateDisplayOrder(ctx, photoID, int32(i)); err != nil {
			return fmt.Errorf("failed to update display order: %w", err)
		}
	}

	return nil
}

// DeletePhoto deletes a photo and its files from storage
func (s *Service) DeletePhoto(ctx context.Context, id, workspaceID uuid.UUID) error {
	// Get photo to verify it exists and belongs to workspace
	photo, err := s.fetchPhoto(ctx, id)
	if err != nil {
		return err
	}
	if photo.WorkspaceID != workspaceID {
		return ErrPhotoNotFound // 404, not 403: don't reveal it exists elsewhere
	}

	// Delete from database first
	if err := s.repo.Delete(ctx, id); err != nil {
		return fmt.Errorf("failed to delete photo from database: %w", err)
	}

	// Delete files from storage (best effort - don't fail if files are already gone)
	_ = s.storage.Delete(ctx, photo.StoragePath)
	if photo.ThumbnailPath != "" {
		_ = s.storage.Delete(ctx, photo.ThumbnailPath)
	}
	// Delete multi-size thumbnails if they exist
	if photo.ThumbnailSmallPath != nil && *photo.ThumbnailSmallPath != "" {
		_ = s.storage.Delete(ctx, *photo.ThumbnailSmallPath)
	}
	if photo.ThumbnailMediumPath != nil && *photo.ThumbnailMediumPath != "" {
		_ = s.storage.Delete(ctx, *photo.ThumbnailMediumPath)
	}
	if photo.ThumbnailLargePath != nil && *photo.ThumbnailLargePath != "" {
		_ = s.storage.Delete(ctx, *photo.ThumbnailLargePath)
	}

	// If this was the primary photo, set another photo as primary
	if photo.IsPrimary {
		remainingPhotos, err := s.repo.GetByItem(ctx, photo.ItemID, workspaceID)
		if err == nil && len(remainingPhotos) > 0 {
			// Set the first remaining photo as primary
			_ = s.repo.SetPrimary(ctx, remainingPhotos[0].ID)
		}
	}

	return nil
}

// GetPrimary returns the primary photo for an item, or nil if no primary exists.
// A missing primary is NOT an error — the list handler uses this to decorate
// ItemResponse.PrimaryPhotoThumbnailURL, and absence is expected for items that
// haven't had any photos uploaded yet.
func (s *Service) GetPrimary(ctx context.Context, itemID, workspaceID uuid.UUID) (*ItemPhoto, error) {
	photo, err := s.repo.GetPrimary(ctx, itemID, workspaceID)
	if err != nil {
		// Treat "no primary photo" as nil, not an error. The postgres repo returns
		// shared.ErrNotFound for pgx.ErrNoRows; ErrPhotoNotFound is the domain
		// equivalent. Either means "no primary photo exists for this item".
		if errors.Is(err, ErrPhotoNotFound) || errors.Is(err, shared.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return photo, nil
}

// ListPrimaryByItemIDs fetches primary photos for a batch of items in one query.
// Items without a primary photo are absent from the returned map; callers should
// treat a missing key as "no primary photo for that item" (not an error).
func (s *Service) ListPrimaryByItemIDs(ctx context.Context, workspaceID uuid.UUID, itemIDs []uuid.UUID) (map[uuid.UUID]*ItemPhoto, error) {
	if len(itemIDs) == 0 {
		return map[uuid.UUID]*ItemPhoto{}, nil
	}
	return s.repo.ListPrimaryByItemIDs(ctx, workspaceID, itemIDs)
}

// isValidMimeType checks if a MIME type is allowed
func isValidMimeType(mimeType string) bool {
	for _, allowed := range AllowedMimeTypes {
		if mimeType == allowed {
			return true
		}
	}
	return false
}

// BulkDeletePhotos deletes multiple photos for an item
func (s *Service) BulkDeletePhotos(ctx context.Context, itemID, workspaceID uuid.UUID, photoIDs []uuid.UUID) error {
	if len(photoIDs) == 0 {
		return nil
	}

	// Get photos to verify ownership and get storage paths
	photos, err := s.repo.GetByIDs(ctx, photoIDs, workspaceID)
	if err != nil {
		return fmt.Errorf("failed to get photos: %w", err)
	}

	// Verify all photos belong to the specified item
	for _, photo := range photos {
		if photo.ItemID != itemID {
			return fmt.Errorf("photo %s does not belong to item %s", photo.ID, itemID)
		}
	}

	// Delete from database first
	if err := s.repo.BulkDelete(ctx, photoIDs, workspaceID); err != nil {
		return fmt.Errorf("failed to delete photos from database: %w", err)
	}

	// Delete files from storage (best effort - don't fail if files are already gone)
	for _, photo := range photos {
		s.deletePhotoFiles(ctx, photo)
	}

	// If a primary photo was deleted, promote a remaining one.
	s.reassignPrimaryIfNeeded(ctx, itemID, workspaceID)

	return nil
}

// deletePhotoFiles best-effort removes a photo's original and every thumbnail
// variant from storage; missing files are ignored.
func (s *Service) deletePhotoFiles(ctx context.Context, photo *ItemPhoto) {
	_ = s.storage.Delete(ctx, photo.StoragePath)
	if photo.ThumbnailPath != "" {
		_ = s.storage.Delete(ctx, photo.ThumbnailPath)
	}
	for _, p := range []*string{photo.ThumbnailSmallPath, photo.ThumbnailMediumPath, photo.ThumbnailLargePath} {
		if p != nil && *p != "" {
			_ = s.storage.Delete(ctx, *p)
		}
	}
}

// reassignPrimaryIfNeeded promotes the first remaining photo to primary when a
// delete left the item with photos but none flagged primary. Best-effort.
func (s *Service) reassignPrimaryIfNeeded(ctx context.Context, itemID, workspaceID uuid.UUID) {
	remainingPhotos, err := s.repo.GetByItem(ctx, itemID, workspaceID)
	if err != nil || len(remainingPhotos) == 0 {
		return
	}
	for _, p := range remainingPhotos {
		if p.IsPrimary {
			return
		}
	}
	_ = s.repo.SetPrimary(ctx, remainingPhotos[0].ID)
}

// BulkUpdateCaptions updates captions for multiple photos
func (s *Service) BulkUpdateCaptions(ctx context.Context, workspaceID uuid.UUID, updates []CaptionUpdate) error {
	if len(updates) == 0 {
		return nil
	}

	// Update each caption
	for _, update := range updates {
		if err := s.repo.UpdateCaption(ctx, update.PhotoID, workspaceID, update.Caption); err != nil {
			return fmt.Errorf("failed to update caption for photo %s: %w", update.PhotoID, err)
		}
	}

	return nil
}

// GetPhotosForDownload returns all photos for an item with full metadata for zip download
func (s *Service) GetPhotosForDownload(ctx context.Context, itemID, workspaceID uuid.UUID) ([]*ItemPhoto, error) {
	return s.repo.GetByItem(ctx, itemID, workspaceID)
}

// GetPhotosByIDs returns photos by their IDs with workspace verification
func (s *Service) GetPhotosByIDs(ctx context.Context, photoIDs []uuid.UUID, workspaceID uuid.UUID) ([]*ItemPhoto, error) {
	return s.repo.GetByIDs(ctx, photoIDs, workspaceID)
}

// CheckDuplicates finds photos with similar perceptual hashes
func (s *Service) CheckDuplicates(ctx context.Context, workspaceID uuid.UUID, hash int64) ([]DuplicateCandidate, error) {
	if s.hasher == nil {
		return nil, nil
	}

	// Get all photos with hashes in the workspace
	photos, err := s.repo.GetPhotosWithHashes(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("failed to get photos: %w", err)
	}

	var candidates []DuplicateCandidate
	for _, photo := range photos {
		if photo.PerceptualHash == nil {
			continue
		}

		similar, distance := s.hasher.CompareHashes(hash, *photo.PerceptualHash)
		if similar {
			// Calculate similarity percentage (0 distance = 100%, threshold distance = 0%)
			// Using 10 as max threshold for percentage calculation
			similarityPct := 100.0 - (float64(distance) / 10.0 * 100.0)
			if similarityPct < 0 {
				similarityPct = 0
			}

			candidates = append(candidates, DuplicateCandidate{
				PhotoID:       photo.ID,
				ItemID:        photo.ItemID,
				Filename:      photo.Filename,
				Distance:      distance,
				SimilarityPct: similarityPct,
			})
		}
	}

	// Sort by distance (most similar first)
	for i := 0; i < len(candidates); i++ {
		for j := i + 1; j < len(candidates); j++ {
			if candidates[j].Distance < candidates[i].Distance {
				candidates[i], candidates[j] = candidates[j], candidates[i]
			}
		}
	}

	return candidates, nil
}
