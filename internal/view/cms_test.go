package view

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/Adam-Evans/ghost-stack/internal/cms"
)

func renderMarkdown(t testing.TB, src string) string {
	var b bytes.Buffer
	if err := CMSMarkdown(cms.ParseMarkdown(src)).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestCMSMarkdown(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"paragraphs", "One\nline.\n\nTwo.", `<p>One line.</p><p>Two.</p>`},
		{"headings", "### Three\n#### Four", `<h3>Three</h3><h4>Four</h4>`},
		{"h1 and h2 stay text", "# One\n## Two", `<p># One ## Two</p>`},
		{"bold and italic", "a **b *c* d** e", `<p>a <strong>b <em>c</em> d</strong> e</p>`},
		{"list", "- a\n- **b**\n  more", `<ul><li>a</li><li><strong>b</strong> more</li></ul>`},
		{"ordered list then paragraph", "1. a\n2. b\nafter", `<ol><li>a</li><li>b</li></ol><p>after</p>`},
		{"lists of different kinds", "- a\n1. b", `<ul><li>a</li></ul><ol><li>b</li></ol>`},
		{"link", "see [the *docs*](https://example.com/a?b=1&c=2)", `<p>see <a href="https://example.com/a?b=1&amp;c=2">the *docs*</a></p>`},
		{"site path and fragment", "[a](/about) [b](#top)", `<p><a href="/about">a</a> <a href="#top">b</a></p>`},
		{"mailto", "[mail](mailto:hi@example.com)", `<p><a href="mailto:hi@example.com">mail</a></p>`},
		{"escapes", `\*not italic\* \[x\](y)`, `<p>*not italic* [x](y)</p>`},
		{"unclosed markers", "**a *b [c](", `<p>**a *b [c](</p>`},
		{"html is text", `<script>alert(1)</script><img src=x onerror=alert(1)>`, `<p>&lt;script&gt;alert(1)&lt;/script&gt;&lt;img src=x onerror=alert(1)&gt;</p>`},
		{"javascript link is text", "[x](javascript:alert(1))", `<p>x)</p>`},
		{"JaVaScRiPt link is text", "[x](JaVaScRiPt:alert`1`)", `<p>x</p>`},
		{"data link is text", "[x](data:text/html,hi)", `<p>x</p>`},
		{"protocol-relative is text", "[x](//evil.example)", `<p>x</p>`},
		{"backslash trick is text", `[x](/\evil.example)`, `<p>x</p>`},
		{"quote in href is text", `[x](/a"onmouseover=alert(1))`, `<p>x)</p>`},
		{"empty link text is text", "[](/a) [ ](/b)", `<p>[](/a) [ ](/b)</p>`},
		{"colon in a path is text", "[x](/a:b) [y](#:)", `<p>x y</p>`},
		{"links don't nest", "[a [b](/c)](/d)", `<p>[a <a href="/c">b</a>](/d)</p>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := renderMarkdown(t, tc.src); got != tc.want {
				t.Errorf("\n got %s\nwant %s", got, tc.want)
			}
		})
	}
}

var allowed = map[string]bool{"p": true, "h3": true, "h4": true, "ul": true, "ol": true, "li": true, "strong": true, "em": true, "a": true}

// Whatever an editor types, the output holds only the subset's elements,
// the only attribute is a link's href, and every href is one SafeHref allows.
func FuzzCMSMarkdown(f *testing.F) {
	for _, s := range []string{
		"**a** *b* [c](/d)\n\n- e\n1. f\n### g",
		`<script>alert(1)</script>`, `[x](javascript:alert(1))`, `[x](" onclick="alert(1))`,
		"<a href=javascript:alert(1)>x</a>", `\<b\>`, "[a](/b)[c](https://d)", "***x***", "[[[[",
		"<!--", "<![CDATA[x]]>", "&lt;script&gt;", "\x00<p>", "[x](/a\x00b)",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		out := renderMarkdown(t, src)
		z := html.NewTokenizer(strings.NewReader(out))
		for {
			switch z.Next() {
			case html.ErrorToken:
				return
			case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
				tok := z.Token()
				if !allowed[tok.Data] {
					t.Fatalf("element <%s> in output of %q:\n%s", tok.Data, src, out)
				}
				for _, a := range tok.Attr {
					if tok.Data != "a" || a.Key != "href" || cms.SafeHref(a.Val) == "" {
						t.Fatalf("attribute %s=%q on <%s> in output of %q", a.Key, a.Val, tok.Data, src)
					}
				}
			case html.CommentToken, html.DoctypeToken:
				t.Fatalf("comment or doctype in output of %q:\n%s", src, out)
			}
		}
	})
}

// Hostile input the size of the largest Markdown field renders quickly.
func TestCMSMarkdownHostileInputIsFast(t *testing.T) {
	for _, s := range []string{
		strings.Repeat("[", 20000), strings.Repeat("*", 20000), strings.Repeat("**a", 6666),
		strings.Repeat("[a](", 5000), strings.Repeat("- ", 10000), strings.Repeat("\\", 20000),
	} {
		start := time.Now()
		renderMarkdown(t, s)
		if d := time.Since(start); d > 200*time.Millisecond {
			t.Errorf("%q… took %v", s[:8], d)
		}
	}
}
