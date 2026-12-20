package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antti/home-warehouse/go-backend/internal/infra/queries"
	"github.com/antti/home-warehouse/go-backend/internal/infra/webpush"
)

// LoanReminderPayload is the payload for loan reminder tasks.
type LoanReminderPayload struct {
	LoanID        uuid.UUID `json:"loan_id"`
	WorkspaceID   uuid.UUID `json:"workspace_id"`
	BorrowerName  string    `json:"borrower_name"`
	BorrowerEmail string    `json:"borrower_email"`
	ItemName      string    `json:"item_name"`
	DueDate       time.Time `json:"due_date"`
	IsOverdue     bool      `json:"is_overdue"`
}

// LoanReminderProcessor handles loan reminder tasks.
type LoanReminderProcessor struct {
	pool        *pgxpool.Pool
	emailSender EmailSender
	pushSender  *webpush.Sender
}

// EmailSender is an interface for sending emails.
type EmailSender interface {
	SendLoanReminder(ctx context.Context, to, borrowerName, itemName string, dueDate time.Time, isOverdue bool) error
}

// NewLoanReminderProcessor creates a new loan reminder processor.
func NewLoanReminderProcessor(pool *pgxpool.Pool, emailSender EmailSender, pushSender *webpush.Sender) *LoanReminderProcessor {
	return &LoanReminderProcessor{
		pool:        pool,
		emailSender: emailSender,
		pushSender:  pushSender,
	}
}

// loanPrefKey is the users.notification_preferences key gating loan
// due-soon/overdue alerts. Missing key means enabled.
const loanPrefKey = "loan_alerts"

// Notification metadata keys shared with the other reminder jobs.
const (
	metaDedupeKey = "dedupe_key" // read back by CountNotificationsByDedupeKey
	metaItemName  = "item_name"
	metaIsOverdue = "is_overdue"
)

// DedupeKey identifies one (loan, due-soon|overdue, due date) notification
// slot, so each workspace admin is alerted once when a loan nears its due date
// and once more when it becomes overdue, instead of on every daily run.
// Extending the due date produces a fresh key.
func (p LoanReminderPayload) DedupeKey() string {
	kind := "due"
	if p.IsOverdue {
		kind = "overdue"
	}
	return fmt.Sprintf("loan:%s:%s:%s", p.LoanID, kind, p.DueDate.Format("2006-01-02"))
}

// ProcessTask handles the loan reminder task.
func (p *LoanReminderProcessor) ProcessTask(ctx context.Context, t *asynq.Task) error {
	var payload LoanReminderPayload
	if err := json.Unmarshal(t.Payload(), &payload); err != nil {
		return fmt.Errorf("failed to unmarshal payload: %w", err)
	}

	log.Printf("Processing loan reminder for loan %s, borrower: %s, item: %s",
		payload.LoanID, payload.BorrowerName, payload.ItemName)

	// Email the borrower, when there is a mailer and an address.
	if p.emailSender != nil && payload.BorrowerEmail != "" {
		if err := p.emailSender.SendLoanReminder(
			ctx,
			payload.BorrowerEmail,
			payload.BorrowerName,
			payload.ItemName,
			payload.DueDate,
			payload.IsOverdue,
		); err != nil {
			return fmt.Errorf("failed to send loan reminder email: %w", err)
		}
	}

	// Alert workspace owners/admins: in-app notification, plus web push when
	// configured (same as the expiry/maintenance jobs).
	if p.pool != nil {
		if err := p.notifyMembers(ctx, payload); err != nil {
			// Log but don't fail the task if alerting fails
			log.Printf("Failed to alert members for loan %s: %v", payload.LoanID, err)
		}
	}

	log.Printf("Loan reminder sent for loan %s", payload.LoanID)
	return nil
}

// loanMessage builds the notification type/title/body for a payload.
func loanMessage(payload LoanReminderPayload) (notifType queries.AuthNotificationTypeEnum, title, body string) {
	dateStr := payload.DueDate.Format("Jan 2, 2006")
	if payload.IsOverdue {
		return queries.AuthNotificationTypeEnumLOANOVERDUE, "Loan Overdue",
			fmt.Sprintf("%s borrowed by %s was due on %s", payload.ItemName, payload.BorrowerName, dateStr)
	}
	return queries.AuthNotificationTypeEnumLOANDUESOON, "Loan Due Soon",
		fmt.Sprintf("%s borrowed by %s is due on %s", payload.ItemName, payload.BorrowerName, dateStr)
}

// notifyMembers creates deduplicated in-app notifications for workspace
// owners/admins with loan_alerts enabled and, when web push is configured,
// pushes to exactly those users.
func (p *LoanReminderProcessor) notifyMembers(ctx context.Context, payload LoanReminderPayload) error {
	q := queries.New(p.pool)

	members, err := q.ListWorkspaceMembersByRole(ctx, queries.ListWorkspaceMembersByRoleParams{
		WorkspaceID: payload.WorkspaceID,
		Column2:     []queries.AuthWorkspaceRoleEnum{queries.AuthWorkspaceRoleEnumOwner, queries.AuthWorkspaceRoleEnumAdmin},
	})
	if err != nil {
		return fmt.Errorf("failed to get workspace members: %w", err)
	}

	notifType, title, body := loanMessage(payload)
	metadata, _ := json.Marshal(map[string]interface{}{
		metaDedupeKey:   payload.DedupeKey(),
		"loan_id":       payload.LoanID.String(),
		metaItemName:    payload.ItemName,
		"borrower_name": payload.BorrowerName,
		"due_date":      payload.DueDate.Format("2006-01-02"),
		metaIsOverdue:   payload.IsOverdue,
	})

	userIDs := createDedupedNotifications(ctx, q, members, dedupedNotification{
		WorkspaceID: payload.WorkspaceID,
		PrefKey:     loanPrefKey,
		Type:        notifType,
		DedupeKey:   payload.DedupeKey(),
		Title:       title,
		Body:        body,
		Metadata:    metadata,
	})
	if len(userIDs) == 0 || p.pushSender == nil || !p.pushSender.IsEnabled() {
		return nil
	}

	return p.pushSender.SendToUsers(ctx, userIDs, webpush.PushMessage{
		Title: title,
		Body:  body,
		Icon:  "/icon-192.png",
		// Per-loan tag: two overdue loans must not replace each other on the
		// device; a loan's overdue alert does replace its own due-soon one.
		Tag: "loan-" + payload.LoanID.String(),
		URL: "/loans",
		Data: map[string]interface{}{
			"type":         "loan_reminder",
			"loan_id":      payload.LoanID.String(),
			"workspace_id": payload.WorkspaceID.String(),
			metaIsOverdue:  payload.IsOverdue,
		},
	})
}

// LoanReminderScheduler schedules loan reminder tasks.
type LoanReminderScheduler struct {
	pool   *pgxpool.Pool
	client *asynq.Client
}

// NewLoanReminderScheduler creates a new loan reminder scheduler.
func NewLoanReminderScheduler(pool *pgxpool.Pool, client *asynq.Client) *LoanReminderScheduler {
	return &LoanReminderScheduler{
		pool:   pool,
		client: client,
	}
}

// ScheduleReminders finds loans needing reminders and enqueues tasks.
func (s *LoanReminderScheduler) ScheduleReminders(ctx context.Context) error {
	q := queries.New(s.pool)

	// Find loans due within the next 3 days (including overdue)
	reminderDate := time.Now().AddDate(0, 0, 3)
	var pgDate pgtype.Date
	pgDate.Time = reminderDate
	pgDate.Valid = true

	loans, err := q.ListLoansNeedingReminder(ctx, pgDate)
	if err != nil {
		return fmt.Errorf("failed to list loans needing reminder: %w", err)
	}

	log.Printf("Found %d loans needing reminders", len(loans))

	now := time.Now()
	for _, loan := range loans {
		// A borrower without an email still produces a reminder: the admin
		// push does not depend on it, only the (optional) borrower email does.
		var borrowerEmail string
		if loan.BorrowerEmail != nil {
			borrowerEmail = *loan.BorrowerEmail
		}

		var dueDate time.Time
		if loan.DueDate.Valid {
			dueDate = loan.DueDate.Time
		}

		payload := LoanReminderPayload{
			LoanID:        loan.ID,
			WorkspaceID:   loan.WorkspaceID,
			BorrowerName:  loan.BorrowerName,
			BorrowerEmail: borrowerEmail,
			ItemName:      loan.ItemName,
			DueDate:       dueDate,
			IsOverdue:     dueDate.Before(now),
		}

		payloadBytes, err := json.Marshal(payload)
		if err != nil {
			log.Printf("Failed to marshal payload for loan %s: %v", loan.ID, err)
			continue
		}

		task := asynq.NewTask(TypeLoanReminder, payloadBytes)
		_, err = s.client.Enqueue(task,
			asynq.Queue(QueueDefault),
			asynq.MaxRetry(3),
			asynq.Timeout(30*time.Second),
		)
		if err != nil {
			log.Printf("Failed to enqueue loan reminder for loan %s: %v", loan.ID, err)
			continue
		}

		log.Printf("Enqueued loan reminder for loan %s (borrower: %s)", loan.ID, loan.BorrowerName)
	}

	return nil
}

// NewScheduleLoanRemindersTask creates a task that schedules all loan reminders.
// This is used by the scheduler to periodically check for loans needing reminders.
func NewScheduleLoanRemindersTask() *asynq.Task {
	return asynq.NewTask(TypeLoanReminder+":schedule", nil)
}
