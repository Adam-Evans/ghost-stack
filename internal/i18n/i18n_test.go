package i18n_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/i18n"
)

func catalog(t *testing.T, pseudo bool) *i18n.Catalog {
	t.Helper()
	c, err := i18n.New(pseudo)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestResolveOrder(t *testing.T) {
	c := catalog(t, true)
	for _, tc := range []struct{ saved, cookie, accept, want string }{
		{"", "", "", "en"},
		{"es", "en", "en-GB", "es"},               // a saved choice wins
		{"", "es", "en-GB", "es"},                 // then the cookie
		{"", "", "es-MX,es;q=0.9,en;q=0.5", "es"}, // then the browser
		{"", "", "fr-FR,de;q=0.8", "en"},          // nothing offered fits: English
		{"klingon", "zz", "es", "es"},             // unknown codes are skipped
		{"", "", "en-XA", "en"},                   // pseudo-locales are never picked for a browser
		{"", "en-XA", "", "en-XA"},                // but can be chosen
	} {
		if got := c.Resolve(tc.saved, tc.cookie, tc.accept).Code; got != tc.want {
			t.Errorf("Resolve(%q, %q, %q) = %s, want %s", tc.saved, tc.cookie, tc.accept, got, tc.want)
		}
	}
	if c := catalog(t, false); len(c.Locales()) != 2 {
		t.Errorf("without pseudo-locales want en and es, got %d locales", len(c.Locales()))
	}
}

func ctxFor(t *testing.T, c *i18n.Catalog, code string) context.Context {
	l, ok := c.Lookup(code)
	if !ok {
		t.Fatalf("no locale %s", code)
	}
	return i18n.WithLocale(context.Background(), l)
}

func TestNumbersAndDates(t *testing.T) {
	c := catalog(t, false)
	en, es := ctxFor(t, c, "en"), ctxFor(t, c, "es")
	if got := i18n.Number(en, 1234567); got != "1,234,567" {
		t.Errorf("en number = %q", got)
	}
	if got := i18n.Number(es, 1234567); got != "1.234.567" {
		t.Errorf("es number = %q", got)
	}
	for _, tc := range []struct {
		ctx   context.Context
		code  string
		minor int64
		want  string
	}{
		{en, "EUR", 123450, "€1,234.50"},
		{es, "EUR", 123450, "1.234,50 €"},
		{en, "GBP", 999, "£9.99"},
		{en, "JPY", 1200, "¥1,200"}, // yen have no minor unit
		{es, "XXQ", 5, "XXQ 5"},
	} {
		if got := i18n.Money(tc.ctx, tc.code, tc.minor); got != tc.want {
			t.Errorf("Money(%s, %s, %d) = %q, want %q", i18n.From(tc.ctx).Code, tc.code, tc.minor, got, tc.want)
		}
	}
	d := time.Date(2026, time.January, 2, 15, 4, 0, 0, time.UTC)
	if got := i18n.Date(es, d); got != "2 ene 2026" {
		t.Errorf("es date = %q", got)
	}
	if got := i18n.DateTime(en, d); got != "2 Jan 15:04" {
		t.Errorf("en datetime = %q", got)
	}
}

func TestPseudoLocalesKeepArgumentsAndDirection(t *testing.T) {
	c := catalog(t, true)
	xa, xb := ctxFor(t, c, "en-XA"), ctxFor(t, c, "ar-XB")
	got := i18n.T(xa, "Signed in as %s", "ada@example.com")
	if !strings.HasPrefix(got, i18n.PseudoOpen) || !strings.HasSuffix(got, i18n.PseudoClose) || !strings.Contains(got, "ada@example.com") {
		t.Errorf("en-XA = %q: want brackets around it and the argument untouched", got)
	}
	if strings.Contains(got, "Signed") || len([]rune(got)) < len("Signed in as ada@example.com")*13/10 {
		t.Errorf("en-XA = %q: want accented and longer", got)
	}
	if l, _ := c.Lookup("ar-XB"); l.Dir != "rtl" {
		t.Errorf("ar-XB dir = %s", l.Dir)
	}
	if got := i18n.T(xb, "%d results", 4); !strings.Contains(got, "4") || !strings.Contains(got, "‮") {
		t.Errorf("ar-XB = %q", got)
	}
}
