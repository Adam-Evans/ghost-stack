// Package i18n translates the app's words and formats numbers and dates for
// the reader's language.
//
// English source text is its own message key: write i18n.T(ctx, "Sign in") and
// a language without that entry shows the English. Catalogues are JSON files
// in locales/, one per language; a value is either the translation or, for a
// message with a count, its plural forms:
//
//	"%d results": {"one": "%d resultado", "other": "%d resultados"}
//
// Two pretend languages exist for testing when pseudo-locales are switched
// on: en-XA (accented and about 40% longer, in brackets, so untranslated or
// clipped text stands out) and ar-XB (English laid out right to left).
package i18n

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/currency"
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/message/catalog"
	"golang.org/x/text/number"
)

//go:embed locales/*.json
var files embed.FS

// Locale is a language the app can be read in.
type Locale struct {
	Code   string // BCP 47, as in lang="…": "en", "es", "en-XA"
	Name   string // its own name for itself, for the language picker
	Dir    string // "ltr" or "rtl"
	Pseudo bool   // a pretend language for testing

	tag     language.Tag
	printer *message.Printer
}

// Default is the language the app is written in.
const Default = "en"

const (
	pseudoAccents = "en-XA"
	pseudoRTL     = "ar-XB"
)

// Catalog holds every language the app offers.
type Catalog struct {
	locales []Locale
	matcher language.Matcher
}

// New loads the embedded catalogues. With pseudo set, en-XA and ar-XB are
// offered too; switch them on in development and tests only.
func New(pseudo bool) (*Catalog, error) {
	sub, err := fs.Sub(files, "locales")
	if err != nil {
		return nil, err
	}
	return newFrom(sub, pseudo)
}

// newFrom loads the catalogues in dir, one <code>.json per language.
func newFrom(dir fs.FS, pseudo bool) (*Catalog, error) {
	b := catalog.NewBuilder(catalog.Fallback(language.English))
	names := map[string]string{}
	entries, err := fs.ReadDir(dir, ".")
	if err != nil {
		return nil, err
	}
	codes := []string{}
	for _, e := range entries {
		code := strings.TrimSuffix(e.Name(), ".json")
		raw, err := fs.ReadFile(dir, e.Name())
		if err != nil {
			return nil, err
		}
		name, err := load(b, code, raw)
		if err != nil {
			return nil, fmt.Errorf("locales/%s: %w", e.Name(), err)
		}
		names[code] = name
		codes = append(codes, code)
	}
	// English first: it's the default, and Accept-Language matching prefers
	// the first supported tag when nothing fits.
	slices.SortFunc(codes, func(a, b string) int {
		switch {
		case a == Default:
			return -1
		case b == Default:
			return 1
		}
		return strings.Compare(a, b)
	})
	if pseudo {
		codes = append(codes, pseudoAccents, pseudoRTL)
		names[pseudoAccents], names[pseudoRTL] = "[Ƥşḗŭḓǿ]", "Pseudo RTL"
	}

	c := &Catalog{}
	var tags []language.Tag
	for _, code := range codes {
		tag := language.MustParse(code)
		l := Locale{Code: code, Name: names[code], Dir: "ltr", Pseudo: code == pseudoAccents || code == pseudoRTL, tag: tag}
		if code == pseudoRTL || rtl(tag) {
			l.Dir = "rtl"
		}
		// Pseudo-locales print the English catalogue and transform it after.
		printTag := tag
		if l.Pseudo {
			printTag = language.English
		}
		l.printer = message.NewPrinter(printTag, message.Catalog(b))
		c.locales = append(c.locales, l)
		tags = append(tags, tag)
	}
	c.matcher = language.NewMatcher(tags)
	return c, nil
}

// load adds one catalogue file to b and returns the language's own name,
// from the file's "_name" entry.
func load(b *catalog.Builder, code string, raw []byte) (string, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", err
	}
	tag, err := language.Parse(code)
	if err != nil {
		return "", err
	}
	var name string
	for key, v := range m {
		if strings.HasPrefix(key, "_") {
			if key == "_name" {
				json.Unmarshal(v, &name)
			}
			continue
		}
		var s string
		if json.Unmarshal(v, &s) == nil {
			if err := b.SetString(tag, key, s); err != nil {
				return "", err
			}
			continue
		}
		var forms map[string]string
		if err := json.Unmarshal(v, &forms); err != nil {
			return "", fmt.Errorf("%q: want a string or plural forms", key)
		}
		if forms["other"] == "" {
			return "", fmt.Errorf("%q: plural forms need \"other\"", key)
		}
		var cases []any
		for _, form := range []string{"zero", "one", "two", "few", "many", "other"} {
			if msg, ok := forms[form]; ok {
				cases = append(cases, form, msg)
			}
		}
		// The count is the first argument.
		if err := b.Set(tag, key, plural.Selectf(1, "%d", cases...)); err != nil {
			return "", err
		}
	}
	if name == "" {
		return "", fmt.Errorf("missing \"_name\"")
	}
	return name, nil
}

func rtl(tag language.Tag) bool {
	base, _ := tag.Base()
	switch base.String() {
	case "ar", "fa", "he", "ur", "ps", "yi", "dv", "sd", "ug", "ku":
		return true
	}
	return false
}

// Locales lists the languages on offer, English first.
func (c *Catalog) Locales() []Locale { return c.locales }

// Lookup returns the locale with this exact code.
func (c *Catalog) Lookup(code string) (Locale, bool) {
	for _, l := range c.locales {
		if strings.EqualFold(l.Code, code) {
			return l, true
		}
	}
	return Locale{}, false
}

// Resolve picks the reader's language: a saved choice, then the cookie, then
// the browser's Accept-Language, then English. Unknown codes are skipped.
func (c *Catalog) Resolve(saved, cookie, acceptLanguage string) Locale {
	for _, code := range []string{saved, cookie} {
		if l, ok := c.Lookup(code); ok && code != "" {
			return l
		}
	}
	if acceptLanguage != "" {
		tags, _, err := language.ParseAcceptLanguage(acceptLanguage)
		if err == nil && len(tags) > 0 {
			_, i, conf := c.matcher.Match(tags...)
			if conf != language.No && !c.locales[i].Pseudo {
				return c.locales[i]
			}
		}
	}
	return c.locales[0]
}

type key struct{}

// WithLocale returns ctx carrying l.
func WithLocale(ctx context.Context, l Locale) context.Context {
	return context.WithValue(ctx, key{}, l)
}

var english = func() Locale {
	c, err := New(false)
	if err != nil {
		panic(err)
	}
	return c.locales[0]
}()

// From returns the locale in ctx, or English.
func From(ctx context.Context) Locale {
	if l, ok := ctx.Value(key{}).(Locale); ok && l.printer != nil {
		return l
	}
	return english
}

// T translates msg into ctx's language and formats args into it, fmt-style.
// msg must be a constant: it is the catalogue key.
func T(ctx context.Context, msg string, args ...any) string {
	return From(ctx).Sprintf(msg, args...)
}

// Sprintf translates msg into l's language and formats args into it.
func (l Locale) Sprintf(msg string, args ...any) string {
	// Pseudo-locales transform the English template, not the formatted text,
	// so arguments (names, counts, user data) come through unchanged.
	switch l.Code {
	case pseudoAccents:
		return l.printer.Sprintf(accented(msg), args...)
	case pseudoRTL:
		return l.printer.Sprintf(rightToLeft(msg), args...)
	}
	return l.printer.Sprintf(msg, args...)
}

var months = [...]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

// Date formats t as a day, short month and year, in the language's order:
// "2 Jan 2006", "2 ene 2006".
func Date(ctx context.Context, t time.Time) string {
	// The year goes in as text: as a number it would get grouping ("2.026").
	return T(ctx, "%[1]d %[2]s %[3]s", t.Day(), T(ctx, months[t.Month()-1]), strconv.Itoa(t.Year()))
}

// DateTime formats t as a day, short month and 24-hour time: "2 Jan 15:04".
func DateTime(ctx context.Context, t time.Time) string {
	return T(ctx, "%[1]d %[2]s %[3]s", t.Day(), T(ctx, months[t.Month()-1]), t.Format("15:04"))
}

// Money formats an amount in minor units (cents, pence; yen have none) of
// the ISO 4217 currency code, the way the reader's language writes it:
// "€1,234.50" in English, "1.234,50 €" in Spanish. Unknown codes are shown
// as the bare code and number.
func Money(ctx context.Context, code string, minor int64) string {
	l := From(ctx)
	unit, err := currency.ParseISO(code)
	if err != nil {
		return code + " " + l.printer.Sprint(minor)
	}
	scale, _ := currency.Standard.Rounding(unit)
	amount := float64(minor)
	for range scale {
		amount /= 10
	}
	symbol := l.printer.Sprint(currency.NarrowSymbol(unit))
	// The message orders symbol (1) and amount (2); languages that write the
	// symbol after the number translate it as "%[2]s %[1]s".
	return T(ctx, "%[1]s%[2]s", symbol, l.printer.Sprint(number.Decimal(amount, number.Scale(scale))))
}

// Mark returns msg as it is. Wrap text made where there is no reader to
// translate for (an error message in a feature package) so the catalogue
// tests find it; Translate it where it is shown.
func Mark(msg string) string { return msg }

// Translate translates text that was marked with Mark, for ctx's reader,
// filling args into its placeholders.
func Translate(ctx context.Context, msg string, args ...any) string {
	return From(ctx).Sprintf(msg, args...)
}

// Number formats n with the language's digit grouping and decimal mark.
func Number(ctx context.Context, n any) string {
	return From(ctx).printer.Sprint(n)
}
