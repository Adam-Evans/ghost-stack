package auth_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/Adam-Evans/ghost-stack/internal/auth"
)

// fakeIdP is a minimal OpenID Connect provider: discovery, keys, and a token
// endpoint that checks the PKCE verifier and signs a real RS256 ID token.
type fakeIdP struct {
	*httptest.Server
	key       *rsa.PrivateKey
	challenge string // from the authorize URL
	nonce     string
	sub       string
	email     string
	verified  bool
}

func newIdP(t *testing.T) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	idp := &fakeIdP{key: key, sub: "user-123", email: "ada@corp.example", verified: true}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"issuer": idp.URL, "authorization_endpoint": idp.URL + "/authorize", "token_endpoint": idp.URL + "/token",
			"jwks_uri": idp.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if r.PostForm.Get("code") != "good-code" || base64.RawURLEncoding.EncodeToString(sum[:]) != idp.challenge {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		claims, _ := json.Marshal(map[string]any{
			"iss": idp.URL, "sub": idp.sub, "aud": "ghost-app", "exp": time.Now().Add(time.Hour).Unix(),
			"iat": time.Now().Unix(), "nonce": idp.nonce, "email": idp.email, "email_verified": idp.verified,
		})
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k1"}}, nil)
		jws, _ := signer.Sign(claims)
		idt, _ := jws.CompactSerialize()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": idt, "expires_in": 3600})
	})
	idp.Server = httptest.NewServer(mux)
	t.Cleanup(idp.Close)
	return idp
}

// login runs the browser's part: follow the authorize URL, come back with a code.
func (idp *fakeIdP) login(t *testing.T, s *auth.Service, code string) (auth.User, error) {
	t.Helper()
	redirect, flow, err := s.StartOIDC(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(redirect)
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != "https://app.example.com/auth/oidc/callback" {
		t.Fatalf("authorize URL lacks PKCE or redirect: %s", redirect)
	}
	idp.challenge, idp.nonce = q.Get("code_challenge"), q.Get("nonce")
	return s.FinishOIDC(context.Background(), flow, q.Get("state"), code)
}

func oidcService(t *testing.T, idp *fakeIdP) *auth.Service {
	s, _, _ := newService(t, auth.Config{BaseURL: "https://app.example.com", OIDC: auth.OIDCConfig{
		Issuer: idp.URL, ClientID: "ghost-app", ClientSecret: "secret", Name: "Corp SSO",
	}})
	return s
}

func TestOIDCSignInCreatesThenFindsTheAccount(t *testing.T) {
	idp := newIdP(t)
	s := oidcService(t, idp)
	if s.OIDCName() != "Corp SSO" {
		t.Fatalf("name = %q", s.OIDCName())
	}
	first, err := idp.login(t, s, "good-code")
	if err != nil || first.Email != "ada@corp.example" || first.HasPassword {
		t.Fatalf("first sign-in = %+v, %v", first, err)
	}
	idp.email = "renamed@corp.example" // the identity, not the email, finds the account
	again, err := idp.login(t, s, "good-code")
	if err != nil || again.ID != first.ID {
		t.Fatalf("second sign-in = %+v, %v; want account %d", again, err, first.ID)
	}
}

func TestOIDCRejectsBadCodesAndForgedState(t *testing.T) {
	idp := newIdP(t)
	s := oidcService(t, idp)
	if _, err := idp.login(t, s, "stolen-code"); err == nil {
		t.Fatal("a code the provider rejects signed someone in")
	}
	_, flow, _ := s.StartOIDC(context.Background())
	_, err := s.FinishOIDC(context.Background(), flow, "forged-state", "good-code")
	if _, ok := errors.AsType[*auth.InvalidError](err); !ok {
		t.Fatalf("forged state err = %v, want InvalidError", err)
	}
}

func TestOIDCLinksExistingAccountsOnlyByVerifiedEmail(t *testing.T) {
	idp := newIdP(t)
	s := oidcService(t, idp)
	local, _ := s.SignUp(context.Background(), "ada@corp.example", goodPassword)

	idp.verified = false
	_, err := idp.login(t, s, "good-code")
	if inv, ok := errors.AsType[*auth.InvalidError](err); !ok || !strings.Contains(inv.Message, "already exists") {
		t.Fatalf("unverified email linked an existing account: %v", err)
	}

	idp.verified = true
	linked, err := idp.login(t, s, "good-code")
	if err != nil || linked.ID != local.ID {
		t.Fatalf("verified email = %+v, %v; want link to %d", linked, err, local.ID)
	}
}
