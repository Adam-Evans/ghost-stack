package assets

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

var (
	jsComment = regexp.MustCompile(`(?m)^\s*//.*$|/\*[\s\S]*?\*/`)
	jsString  = regexp.MustCompile("'[^'\\n]*'|\"[^\"\\n]*\"|`[^`]*`")
	prose     = regexp.MustCompile(`\p{Lu}\p{Ll}+ \p{Ll}+`)
)

// People read words only from the server, where they're translated: a
// sentence written into a script would show in English whatever the
// language. Scripts take their words from data- attributes instead.
func TestScriptsHaveNoProse(t *testing.T) {
	files, _ := filepath.Glob("js/*.js")
	if len(files) == 0 {
		t.Fatal("no scripts found")
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range jsString.FindAllString(jsComment.ReplaceAllString(string(src), ""), -1) {
			if prose.MatchString(s) {
				t.Errorf("%s: %s reads as prose; render it translated in a data- attribute", f, s)
			}
		}
	}
}
