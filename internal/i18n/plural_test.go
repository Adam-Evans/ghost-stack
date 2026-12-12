package i18n

import (
	"context"
	"testing"
	"testing/fstest"
)

func TestPluralsAndFallback(t *testing.T) {
	c, err := newFrom(fstest.MapFS{
		"en.json": {Data: []byte(`{"_name": "English", "%d results": {"one": "%d result", "other": "%d results"}}`)},
		"es.json": {Data: []byte(`{"_name": "Español", "%d results": {"one": "%d resultado", "other": "%d resultados"}}`)},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := func(code string) context.Context {
		l, _ := c.Lookup(code)
		return WithLocale(context.Background(), l)
	}
	en, es := ctx("en"), ctx("es")
	for _, tc := range []struct {
		ctx  context.Context
		n    int
		want string
	}{
		{en, 1, "1 result"}, {en, 3, "3 results"}, {es, 1, "1 resultado"}, {es, 0, "0 resultados"},
	} {
		if got := T(tc.ctx, "%d results", tc.n); got != tc.want {
			t.Errorf("T(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
	if got := T(es, "Nothing has translated this yet, %s", "Ada"); got != "Nothing has translated this yet, Ada" {
		t.Errorf("a missing entry should fall back to English, got %q", got)
	}
	if got := T(context.Background(), "Hello %s", "Ada"); got != "Hello Ada" {
		t.Errorf("no locale in ctx should mean English, got %q", got)
	}
}

func TestBadCataloguesAreRejected(t *testing.T) {
	for name, data := range map[string]string{
		"no name":       `{"Hi": "Hola"}`,
		"no other form": `{"_name": "X", "%d": {"one": "%d"}}`,
		"not json":      `{`,
	} {
		if _, err := newFrom(fstest.MapFS{"es.json": {Data: []byte(data)}}, false); err == nil {
			t.Errorf("%s: loaded without error", name)
		}
	}
}
