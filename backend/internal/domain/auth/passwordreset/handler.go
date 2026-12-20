package passwordreset

import (
	"context"
	"errors"
	"log/slog"

	"github.com/danielgtaylor/huma/v2"

	appMiddleware "github.com/antti/home-warehouse/go-backend/internal/api/middleware"
)

// Handler exposes the reset flow over HTTP.
type Handler struct {
	svc *Service
}

// NewHandler creates a Handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// ForgotPasswordInput is the POST /auth/forgot-password request.
type ForgotPasswordInput struct {
	Body struct {
		Email string `json:"email" required:"true" format:"email"`
	}
}

// ResetPasswordInput is the POST /auth/reset-password request.
type ResetPasswordInput struct {
	Body struct {
		Token    string `json:"token" required:"true" minLength:"1"`
		Password string `json:"password" required:"true" minLength:"8"`
	}
}

// RegisterPublicRoutes registers the unauthenticated routes. Mount them on the
// rate-limited auth group, same as /auth/login.
func (h *Handler) RegisterPublicRoutes(api huma.API) {
	huma.Post(api, "/auth/forgot-password", h.forgotPassword)
	huma.Post(api, "/auth/reset-password", h.resetPassword)
}

func (h *Handler) forgotPassword(ctx context.Context, input *ForgotPasswordInput) (*struct{}, error) {
	// Always succeeds: an error here must not tell the caller whether the
	// email exists or whether mail is working.
	if err := h.svc.RequestReset(ctx, input.Body.Email); err != nil {
		slog.ErrorContext(ctx, "forgot-password: request failed", "error", err)
	}
	return nil, nil
}

func (h *Handler) resetPassword(ctx context.Context, input *ResetPasswordInput) (*struct{}, error) {
	err := h.svc.Reset(ctx, input.Body.Token, input.Body.Password)
	switch {
	case err == nil:
		return nil, nil
	case errors.Is(err, ErrInvalidToken):
		return nil, huma.Error400BadRequest("reset link is invalid or has expired")
	case errors.Is(err, ErrPasswordLength):
		// Not 400: the frontend reads 400 as "this link is dead".
		return nil, huma.Error422UnprocessableEntity(err.Error())
	default:
		return nil, appMiddleware.MapDomainError(err)
	}
}
