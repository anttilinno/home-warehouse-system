package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/passwordreset"
	"github.com/antti/home-warehouse/go-backend/internal/infra/queries"
)

// PasswordResetRepository implements passwordreset.TokenStore.
type PasswordResetRepository struct {
	q *queries.Queries
}

// NewPasswordResetRepository creates a PasswordResetRepository.
func NewPasswordResetRepository(pool *pgxpool.Pool) *PasswordResetRepository {
	return &PasswordResetRepository{q: queries.New(pool)}
}

// Create stores a new token hash.
func (r *PasswordResetRepository) Create(ctx context.Context, userID uuid.UUID, tokenHash string, expiresAt time.Time) error {
	return r.q.CreatePasswordResetToken(ctx, queries.CreatePasswordResetTokenParams{
		UserID: userID, TokenHash: tokenHash, ExpiresAt: expiresAt,
	})
}

// Consume burns a live token and returns its user.
func (r *PasswordResetRepository) Consume(ctx context.Context, tokenHash string) (uuid.UUID, error) {
	id, err := r.q.ConsumePasswordResetToken(ctx, tokenHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, passwordreset.ErrInvalidToken
	}
	return id, err
}
