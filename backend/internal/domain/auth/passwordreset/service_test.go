package passwordreset_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/passwordreset"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/session"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/user"
	"github.com/antti/home-warehouse/go-backend/internal/shared"
	"github.com/antti/home-warehouse/go-backend/internal/testutil"
)

// fakeTokens mirrors the SQL consume predicate: unused and unexpired.
type fakeTokens struct {
	rows map[string]*tokenRow
}

type tokenRow struct {
	userID  uuid.UUID
	expires time.Time
	used    bool
}

func (f *fakeTokens) Create(_ context.Context, userID uuid.UUID, hash string, exp time.Time) error {
	f.rows[hash] = &tokenRow{userID: userID, expires: exp}
	return nil
}

func (f *fakeTokens) Consume(_ context.Context, hash string) (uuid.UUID, error) {
	r, ok := f.rows[hash]
	if !ok || r.used || time.Now().After(r.expires) {
		return uuid.Nil, passwordreset.ErrInvalidToken
	}
	r.used = true
	return r.userID, nil
}

type fakeUsers struct{ byID map[uuid.UUID]*user.User }

func (f *fakeUsers) FindByEmail(_ context.Context, email string) (*user.User, error) {
	for _, u := range f.byID {
		if u.Email() == email {
			return u, nil
		}
	}
	return nil, shared.ErrNotFound
}

func (f *fakeUsers) FindByID(_ context.Context, id uuid.UUID) (*user.User, error) {
	if u, ok := f.byID[id]; ok {
		return u, nil
	}
	return nil, shared.ErrNotFound
}

func (f *fakeUsers) Save(_ context.Context, u *user.User) error {
	f.byID[u.ID()] = u
	return nil
}

type fakeSessions struct{ revoked []uuid.UUID }

func (f *fakeSessions) RevokeAll(_ context.Context, id uuid.UUID) error {
	f.revoked = append(f.revoked, id)
	return nil
}

type fakeMailer struct {
	to, body string
	sent     int
	err      error
}

func (f *fakeMailer) Send(_ context.Context, to, _, body string) error {
	f.sent++
	f.to, f.body = to, body
	return f.err
}

type rig struct {
	tokens   *fakeTokens
	users    *fakeUsers
	sessions *fakeSessions
	mailer   *fakeMailer
	svc      *passwordreset.Service
	user     *user.User
}

func newRig(t *testing.T) *rig {
	t.Helper()
	u, err := user.NewUser("ada@example.com", "Ada", "oldpassword")
	require.NoError(t, err)
	r := &rig{
		tokens:   &fakeTokens{rows: map[string]*tokenRow{}},
		users:    &fakeUsers{byID: map[uuid.UUID]*user.User{u.ID(): u}},
		sessions: &fakeSessions{},
		mailer:   &fakeMailer{},
		user:     u,
	}
	r.svc = passwordreset.NewService(r.tokens, r.users, r.sessions, r.mailer, "https://app.test/")
	return r
}

var linkRe = regexp.MustCompile(`https://app\.test/reset-password\?token=(\S+)`)

// mailedToken extracts the raw token from the mailed link.
func (r *rig) mailedToken(t *testing.T) string {
	t.Helper()
	m := linkRe.FindStringSubmatch(r.mailer.body)
	require.Len(t, m, 2, "mail body has no reset link: %q", r.mailer.body)
	return m[1]
}

func TestRequestReset_KnownEmailStoresHashAndMailsRawLink(t *testing.T) {
	r := newRig(t)
	require.NoError(t, r.svc.RequestReset(context.Background(), "ada@example.com"))

	assert.Equal(t, "ada@example.com", r.mailer.to)
	token := r.mailedToken(t)
	_, storedRaw := r.tokens.rows[token]
	assert.False(t, storedRaw, "raw token must never be stored")
	row, ok := r.tokens.rows[session.HashToken(token)]
	require.True(t, ok, "hash of the mailed token must be stored")
	assert.Equal(t, r.user.ID(), row.userID)
	assert.WithinDuration(t, time.Now().Add(passwordreset.TokenTTL), row.expires, time.Minute)
}

func TestRequestReset_UnknownOrInactiveEmailSendsNothing(t *testing.T) {
	r := newRig(t)
	require.NoError(t, r.svc.RequestReset(context.Background(), "nobody@example.com"))
	r.user.Deactivate()
	require.NoError(t, r.svc.RequestReset(context.Background(), "ada@example.com"))
	assert.Zero(t, r.mailer.sent)
	assert.Empty(t, r.tokens.rows)
}

func TestReset_SetsPasswordRevokesSessionsAndBurnsToken(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	require.NoError(t, r.svc.RequestReset(ctx, "ada@example.com"))
	token := r.mailedToken(t)

	require.NoError(t, r.svc.Reset(ctx, token, "brandnewpass"))
	assert.True(t, r.user.CheckPassword("brandnewpass"))
	assert.False(t, r.user.CheckPassword("oldpassword"))
	assert.Equal(t, []uuid.UUID{r.user.ID()}, r.sessions.revoked)

	err := r.svc.Reset(ctx, token, "anotherpass1")
	assert.ErrorIs(t, err, passwordreset.ErrInvalidToken, "a used token must not work twice")
	assert.True(t, r.user.CheckPassword("brandnewpass"))
}

func TestReset_BadOrExpiredTokenLeavesPasswordAlone(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	assert.ErrorIs(t, r.svc.Reset(ctx, "not-a-token", "brandnewpass"), passwordreset.ErrInvalidToken)

	require.NoError(t, r.svc.RequestReset(ctx, "ada@example.com"))
	token := r.mailedToken(t)
	r.tokens.rows[session.HashToken(token)].expires = time.Now().Add(-time.Second)
	assert.ErrorIs(t, r.svc.Reset(ctx, token, "brandnewpass"), passwordreset.ErrInvalidToken)

	assert.True(t, r.user.CheckPassword("oldpassword"))
	assert.Empty(t, r.sessions.revoked)
}

func TestReset_OverlongPasswordDoesNotBurnToken(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	require.NoError(t, r.svc.RequestReset(ctx, "ada@example.com"))
	token := r.mailedToken(t)

	assert.ErrorIs(t, r.svc.Reset(ctx, token, strings.Repeat("x", 73)), passwordreset.ErrPasswordLength)
	require.NoError(t, r.svc.Reset(ctx, token, "brandnewpass"), "the link must survive a rejected password")
	assert.True(t, r.user.CheckPassword("brandnewpass"))
}

func newHandler(r *rig) *testutil.HandlerTestSetup {
	setup := testutil.NewHandlerTestSetup()
	passwordreset.NewHandler(r.svc).RegisterPublicRoutes(setup.API)
	return setup
}

func TestHandler_ForgotPasswordAlwaysSucceeds(t *testing.T) {
	r := newRig(t)
	r.mailer.err = errors.New("smtp down")
	setup := newHandler(r)

	for _, email := range []string{"ada@example.com", "nobody@example.com"} {
		rec := setup.Post("/auth/forgot-password", `{"email":"`+email+`"}`)
		assert.Equal(t, http.StatusNoContent, rec.Code, email)
	}
	assert.Equal(t, 1, r.mailer.sent)
}

func TestHandler_ResetPassword(t *testing.T) {
	r := newRig(t)
	setup := newHandler(r)
	require.NoError(t, r.svc.RequestReset(context.Background(), "ada@example.com"))
	token := url.QueryEscape(r.mailedToken(t))

	// Short / overlong passwords are rejected BEFORE the token is consumed.
	rec := setup.Post("/auth/reset-password", `{"token":"`+token+`","password":"short"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	rec = setup.Post("/auth/reset-password", `{"token":"`+token+`","password":"`+strings.Repeat("x", 73)+`"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)

	rec = setup.Post("/auth/reset-password", `{"token":"`+token+`","password":"brandnewpass"}`)
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.True(t, r.user.CheckPassword("brandnewpass"))

	rec = setup.Post("/auth/reset-password", `{"token":"`+token+`","password":"brandnewpass"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}
