// Package auth is identity: accounts, server-side sessions, passwords,
// passkeys, one-time email links and sign-in through an outside OIDC provider.
// It knows nothing of HTTP or HTML; internal/web sets cookies and renders pages.
//
// Sessions are opaque random tokens. Only their SHA-256 hash is stored, so a
// copy of the database can't be replayed as cookies, and signing out deletes
// the row, so it really ends the session.
package auth

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Adam-Evans/ghost-stack/internal/jobs"
	"github.com/Adam-Evans/ghost-stack/internal/store"
)

const (
	// IdleTimeout ends a session nobody has used for this long.
	IdleTimeout = 7 * 24 * time.Hour
	// MaxAge ends every session this long after sign-in, used or not.
	MaxAge = 30 * 24 * time.Hour
	// touchEvery limits session writes to one a minute per session, not one per request.
	touchEvery = time.Minute
	// linkTTL is how long an emailed sign-in link works.
	linkTTL = 15 * time.Minute
)

var (
	// ErrNotFound means no such user, session, passkey or link.
	ErrNotFound = errors.New("not found")
	// ErrBadCredentials is the one message for a wrong email or a wrong password,
	// so the form can't be used to find out which emails have accounts.
	ErrBadCredentials = errors.New("That email and password don't match an account.")
	// ErrRateLimited means too many failed attempts; try again later.
	ErrRateLimited = errors.New("Too many attempts. Wait a few minutes and try again.")
)

// InvalidError is input the user can fix; Message is safe to show them.
type InvalidError struct{ Message string }

func (e *InvalidError) Error() string { return e.Message }

// Mailer sends plain-text email. internal/mail provides SMTP and a dev logger.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Config is what the service needs from the outside world.
type Config struct {
	AppName string
	// BaseURL is the public origin, e.g. https://app.example.com. Passkeys are
	// bound to its host, and emailed links point at it.
	BaseURL string
	// Mailer sends sign-in links; nil turns email links off.
	Mailer Mailer
	// Jobs sends email and prunes expired sessions in the background. Required.
	Jobs *jobs.Queue
	OIDC OIDCConfig
	// Now is the clock; nil means time.Now. Tests move it forward.
	Now func() time.Time
}

// Store is the storage this feature needs; sqlc's *store.Queries satisfies it.
type Store interface {
	CreateUser(context.Context, store.CreateUserParams) (store.User, error)
	UserByID(context.Context, int64) (store.User, error)
	UserByEmail(context.Context, string) (store.User, error)
	UserByWebAuthnID(context.Context, []byte) (store.User, error)
	SetPasswordHash(context.Context, store.SetPasswordHashParams) error
	CreateSession(context.Context, store.CreateSessionParams) error
	SessionUser(context.Context, []byte) (store.SessionUserRow, error)
	TouchSession(context.Context, store.TouchSessionParams) error
	DeleteSession(context.Context, []byte) error
	DeleteOtherSessions(context.Context, store.DeleteOtherSessionsParams) (int64, error)
	ListSessions(context.Context, int64) ([]store.ListSessionsRow, error)
	DeleteExpiredSessions(context.Context, store.DeleteExpiredSessionsParams) (int64, error)
	CreatePasskey(context.Context, store.CreatePasskeyParams) error
	ListPasskeys(context.Context, int64) ([]store.Passkey, error)
	UpdatePasskeyUse(context.Context, store.UpdatePasskeyUseParams) error
	DeletePasskey(context.Context, store.DeletePasskeyParams) (int64, error)
	CreateLoginToken(context.Context, store.CreateLoginTokenParams) error
	DeleteExpiredLoginTokens(context.Context, int64) (int64, error)
	UseLoginToken(context.Context, store.UseLoginTokenParams) (int64, error)
	IdentityUser(context.Context, store.IdentityUserParams) (int64, error)
	PutAuthFlow(context.Context, store.PutAuthFlowParams) error
	TakeAuthFlow(context.Context, string) (store.TakeAuthFlowRow, error)
	DeleteExpiredAuthFlows(context.Context, int64) error
	AuthLimit(context.Context, string) (store.AuthLimitRow, error)
	CountAuthFailure(context.Context, store.CountAuthFailureParams) error
	ResetAuthLimit(context.Context, string) error
	DeleteStaleAuthLimits(context.Context, int64) error
	CreateIdentity(context.Context, store.CreateIdentityParams) error
}

var _ Store = (*store.Queries)(nil)

// User is an account, as the rest of the app sees it.
type User struct {
	ID          int64
	Email       string
	HasPassword bool
}

// Service runs identity use cases.
type Service struct {
	q        Store
	cfg      Config
	webauthn *webauthn.WebAuthn
	flows    *flows
	failures *limiter
	oidc     *oidcClient
}

// New returns a Service over any Store.
func New(st Store, cfg Config) (*Service, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.AppName == "" {
		cfg.AppName = "App"
	}
	if cfg.Jobs == nil {
		return nil, errors.New("auth: Config.Jobs is required")
	}
	wa, err := newWebAuthn(cfg)
	if err != nil {
		return nil, err
	}
	s := &Service{q: st, cfg: cfg, webauthn: wa, flows: &flows{st, cfg.Now}, failures: &limiter{st, cfg.Now}}
	if cfg.OIDC.Issuer != "" {
		s.oidc = newOIDCClient(cfg)
	}
	jobs.Handle(cfg.Jobs, "auth.login_link", s.sendLoginLink)
	jobs.Handle(cfg.Jobs, "auth.prune", s.prune)
	cfg.Jobs.Every("auth.prune", time.Hour, struct{}{})
	return s, nil
}

// NewService wires the real Postgres queries.
func NewService(db store.DBTX, cfg Config) (*Service, error) {
	return New(store.New(db), cfg)
}

// EmailLinks reports whether sign-in links can be sent.
func (s *Service) EmailLinks() bool { return s.cfg.Mailer != nil }

// SignUp creates an account. password may be empty for an account that signs in
// with a passkey or an emailed link instead.
func (s *Service) SignUp(ctx context.Context, email, password string) (User, error) {
	email, err := cleanEmail(email)
	if err != nil {
		return User{}, err
	}
	var hash sql.NullString
	if password != "" {
		if err := checkPassword(password); err != nil {
			return User{}, err
		}
		hash = sql.NullString{String: hashPassword(password), Valid: true}
	}
	return s.createUser(ctx, email, hash)
}

func (s *Service) createUser(ctx context.Context, email string, hash sql.NullString) (User, error) {
	if _, err := s.q.UserByEmail(ctx, email); err == nil {
		// Saying so reveals the account exists. Sign-up forms usually accept that;
		// the stricter option is to email the address instead of answering here.
		return User{}, &InvalidError{"That email already has an account. Sign in instead."}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return User{}, err
	}
	row, err := s.q.CreateUser(ctx, store.CreateUserParams{
		Email: email, PasswordHash: hash, WebauthnID: randomBytes(64), CreatedAt: s.cfg.Now().Unix(),
	})
	if err != nil {
		return User{}, err
	}
	return fromRow(row), nil
}

// PasswordLogin checks an email and password. key identifies the client (its
// IP address) so one client can't try many accounts, nor many clients one account.
func (s *Service) PasswordLogin(ctx context.Context, email, password, key string) (User, error) {
	email = strings.TrimSpace(email)
	if ok, err := s.allowAll(ctx, limit{"ip:" + key, 50}, limit{"email:" + strings.ToLower(email), 10}); err != nil || !ok {
		return User{}, cmp.Or(err, ErrRateLimited)
	}
	row, err := s.q.UserByEmail(ctx, email)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return User{}, err
	}
	ok := false
	if err == nil && row.PasswordHash.Valid {
		ok = verifyPassword(row.PasswordHash.String, password)
	} else {
		verifyPassword(dummyHash, password) // same work either way, so timing doesn't reveal accounts
	}
	if !ok {
		if err := s.failAll(ctx, "ip:"+key, "email:"+strings.ToLower(email)); err != nil {
			return User{}, err
		}
		return User{}, ErrBadCredentials
	}
	if err := s.failures.reset(ctx, "email:"+strings.ToLower(email)); err != nil {
		return User{}, err
	}
	return fromRow(row), nil
}

// SetPassword sets or replaces the user's password.
func (s *Service) SetPassword(ctx context.Context, userID int64, password string) error {
	if err := checkPassword(password); err != nil {
		return err
	}
	return s.q.SetPasswordHash(ctx, store.SetPasswordHashParams{
		ID: userID, PasswordHash: sql.NullString{String: hashPassword(password), Valid: true},
	})
}

// StartSession signs the user in and returns the token for their cookie.
// Always start a new session at sign-in; never reuse one from before it.
func (s *Service) StartSession(ctx context.Context, userID int64, userAgent string) (string, error) {
	token := base64.RawURLEncoding.EncodeToString(randomBytes(32))
	now := s.cfg.Now().Unix()
	err := s.q.CreateSession(ctx, store.CreateSessionParams{
		TokenHash: hashToken(token), UserID: userID, CreatedAt: now, SeenAt: now, UserAgent: truncate(userAgent, 200),
	})
	return token, err
}

// SessionUser returns the user a session token belongs to, or ErrNotFound if
// it's unknown or expired.
func (s *Service) SessionUser(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrNotFound
	}
	h := hashToken(token)
	row, err := s.q.SessionUser(ctx, h)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	now := s.cfg.Now()
	seen, created := time.Unix(row.SeenAt, 0), time.Unix(row.CreatedAt, 0)
	if now.Sub(seen) > IdleTimeout || now.Sub(created) > MaxAge {
		s.q.DeleteSession(ctx, h)
		return User{}, ErrNotFound
	}
	if now.Sub(seen) > touchEvery {
		if err := s.q.TouchSession(ctx, store.TouchSessionParams{SeenAt: now.Unix(), TokenHash: h}); err != nil {
			return User{}, err
		}
	}
	return fromRow(row.User), nil
}

// EndSession signs one session out.
func (s *Service) EndSession(ctx context.Context, token string) error {
	return s.q.DeleteSession(ctx, hashToken(token))
}

// EndOtherSessions signs the user out everywhere except the session holding token.
func (s *Service) EndOtherSessions(ctx context.Context, userID int64, token string) (int64, error) {
	return s.q.DeleteOtherSessions(ctx, store.DeleteOtherSessionsParams{UserID: userID, TokenHash: hashToken(token)})
}

// SessionInfo describes one signed-in device for the account page.
type SessionInfo struct {
	Current   bool
	Device    string
	CreatedAt time.Time
	SeenAt    time.Time
}

// Sessions lists the user's sessions, most recently used first.
func (s *Service) Sessions(ctx context.Context, userID int64, currentToken string) ([]SessionInfo, error) {
	rows, err := s.q.ListSessions(ctx, userID)
	if err != nil {
		return nil, err
	}
	cur := hashToken(currentToken)
	out := make([]SessionInfo, len(rows))
	for i, r := range rows {
		out[i] = SessionInfo{
			Current: string(r.TokenHash) == string(cur), Device: describeAgent(r.UserAgent),
			CreatedAt: time.Unix(r.CreatedAt, 0), SeenAt: time.Unix(r.SeenAt, 0),
		}
	}
	return out, nil
}

func (s *Service) prune(ctx context.Context, _ struct{}) error {
	now := s.cfg.Now()
	if _, err := s.q.DeleteExpiredSessions(ctx, store.DeleteExpiredSessionsParams{
		SeenAt: now.Add(-IdleTimeout).Unix(), CreatedAt: now.Add(-MaxAge).Unix(),
	}); err != nil {
		return err
	}
	if _, err := s.q.DeleteExpiredLoginTokens(ctx, now.Unix()); err != nil {
		return err
	}
	if err := s.q.DeleteExpiredAuthFlows(ctx, now.Unix()); err != nil {
		return err
	}
	return s.q.DeleteStaleAuthLimits(ctx, now.Add(-limitWindow).Unix())
}

type limit struct {
	key string
	max int
}

func (s *Service) allowAll(ctx context.Context, limits ...limit) (bool, error) {
	for _, l := range limits {
		if ok, err := s.failures.allow(ctx, l.key, l.max); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func (s *Service) failAll(ctx context.Context, keys ...string) error {
	for _, k := range keys {
		if err := s.failures.fail(ctx, k); err != nil {
			return err
		}
	}
	return nil
}

// SendLoginLink emails a one-time sign-in link if the address has an account.
// It answers the same either way, so it can't be used to find accounts.
func (s *Service) SendLoginLink(ctx context.Context, email, key string) error {
	if s.cfg.Mailer == nil {
		return errors.New("email links are off: no mailer configured")
	}
	email = strings.TrimSpace(email)
	if ok, err := s.allowAll(ctx, limit{"ip:" + key, 50}, limit{"link:" + strings.ToLower(email), 5}); err != nil || !ok {
		return cmp.Or(err, ErrRateLimited)
	}
	// Count requests, not failures: 5 per address, and each spends some of the IP's
	// budget, so one client can't mail thousands of addresses.
	if err := s.failAll(ctx, "link:"+strings.ToLower(email), "ip:"+key); err != nil {
		return err
	}
	row, err := s.q.UserByEmail(ctx, email)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Queued, not sent here: an SMTP round trip only for real accounts would let
	// response times reveal which emails have one.
	return s.cfg.Jobs.Enqueue(ctx, "auth.login_link", loginLink{UserID: row.ID})
}

// loginLink carries only the user. The job makes the token when it sends, so no
// working sign-in link is ever stored in the jobs table or its backups.
type loginLink struct {
	UserID int64 `json:"user_id"`
}

func (s *Service) sendLoginLink(ctx context.Context, job loginLink) error {
	if s.cfg.Mailer == nil { // queued before a restart that removed SMTP_URL
		return jobs.Permanent(errors.New("email links are off: no mailer configured"))
	}
	row, err := s.q.UserByID(ctx, job.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return jobs.Permanent(err) // the account was deleted meanwhile
	}
	if err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(randomBytes(32))
	err = s.q.CreateLoginToken(ctx, store.CreateLoginTokenParams{
		TokenHash: hashToken(token), UserID: row.ID, ExpiresAt: s.cfg.Now().Add(linkTTL).Unix(),
	})
	if err != nil {
		return err
	}
	link := strings.TrimSuffix(s.cfg.BaseURL, "/") + "/login/link?token=" + token
	body := fmt.Sprintf("Use this link to sign in to %s. It works once, for 15 minutes:\n\n%s\n\nIf you didn't ask for it, ignore this email.\n", s.cfg.AppName, link)
	return s.cfg.Mailer.Send(ctx, row.Email, "Your sign-in link", body)
}

// UseLoginLink spends a sign-in link and returns its user.
func (s *Service) UseLoginLink(ctx context.Context, token string) (User, error) {
	id, err := s.q.UseLoginToken(ctx, store.UseLoginTokenParams{TokenHash: hashToken(token), ExpiresAt: s.cfg.Now().Unix()})
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	row, err := s.q.UserByID(ctx, id)
	if err != nil {
		return User{}, err
	}
	return fromRow(row), nil
}

func cleanEmail(email string) (string, error) {
	email = strings.TrimSpace(email)
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > 254 {
		return "", &InvalidError{"Enter an email address like name@example.com."}
	}
	return email, nil
}

func fromRow(r store.User) User {
	return User{ID: r.ID, Email: r.Email, HasPassword: r.PasswordHash.Valid}
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b) // never fails on supported platforms (Go 1.24+)
	return b
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// describeAgent turns a User-Agent into "Chrome on macOS"-style text.
func describeAgent(ua string) string {
	browser, os := "Browser", "unknown system"
	for _, b := range []struct{ token, name string }{
		{"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}, {"curl/", "curl"},
	} {
		if strings.Contains(ua, b.token) {
			browser = b.name
			break
		}
	}
	for _, o := range []struct{ token, name string }{
		{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Mac OS X", "macOS"},
		{"Windows", "Windows"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"},
	} {
		if strings.Contains(ua, o.token) {
			os = o.name
			break
		}
	}
	return browser + " on " + os
}
