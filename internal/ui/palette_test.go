package ui

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// rawColour matches a Tailwind colour utility that names a palette colour
// (text-red-300, bg-white, …) or an arbitrary one (bg-[#123], text-[oklch(…)]).
var rawColour = regexp.MustCompile(`\b(?:bg|text|border(?:-[trblxy])?|ring|ring-offset|fill|stroke|outline|divide|shadow|decoration|accent|caret|placeholder|from|via|to)-(?:(?:red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|slate|gray|zinc|neutral|stone|ghost|ink)-\d{2,3}|white|black|\[(?:#|rgb|hsl|oklch|oklab|lab|lch|color)[^\]]*\])\b`)

// TestPagesUseThemeTokens keeps raw colours out of every view and component,
// so styles/theme.css is the one place that decides how the app looks.
func TestPagesUseThemeTokens(t *testing.T) {
	root := "../"
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() || strings.HasSuffix(name, "_templ.go") || strings.HasSuffix(name, "_test.go") ||
			!(strings.HasSuffix(name, ".templ") || strings.HasSuffix(name, ".go")) {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(src), "\n") {
			for _, m := range rawColour.FindAllString(line, -1) {
				t.Errorf("%s:%d: %s is a raw colour; use a theme token (text-fg-muted, bg-surface, text-danger, …)", path, i+1, m)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

var (
	gridClass      = regexp.MustCompile(`class="([^"]*)"`)
	breakpointCols = regexp.MustCompile(`(^|\s)(sm|md|lg|xl|2xl):grid-cols-`)
	phoneCols      = regexp.MustCompile(`(^|\s)grid-cols-`)
)

// TestGridsHaveAPhoneColumn: a grid given columns only from a breakpoint up
// has an implicit column on phones that grows to its widest content instead
// of the screen, so one long word pushes the page sideways. grid-cols-1
// gives it a column that shrinks.
func TestGridsHaveAPhoneColumn(t *testing.T) {
	files, err := filepath.Glob("../view/*.templ")
	if err != nil {
		t.Fatal(err)
	}
	own, _ := filepath.Glob("*.templ")
	for _, path := range append(files, own...) {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			for _, m := range gridClass.FindAllStringSubmatch(line, -1) {
				cls := " " + m[1] + " "
				if strings.Contains(cls, " grid ") && breakpointCols.MatchString(m[1]) && !phoneCols.MatchString(m[1]) {
					t.Errorf("%s:%d: grid has breakpoint columns but none for phones; add grid-cols-1", path, i+1)
				}
			}
		}
	}
}

// Physical sides don't mirror for right-to-left languages; their logical
// twins (ms-, pe-, start-, text-end, border-s, rounded-e …) do.
var (
	physicalClass = regexp.MustCompile(`(^|[\s:"])-?(?:m[lr]|p[lr]|left|right|border-[lr]|rounded-(?:[lr]|[tb][lr])|text-(?:left|right)|float-(?:left|right)|clear-(?:left|right)|scroll-[mp][lr])(?:-[\w./\[\]%-]+)?($|[\s"])`)
	physicalCSS   = regexp.MustCompile(`(?:^|[\s;{])(?:(?:margin|padding|border|scroll-margin|scroll-padding)-(?:left|right)|left|right|text-align:\s*(?:left|right)|float:\s*(?:left|right))\s*:?`)
)

func TestLayoutMirrorsForRightToLeft(t *testing.T) {
	files, _ := filepath.Glob("../view/*.templ")
	own, _ := filepath.Glob("*.templ")
	for _, path := range append(files, own...) {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			for _, m := range gridClass.FindAllStringSubmatch(line, -1) {
				if physicalClass.MatchString(m[1]) {
					t.Errorf("%s:%d: %q uses a physical side; use the logical class (ms-/me-, ps-/pe-, start-/end-, text-start/end)", path, i+1, m[1])
				}
			}
		}
	}
	css, _ := filepath.Glob("../../styles/*.css")
	for _, path := range css {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if m := physicalCSS.FindString(line); m != "" && strings.Contains(line, ":") {
				t.Errorf("%s:%d: %q is a physical side; use margin-inline-start, inset-inline-end, text-align: start …", path, i+1, strings.TrimSpace(m))
			}
		}
	}
}
