package auth

import (
	"strings"
	"testing"
	"time"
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
	now := time.Unix(0, 0)
	l := newLimiter(func() time.Time { return now })
	for range 3 {
		l.fail("k")
	}
	if l.allow("k", 3) {
		t.Fatal("allowed after 3 failures with max 3")
	}
	now = now.Add(limitWindow + time.Second)
	if !l.allow("k", 3) {
		t.Fatal("still blocked after the window")
	}
	l.fail("k")
	l.reset("k")
	if !l.allow("k", 1) {
		t.Fatal("reset didn't clear")
	}
}

func TestFlowsAreOneTimeAndExpire(t *testing.T) {
	now := time.Unix(0, 0)
	f := newFlows(func() time.Time { return now })
	id := f.put("login", 42)
	if _, ok := f.take(id, "register"); ok {
		t.Fatal("taken with the wrong kind")
	}
	id = f.put("login", 42)
	if v, ok := f.take(id, "login"); !ok || v != 42 {
		t.Fatalf("take = %v, %v", v, ok)
	}
	if _, ok := f.take(id, "login"); ok {
		t.Fatal("taken twice")
	}
	id = f.put("login", 1)
	now = now.Add(flowTTL + time.Second)
	if _, ok := f.take(id, "login"); ok {
		t.Fatal("expired flow taken")
	}
}

func TestDescribeAgent(t *testing.T) {
	ua := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
	if got := describeAgent(ua); got != "Chrome on macOS" {
		t.Fatalf("got %q", got)
	}
}
