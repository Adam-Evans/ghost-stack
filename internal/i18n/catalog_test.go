package i18n

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// message matches a translated literal: T(ctx, "…") or i18n.T(r.Context(), "…").
var tCall = regexp.MustCompile(`\bT\([^,()]+(?:\(\))?, ("(?:[^"\\]|\\.)*")`)

// usedMessages is every message the app's source passes to T, plus the
// month names Date builds from.
func usedMessages(t *testing.T) map[string]string {
	t.Helper()
	used := map[string]string{}
	for _, m := range months {
		used[m] = "i18n.go (months)"
	}
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name := d.Name()
		generated := strings.HasSuffix(name, "_templ.go") || strings.HasSuffix(name, "_test.go")
		if generated || !(strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".templ")) {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range tCall.FindAllStringSubmatch(string(src), -1) {
			s, err := strconv.Unquote(m[1])
			if err != nil {
				t.Errorf("%s: %s: %v", path, m[1], err)
				continue
			}
			used[s] = path
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return used
}

// Every message must be translated in every language but English, and a
// catalogue must not keep messages nothing uses any more.
func TestCataloguesAreComplete(t *testing.T) {
	used := usedMessages(t)
	if len(used) < 20 {
		t.Fatalf("found only %d messages; is the pattern still matching?", len(used))
	}
	paths, _ := filepath.Glob("locales/*.json")
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var cat map[string]json.RawMessage
		if err := json.Unmarshal(raw, &cat); err != nil {
			t.Fatal(err)
		}
		english := filepath.Base(path) == Default+".json"
		var missing []string
		if !english {
			for msg, where := range used {
				if _, ok := cat[msg]; !ok {
					missing = append(missing, strconv.Quote(msg)+" ("+where+")")
				}
			}
		}
		slices.Sort(missing)
		for _, m := range missing {
			t.Errorf("%s: missing %s", path, m)
		}
		for msg := range cat {
			if _, ok := used[msg]; !ok && !strings.HasPrefix(msg, "_") {
				t.Errorf("%s: %q is not used anywhere; delete it", path, msg)
			}
		}
	}
}

// A translation must keep the original's placeholders, or Sprintf prints
// %!d(MISSING) and friends.
func TestTranslationsKeepPlaceholders(t *testing.T) {
	paths, _ := filepath.Glob("locales/*.json")
	for _, path := range paths {
		raw, _ := os.ReadFile(path)
		var cat map[string]json.RawMessage
		json.Unmarshal(raw, &cat)
		for key, v := range cat {
			if strings.HasPrefix(key, "_") {
				continue
			}
			var forms []string
			var s string
			if json.Unmarshal(v, &s) == nil {
				forms = []string{s}
			} else {
				var m map[string]string
				json.Unmarshal(v, &m)
				for _, f := range m {
					forms = append(forms, f)
				}
			}
			want := placeholders(key)
			for _, f := range forms {
				if got := placeholders(f); !slices.Equal(got, want) {
					t.Errorf("%s: %q → %q: placeholders %v, want %v", path, key, f, got, want)
				}
			}
		}
	}
}

func placeholders(s string) []string {
	var out []string
	for _, v := range verb.FindAllString(s, -1) {
		if v != "%%" {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}
