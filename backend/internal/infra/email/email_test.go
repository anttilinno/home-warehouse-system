package email

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResendSender_Send(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/emails", r.URL.Path)
		auth = r.Header.Get("Authorization")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	s := NewResendSender("re_key", "Home Warehouse", "noreply@hws.test")
	s.BaseURL = srv.URL
	require.NoError(t, s.Send(context.Background(), "ada@example.com", "Subj", "Body"))

	assert.Equal(t, "Bearer re_key", auth)
	assert.Equal(t, "Home Warehouse <noreply@hws.test>", got["from"])
	assert.Equal(t, []any{"ada@example.com"}, got["to"])
	assert.Equal(t, "Body", got["text"])
}

func TestResendSender_ErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	s := NewResendSender("bad", "n", "a@b.test")
	s.BaseURL = srv.URL
	assert.Error(t, s.Send(context.Background(), "x@y.test", "s", "b"))
}

// The body holds the secret reset link: it may reach the log only under DEBUG.
func TestLogSender_LogsBodyOnlyInDebug(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	require.NoError(t, LogSender{Debug: false}.Send(context.Background(), "a@b.test", "s", "SECRET-LINK"))
	assert.NotContains(t, buf.String(), "SECRET-LINK")

	require.NoError(t, LogSender{Debug: true}.Send(context.Background(), "a@b.test", "s", "SECRET-LINK"))
	assert.Contains(t, buf.String(), "SECRET-LINK")
}
