// Integration tests: the service over real SQLite.
package cms_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/cms"
	"github.com/Adam-Evans/ghost-stack/internal/db"
)

const ed = "ed@example.com"

func newService(t *testing.T, langs ...string) (*cms.Service, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cms.db")
	return open(t, path, langs...), path
}

func open(t *testing.T, path string, langs ...string) *cms.Service {
	t.Helper()
	conn, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	s, err := cms.NewService(conn, cms.Config{Languages: langs, Reserved: []string{"shop"}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func about() cms.Doc {
	return cms.Doc{
		Slug:  cms.Text{"en": "about"},
		Title: cms.Text{"en": "About us"},
		Blocks: []cms.Block{{
			ID: cms.NewBlockID(), Type: "text",
			Text: map[string]cms.Text{"body": {"en": "We fix things."}},
		}},
	}
}

func inSpanish(d cms.Doc) cms.Doc {
	d.Slug["es"] = "sobre-nosotros"
	d.Title["es"] = "Sobre nosotros"
	d.Blocks[0].Text["body"]["es"] = "Arreglamos cosas."
	return d
}

func TestPublishShowsOnlyCompleteLanguages(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t, "en", "es")

	r1, err := s.Create(ctx, ed, about())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Live(ctx, "en", "about"); !errors.Is(err, cms.ErrNotFound) {
		t.Fatalf("draft is live before publishing: %v", err)
	}
	if err := s.Publish(ctx, r1.PageID, r1.ID); err != nil {
		t.Fatal(err)
	}
	p, err := s.Live(ctx, "en", "about")
	if err != nil || p.RevisionID != r1.ID {
		t.Fatalf("Live(en) = %+v, %v; want revision %d", p, err, r1.ID)
	}
	if got := s.Status(r1.Doc)["es"]; len(got) != 3 {
		t.Errorf("Spanish missing %v, want slug, title and body", got)
	}
	if langs, _ := s.LiveLanguages(ctx, r1.PageID); !reflect.DeepEqual(langs, map[string]string{"en": "about"}) {
		t.Errorf("live languages = %v, want only en", langs)
	}

	r2, err := s.Save(ctx, ed, r1.PageID, r1.ID, inSpanish(about()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Live(ctx, "es", "sobre-nosotros"); !errors.Is(err, cms.ErrNotFound) {
		t.Fatalf("saved but unpublished Spanish is live: %v", err)
	}
	if p, _ := s.Live(ctx, "en", "about"); p.RevisionID != r1.ID {
		t.Fatalf("readers see revision %d, want the published %d", p.RevisionID, r1.ID)
	}
	if err := s.Publish(ctx, r1.PageID, r2.ID); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Live(ctx, "es", "sobre-nosotros"); err != nil || p.Doc.Title["es"] != "Sobre nosotros" {
		t.Fatalf("Live(es) = %+v, %v", p, err)
	}

	if err := s.Unpublish(ctx, r1.PageID); err != nil {
		t.Fatal(err)
	}
	for _, l := range [][2]string{{"en", "about"}, {"es", "sobre-nosotros"}} {
		if _, err := s.Live(ctx, l[0], l[1]); !errors.Is(err, cms.ErrNotFound) {
			t.Errorf("Live(%s) after unpublish: %v", l[0], err)
		}
	}
	if revs, pub, _ := s.History(ctx, r1.PageID); pub != 0 || len(revs) != 2 {
		t.Errorf("history after unpublish: %d revisions, published %d", len(revs), pub)
	}
}

// Wording in the default language makes a field needed in every language,
// even an optional one: otherwise it would vanish from that language's page.
func TestOptionalWordingInTheDefaultIsNeededEverywhere(t *testing.T) {
	d := inSpanish(about())
	d.Blocks[0].Text["heading"] = cms.Text{"en": "Who we are"}
	got := d.Complete("es", "en")
	if want := []cms.Missing{{Block: 0, Field: "heading"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("Complete(es) = %v, want %v", got, want)
	}
}

// An image block can be saved before its image is chosen, but can't go live.
func TestImageBlockWithoutAnImageIsADraft(t *testing.T) {
	d := about()
	d.Blocks = append(d.Blocks, cms.Block{ID: cms.NewBlockID(), Type: "image", Text: map[string]cms.Text{"alt": {"en": "x"}}})
	want := []cms.Missing{{Block: 1, Field: "image"}}
	if got := d.Complete("en", "en"); !reflect.DeepEqual(got, want) {
		t.Errorf("Complete = %v, want %v", got, want)
	}
}

func TestDefaultLanguageMustBeComplete(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t, "en", "es")
	d := about()
	d.Title = cms.Text{}
	r, err := s.Create(ctx, ed, d)
	if err != nil {
		t.Fatal(err)
	}
	err = s.Publish(ctx, r.PageID, r.ID)
	inc, ok := errors.AsType[*cms.IncompleteError](err)
	if !ok || inc.Lang != "en" || !reflect.DeepEqual(inc.Missing, []cms.Missing{{Block: -1, Field: "title"}}) {
		t.Fatalf("Publish = %v, want the English title missing", err)
	}
	if _, err := s.Live(ctx, "en", "about"); !errors.Is(err, cms.ErrNotFound) {
		t.Errorf("incomplete page went live: %v", err)
	}
}

func TestConcurrentSavesConflict(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t, "en")
	r1, _ := s.Create(ctx, ed, about())

	a := about()
	a.Title["en"] = "Alice's title"
	ra, err := s.Save(ctx, "alice@example.com", r1.PageID, r1.ID, a)
	if err != nil {
		t.Fatal(err)
	}
	b := about()
	b.Title["en"] = "Bob's title"
	_, err = s.Save(ctx, "bob@example.com", r1.PageID, r1.ID, b)
	c, ok := errors.AsType[*cms.ConflictError](err)
	if !ok || c.Latest.ID != ra.ID || c.Latest.AuthorEmail != "alice@example.com" {
		t.Fatalf("second save from the same base = %v, want a conflict naming Alice's revision", err)
	}
	if latest, _ := s.Latest(ctx, r1.PageID); latest.Doc.Title["en"] != "Alice's title" {
		t.Errorf("latest title = %q: the conflicting save overwrote it", latest.Doc.Title["en"])
	}
}

func TestRestoreBringsBackOldWordingAsANewRevision(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t, "en")
	r1, _ := s.Create(ctx, ed, about())
	if err := s.Publish(ctx, r1.PageID, r1.ID); err != nil {
		t.Fatal(err)
	}
	d := about()
	d.Title["en"] = "Oops"
	r2, _ := s.Save(ctx, ed, r1.PageID, r1.ID, d)

	if _, err := s.Restore(ctx, ed, r1.PageID, r1.ID, r1.ID); !errors.As(err, new(*cms.ConflictError)) {
		t.Fatalf("restore from a stale base = %v, want a conflict", err)
	}
	r3, err := s.Restore(ctx, ed, r1.PageID, r1.ID, r2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r3.BaseID != r2.ID || !reflect.DeepEqual(r3.Doc, r1.Doc) {
		t.Fatalf("restored revision = %+v, want r1's doc on top of r2", r3)
	}
	if err := s.Publish(ctx, r1.PageID, r3.ID); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Live(ctx, "en", "about"); !reflect.DeepEqual(p.Doc, r1.Doc) {
		t.Errorf("live after restore = %+v, want r1's doc", p.Doc)
	}
	if revs, pub, _ := s.History(ctx, r1.PageID); len(revs) != 3 || revs[0].ID != r3.ID || pub != r3.ID {
		t.Errorf("history = %+v published %d", revs, pub)
	}
}

func TestSlugsBelongToOnePage(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t, "en")
	a, _ := s.Create(ctx, ed, about())
	b, err := s.Create(ctx, ed, about()) // same slug: fine while neither is live
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, a.PageID, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, b.PageID, b.ID); !isInvalid(err, "Another page") {
		t.Errorf("publishing a second page at a live slug = %v", err)
	}
	if _, err := s.Save(ctx, ed, b.PageID, b.ID, about()); !isInvalid(err, "Another page") {
		t.Errorf("saving a live slug onto another page = %v", err)
	}
	if _, err := s.Save(ctx, ed, a.PageID, a.ID, about()); err != nil {
		t.Errorf("a page keeping its own slug: %v", err)
	}
	d := about()
	d.Slug["en"] = "shop"
	if _, err := s.Create(ctx, ed, d); !isInvalid(err, "used by the app") {
		t.Errorf("reserved slug = %v", err)
	}
}

func TestRevisionsAreImmutable(t *testing.T) {
	ctx := context.Background()
	s, path := newService(t, "en")
	r, _ := s.Create(ctx, ed, about())
	conn, err := db.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, err = conn.ExecContext(ctx, `UPDATE cms_revisions SET doc = '{}' WHERE id = ?`, r.ID)
	if err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("UPDATE of a revision = %v, want it refused", err)
	}
}

// A language taken off the site stops being shown at once, though its rows
// stay until the page is next published.
func TestRemovedLanguageIsNeverShown(t *testing.T) {
	ctx := context.Background()
	s, path := newService(t, "en", "es")
	r, _ := s.Create(ctx, ed, inSpanish(about()))
	if err := s.Publish(ctx, r.PageID, r.ID); err != nil {
		t.Fatal(err)
	}
	en := open(t, path, "en")
	if _, err := en.Live(ctx, "es", "sobre-nosotros"); !errors.Is(err, cms.ErrNotFound) {
		t.Errorf("removed language still live: %v", err)
	}
	if langs, _ := en.LiveLanguages(ctx, r.PageID); len(langs) != 1 {
		t.Errorf("live languages = %v, want en only", langs)
	}
	if latest, _ := en.Latest(ctx, r.PageID); latest.Doc.Title["es"] != "" {
		t.Errorf("removed language's wording still in the doc: %v", latest.Doc.Title)
	}
}

func TestInvalidDocs(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t, "en")
	hash := strings.Repeat("ab", 32)
	for _, tc := range []struct {
		name string
		edit func(*cms.Doc)
		want string
	}{
		{"unknown block type", func(d *cms.Doc) { d.Blocks[0].Type = "html" }, "no kind of block"},
		{"unknown field", func(d *cms.Doc) { d.Blocks[0].Text["onclick"] = cms.Text{"en": "x"} }, "no field"},
		{"unknown language", func(d *cms.Doc) { d.Title["fr"] = "À propos" }, "doesn't offer"},
		{"newline in a one-line field", func(d *cms.Doc) { d.Title["en"] = "a\nb" }, "single line"},
		{"slug with a slash", func(d *cms.Doc) { d.Slug["en"] = "../admin" }, "lower-case letters"},
		{"slug with capitals", func(d *cms.Doc) { d.Slug["en"] = "About" }, "lower-case letters"},
		{"duplicate block IDs", func(d *cms.Doc) { d.Blocks = append(d.Blocks, d.Blocks[0]) }, "unique"},
		{"made-up block ID", func(d *cms.Doc) { d.Blocks[0].ID = "<b>" }, "unique"},
		{"too long", func(d *cms.Doc) { d.Title["en"] = strings.Repeat("x", 121) }, "longer than 120"},
		{"too many blocks", func(d *cms.Doc) {
			for range 100 {
				d.Blocks = append(d.Blocks, cms.Block{ID: cms.NewBlockID(), Type: "text"})
			}
		}, "at most 100"},
		{"image pointing at a path", func(d *cms.Doc) {
			d.Blocks[0] = cms.Block{ID: cms.NewBlockID(), Type: "image", Media: map[string]string{"image": "../../etc/passwd"}}
		}, "isn't an uploaded image"},
		{"media on a text block", func(d *cms.Doc) { d.Blocks[0].Media = map[string]string{"image": hash} }, "no field"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := about()
			tc.edit(&d)
			if _, err := s.Create(ctx, ed, d); !isInvalid(err, tc.want) {
				t.Errorf("Create = %v, want an InvalidError containing %q", err, tc.want)
			}
		})
	}
	if _, err := s.Create(ctx, ed, about()); err != nil {
		t.Errorf("valid page: %v", err)
	}
	if pages, _ := s.Pages(ctx); len(pages) != 1 {
		t.Errorf("%d pages saved, want only the valid one", len(pages))
	}
}

func isInvalid(err error, want string) bool {
	inv, ok := errors.AsType[*cms.InvalidError](err)
	return ok && strings.Contains(inv.Error(), want)
}
