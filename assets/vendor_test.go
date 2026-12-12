package assets

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Renovate bumps HTMX_VERSION in Taskfile.yml but can't download files, so this
// keeps the pin and the vendored copy from drifting: run `task vendor` to fix.
func TestVendoredHTMXMatchesThePin(t *testing.T) {
	taskfile, err := os.ReadFile("../Taskfile.yml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s+HTMX_VERSION:\s*(\S+)`).FindSubmatch(taskfile)
	if m == nil {
		t.Fatal("HTMX_VERSION not found in Taskfile.yml")
	}
	js, err := os.ReadFile("vendor/htmx.min.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), `"`+string(m[1])+`"`) {
		t.Fatalf("assets/vendor/htmx.min.js isn't htmx %s: run `task vendor`", m[1])
	}
}
