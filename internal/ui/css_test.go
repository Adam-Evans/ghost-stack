package ui

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

var (
	literalColour = regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b|\b(rgba?|hsla?|oklch|oklab|lab|lch|hwb|color)\(|\b(white|black|red|green|blue|gray|grey|silver|purple|orange|yellow|pink)\b`)
	declaration   = regexp.MustCompile(`([a-z-]+)\s*:\s*([^;{}]+)`)
	tokenOnly     = map[string]bool{"font-family": true, "border-radius": true, "box-shadow": true}
)

// TestUICSSUsesTokens keeps every colour, font, radius and shadow in
// styles/theme.css, so swapping that one file restyles every component.
func TestUICSSUsesTokens(t *testing.T) {
	src, err := os.ReadFile("../../styles/ui.css")
	if err != nil {
		t.Fatal(err)
	}
	css := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(string(src), "")
	for _, d := range declaration.FindAllStringSubmatch(css, -1) {
		prop, value := d[1], strings.TrimSpace(d[2])
		if literalColour.MatchString(value) {
			t.Errorf("%s: %s has a literal colour; use a --color-* token from theme.css", prop, value)
		}
		if tokenOnly[prop] && !strings.HasPrefix(value, "var(--") {
			t.Errorf("%s: %s must come from a theme.css token", prop, value)
		}
	}
}
