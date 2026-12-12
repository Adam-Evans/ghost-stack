package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/Adam-Evans/ghost-stack/internal/store"
)

// OIDCConfig turns on "Sign in with …" through any OpenID Connect provider:
// Keycloak, Authentik, Zitadel, Entra ID, Google, Okta. Register the app with
// the provider using the redirect URL BaseURL + "/auth/oidc/callback".
type OIDCConfig struct {
	Issuer       string // e.g. https://sso.example.com/realms/main
	ClientID     string
	ClientSecret string
	Name         string // button label, e.g. "Company SSO"
}

type oidcClient struct {
	cfg      Config
	mu       sync.Mutex
	provider *oidc.Provider
}

func newOIDCClient(cfg Config) *oidcClient { return &oidcClient{cfg: cfg} }

// discover fetches the provider's settings on first use rather than at start,
// so an unreachable provider doesn't stop the app from starting.
func (c *oidcClient) discover(ctx context.Context) (*oidc.Provider, *oauth2.Config, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.provider == nil {
		p, err := oidc.NewProvider(ctx, c.cfg.OIDC.Issuer)
		if err != nil {
			return nil, nil, err
		}
		c.provider = p
	}
	return c.provider, &oauth2.Config{
		ClientID:     c.cfg.OIDC.ClientID,
		ClientSecret: c.cfg.OIDC.ClientSecret,
		Endpoint:     c.provider.Endpoint(),
		RedirectURL:  strings.TrimSuffix(c.cfg.BaseURL, "/") + "/auth/oidc/callback",
		Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
	}, nil
}

type oidcFlow struct{ state, nonce, verifier string }

// OIDCName is the provider's button label, or "" when OIDC is off.
func (s *Service) OIDCName() string {
	if s.oidc == nil {
		return ""
	}
	if s.cfg.OIDC.Name != "" {
		return s.cfg.OIDC.Name
	}
	return "single sign-on"
}

// StartOIDC returns the provider URL to send the browser to, and the flow ID
// to keep in a cookie until it comes back.
func (s *Service) StartOIDC(ctx context.Context) (redirect, flowID string, err error) {
	if s.oidc == nil {
		return "", "", ErrNotFound
	}
	_, conf, err := s.oidc.discover(ctx)
	if err != nil {
		return "", "", err
	}
	f := oidcFlow{state: encodeID(randomBytes(18)), nonce: encodeID(randomBytes(18)), verifier: oauth2.GenerateVerifier()}
	url := conf.AuthCodeURL(f.state, oidc.Nonce(f.nonce), oauth2.S256ChallengeOption(f.verifier))
	return url, s.flows.put("oidc", f), nil
}

// FinishOIDC checks the provider's answer and returns the signed-in user,
// creating or linking an account on first sign-in.
func (s *Service) FinishOIDC(ctx context.Context, flowID, state, code string) (User, error) {
	data, ok := s.flows.take(flowID, "oidc")
	f, _ := data.(oidcFlow)
	if !ok || subtle.ConstantTimeCompare([]byte(f.state), []byte(state)) != 1 {
		return User{}, &InvalidError{Message: i18n.Mark("That sign-in expired or came from somewhere else. Try again.")}
	}
	provider, conf, err := s.oidc.discover(ctx)
	if err != nil {
		return User{}, err
	}
	tok, err := conf.Exchange(ctx, code, oauth2.VerifierOption(f.verifier))
	if err != nil {
		return User{}, err
	}
	raw, _ := tok.Extra("id_token").(string)
	idt, err := provider.Verifier(&oidc.Config{ClientID: conf.ClientID}).Verify(ctx, raw)
	if err != nil {
		return User{}, err
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(f.nonce)) != 1 {
		return User{}, errors.New("oidc: nonce mismatch")
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
	}
	if err := idt.Claims(&claims); err != nil {
		return User{}, err
	}
	return s.oidcUser(ctx, idt.Issuer, idt.Subject, claims.Email, claims.EmailVerified)
}

// oidcUser finds the account for an outside identity. An existing account is
// linked by email only if the provider says it verified that email; otherwise
// anyone who could set that address at the provider could take the account.
func (s *Service) oidcUser(ctx context.Context, issuer, subject, email string, verified bool) (User, error) {
	id, err := s.q.IdentityUser(ctx, store.IdentityUserParams{Issuer: issuer, Subject: subject})
	if err == nil {
		row, err := s.q.UserByID(ctx, id)
		return fromRow(row), err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return User{}, err
	}
	if email == "" {
		return User{}, &InvalidError{Message: i18n.Mark("Your sign-in provider didn't share an email address, which this app needs.")}
	}
	row, err := s.q.UserByEmail(ctx, email)
	switch {
	case err == nil && !verified:
		return User{}, &InvalidError{Message: i18n.Mark("An account with that email already exists. Sign in to it, then link your provider.")}
	case err == nil:
	case errors.Is(err, sql.ErrNoRows):
		u, err := s.createUser(ctx, email, sql.NullString{})
		if err != nil {
			return User{}, err
		}
		row, err = s.q.UserByID(ctx, u.ID)
		if err != nil {
			return User{}, err
		}
	default:
		return User{}, err
	}
	if err := s.q.CreateIdentity(ctx, store.CreateIdentityParams{Issuer: issuer, Subject: subject, UserID: row.ID}); err != nil {
		return User{}, err
	}
	return fromRow(row), nil
}
