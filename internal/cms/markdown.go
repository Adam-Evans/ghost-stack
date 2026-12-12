package cms

import (
	"strings"
	"unicode"
)

// The CMS's Markdown is a small subset: paragraphs, ### and #### headings,
// - and 1. lists, **bold**, *italic*, [links](url) and \ escapes. Parsing
// never fails: anything else is text. It yields a tree, not HTML, so the
// views render it with templ's escaping and no markup from editors survives.

// MDKind is a kind of Markdown block.
type MDKind int

const (
	MDParagraph MDKind = iota
	MDHeading3
	MDHeading4
	MDList
	MDOrderedList
)

// MDBlock is a paragraph, heading or list. Lists keep each item in Items;
// paragraphs and headings use Inline.
type MDBlock struct {
	Kind   MDKind
	Inline []Inline
	Items  [][]Inline
}

// InlineKind is a kind of inline run.
type InlineKind int

const (
	InlineText InlineKind = iota
	InlineStrong
	InlineEm
	InlineLink
)

// Inline is a run of text. Strong, Em and Link hold their content in
// Children; Text holds Text. Href is set only on links, and only to an
// allowed URL (see SafeHref).
type Inline struct {
	Kind     InlineKind
	Text     string
	Href     string
	Children []Inline
}

// ParseMarkdown parses the CMS's Markdown subset.
func ParseMarkdown(src string) []MDBlock {
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	var (
		out   []MDBlock
		para  []string
		list  *MDBlock
		items [][]string
	)
	flush := func() {
		if len(para) > 0 {
			out = append(out, MDBlock{Kind: MDParagraph, Inline: parseInline(strings.Join(para, " "), 0)})
			para = nil
		}
		if list != nil {
			for _, it := range items {
				list.Items = append(list.Items, parseInline(strings.Join(it, " "), 0))
			}
			out = append(out, *list)
			list, items = nil, nil
		}
	}
	item := func(kind MDKind, text string) {
		if len(para) > 0 || (list != nil && list.Kind != kind) {
			flush()
		}
		if list == nil {
			list = &MDBlock{Kind: kind}
		}
		items = append(items, []string{text})
	}
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			flush()
		case strings.HasPrefix(trimmed, "#### "):
			flush()
			out = append(out, MDBlock{Kind: MDHeading4, Inline: parseInline(strings.TrimSpace(trimmed[5:]), 0)})
		case strings.HasPrefix(trimmed, "### "):
			flush()
			out = append(out, MDBlock{Kind: MDHeading3, Inline: parseInline(strings.TrimSpace(trimmed[4:]), 0)})
		case strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* "):
			item(MDList, strings.TrimSpace(trimmed[2:]))
		case orderedItem(trimmed) > 0:
			item(MDOrderedList, strings.TrimSpace(trimmed[orderedItem(trimmed):]))
		case list != nil && line != trimmed:
			items[len(items)-1] = append(items[len(items)-1], trimmed)
		default:
			if list != nil {
				flush()
			}
			para = append(para, trimmed)
		}
	}
	flush()
	return out
}

// orderedItem returns the length of a "12. " marker, or 0.
func orderedItem(s string) int {
	i := 0
	for i < len(s) && i < 9 && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > 0 && strings.HasPrefix(s[i:], ". ") {
		return i + 2
	}
	return 0
}

const escapable = "\\`*_[]()#+-.!"

// maxDepth bounds nesting (a link in italics in bold), which keeps parsing
// linear-ish on hostile input.
const maxDepth = 3

func parseInline(s string, depth int) []Inline {
	var out []Inline
	var text strings.Builder
	emit := func(in Inline) {
		if text.Len() > 0 {
			out = append(out, Inline{Kind: InlineText, Text: text.String()})
			text.Reset()
		}
		out = append(out, in)
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && strings.IndexByte(escapable, s[i+1]) >= 0:
			text.WriteByte(s[i+1])
			i += 2
			continue
		case depth < maxDepth && strings.HasPrefix(s[i:], "**"):
			if end := strings.Index(s[i+2:], "**"); end > 0 {
				emit(Inline{Kind: InlineStrong, Children: parseInline(s[i+2:i+2+end], depth+1)})
				i += 2 + end + 2
				continue
			}
			// An unclosed ** is two literal stars, not the start of italics.
			text.WriteString("**")
			i += 2
			continue
		case depth < maxDepth && c == '*':
			if end := closingStar(s[i+1:]); end > 0 {
				emit(Inline{Kind: InlineEm, Children: parseInline(s[i+1:i+1+end], depth+1)})
				i += 1 + end + 1
				continue
			}
		case depth < maxDepth && c == '[':
			if label, href, n, ok := link(s[i:]); ok {
				if safe := SafeHref(href); safe != "" {
					emit(Inline{Kind: InlineLink, Href: safe, Children: parseInline(label, maxDepth)})
				} else {
					emit(Inline{Kind: InlineText, Text: label})
				}
				i += n
				continue
			}
		}
		text.WriteByte(c)
		i++
	}
	if text.Len() > 0 {
		out = append(out, Inline{Kind: InlineText, Text: text.String()})
	}
	return out
}

// closingStar finds a lone * that isn't part of **.
func closingStar(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] != '*' {
			continue
		}
		if i+1 < len(s) && s[i+1] == '*' {
			i++
			continue
		}
		return i
	}
	return -1
}

// link reads "[label](href)" at the start of s.
func link(s string) (label, href string, n int, ok bool) {
	mid := strings.Index(s, "](")
	// An empty label would make a link with no name for screen readers.
	if mid < 2 || strings.TrimSpace(s[1:mid]) == "" || strings.ContainsAny(s[1:mid], "[]") {
		return "", "", 0, false
	}
	end := strings.IndexByte(s[mid+2:], ')')
	if end < 1 {
		return "", "", 0, false
	}
	return s[1:mid], s[mid+2 : mid+2+end], mid + 2 + end + 1, true
}

// SafeHref returns href if a link may point there: http(s), mailto, a path
// on this site or a fragment. Anything else, javascript: and data: included,
// returns "".
func SafeHref(href string) string {
	if href == "" || len(href) > 2000 || strings.ContainsFunc(href, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\\' || r == '"' || r == '<' || r == '>'
	}) {
		return ""
	}
	lower := strings.ToLower(href)
	switch {
	case strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "mailto:"):
		return href
	// Paths and fragments have no colon, so nothing can read them as a scheme.
	case (strings.HasPrefix(href, "/") && !strings.HasPrefix(href, "//") || strings.HasPrefix(href, "#")) && !strings.Contains(href, ":"):
		return href
	}
	return ""
}
