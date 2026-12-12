// Integration tests: the service over real SQLite, with a movable clock.
package auth_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/auth"
	"github.com/Adam-Evans/ghost-stack/internal/db"
	"github.com/Adam-Evans/ghost-stack/internal/jobs"
)

const goodPassword = "correct horse battery staple"

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

type outbox struct {
	mu   sync.Mutex
	sent []string // "to|subject|body"
}

func (o *outbox) Send(_ context.Context, to, subject, body string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.sent = append(o.sent, to+"|"+subject+"|"+body)
	return nil
}

func newService(t *testing.T, cfg auth.Config) (*auth.Service, *clock, *jobs.Queue) {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	c := &clock{time.Unix(1_800_000_000, 0)}
	cfg.Now = c.Now
	if cfg.BaseURL == "" {
		cfg.BaseURL = "http://localhost:8080"
	}
	q := jobs.New(conn, jobs.Options{Now: c.Now})
	cfg.Jobs = q
	s, err := auth.NewService(conn, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s, c, q
}

func TestSignUpAndPasswordLogin(t *testing.T) {
	s, _, _ := newService(t, auth.Config{})
	ctx := context.Background()

	u, err := s.SignUp(ctx, " ada@example.com ", goodPassword)
	if err != nil || u.Email != "ada@example.com" || !u.HasPassword {
		t.Fatalf("SignUp = %+v, %v", u, err)
	}
	for _, tc := range []struct{ email, pass, want string }{
		{"ADA@example.com", goodPassword, "already has an account"}, // emails compare case-insensitively
		{"not an email", goodPassword, "email address like"},
		{"bob@example.com", "too short", "at least 15"},
	} {
		_, err := s.SignUp(ctx, tc.email, tc.pass)
		if inv, ok := errors.AsType[*auth.InvalidError](err); !ok || !strings.Contains(inv.Error(), tc.want) {
			t.Errorf("SignUp(%q) err = %v, want %q", tc.email, err, tc.want)
		}
	}

	if got, err := s.PasswordLogin(ctx, "Ada@Example.com", goodPassword, "1.2.3.4"); err != nil || got.ID != u.ID {
		t.Fatalf("login = %+v, %v", got, err)
	}
	for _, email := range []string{"ada@example.com", "nobody@example.com"} {
		if _, err := s.PasswordLogin(ctx, email, "wrong password entirely", "1.2.3.4"); !errors.Is(err, auth.ErrBadCredentials) {
			t.Errorf("bad login for %s = %v, want the same ErrBadCredentials", email, err)
		}
	}
}

func TestPasswordLoginIsRateLimitedPerAccount(t *testing.T) {
	s, c, _ := newService(t, auth.Config{})
	ctx := context.Background()
	s.SignUp(ctx, "ada@example.com", goodPassword)
	for i := range 10 {
		s.PasswordLogin(ctx, "ada@example.com", "wrong password entirely", "10.0.0."+string(rune('0'+i)))
	}
	if _, err := s.PasswordLogin(ctx, "ada@example.com", goodPassword, "10.0.0.99"); !errors.Is(err, auth.ErrRateLimited) {
		t.Fatalf("11th try from a new IP = %v, want ErrRateLimited", err)
	}
	c.now = c.now.Add(16 * time.Minute)
	if _, err := s.PasswordLogin(ctx, "ada@example.com", goodPassword, "10.0.0.99"); err != nil {
		t.Fatalf("after the window = %v", err)
	}
}

func TestSessionsExpireAndEnd(t *testing.T) {
	s, c, _ := newService(t, auth.Config{})
	ctx := context.Background()
	u, _ := s.SignUp(ctx, "ada@example.com", goodPassword)

	token, err := s.StartSession(ctx, u.ID, "Mozilla/5.0 (X11; Linux x86_64) Chrome/131.0")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.SessionUser(ctx, token); err != nil || got.ID != u.ID {
		t.Fatalf("SessionUser = %+v, %v", got, err)
	}
	if _, err := s.SessionUser(ctx, token+"x"); !errors.Is(err, auth.ErrNotFound) {
		t.Fatal("a wrong token found a session")
	}

	// Used every 6 days, a session survives idle checks but not the 30-day cap.
	for range 4 {
		c.now = c.now.Add(6 * 24 * time.Hour)
		if _, err := s.SessionUser(ctx, token); err != nil {
			t.Fatalf("active session ended early: %v", err)
		}
	}
	c.now = c.now.Add(7 * 24 * time.Hour)
	if _, err := s.SessionUser(ctx, token); !errors.Is(err, auth.ErrNotFound) {
		t.Fatal("session outlived MaxAge")
	}

	idle, _ := s.StartSession(ctx, u.ID, "")
	c.now = c.now.Add(auth.IdleTimeout + time.Minute)
	if _, err := s.SessionUser(ctx, idle); !errors.Is(err, auth.ErrNotFound) {
		t.Fatal("idle session survived")
	}

	a, _ := s.StartSession(ctx, u.ID, "curl/8")
	b, _ := s.StartSession(ctx, u.ID, "curl/8")
	list, _ := s.Sessions(ctx, u.ID, a)
	if len(list) != 2 || !(list[0].Current || list[1].Current) {
		t.Fatalf("sessions = %+v", list)
	}
	if n, _ := s.EndOtherSessions(ctx, u.ID, a); n != 1 {
		t.Fatalf("ended %d others, want 1", n)
	}
	if _, err := s.SessionUser(ctx, b); !errors.Is(err, auth.ErrNotFound) {
		t.Fatal("other session survived sign-out-everywhere")
	}
	s.EndSession(ctx, a)
	if _, err := s.SessionUser(ctx, a); !errors.Is(err, auth.ErrNotFound) {
		t.Fatal("ended session still works")
	}
}

func TestLoginLinks(t *testing.T) {
	box := &outbox{}
	s, c, q := newService(t, auth.Config{Mailer: box, BaseURL: "https://app.example.com"})
	ctx := context.Background()
	u, _ := s.SignUp(ctx, "ada@example.com", "")

	s.SendLoginLink(ctx, "nobody@example.com", "ip")
	if n, err := q.Work(ctx); err != nil || n != 0 || len(box.sent) != 0 {
		t.Fatalf("unknown email: ran %d jobs, err %v, sent %d (should be silent)", n, err, len(box.sent))
	}
	if err := s.SendLoginLink(ctx, "ada@example.com", "ip"); err != nil || len(box.sent) != 0 {
		t.Fatalf("send: %v; %d sent inline, want 0 (queued)", err, len(box.sent))
	}
	if _, err := q.Work(ctx); err != nil || len(box.sent) != 1 {
		t.Fatalf("after Work: %v, %d sent", err, len(box.sent))
	}
	_, link, _ := strings.Cut(box.sent[0], "https://app.example.com/login/link?token=")
	token, _, _ := strings.Cut(link, "\n")
	token, _ = url.QueryUnescape(token)

	got, err := s.UseLoginLink(ctx, token)
	if err != nil || got.ID != u.ID {
		t.Fatalf("UseLoginLink = %+v, %v", got, err)
	}
	if _, err := s.UseLoginLink(ctx, token); !errors.Is(err, auth.ErrNotFound) {
		t.Fatal("link worked twice")
	}

	s.SendLoginLink(ctx, "ada@example.com", "ip")
	q.Work(ctx)
	_, link, _ = strings.Cut(box.sent[1], "token=")
	token, _, _ = strings.Cut(link, "\n")
	c.now = c.now.Add(16 * time.Minute)
	if _, err := s.UseLoginLink(ctx, token); !errors.Is(err, auth.ErrNotFound) {
		t.Fatal("expired link worked")
	}
}

func TestPasskeyRegistrationStartsACeremony(t *testing.T) {
	s, _, _ := newService(t, auth.Config{BaseURL: "https://app.example.com", AppName: "GHOST"})
	ctx := context.Background()
	u, _ := s.SignUp(ctx, "ada@example.com", "")
	opts, flow, err := s.BeginPasskeyRegistration(ctx, u.ID)
	if err != nil || flow == "" {
		t.Fatal(err)
	}
	pk := opts.Response
	if pk.RelyingParty.ID != "app.example.com" || pk.User.Name != "ada@example.com" || len(pk.Challenge) < 16 {
		t.Fatalf("options = %+v", pk)
	}
	if pk.AuthenticatorSelection.ResidentKey != "required" {
		t.Fatal("passkeys must be discoverable for email-free sign-in")
	}
	if _, _, err := s.BeginPasskeyLogin(); err != nil {
		t.Fatal(err)
	}
	// The browser half of the ceremony is covered by e2e/auth.mjs with a virtual authenticator.
}

func TestLoginLinksAreRateLimitedPerIP(t *testing.T) {
	s, _, _ := newService(t, auth.Config{Mailer: &outbox{}})
	ctx := context.Background()
	for i := range 50 {
		if err := s.SendLoginLink(ctx, fmt.Sprintf("u%d@example.com", i), "6.6.6.6"); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
	}
	if err := s.SendLoginLink(ctx, "victim@example.com", "6.6.6.6"); !errors.Is(err, auth.ErrRateLimited) {
		t.Fatalf("51st address from one IP = %v, want ErrRateLimited", err)
	}
	if err := s.SendLoginLink(ctx, "victim@example.com", "7.7.7.7"); err != nil {
		t.Fatalf("other IP blocked: %v", err)
	}
}

func TestPruneRemovesExpiredSessionsAndLinks(t *testing.T) {
	box := &outbox{}
	s, c, q := newService(t, auth.Config{Mailer: box})
	ctx := context.Background()
	u, _ := s.SignUp(ctx, "ada@example.com", "")
	token, _ := s.StartSession(ctx, u.ID, "")
	s.SendLoginLink(ctx, "ada@example.com", "ip")
	q.Work(ctx)

	c.now = c.now.Add(auth.IdleTimeout + time.Hour)
	q.Enqueue(ctx, "auth.prune", struct{}{})
	if n, err := q.Work(ctx); err != nil || n != 1 {
		t.Fatalf("prune: ran %d, %v", n, err)
	}
	if _, err := s.SessionUser(ctx, token); !errors.Is(err, auth.ErrNotFound) {
		t.Fatal("expired session survived the prune")
	}
}

func TestLinkJobsQueuedBeforeMailIsTurnedOffDieCleanly(t *testing.T) {
	s, _, q := newService(t, auth.Config{Mailer: &outbox{}})
	ctx := context.Background()
	s.SignUp(ctx, "ada@example.com", "")
	s.SendLoginLink(ctx, "ada@example.com", "ip")

	// The same database after a restart with SMTP_URL removed.
	off, err := auth.New(nil, auth.Config{BaseURL: "http://localhost", Jobs: q})
	if err != nil || off.EmailLinks() {
		t.Fatalf("New = %v, links %v", err, off.EmailLinks())
	}
	q.Work(ctx)
	dead, _ := q.DeadJobs(ctx)
	if len(dead) != 1 || dead[0].Attempts != 1 || !strings.Contains(dead[0].LastError, "no mailer") {
		t.Fatalf("dead = %+v, want one job dead on its first attempt", dead)
	}
}
