package jobs

import (
	"context"
	"log"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antti/home-warehouse/go-backend/internal/infra/events"
	"github.com/antti/home-warehouse/go-backend/internal/infra/imageprocessor"
	"github.com/antti/home-warehouse/go-backend/internal/infra/storage"
	"github.com/antti/home-warehouse/go-backend/internal/infra/webpush"
)

const cronDailyAt9AM = "0 9 * * *"

// SchedulerConfig holds configuration for the job scheduler.
type SchedulerConfig struct {
	RedisAddr string
	Queues    map[string]int
}

// DefaultSchedulerConfig returns the default scheduler configuration.
func DefaultSchedulerConfig(redisAddr string) SchedulerConfig {
	return SchedulerConfig{
		RedisAddr: redisAddr,
		Queues: map[string]int{
			QueueCritical: 6,
			QueueDefault:  3,
			QueueLow:      1,
		},
	}
}

// Scheduler manages background jobs using asynq.
type Scheduler struct {
	client    *asynq.Client
	server    *asynq.Server
	scheduler *asynq.Scheduler
	pool      *pgxpool.Pool
	config    SchedulerConfig
}

// NewScheduler creates a new job scheduler.
func NewScheduler(pool *pgxpool.Pool, config SchedulerConfig) *Scheduler {
	redisOpt := asynq.RedisClientOpt{Addr: config.RedisAddr}

	client := asynq.NewClient(redisOpt)

	server := asynq.NewServer(
		redisOpt,
		asynq.Config{
			Queues:      config.Queues,
			Concurrency: 10,
			// Retry configuration
			RetryDelayFunc: func(n int, e error, t *asynq.Task) time.Duration {
				return time.Duration(n) * time.Minute
			},
		},
	)

	scheduler := asynq.NewScheduler(redisOpt, nil)

	return &Scheduler{
		client:    client,
		server:    server,
		scheduler: scheduler,
		pool:      pool,
		config:    config,
	}
}

// ThumbnailConfig holds configuration for thumbnail processing.
type ThumbnailConfig struct {
	Processor   imageprocessor.ImageProcessor
	Storage     storage.Storage
	Broadcaster *events.Broadcaster
	UploadDir   string
}

// RegisterHandlers registers all task handlers.
func (s *Scheduler) RegisterHandlers(emailSender EmailSender, pushSender *webpush.Sender, cleanupConfig CleanupConfig, thumbnailConfig *ThumbnailConfig) *asynq.ServeMux {
	mux := asynq.NewServeMux()

	// Loan and repair reminder processors. Like expiry/maintenance below, the
	// ":schedule" fan-out handler MUST be registered explicitly: asynq's mux is
	// prefix-based, so without it "loan:reminder:schedule" lands in ProcessTask
	// with a nil payload, fails to unmarshal, and no reminder ever goes out.
	loanProcessor := NewLoanReminderProcessor(s.pool, emailSender, pushSender)
	mux.HandleFunc(TypeLoanReminder, loanProcessor.ProcessTask)
	mux.HandleFunc(TypeLoanReminder+":schedule", func(ctx context.Context, t *asynq.Task) error {
		return NewLoanReminderScheduler(s.pool, s.client).ScheduleReminders(ctx)
	})

	repairProcessor := NewRepairReminderProcessor(s.pool, pushSender)
	mux.HandleFunc(TypeRepairReminder, repairProcessor.ProcessTask)
	mux.HandleFunc(TypeRepairReminder+":schedule", func(ctx context.Context, t *asynq.Task) error {
		return NewRepairReminderScheduler(s.pool, s.client).ScheduleReminders(ctx)
	})

	// Expiry reminder processor. The ":schedule" handler is registered
	// explicitly (asynq's ServeMux is prefix-based, the longer pattern wins)
	// so the periodic task fans out into per-row reminder tasks.
	expiryProcessor := NewExpiryReminderProcessor(s.pool, pushSender)
	mux.HandleFunc(TypeExpiryReminder, expiryProcessor.ProcessTask)
	mux.HandleFunc(TypeExpiryReminder+":schedule", func(ctx context.Context, t *asynq.Task) error {
		return NewExpiryReminderScheduler(s.pool, s.client).ScheduleReminders(ctx)
	})

	// Maintenance reminder processor (same explicit ":schedule" pattern).
	maintenanceProcessor := NewMaintenanceReminderProcessor(s.pool, pushSender)
	mux.HandleFunc(TypeMaintenanceReminder, maintenanceProcessor.ProcessTask)
	mux.HandleFunc(TypeMaintenanceReminder+":schedule", func(ctx context.Context, t *asynq.Task) error {
		return NewMaintenanceReminderScheduler(s.pool, s.client).ScheduleReminders(ctx)
	})

	// Cleanup processor
	cleanupProcessor := NewCleanupProcessor(s.pool, cleanupConfig)
	mux.HandleFunc(TypeCleanupDeletedRecords, cleanupProcessor.ProcessDeletedRecordsCleanup)
	mux.HandleFunc(TypeCleanupOldActivity, cleanupProcessor.ProcessActivityCleanup)

	// Both of these need blob storage, which only the thumbnail config carries.
	// The orphan sweep in particular MUST NOT run without it: it would delete
	// file rows and strand their bytes forever — the opposite of its job.
	if thumbnailConfig != nil {
		thumbnailProcessor := NewThumbnailProcessor(
			s.pool,
			thumbnailConfig.Processor,
			thumbnailConfig.Storage,
			thumbnailConfig.Broadcaster,
			thumbnailConfig.UploadDir,
		)
		mux.HandleFunc(TypeThumbnailGeneration, thumbnailProcessor.ProcessTask)
		log.Println("Registered thumbnail processor")

		orphanProcessor := NewOrphanedFilesProcessor(s.pool, thumbnailConfig.Storage)
		mux.HandleFunc(TypeCleanupOrphanedFiles, orphanProcessor.ProcessTask)
		log.Println("Registered orphaned-file sweep")
	}

	return mux
}

// RegisterScheduledTasks registers all scheduled/periodic tasks.
func (s *Scheduler) RegisterScheduledTasks() error {
	// Schedule loan reminders check daily at 9 AM
	_, err := s.scheduler.Register(cronDailyAt9AM, NewScheduleLoanRemindersTask(),
		asynq.Queue(QueueDefault),
	)
	if err != nil {
		return err
	}
	log.Println("Registered scheduled task: loan reminders (daily at 9 AM)")

	// Schedule repair reminders check daily at 9 AM (same schedule as loan reminders)
	_, err = s.scheduler.Register(cronDailyAt9AM, NewScheduleRepairRemindersTask(),
		asynq.Queue(QueueDefault),
	)
	if err != nil {
		return err
	}
	log.Println("Registered scheduled task: repair reminders (daily at 9 AM)")

	// Schedule expiry/warranty reminders check daily at 9 AM
	_, err = s.scheduler.Register(cronDailyAt9AM, NewScheduleExpiryRemindersTask(),
		asynq.Queue(QueueDefault),
	)
	if err != nil {
		return err
	}
	log.Println("Registered scheduled task: expiry reminders (daily at 9 AM)")

	// Schedule maintenance due/overdue reminders check daily at 9 AM
	_, err = s.scheduler.Register(cronDailyAt9AM, NewScheduleMaintenanceRemindersTask(),
		asynq.Queue(QueueDefault),
	)
	if err != nil {
		return err
	}
	log.Println("Registered scheduled task: maintenance reminders (daily at 9 AM)")

	// Schedule deleted records cleanup weekly on Sunday at 3 AM
	_, err = s.scheduler.Register("0 3 * * 0", NewCleanupDeletedRecordsTask(),
		asynq.Queue(QueueLow),
	)
	if err != nil {
		return err
	}
	log.Println("Registered scheduled task: deleted records cleanup (weekly Sunday 3 AM)")

	// Schedule activity logs cleanup weekly on Sunday at 4 AM
	_, err = s.scheduler.Register("0 4 * * 0", NewCleanupActivityTask(),
		asynq.Queue(QueueLow),
	)
	if err != nil {
		return err
	}
	log.Println("Registered scheduled task: activity logs cleanup (weekly Sunday 4 AM)")

	// Sweep unreferenced files weekly on Sunday at 5 AM — after the two cleanups
	// above, so anything they orphan is picked up in the same maintenance window
	// (subject to the sweep's own grace period).
	_, err = s.scheduler.Register("0 5 * * 0", NewCleanupOrphanedFilesTask(),
		asynq.Queue(QueueLow),
	)
	if err != nil {
		return err
	}
	log.Println("Registered scheduled task: orphaned-file sweep (weekly Sunday 5 AM)")

	return nil
}

// Start starts the scheduler and worker server.
func (s *Scheduler) Start(mux *asynq.ServeMux) error {
	// Start the scheduler for periodic tasks
	if err := s.scheduler.Start(); err != nil {
		return err
	}
	log.Println("Asynq scheduler started")

	// Start the worker server
	if err := s.server.Start(mux); err != nil {
		return err
	}
	log.Println("Asynq worker server started")

	return nil
}

// Stop gracefully stops the scheduler and worker server.
func (s *Scheduler) Stop() {
	log.Println("Stopping asynq scheduler...")
	s.scheduler.Shutdown()

	log.Println("Stopping asynq worker server...")
	s.server.Shutdown()

	log.Println("Closing asynq client...")
	s.client.Close()
}

// Client returns the asynq client for enqueueing tasks.
func (s *Scheduler) Client() *asynq.Client {
	return s.client
}

// EnqueueLoanReminders manually triggers loan reminder scheduling.
// This is useful for testing or manual triggering.
func (s *Scheduler) EnqueueLoanReminders() error {
	scheduler := NewLoanReminderScheduler(s.pool, s.client)
	return scheduler.ScheduleReminders(context.Background())
}

// EnqueueRepairReminders manually triggers repair reminder scheduling.
// This is useful for testing or manual triggering.
func (s *Scheduler) EnqueueRepairReminders() error {
	scheduler := NewRepairReminderScheduler(s.pool, s.client)
	return scheduler.ScheduleReminders(context.Background())
}

// EnqueueExpiryReminders manually triggers expiry reminder scheduling.
// This is useful for testing or manual triggering.
func (s *Scheduler) EnqueueExpiryReminders() error {
	scheduler := NewExpiryReminderScheduler(s.pool, s.client)
	return scheduler.ScheduleReminders(context.Background())
}

// EnqueueMaintenanceReminders manually triggers maintenance reminder scheduling.
// This is useful for testing or manual triggering.
func (s *Scheduler) EnqueueMaintenanceReminders() error {
	scheduler := NewMaintenanceReminderScheduler(s.pool, s.client)
	return scheduler.ScheduleReminders(context.Background())
}
