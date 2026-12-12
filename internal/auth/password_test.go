package auth

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/db/dbtest"
	"github.com/Adam-Evans/ghost-stack/internal/store"
)

func TestPasswordHashRoundTrip(t *testing.T) {
	h := hashPassword("correct horse battery staple")
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("hash format = %s", h)
	}
	if !verifyPassword(h, "correct horse battery staple") {
		t.Fatal("right password rejected")
	}
	if verifyPassword(h, "correct horse battery stapler") {
		t.Fatal("wrong password accepted")
	}
	if hashPassword("same") == hashPassword("same") {
		t.Fatal("hashes must be salted")
	}
	for _, bad := range []string{"", "$argon2i$v=19$m=1,t=1,p=1$a$b", "$argon2id$v=19$m=x$a$b", "plain"} {
		if verifyPassword(bad, "x") {
			t.Errorf("malformed hash %q verified", bad)
		}
	}
}

func TestPasswordRules(t *testing.T) {
	tests := map[string]bool{
		strings.Repeat("a", 14):  false,
		strings.Repeat("a", 15):  true,
		strings.Repeat("é", 15):  true, // counts characters, not bytes
		strings.Repeat("a", 128): true,
		strings.Repeat("a", 129): false,
		"short words in a row":   true, // no symbol or digit rules
	}
	for p, ok := range tests {
		if err := checkPassword(p); (err == nil) != ok {
			t.Errorf("checkPassword(%d runes) = %v, want ok=%v", len([]rune(p)), err, ok)
		}
	}
}

func TestLimiterWindow(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	l := &limiter{store.New(dbtest.Open(t)), func() time.Time { return now }}
	allow := func(max int) bool {
		ok, err := l.allow(ctx, "k", max)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	for range 3 {
		l.fail(ctx, "k")
	}
	if allow(3) {
		t.Fatal("allowed after 3 failures with max 3")
	}
	now = now.Add(limitWindow + time.Second)
	if !allow(3) {
		t.Fatal("still blocked after the window")
	}
	l.fail(ctx, "k")
	if !allow(2) {
		t.Fatal("a new window didn't restart the count")
	}
	l.reset(ctx, "k")
	if !allow(1) {
		t.Fatal("reset didn't clear")
	}
}

func TestFlowsAreOneTimeAndExpire(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	f := &flows{store.New(dbtest.Open(t)), func() time.Time { return now }}
	put := func(v int) string {
		id, err := f.put(ctx, "login", v)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	take := func(id, kind string) (int, bool) {
		var v int
		ok, err := f.take(ctx, id, kind, &v)
		if err != nil {
			t.Fatal(err)
		}
		return v, ok
	}
	if _, ok := take(put(42), "register"); ok {
		t.Fatal("taken with the wrong kind")
	}
	id := put(42)
	if v, ok := take(id, "login"); !ok || v != 42 {
		t.Fatalf("take = %v, %v", v, ok)
	}
	if _, ok := take(id, "login"); ok {
		t.Fatal("taken twice")
	}
	id = put(1)
	now = now.Add(flowTTL + time.Second)
	if _, ok := take(id, "login"); ok {
		t.Fatal("expired flow taken")
	}
}

func TestDescribeAgent(t *testing.T) {
	ua := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
	if got := describeAgent(ua); got != "Chrome on macOS" {
		t.Fatalf("got %q", got)
	}
}
