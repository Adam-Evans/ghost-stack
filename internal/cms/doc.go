package cms

import (
	"bytes"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Adam-Evans/ghost-stack/internal/i18n"
)

// Text is one piece of wording in every language it has been written in,
// keyed by language code.
type Text map[string]string

// Doc is a page: its address and title in each language, and its blocks in
// order. Every language shares the blocks; only the wording differs.
type Doc struct {
	Slug        Text    `json:"slug"`
	Title       Text    `json:"title"`
	Description Text    `json:"description,omitempty"`
	Blocks      []Block `json:"blocks"`
}

// Block is one section of a page. Its type decides which text and media
// fields it has (see BlockTypes).
type Block struct {
	ID    string            `json:"id"`
	Type  string            `json:"type"`
	Text  map[string]Text   `json:"text,omitempty"`
	Media map[string]string `json:"media,omitempty"`
}

// FieldKind says how a text field is written and shown.
type FieldKind int

const (
	Plain    FieldKind = iota // one line, shown as written
	Markdown                  // paragraphs in the CMS's small Markdown subset
)

// TextField is one text field of a block type.
type TextField struct {
	Name     string
	Kind     FieldKind
	Required bool
	Max      int // characters, in any one language
}

// BlockType lists a kind of block's fields. Adding a kind of block is one
// entry here plus its renderer and form.
type BlockType struct {
	Text  []TextField
	Media []string // image fields, all required
}

// BlockTypes are the blocks an editor can use.
var BlockTypes = map[string]BlockType{
	"text": {Text: []TextField{
		{Name: "heading", Kind: Plain, Max: 120},
		{Name: "body", Kind: Markdown, Required: true, Max: 20000},
	}},
	"image": {
		Text: []TextField{
			{Name: "alt", Kind: Plain, Required: true, Max: 300},
			{Name: "caption", Kind: Plain, Max: 300},
		},
		Media: []string{"image"},
	},
}

const (
	maxDocBytes = 256 << 10 // matches the CHECK on cms_revisions.doc
	maxBlocks   = 100
	maxTitle    = 120
	maxDesc     = 300
)

var (
	slugPattern    = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	blockIDPattern = regexp.MustCompile(`^[a-z2-7]{8}$`)
	mediaPattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	idEncoding     = base32.StdEncoding.WithPadding(base32.NoPadding)
)

// Clone returns a deep copy, for editing without touching a revision.
func (d Doc) Clone() Doc {
	b, _ := json.Marshal(d)
	var c Doc
	json.Unmarshal(b, &c)
	for _, t := range []*Text{&c.Slug, &c.Title, &c.Description} {
		if *t == nil {
			*t = Text{}
		}
	}
	return c
}

// NewBlockID returns a random ID for a new block. IDs are stable across
// revisions, so the editor can tell a moved block from a new one.
func NewBlockID() string {
	b := make([]byte, 5)
	rand.Read(b)
	return strings.ToLower(idEncoding.EncodeToString(b))
}

// Missing names a field that has no wording in some language. Block is the
// block's index, or -1 for the page's own fields.
type Missing struct {
	Block int
	Field string
}

// Complete lists the fields that need wording in lang before the page can
// be shown in it. A field needs wording when its type requires it, or when
// the default language has some: a heading written in English but not in
// Spanish would otherwise vanish from the Spanish page.
func (d Doc) Complete(lang, def string) []Missing {
	var out []Missing
	need := func(block int, field string, t Text, required bool) {
		if (required || strings.TrimSpace(t[def]) != "") && strings.TrimSpace(t[lang]) == "" {
			out = append(out, Missing{block, field})
		}
	}
	need(-1, "slug", d.Slug, true)
	need(-1, "title", d.Title, true)
	need(-1, "description", d.Description, false)
	for i, b := range d.Blocks {
		for _, f := range BlockTypes[b.Type].Text {
			need(i, f.Name, b.Text[f.Name], f.Required)
		}
		// A block saved before its image was chosen is a draft in every language.
		for _, name := range BlockTypes[b.Type].Media {
			if b.Media[name] == "" {
				out = append(out, Missing{i, name})
			}
		}
	}
	return out
}

func invalid(msg string, args ...any) error { return &InvalidError{Message: msg, Args: args} }

// decode parses a stored doc. Languages no longer offered are dropped, so a
// language removed from the app is never shown.
func decode(raw string, langs []string) (Doc, error) {
	var d Doc
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return Doc{}, err
	}
	keep := func(t Text) {
		for code := range t {
			if !slices.Contains(langs, code) {
				delete(t, code)
			}
		}
	}
	keep(d.Slug)
	keep(d.Title)
	keep(d.Description)
	for _, b := range d.Blocks {
		for _, t := range b.Text {
			keep(t)
		}
	}
	return d, nil
}

// encode checks a doc an editor wrote and returns it as stored.
func encode(d Doc, langs []string) (string, error) {
	if len(d.Blocks) > maxBlocks {
		return "", invalid(i18n.Mark("A page can have at most %d blocks."), maxBlocks)
	}
	text := func(field string, t Text, max int, line bool) error {
		for code, s := range t {
			if !slices.Contains(langs, code) {
				return invalid(i18n.Mark("%[1]s has wording in %[2]s, which this site doesn't offer."), field, code)
			}
			if utf8.RuneCountInString(s) > max {
				return invalid(i18n.Mark("%[1]s is longer than %[2]d characters."), field, max)
			}
			if !utf8.ValidString(s) || (line && strings.ContainsAny(s, "\r\n")) {
				return invalid(i18n.Mark("%s must be a single line of text."), field)
			}
		}
		return nil
	}
	if err := text("slug", d.Slug, 80, true); err != nil {
		return "", err
	}
	for code, s := range d.Slug {
		if s != "" && !slugPattern.MatchString(s) {
			return "", invalid(i18n.Mark("The %s address can only use lower-case letters, digits and single hyphens."), code)
		}
	}
	if err := text("title", d.Title, maxTitle, true); err != nil {
		return "", err
	}
	if err := text("description", d.Description, maxDesc, true); err != nil {
		return "", err
	}
	seen := map[string]bool{}
	for _, b := range d.Blocks {
		bt, ok := BlockTypes[b.Type]
		if !ok {
			return "", invalid(i18n.Mark("There's no kind of block called %q."), b.Type)
		}
		if !blockIDPattern.MatchString(b.ID) || seen[b.ID] {
			return "", invalid(i18n.Mark("Block IDs must be unique, 8 characters from NewBlockID."))
		}
		seen[b.ID] = true
		for name, t := range b.Text {
			f, ok := field(bt, name)
			if !ok {
				return "", invalid(i18n.Mark("A %[1]s block has no field called %[2]q."), b.Type, name)
			}
			if err := text(name, t, f.Max, f.Kind == Plain); err != nil {
				return "", err
			}
		}
		for name, hash := range b.Media {
			if !slices.Contains(bt.Media, name) {
				return "", invalid(i18n.Mark("A %[1]s block has no field called %[2]q."), b.Type, name)
			}
			if !mediaPattern.MatchString(hash) {
				return "", invalid(i18n.Mark("%s isn't an uploaded image."), name)
			}
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(d); err != nil {
		return "", err
	}
	if buf.Len() > maxDocBytes {
		return "", invalid(i18n.Mark("This page is too large to save. Split it into smaller pages."))
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

func field(bt BlockType, name string) (TextField, bool) {
	for _, f := range bt.Text {
		if f.Name == name {
			return f, true
		}
	}
	return TextField{}, false
}
