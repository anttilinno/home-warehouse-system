package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antti/home-warehouse/go-backend/internal/api/health"
	appMiddleware "github.com/antti/home-warehouse/go-backend/internal/api/middleware"
	"github.com/antti/home-warehouse/go-backend/internal/config"
	"github.com/antti/home-warehouse/go-backend/internal/domain/analytics"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/authelia"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/member"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/notification"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/oauth"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/passwordreset"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/pushsubscription"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/session"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/user"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/workspace"
	"github.com/antti/home-warehouse/go-backend/internal/domain/barcode"
	"github.com/antti/home-warehouse/go-backend/internal/domain/batch"
	"github.com/antti/home-warehouse/go-backend/internal/domain/events"
	"github.com/antti/home-warehouse/go-backend/internal/domain/importexport"
	"github.com/antti/home-warehouse/go-backend/internal/domain/paperless"
	"github.com/antti/home-warehouse/go-backend/internal/domain/shortlink"
	"github.com/antti/home-warehouse/go-backend/internal/domain/sync"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/activity"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/attachment"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/borrower"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/category"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/company"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/container"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/declutter"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/deleted"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/favorite"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/idempotency"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/importjob"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/inventory"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/item"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/itemphoto"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/label"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/loan"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/location"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/locationphoto"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/maintenance"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/movement"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/pendingchange"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/repairattachment"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/repairlog"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/repairphoto"
	"github.com/antti/home-warehouse/go-backend/internal/domain/warehouse/wishlist"
	"github.com/antti/home-warehouse/go-backend/internal/infra/email"
	infraEvents "github.com/antti/home-warehouse/go-backend/internal/infra/events"
	"github.com/antti/home-warehouse/go-backend/internal/infra/imageprocessor"
	infrapaperless "github.com/antti/home-warehouse/go-backend/internal/infra/paperless"
	"github.com/antti/home-warehouse/go-backend/internal/infra/postgres"
	"github.com/antti/home-warehouse/go-backend/internal/infra/queries"
	"github.com/antti/home-warehouse/go-backend/internal/infra/queue"
	"github.com/antti/home-warehouse/go-backend/internal/infra/storage"
	"github.com/antti/home-warehouse/go-backend/internal/infra/webpush"
	"github.com/antti/home-warehouse/go-backend/internal/shared"
	"github.com/antti/home-warehouse/go-backend/internal/shared/crypto"
	"github.com/antti/home-warehouse/go-backend/internal/shared/jwt"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

const apiTitle = "Home Warehouse API"

// sessionResolverAdapter adapts *session.Service to the
// appMiddleware.SessionResolver interface. The middleware package cannot
// import the session package (session/handler.go already imports middleware),
// so it declares a minimal interface returning appMiddleware.IdentifiedSession;
// this adapter bridges *session.Session (which satisfies that interface via
// its ID() method) to it.
type sessionResolverAdapter struct {
	svc *session.Service
}

func (a sessionResolverAdapter) FindByTokenHash(ctx context.Context, tokenHash string) (appMiddleware.IdentifiedSession, error) {
	sess, err := a.svc.FindByTokenHash(ctx, tokenHash)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		// Avoid handing back a typed-nil that reads as non-nil through the interface.
		return nil, nil
	}
	return sess, nil
}

// memberUserFinder adapts the user service to the member.UserFinder port,
// resolving an email to an existing user id and mapping a not-found user to
// member.ErrUserNotRegistered (which the member handler maps to a 404).
type memberUserFinder struct {
	users *user.Service
}

func (f memberUserFinder) FindUserIDByEmail(ctx context.Context, email string) (uuid.UUID, error) {
	u, err := f.users.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, user.ErrUserNotFound) || errors.Is(err, shared.ErrNotFound) {
			return uuid.Nil, member.ErrUserNotRegistered
		}
		return uuid.Nil, err
	}
	if u == nil {
		return uuid.Nil, member.ErrUserNotRegistered
	}
	return u.ID(), nil
}

// NewRouter creates and configures the main router.
func NewRouter(pool *pgxpool.Pool, cfg *config.Config) chi.Router {
	r := chi.NewRouter()

	// Create structured logger
	logger := appMiddleware.NewLogger(cfg.DebugMode)

	// Global middleware
	r.Use(middleware.RequestID) // Must be first to generate request IDs
	// RealIP rewrites RemoteAddr from True-Client-IP / X-Real-IP / X-Forwarded-For
	// (leftmost), trusting whichever it finds — it does NOT validate the peer.
	// The auth rate limiter keys on RemoteAddr, so those headers are a trust
	// boundary and the INGRESS is what enforces it: docker/angie/proxy_params.conf
	// overwrites X-Forwarded-For with the real peer and clears True-Client-IP,
	// so a client cannot supply any of them. Change either side and they must
	// change together, or the limiter becomes bypassable by rotating a header.
	//
	// Upstream deprecated RealIP in chi v5.3.0 (GHSA-3fxj-6jh8-hvhx and friends)
	// in favour of ClientIPFromXFFTrustedProxies + GetClientIP, which move the
	// trust decision into the app via a proxy allowlist. Worth migrating to if a
	// second proxy hop is ever introduced — the ingress guarantee above is what
	// makes the deprecated call safe here, and it only holds for one hop.
	r.Use(middleware.RealIP)
	r.Use(appMiddleware.StructuredLogger(logger)) // Structured logging with user context
	r.Use(middleware.Recoverer)
	r.Use(appMiddleware.TimeoutWithSkip(60*time.Second, "/sse"))
	r.Use(appMiddleware.SecurityHeaders)
	r.Use(appMiddleware.MaxBodySize(cfg.MaxBodyBytes))
	r.Use(appMiddleware.CORS)
	r.Use(appMiddleware.CSRFProtect)

	// Configure the Secure flag on auth cookies from the single production
	// signal in config (replaces the previous per-package env checks).
	user.SetSecureCookies(cfg.SecureCookies())

	// Create JWT service
	jwtService := jwt.NewService(cfg.JWTSecret, cfg.JWTExpirationHours)

	// Create event broadcaster for SSE
	broadcaster := infraEvents.NewBroadcaster()

	// Initialize Redis for background jobs (single source of truth: config's
	// RedisURL, which already defaults REDIS_URL to redis://localhost:6379/0).
	redisOpts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		log.Fatalf("failed to parse Redis URL: %v", err)
	}
	redisClient := redis.NewClient(redisOpts)
	importQueue := queue.NewQueue(redisClient, "imports")

	// Create asynq client for background job enqueuing (thumbnails, etc.)
	asynqClient := asynq.NewClient(asynq.RedisClientOpt{Addr: redisOpts.Addr, Password: redisOpts.Password, DB: redisOpts.DB})

	// Create Huma API with OpenAPI configuration
	humaAPIConfig := huma.DefaultConfig(apiTitle, "1.0.0")
	humaAPIConfig.Info.Description = "Go backend for Home Warehouse System - a comprehensive inventory management solution for home and small business use. Features include item tracking, location management, loan tracking, and PWA offline support."
	humaAPIConfig.Info.Contact = &huma.Contact{
		Name:  "Home Warehouse Team",
		Email: "support@example.com",
	}
	humaAPIConfig.Info.License = &huma.License{
		Name: "MIT",
		URL:  "https://opensource.org/licenses/MIT",
	}
	// Configure servers for OpenAPI spec
	humaAPIConfig.Servers = []*huma.Server{
		{URL: "http://localhost:8080", Description: "Local development server"},
	}
	// DocsPath defaults to /docs which shows the Scalar UI
	// OpenAPI JSON is available at /openapi.json by default
	api := humachi.New(r, humaAPIConfig)

	// Health check endpoint
	healthHandler := health.NewHandler(pool)
	huma.Get(api, "/health", healthHandler.Health)

	// Register additional documentation routes (Redoc UI)
	RegisterDocsRoutes(r)

	// Initialize transaction manager
	txManager := postgres.NewTxManager(pool)

	// Initialize repositories
	// Auth repositories
	userRepo := postgres.NewUserRepository(pool)
	workspaceRepo := postgres.NewWorkspaceRepository(pool)
	memberRepo := postgres.NewMemberRepository(pool)
	notificationRepo := postgres.NewNotificationRepository(pool)
	pushSubscriptionRepo := postgres.NewPushSubscriptionRepository(pool)
	// Phase 1 repositories
	categoryRepo := postgres.NewCategoryRepository(pool)
	locationRepo := postgres.NewLocationRepository(pool)
	containerRepo := postgres.NewContainerRepository(pool)
	idempotencyRepo := postgres.NewIdempotencyRepository(pool)
	// Phase 2 repositories
	companyRepo := postgres.NewCompanyRepository(pool)
	labelRepo := postgres.NewLabelRepository(pool)
	// Phase 3 repositories
	itemRepo := postgres.NewItemRepository(pool)
	itemPhotoRepo := postgres.NewItemPhotoRepository(pool, txManager)
	inventoryRepo := postgres.NewInventoryRepository(pool)
	// Phase 4 repositories
	borrowerRepo := postgres.NewBorrowerRepository(pool)
	loanRepo := postgres.NewLoanRepository(pool)
	repairLogRepo := postgres.NewRepairLogRepository(pool)
	maintenanceRepo := postgres.NewMaintenanceRepository(pool)
	wishlistRepo := postgres.NewWishlistRepository(pool)
	// Phase 5 repositories
	fileRepo := postgres.NewFileRepository(pool)
	attachmentRepo := postgres.NewAttachmentRepository(pool)
	activityRepo := postgres.NewActivityRepository(pool)
	deletedRepo := postgres.NewDeletedRepository(pool)
	favoriteRepo := postgres.NewFavoriteRepository(pool)
	movementRepo := postgres.NewMovementRepository(pool)
	analyticsRepo := postgres.NewAnalyticsRepository(pool)
	importExportRepo := postgres.NewImportExportRepository(pool)
	syncRepo := postgres.NewSyncRepository(pool)
	importJobRepo := postgres.NewImportJobRepository(pool)
	pendingChangeRepo := postgres.NewPendingChangeRepository(pool)
	repairAttachmentRepo := postgres.NewRepairAttachmentRepository(pool)
	repairPhotoRepo := postgres.NewRepairPhotoRepository(pool)
	declutterRepo := postgres.NewDeclutterRepository(pool)

	// Initialize web push sender (optional - only if VAPID keys are configured)
	var pushSender *webpush.Sender
	var vapidPublicKey string // exposed via /push/status only when sending works
	if cfg.VAPIDPublicKey != "" && cfg.VAPIDPrivateKey != "" {
		vapidPublicKey = cfg.VAPIDPublicKey
		pushSender = webpush.NewSender(
			cfg.VAPIDPublicKey,
			cfg.VAPIDPrivateKey,
			cfg.VAPIDSubscriber,
			pushSubscriptionRepo,
		)
		log.Println("Web push notifications enabled")
	} else {
		log.Println("Web push notifications disabled (VAPID keys not configured)")
	}

	// Initialize session repository
	sessionRepo := postgres.NewSessionRepository(pool)

	// Initialize services
	// Auth services
	userSvc := user.NewService(userRepo)
	sessionSvc := session.NewService(sessionRepo)
	workspaceSvc := workspace.NewService(workspaceRepo, memberRepo)
	memberSvc := member.NewService(memberRepo, memberUserFinder{users: userSvc})
	notificationSvc := notification.NewService(notificationRepo)
	pushSubscriptionSvc := pushsubscription.NewService(pushSubscriptionRepo)
	// Phase 1 services
	categorySvc := category.NewService(categoryRepo)
	locationSvc := location.NewService(locationRepo)
	containerSvc := container.NewService(containerRepo, locationRepo)
	// Phase 2 services
	companySvc := company.NewService(companyRepo)
	labelSvc := label.NewService(labelRepo)
	// Phase 3 services
	itemSvc := item.NewService(itemRepo, categoryRepo)

	// Offline-first PWA: dedup replayed CREATE requests (Idempotency-Key
	// header) so a lost-response retry returns the original entity instead
	// of a duplicate. item/container/location CREATE only (see
	// internal/domain/warehouse/idempotency).
	locationSvc.SetIdempotencyStore(idempotencyRepo)
	containerSvc.SetIdempotencyStore(idempotencyRepo)
	itemSvc.SetIdempotencyStore(idempotencyRepo)

	// Initialize storage and image processor for item photos
	uploadDir := getUploadDir()
	photoStorageDir := getPhotoStorageDir()
	photoStorage, err := storage.NewLocalStorage(photoStorageDir)
	if err != nil {
		log.Fatalf("failed to initialize photo storage: %v", err)
	}
	imageProcessor := imageprocessor.NewProcessor(imageprocessor.DefaultConfig())
	imageHasher := imageprocessor.NewHasher() // Perceptual hasher for duplicate detection
	itemPhotoSvc := itemphoto.NewService(itemPhotoRepo, photoStorage, imageProcessor, uploadDir)
	itemPhotoSvc.SetAsynqClient(asynqClient) // Enable async thumbnail generation
	itemPhotoSvc.SetHasher(imageHasher)      // Enable duplicate detection
	// Phase 5 services (movement service created before inventory to allow dependency)
	movementSvc := movement.NewService(movementRepo)
	inventorySvc := inventory.NewService(inventoryRepo, movementSvc, itemRepo, locationRepo, containerRepo)
	// Offline-first PWA C-create: inventory (stock) CREATE also dedupes on the
	// Idempotency-Key so a replayed offline create returns the original entry
	// (see idempotency package; wired here because inventorySvc is constructed
	// after the item/container/location block above).
	inventorySvc.SetIdempotencyStore(idempotencyRepo)
	// Phase 4 services
	borrowerSvc := borrower.NewService(borrowerRepo)
	loanSvc := loan.NewService(loanRepo, inventoryRepo, txManager)
	repairLogSvc := repairlog.NewService(repairLogRepo, inventoryRepo)
	maintenanceSvc := maintenance.NewService(maintenanceRepo, inventoryRepo, txManager)
	wishlistSvc := wishlist.NewService(wishlistRepo, categoryRepo, itemRepo)
	for _, svc := range []interface{ SetIdempotencyStore(idempotency.Store) }{
		categorySvc, labelSvc, borrowerSvc, loanSvc, maintenanceSvc, wishlistSvc,
	} {
		svc.SetIdempotencyStore(idempotencyRepo)
	}
	// Paperless-ngx DMS integration (read-only client + per-workspace settings).
	// Encryptor is nil when PAPERLESS_TOKEN_KEY is unset; token writes then fail
	// rather than storing plaintext.
	paperlessRepo := postgres.NewPaperlessSettingsRepository(pool)
	var paperlessEncryptor *crypto.Encryptor
	if cfg.PaperlessTokenKey != "" {
		enc, err := crypto.NewEncryptor(cfg.PaperlessTokenKey)
		if err != nil {
			logger.Error("paperless token encryptor init failed; token storage disabled", "error", err)
		} else {
			paperlessEncryptor = enc
		}
	}
	paperlessSvc := paperless.NewService(paperlessRepo, infrapaperless.NewClient(), paperlessEncryptor)
	repairPhotoSvc := repairphoto.NewService(repairPhotoRepo, photoStorage, imageProcessor, uploadDir)
	repairAttachmentSvc := repairattachment.NewService(repairAttachmentRepo, fileRepo)
	// Declutter service
	declutterSvc := declutter.NewService(declutterRepo)
	// Phase 5 services (continued)
	// Attachment service is storage-backed (14b-02): real bytes are persisted
	// on multipart upload. Reuse the existing photoStorage instance (same
	// upload dir, no new env var — CONTEXT OQ5).
	attachmentSvc := attachment.NewService(fileRepo, attachmentRepo, photoStorage)
	// Location photos: own link repo, but the attachment service supplies the
	// files plumbing (UploadFileBytes/GetFile) and photoStorage the bytes.
	locationPhotoSvc := locationphoto.NewService(
		postgres.NewLocationPhotoRepository(pool), attachmentSvc, photoStorage,
	)
	activitySvc := activity.NewService(activityRepo)
	// Every entity SSE publish also writes an activity_log row (single chokepoint).
	broadcaster.SetTap(activity.NewEventTap(activitySvc, logger))
	deletedSvc := deleted.NewService(deletedRepo)
	favoriteSvc := favorite.NewService(favoriteRepo)
	// Analytics service
	analyticsSvc := analytics.NewService(analyticsRepo)
	// Import/Export and Sync services
	importExportSvc := importexport.NewService(importExportRepo)
	workspaceBackupSvc := importexport.NewWorkspaceBackupService(queries.New(pool))
	syncSvc := sync.NewService(syncRepo)
	// Barcode service
	barcodeSvc := barcode.NewService()
	// Batch service (for PWA offline sync)
	batchSvc := batch.NewService(itemSvc, locationSvc, containerSvc, inventorySvc, categorySvc, labelSvc, companySvc)
	// Pending change service (for approval workflow)
	pendingChangeSvc := pendingchange.NewService(
		pendingChangeRepo,
		memberRepo,
		userRepo,
		txManager,
		broadcaster,
	)
	// Enable push notifications for approval workflow if configured
	if pushSender != nil {
		pendingChangeSvc.SetPushSender(pushSender)
	}

	// Initialize OAuth service and handler
	oauthRepo := postgres.NewOAuthRepository(pool)
	wsCreator := &workspaceCreatorAdapter{workspaceSvc: workspaceSvc}
	oauthSvc := oauth.NewService(oauthRepo, userSvc, wsCreator)
	redisAdapter := &oauthRedisAdapter{client: redisClient}
	oauthHandler := oauth.NewHandler(oauthSvc, jwtService, sessionSvc, redisAdapter, cfg)

	// Create handlers with dependencies
	userHandler := user.NewHandler(userSvc, jwtService, workspaceSvc)
	// Configure avatar storage for user handler
	avatarStorageAdapter := user.NewAvatarStorageAdapter(photoStorage)
	userHandler.SetAvatarStorage(avatarStorageAdapter)
	userHandler.SetImageProcessor(imageProcessor)
	userHandler.SetUploadDir(uploadDir)
	// Configure session service for session tracking
	userHandler.SetSessionService(sessionSvc)

	// Create session handler
	sessionHandler := session.NewHandler(sessionSvc)
	analyticsHandler := analytics.NewHandler(analyticsSvc)
	importExportHandler := importexport.NewHandler(importExportSvc, workspaceBackupSvc)
	syncHandler := sync.NewHandler(syncSvc)

	// Forgot / reset password. Without RESEND_API_KEY the link goes to the
	// log (DEBUG only) so the request never fails on missing mail config.
	var mailer passwordreset.Mailer = email.LogSender{Debug: cfg.DebugMode}
	if cfg.ResendAPIKey != "" {
		mailer = email.NewResendSender(cfg.ResendAPIKey, cfg.EmailFromName, cfg.EmailFromAddress)
	}
	passwordResetHandler := passwordreset.NewHandler(passwordreset.NewService(
		postgres.NewPasswordResetRepository(pool), userRepo, sessionSvc, mailer, cfg.AppURL))

	// Rate limiter for auth endpoints (20 requests per minute per IP)
	authRateLimiter := appMiddleware.NewRateLimiter(20, time.Minute)

	// Register public routes with rate limiting for auth endpoints
	r.Group(func(r chi.Router) {
		r.Use(appMiddleware.RateLimit(authRateLimiter))
		rateLimitedConfig := huma.DefaultConfig(apiTitle, "1.0.0")
		rateLimitedConfig.DocsPath = ""
		rateLimitedConfig.OpenAPIPath = ""
		rateLimitedAPI := humachi.New(r, rateLimitedConfig)
		userHandler.RegisterPublicRoutes(rateLimitedAPI)
		passwordResetHandler.RegisterPublicRoutes(rateLimitedAPI)
	})

	// OAuth initiate (public, no rate limit -- just redirects)
	r.Get("/auth/oauth/{provider}", oauthHandler.Initiate)

	// OAuth callback (public, rate-limited at 10/min per IP)
	r.Group(func(r chi.Router) {
		oauthCallbackRL := appMiddleware.NewRateLimiter(10, time.Minute)
		r.Use(appMiddleware.RateLimit(oauthCallbackRL))
		r.Get("/auth/oauth/{provider}/callback", oauthHandler.Callback)
	})

	// OAuth exchange (public, rate-limited with auth rate limiter)
	r.Group(func(r chi.Router) {
		r.Use(appMiddleware.RateLimit(authRateLimiter))
		oauthExchangeConfig := huma.DefaultConfig(apiTitle, "1.0.0")
		oauthExchangeConfig.DocsPath = ""
		oauthExchangeConfig.OpenAPIPath = ""
		oauthExchangeAPI := humachi.New(r, oauthExchangeConfig)
		huma.Post(oauthExchangeAPI, "/auth/oauth/exchange", oauthHandler.ExchangeCode)
	})

	// Authelia trusted-header auth (reverse-proxy forward-auth SSO).
	// Only mounted when explicitly enabled; the route trusts Remote-* identity
	// headers gated by an ingress-injected shared secret (see authelia.Handler).
	if cfg.AutheliaEnabled {
		autheliaSvc := authelia.NewService(userSvc, wsCreator)
		autheliaHandler := authelia.NewHandler(autheliaSvc, jwtService, sessionSvc, redisAdapter, cfg)
		r.Group(func(r chi.Router) {
			r.Use(appMiddleware.RateLimit(authRateLimiter))
			// Browser-facing SSO button entry point: resolves the trusted
			// headers and redirects through the one-time-code exchange.
			r.Get("/auth/authelia/login", autheliaHandler.LoginRedirect)
			// Trusted-header exchange for programmatic callers (JSON response).
			autheliaConfig := huma.DefaultConfig(apiTitle, "1.0.0")
			autheliaConfig.DocsPath = ""
			autheliaConfig.OpenAPIPath = ""
			autheliaAPI := humachi.New(r, autheliaConfig)
			huma.Post(autheliaAPI, "/auth/authelia/login", autheliaHandler.Login)
		})
	}

	// Register barcode lookup (public, no auth required)
	barcode.RegisterRoutes(api, barcodeSvc)

	// QR shortlink redirect (s.go/{code} -> Angie rewrites to /r/{code}).
	// Registered at the TOP-LEVEL chi router, OFF the /api workspace tree and
	// NOT behind appMiddleware.JWTAuth: the handler reads the access_token
	// cookie inline and redirects browsers to login on auth failure (a JSON 401
	// is wrong for a phone scan). Reuses jwtService + workspaceSvc + pool.
	shortlinkRepo := postgres.NewShortlinkRepository(pool)
	shortlinkHandler := shortlink.NewHandler(shortlinkRepo, jwtService, workspaceSvc)
	r.Get("/r/{code}", shortlinkHandler.Redirect)

	// Protected routes
	r.Group(func(r chi.Router) {
		r.Use(appMiddleware.JWTAuth(jwtService))
		// Resolve the current server-side session from the refresh_token cookie
		// so is_current and revoke-all-others work (AUTH-07). Best-effort:
		// cookieless callers (SSE, Bearer-only) still authenticate via JWTAuth.
		r.Use(appMiddleware.CurrentSession(sessionResolverAdapter{sessionSvc}))

		// Create protected API config without docs (docs are already registered publicly)
		protectedConfig := huma.DefaultConfig(apiTitle, "1.0.0")
		protectedConfig.DocsPath = ""
		protectedConfig.OpenAPIPath = ""
		protectedAPI := humachi.New(r, protectedConfig)

		// Register protected user routes
		userHandler.RegisterProtectedRoutes(protectedAPI)

		// Register OAuth account management routes (JWT-protected)
		huma.Get(protectedAPI, "/auth/oauth/accounts", oauthHandler.ListAccounts)
		huma.Delete(protectedAPI, "/auth/oauth/accounts/{provider}", oauthHandler.UnlinkAccount)

		// Register session routes
		sessionHandler.RegisterRoutes(protectedAPI)

		// Register avatar routes (uses Chi directly for multipart handling)
		userHandler.RegisterAvatarRoutes(r)

		// Register admin routes (requires superuser check in handler)
		userHandler.RegisterAdminRoutes(protectedAPI)

		// Register workspace management routes (user-level)
		workspace.RegisterRoutes(protectedAPI, workspaceSvc)

		// Register notification routes (user-level)
		notification.RegisterRoutes(protectedAPI, notificationSvc)

		// Register push subscription routes (user-level)
		pushsubscription.RegisterRoutes(protectedAPI, pushSubscriptionSvc, vapidPublicKey)

		// Workspace-scoped routes
		r.Route("/workspaces/{workspace_id}", func(r chi.Router) {
			// Approving a pending change replays the member's stored request
			// through this sub-router (see pendingchange.Service.ApproveChange).
			pendingChangeSvc.SetReplayHandler(r)

			r.Use(appMiddleware.Workspace(appMiddleware.NewMemberAdapter(memberRepo)))

			// Deny viewers (read-only role) any state-changing request. Must run
			// after Workspace (sets the role) and before ApprovalMiddleware so a
			// viewer write is rejected outright, never queued for approval.
			r.Use(appMiddleware.ViewerReadOnly())

			// Apply approval middleware to intercept member operations
			// This must come after Workspace middleware (which sets the role in context)
			pendingChangeAdapter := pendingchange.NewMiddlewareAdapter(pendingChangeSvc)
			r.Use(appMiddleware.ApprovalMiddleware(pendingChangeAdapter))

			// Register SSE endpoint (uses Chi directly, not Huma)
			eventsHandler := events.NewHandler(broadcaster)
			eventsHandler.RegisterRoutes(r)

			// Create workspace API config without docs
			wsConfig := huma.DefaultConfig(apiTitle, "1.0.0")
			wsConfig.DocsPath = ""
			wsConfig.OpenAPIPath = ""
			wsAPI := humachi.New(r, wsConfig)

			// Register single-workspace routes (get, update, delete on "/")
			workspace.RegisterWorkspaceScopedRoutes(wsAPI, workspaceSvc)

			// Register workspace member routes (auth domain)
			member.RegisterRoutes(wsAPI, memberSvc)

			// Register Phase 1 domain routes (hierarchical data)
			category.RegisterRoutes(wsAPI, categorySvc, broadcaster)
			location.RegisterRoutes(wsAPI, locationSvc, broadcaster)
			container.RegisterRoutes(wsAPI, containerSvc, broadcaster)

			// JSON sibling of /r/{code}: resolve a scanned short code to its
			// owning entity inside THIS workspace (scan lookup + code-conflict
			// links). Shares the registry resolver with the redirect handler.
			shortlink.RegisterRoutes(wsAPI, shortlinkRepo)

			// Register Phase 2 domain routes (supporting data)
			company.RegisterRoutes(wsAPI, companySvc, broadcaster)
			label.RegisterRoutes(wsAPI, labelSvc, broadcaster)

			// Item photo URL generator — shared by itemphoto routes AND item handler
			// (the latter uses it to emit primary_photo_thumbnail_url on ItemResponse).
			photoURLGenerator := func(workspaceID, itemID, photoID uuid.UUID, isThumbnail bool) string {
				if isThumbnail {
					return fmt.Sprintf("%s/workspaces/%s/items/%s/photos/%s/thumbnail",
						cfg.BackendURL, workspaceID, itemID, photoID)
				}
				return fmt.Sprintf("%s/workspaces/%s/items/%s/photos/%s",
					cfg.BackendURL, workspaceID, itemID, photoID)
			}

			// Register Phase 3 domain routes (core inventory)
			// Item handler takes the itemphoto service to decorate ItemResponse with
			// a primary photo thumbnail URL in list/detail endpoints (61-01).
			item.RegisterRoutes(wsAPI, itemSvc, broadcaster, itemPhotoSvc, photoURLGenerator)
			inventory.RegisterRoutes(wsAPI, inventorySvc, broadcaster)

			// Register item photo routes
			itemphoto.RegisterRoutes(wsAPI, itemPhotoSvc, broadcaster, photoURLGenerator)

			// Register photo upload and serve handlers (use Chi directly for multipart)
			storageGetter := &photoStorageGetter{storage: photoStorage}
			itemphoto.RegisterUploadHandler(r, itemPhotoSvc, broadcaster, photoURLGenerator)
			itemphoto.RegisterServeHandler(r, itemPhotoSvc, storageGetter)
			itemphoto.RegisterBulkHandler(r, itemPhotoSvc, storageGetter, imageHasher, broadcaster, photoURLGenerator)

			// Attachment byte upload + serve (14b-02) — Chi multipart, alongside
			// the huma JSON metadata routes registered below. Distinct /file
			// suffixes avoid a huma route collision at boot.
			attachment.RegisterUploadHandler(r, attachmentSvc, broadcaster)
			attachment.RegisterServeHandler(r, attachmentSvc, photoStorage)

			// Location photos (migration 010): the link rows live in their own
			// table, but the bytes reuse the attachment service's files
			// plumbing, so there is no third copy of upload/checksum/storage.
			locationphoto.RegisterUploadHandler(r, locationPhotoSvc)
			locationphoto.RegisterServeHandler(r, locationPhotoSvc)
			locationphoto.RegisterRoutes(wsAPI, locationPhotoSvc)

			// Register Phase 4 domain routes (loans & borrowers)
			borrower.RegisterRoutes(wsAPI, borrowerSvc, broadcaster)
			// Loan decoration lookup — batches item + primary-photo + borrower
			// reads into 3 SQL round-trips for every LoanResponse-producing
			// endpoint (plan 62-01 D-03/D-04, T-62-08). Reuses the same
			// photoURLGenerator as item/itemphoto handlers so thumbnail URLs
			// are stable across endpoints.
			loanDecorationLookup := postgres.NewLoanDecorationLookup(pool, itemPhotoSvc, postgres.PhotoURLGenerator(photoURLGenerator))
			loan.RegisterRoutes(wsAPI, loanSvc, broadcaster, loanDecorationLookup)

			// Register repair log routes
			repairlog.RegisterRoutes(wsAPI, repairLogSvc, broadcaster)
			maintenance.RegisterRoutes(wsAPI, maintenanceSvc, broadcaster)
			wishlist.RegisterRoutes(wsAPI, wishlistSvc, broadcaster)
			paperless.RegisterRoutes(wsAPI, paperlessSvc)

			// Register repair photo routes
			repairPhotoURLGenerator := func(workspaceID, repairLogID, photoID uuid.UUID, isThumbnail bool) string {
				if isThumbnail {
					return fmt.Sprintf("%s/workspaces/%s/repairs/%s/photos/%s/thumbnail",
						cfg.BackendURL, workspaceID, repairLogID, photoID)
				}
				return fmt.Sprintf("%s/workspaces/%s/repairs/%s/photos/%s/file",
					cfg.BackendURL, workspaceID, repairLogID, photoID)
			}
			repairphoto.RegisterRoutes(wsAPI, repairPhotoSvc, broadcaster, repairPhotoURLGenerator)
			repairPhotoStorageGetter := &repairPhotoStorageGetter{storage: photoStorage}
			repairphoto.RegisterUploadHandler(r, repairPhotoSvc, broadcaster, repairPhotoURLGenerator)
			repairphoto.RegisterServeHandler(r, repairPhotoSvc, repairPhotoStorageGetter)

			// Register repair attachment routes
			repairattachment.RegisterRoutes(wsAPI, repairAttachmentSvc, broadcaster)

			// Register declutter assistant routes
			declutter.RegisterRoutes(wsAPI, declutterSvc, broadcaster)

			// Register Phase 5 domain routes (activity & sync)
			activity.RegisterRoutes(wsAPI, activitySvc)
			deleted.RegisterRoutes(wsAPI, deletedSvc)
			favorite.RegisterRoutes(wsAPI, favoriteSvc, broadcaster)
			movement.RegisterRoutes(wsAPI, movementSvc)
			attachment.RegisterRoutes(wsAPI, attachmentSvc, broadcaster)

			// Register analytics routes
			analyticsHandler.RegisterRoutes(wsAPI)

			// Register import/export and sync routes
			importExportHandler.RegisterRoutes(wsAPI)
			syncHandler.RegisterRoutes(wsAPI)

			// Register import job routes
			importjob.RegisterRoutes(wsAPI, importJobRepo, importQueue, broadcaster)

			// Register upload handler (uses Chi directly for multipart form data)
			uploadHandler := importjob.NewUploadHandler(importJobRepo, importQueue)
			uploadHandler.RegisterUploadRoutes(r)

			// Register batch operations (for PWA offline sync)
			batch.RegisterRoutes(wsAPI, batchSvc)

			// Register pending change management routes (approval workflow)
			pendingchange.RegisterRoutes(wsAPI, pendingChangeSvc, userRepo)
		})
	})

	return r
}

// getUploadDir returns the configured temporary upload directory for processing files
func getUploadDir() string {
	dir := os.Getenv("PHOTO_UPLOAD_DIR")
	if dir == "" {
		dir = "/tmp/photo-uploads"
	}

	// Create directory if it doesn't exist
	if err := os.MkdirAll(dir, 0750); err != nil {
		log.Printf("Warning: failed to create upload directory %s: %v", dir, err)
	}

	return dir
}

// getPhotoStorageDir returns the configured permanent storage directory for photos
func getPhotoStorageDir() string {
	dir := os.Getenv("PHOTO_STORAGE_DIR")
	if dir == "" {
		dir = "./uploads/photos"
	}

	// Create directory if it doesn't exist
	if err := os.MkdirAll(dir, 0750); err != nil {
		log.Printf("Warning: failed to create photo storage directory %s: %v", dir, err)
	}

	return dir
}

// photoStorageGetter implements the StorageGetter interface
type photoStorageGetter struct {
	storage *storage.LocalStorage
}

func (g *photoStorageGetter) GetStorage() itemphoto.Storage {
	return g.storage
}

// repairPhotoStorageGetter implements the repairphoto.StorageGetter interface
type repairPhotoStorageGetter struct {
	storage *storage.LocalStorage
}

func (g *repairPhotoStorageGetter) GetStorage() repairphoto.Storage {
	return g.storage
}

// workspaceCreatorAdapter implements oauth.WorkspaceCreator using the workspace service.
// This ensures OAuth signup creates a personal workspace using the same logic as
// email/password registration (Pitfall 8-E).
type workspaceCreatorAdapter struct {
	workspaceSvc workspace.ServiceInterface
}

func (a *workspaceCreatorAdapter) CreatePersonalWorkspace(ctx context.Context, userID uuid.UUID, fullName string) error {
	workspaceName := fmt.Sprintf("%s's Workspace", fullName)
	workspaceSlug := fmt.Sprintf("user-%s", userID.String())
	_, err := a.workspaceSvc.Create(ctx, workspace.CreateWorkspaceInput{
		Name:       workspaceName,
		Slug:       workspaceSlug,
		IsPersonal: true,
		CreatedBy:  userID,
	})
	return err
}

// oauthRedisAdapter wraps go-redis client to implement oauth.RedisClient interface.
type oauthRedisAdapter struct {
	client *redis.Client
}

func (a *oauthRedisAdapter) Set(ctx context.Context, key, value string, expiration time.Duration) error {
	return a.client.Set(ctx, key, value, expiration).Err()
}

func (a *oauthRedisAdapter) GetDel(ctx context.Context, key string) (string, error) {
	return a.client.GetDel(ctx, key).Result()
}
