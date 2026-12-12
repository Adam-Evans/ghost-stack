package auth

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"net/url"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Adam-Evans/ghost-stack/internal/store"
)

func newWebAuthn(cfg Config) (*webauthn.WebAuthn, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("auth: BaseURL %q must be an absolute URL like https://app.example.com", cfg.BaseURL)
	}
	return webauthn.New(&webauthn.Config{
		RPID:          u.Hostname(),
		RPDisplayName: cfg.AppName,
		RPOrigins:     []string{u.Scheme + "://" + u.Host},
	})
}

// waUser adapts an account to go-webauthn's User interface.
type waUser struct {
	row   store.User
	creds []webauthn.Credential
}

func (u waUser) WebAuthnID() []byte                         { return u.row.WebauthnID }
func (u waUser) WebAuthnName() string                       { return u.row.Email }
func (u waUser) WebAuthnDisplayName() string                { return u.row.Email }
func (u waUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func (s *Service) loadWAUser(ctx context.Context, row store.User) (waUser, error) {
	keys, err := s.q.ListPasskeys(ctx, row.ID)
	if err != nil {
		return waUser{}, err
	}
	u := waUser{row: row}
	for _, k := range keys {
		var c webauthn.Credential
		if err := json.Unmarshal(k.Credential, &c); err != nil {
			return waUser{}, err
		}
		u.creds = append(u.creds, c)
	}
	return u, nil
}

type registration struct {
	userID  int64
	session webauthn.SessionData
}

// BeginPasskeyRegistration returns the options for navigator.credentials.create
// and the flow ID to send back with the result.
func (s *Service) BeginPasskeyRegistration(ctx context.Context, userID int64) (*protocol.CredentialCreation, string, error) {
	row, err := s.q.UserByID(ctx, userID)
	if err != nil {
		return nil, "", err
	}
	u, err := s.loadWAUser(ctx, row)
	if err != nil {
		return nil, "", err
	}
	exclude := make([]protocol.CredentialDescriptor, len(u.creds))
	for i, c := range u.creds {
		exclude[i] = c.Descriptor()
	}
	opts, session, err := s.webauthn.BeginRegistration(u,
		// Discoverable, so sign-in needs no email first.
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithExclusions(exclude),
	)
	if err != nil {
		return nil, "", err
	}
	return opts, s.flows.put("register", registration{userID, *session}), nil
}

// FinishPasskeyRegistration verifies the authenticator's answer and saves the
// passkey, named after the device that made it (from userAgent).
func (s *Service) FinishPasskeyRegistration(ctx context.Context, userID int64, flowID string, resp *protocol.ParsedCredentialCreationData, userAgent string) error {
	data, ok := s.flows.take(flowID, "register")
	reg, _ := data.(registration)
	if !ok || reg.userID != userID {
		return &InvalidError{Message: i18n.Mark("That took too long. Try again.")}
	}
	row, err := s.q.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	u, err := s.loadWAUser(ctx, row)
	if err != nil {
		return err
	}
	cred, err := s.webauthn.CreateCredential(u, reg.session, resp)
	if err != nil {
		return &InvalidError{Message: i18n.Mark("Your device's answer didn't check out. Try again.")}
	}
	blob, err := json.Marshal(cred)
	if err != nil {
		return err
	}
	now := s.cfg.Now()
	return s.q.CreatePasskey(ctx, store.CreatePasskeyParams{
		ID: cred.ID, UserID: userID, Name: describeAgent(userAgent), Credential: blob, CreatedAt: now.Unix(),
	})
}

// BeginPasskeyLogin returns options for navigator.credentials.get. No email is
// needed: the browser offers the passkeys it holds for this site.
func (s *Service) BeginPasskeyLogin() (*protocol.CredentialAssertion, string, error) {
	opts, session, err := s.webauthn.BeginDiscoverableLogin()
	if err != nil {
		return nil, "", err
	}
	return opts, s.flows.put("login", *session), nil
}

// FinishPasskeyLogin verifies a passkey sign-in and returns its user.
func (s *Service) FinishPasskeyLogin(ctx context.Context, flowID string, resp *protocol.ParsedCredentialAssertionData) (User, error) {
	data, ok := s.flows.take(flowID, "login")
	session, _ := data.(webauthn.SessionData)
	if !ok {
		return User{}, &InvalidError{Message: i18n.Mark("That took too long. Try again.")}
	}
	var found waUser
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		row, err := s.q.UserByWebAuthnID(ctx, userHandle)
		if err != nil {
			return nil, err
		}
		found, err = s.loadWAUser(ctx, row)
		return found, err
	}
	cred, err := s.webauthn.ValidateDiscoverableLogin(handler, session, resp)
	if err != nil {
		return User{}, &InvalidError{Message: i18n.Mark("That passkey isn't registered here, or its answer didn't check out.")}
	}
	// Store the new sign count: a count that goes backwards suggests a cloned key.
	blob, err := json.Marshal(cred)
	if err != nil {
		return User{}, err
	}
	err = s.q.UpdatePasskeyUse(ctx, store.UpdatePasskeyUseParams{
		ID: cred.ID, Credential: blob, LastUsedAt: sql.NullInt64{Int64: s.cfg.Now().Unix(), Valid: true},
	})
	if err != nil {
		return User{}, err
	}
	return fromRow(found.row), nil
}

// PasskeyInfo describes a saved passkey for the account page.
type PasskeyInfo struct {
	ID       string // URL-safe, for the delete form
	Name     string
	Created  time.Time
	LastUsed time.Time // zero if never used
}

// Passkeys lists the user's passkeys, oldest first.
func (s *Service) Passkeys(ctx context.Context, userID int64) ([]PasskeyInfo, error) {
	rows, err := s.q.ListPasskeys(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]PasskeyInfo, len(rows))
	for i, r := range rows {
		out[i] = PasskeyInfo{ID: encodeID(r.ID), Name: r.Name, Created: time.Unix(r.CreatedAt, 0)}
		if r.LastUsedAt.Valid {
			out[i].LastUsed = time.Unix(r.LastUsedAt.Int64, 0)
		}
	}
	return out, nil
}

// DeletePasskey removes one of the user's passkeys.
func (s *Service) DeletePasskey(ctx context.Context, userID int64, id string) error {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return ErrNotFound
	}
	n, err := s.q.DeletePasskey(ctx, store.DeletePasskeyParams{ID: raw, UserID: userID})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func encodeID(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
