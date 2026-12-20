// Package email sends transactional mail: Resend when an API key is set,
// otherwise a log sink so an unconfigured deployment never fails a request.
package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

// ResendSender sends mail through the Resend HTTP API.
type ResendSender struct {
	APIKey  string
	From    string // "Name <addr>"
	BaseURL string // https://api.resend.com; overridable for tests
	Client  *http.Client
}

// NewResendSender creates a ResendSender.
func NewResendSender(apiKey, fromName, fromAddress string) *ResendSender {
	return &ResendSender{
		APIKey:  apiKey,
		From:    fmt.Sprintf("%s <%s>", fromName, fromAddress),
		BaseURL: "https://api.resend.com",
		Client:  &http.Client{Timeout: 10 * time.Second},
	}
}

// Send posts one plain-text email.
func (s *ResendSender) Send(ctx context.Context, to, subject, body string) error {
	payload, err := json.Marshal(map[string]any{
		"from": s.From, "to": []string{to}, "subject": subject, "text": body,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.BaseURL+"/emails", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("resend returned status %d", resp.StatusCode)
	}
	return nil
}

// LogSender stands in when no mail provider is configured. It prints the
// message (which may hold a secret link) only when Debug is on.
type LogSender struct {
	Debug bool
}

// Send logs the message instead of sending it.
func (s LogSender) Send(ctx context.Context, to, subject, body string) error {
	if s.Debug {
		slog.InfoContext(ctx, "email not configured; message logged instead (DEBUG)", "to", to, "subject", subject, "body", body)
		return nil
	}
	slog.WarnContext(ctx, "email not configured (RESEND_API_KEY unset); message dropped", "subject", subject)
	return nil
}
