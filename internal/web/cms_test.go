package web_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/cms"
	"github.com/Adam-Evans/ghost-stack/internal/db"
	"github.com/Adam-Evans/ghost-stack/internal/web"
)

const editor = "ed@example.com"

func cmsServer(t *testing.T, editors ...string) (*httptest.Server, *cms.Service) {
	t.Helper()
	dir := t.TempDir()
	conn, err := db.Open(context.Background(), filepath.Join(dir, "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	svc, err := cms.NewService(conn, cms.Config{Languages: []string{"en", "es"}, MediaDir: filepath.Join(dir, "media")})
	if err != nil {
		t.Fatal(err)
	}
	srv := newServer(t, func(d *web.Deps) { d.CMS, d.Editors = svc, editors })
	return srv, svc
}

func latest(t *testing.T, svc *cms.Service, id int64) cms.Revision {
	t.Helper()
	r, err := svc.Latest(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// formBody posts like form, and returns the body too.
func formBody(t *testing.T, base, path, cookie string, v url.Values) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, base+path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", cookie)
	return do(t, req)
}

func base(r cms.Revision) string { return strconv.FormatInt(r.ID, 10) }

func TestCMSEditorIsOnlyForEditors(t *testing.T) {
	srv, svc := cmsServer(t, editor)
	edCookie := signUp(t, srv.URL, editor)
	bob := signUp(t, srv.URL, "bob@example.com")
	res := form(t, srv.URL, "/admin/cms/pages", edCookie, nil)
	wantStatus(t, res, http.StatusSeeOther)

	// The same account, on a server whose editor list no longer has it.
	removed, _ := cmsServer(t)
	removedCookie := signUp(t, removed.URL, editor)

	routes := []struct{ method, path string }{
		{"GET", "/admin/cms"}, {"POST", "/admin/cms/pages"}, {"GET", "/admin/cms/pages/1"},
		{"POST", "/admin/cms/pages/1"}, {"POST", "/admin/cms/pages/1/publish"}, {"POST", "/admin/cms/pages/1/unpublish"},
		{"GET", "/admin/cms/pages/1/history"}, {"POST", "/admin/cms/pages/1/restore"},
		{"GET", "/admin/cms/pages/1/preview?rev=1"}, {"POST", "/admin/cms/media"},
	}
	for _, who := range []struct {
		name, base, cookie string
	}{{"signed out", srv.URL, ""}, {"not an editor", srv.URL, bob}, {"removed editor", removed.URL, removedCookie}} {
		for _, rt := range routes {
			req, _ := http.NewRequest(rt.method, who.base+rt.path, strings.NewReader("title=x&base=1&rev=1&op=save"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if who.cookie != "" {
				req.Header.Set("Cookie", who.cookie)
			}
			res, _ := do(t, req)
			if res.StatusCode != http.StatusNotFound {
				t.Errorf("%s: %s %s = %d, want 404", who.name, rt.method, rt.path, res.StatusCode)
			}
		}
	}
	if pages, _ := svc.Pages(context.Background()); len(pages) != 1 || latest(t, svc, 1).ID != 1 {
		t.Errorf("non-editors changed something: %d pages, latest revision %d", len(pages), latest(t, svc, 1).ID)
	}

	res, body := getWith(t, srv.URL, "/admin/cms", edCookie, false)
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "New page")
	if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("Cache-Control = %q", cc)
	}
	_, body = getWith(t, srv.URL, "/account", edCookie, false)
	wantContains(t, body, `href="/admin/cms"`)
	_, body = getWith(t, srv.URL, "/account", bob, false)
	if strings.Contains(body, `href="/admin/cms"`) {
		t.Error("a non-editor's account page links to the editor")
	}
}

func TestCMSWriteTranslateAndPublish(t *testing.T) {
	ctx := context.Background()
	srv, svc := cmsServer(t, editor)
	c := signUp(t, srv.URL, editor)
	res := form(t, srv.URL, "/admin/cms/pages", c, nil)
	if loc := res.Header.Get("Location"); loc != "/admin/cms/pages/1" {
		t.Fatalf("new page went to %q", loc)
	}

	r := latest(t, svc, 1)
	res = form(t, srv.URL, "/admin/cms/pages/1", c, url.Values{"base": {base(r)}, "lang": {"en"},
		"slug": {"about"}, "title": {"About us"}, "op": {"add"}, "add": {"text"}})
	wantStatus(t, res, http.StatusSeeOther)
	r = latest(t, svc, 1)
	if len(r.Doc.Blocks) != 1 || !strings.HasSuffix(res.Header.Get("Location"), "#block-"+r.Doc.Blocks[0].ID) {
		t.Fatalf("after add: %d blocks, location %q", len(r.Doc.Blocks), res.Header.Get("Location"))
	}
	id := r.Doc.Blocks[0].ID
	res = form(t, srv.URL, "/admin/cms/pages/1", c, url.Values{"base": {base(r)}, "lang": {"en"},
		"slug": {"about"}, "title": {"About us"}, "t." + id + ".body": {"We **fix** things."}, "op": {"save"}})
	wantStatus(t, res, http.StatusSeeOther)
	r = latest(t, svc, 1)

	res = form(t, srv.URL, "/admin/cms/pages/1/publish", c, url.Values{"rev": {base(r)}})
	wantStatus(t, res, http.StatusSeeOther)
	if p, err := svc.Live(ctx, "en", "about"); err != nil || p.RevisionID != r.ID {
		t.Fatalf("English not live: %v", err)
	}

	_, body := getWith(t, srv.URL, "/admin/cms/pages/1?lang=es", c, false)
	wantContains(t, body, `lang="en" translate="no" class="whitespace-pre-line">We **fix** things.</span>`, `name="t.`+id+`.body"`)
	if strings.Contains(body, `value="add"`) {
		t.Error("the translate view offers structure controls")
	}
	res = form(t, srv.URL, "/admin/cms/pages/1", c, url.Values{"base": {base(r)}, "lang": {"es"},
		"slug": {"sobre-nosotros"}, "title": {"Sobre nosotros"}, "t." + id + ".body": {"**Arreglamos** cosas."}, "op": {"save"}})
	wantStatus(t, res, http.StatusSeeOther)
	r = latest(t, svc, 1)
	if r.Doc.Title["en"] != "About us" || r.Doc.Blocks[0].Text["body"]["en"] != "We **fix** things." {
		t.Errorf("saving Spanish changed English: %+v", r.Doc)
	}
	form(t, srv.URL, "/admin/cms/pages/1/publish", c, url.Values{"rev": {base(r)}})
	if _, err := svc.Live(ctx, "es", "sobre-nosotros"); err != nil {
		t.Fatalf("Spanish not live: %v", err)
	}

	res, body = getWith(t, srv.URL, "/admin/cms/pages/1/preview?rev="+base(r)+"&lang=es", c, false)
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, `<main id="main" lang="es"`, "Sobre nosotros", "<strong>Arreglamos</strong> cosas.")
	if res.Header.Get("X-Robots-Tag") != "noindex" {
		t.Error("preview may be indexed")
	}
	_, body = getWith(t, srv.URL, "/admin/cms", c, false)
	wantContains(t, body, "About us", "Live")
}

func TestCMSMovesAndRemovesBlocks(t *testing.T) {
	srv, svc := cmsServer(t, editor)
	c := signUp(t, srv.URL, editor)
	form(t, srv.URL, "/admin/cms/pages", c, nil)
	for range 3 {
		r := latest(t, svc, 1)
		form(t, srv.URL, "/admin/cms/pages/1", c, url.Values{"base": {base(r)}, "op": {"add"}, "add": {"text"}})
	}
	r := latest(t, svc, 1)
	a, b, z := r.Doc.Blocks[0].ID, r.Doc.Blocks[1].ID, r.Doc.Blocks[2].ID
	form(t, srv.URL, "/admin/cms/pages/1", c, url.Values{"base": {base(r)}, "op": {"up:" + z}})
	r = latest(t, svc, 1)
	form(t, srv.URL, "/admin/cms/pages/1", c, url.Values{"base": {base(r)}, "op": {"remove:" + a}})
	r = latest(t, svc, 1)
	var got []string
	for _, bl := range r.Doc.Blocks {
		got = append(got, bl.ID)
	}
	if strings.Join(got, ",") != z+","+b {
		t.Errorf("blocks = %v, want [%s %s]", got, z, b)
	}
}

func TestCMSConcurrentSaveKeepsTheSecondEditorsText(t *testing.T) {
	srv, svc := cmsServer(t, editor, "ada@example.com")
	ed := signUp(t, srv.URL, editor)
	ada := signUp(t, srv.URL, "ada@example.com")
	form(t, srv.URL, "/admin/cms/pages", ed, nil)
	b := base(latest(t, svc, 1))

	wantStatus(t, form(t, srv.URL, "/admin/cms/pages/1", ed, url.Values{"base": {b}, "title": {"Ed's title"}, "op": {"save"}}), http.StatusSeeOther)
	res, body := formBody(t, srv.URL, "/admin/cms/pages/1", ada, url.Values{"base": {b}, "title": {"Ada's title"}, "op": {"save"}})
	wantStatus(t, res, http.StatusConflict)
	wantContains(t, body, `value="Ada&#39;s title"`, editor, "saving again replaces theirs",
		fmt.Sprintf(`name="base" value="%d"`, latest(t, svc, 1).ID))
	if got := latest(t, svc, 1).Doc.Title["en"]; got != "Ed's title" {
		t.Errorf("title = %q: the conflicting save went through", got)
	}
}

func TestCMSInvalidInputIsShownWithTheForm(t *testing.T) {
	srv, svc := cmsServer(t, editor)
	c := signUp(t, srv.URL, editor)
	form(t, srv.URL, "/admin/cms/pages", c, nil)
	res, body := formBody(t, srv.URL, "/admin/cms/pages/1", c, url.Values{"base": {base(latest(t, svc, 1))}, "slug": {"About Us!"}, "title": {"Kept"}, "op": {"save"}})
	wantStatus(t, res, http.StatusUnprocessableEntity)
	wantContains(t, body, "lower-case letters, digits and single hyphens", `value="About Us!"`, `value="Kept"`)

	res = form(t, srv.URL, "/admin/cms/pages/1/publish", c, url.Values{"rev": {base(latest(t, svc, 1))}})
	wantStatus(t, res, http.StatusUnprocessableEntity)
}

func upload(t *testing.T, base, cookie string, img []byte) *http.Response {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	fw, _ := mw.CreateFormFile("image", "photo.png")
	fw.Write(img)
	mw.Close()
	req, _ := http.NewRequest(http.MethodPost, base+"/admin/cms/media?next=/admin/cms/pages/1", &b)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Cookie", cookie)
	res, _ := do(t, req)
	return res
}

func TestCMSUploadAndPickAnImage(t *testing.T) {
	ctx := context.Background()
	srv, svc := cmsServer(t, editor)
	c := signUp(t, srv.URL, editor)
	form(t, srv.URL, "/admin/cms/pages", c, nil)

	var img bytes.Buffer
	png.Encode(&img, image.NewGray(image.Rect(0, 0, 900, 600)))
	res := upload(t, srv.URL, c, img.Bytes())
	wantStatus(t, res, http.StatusSeeOther)
	if loc := res.Header.Get("Location"); loc != "/admin/cms/pages/1" {
		t.Errorf("upload went back to %q", loc)
	}
	lib, _ := svc.Library(ctx, 10)
	if len(lib) != 1 {
		t.Fatalf("library has %d images", len(lib))
	}
	res = upload(t, srv.URL, c, []byte("<svg onload=alert(1)>"))
	wantStatus(t, res, http.StatusSeeOther)
	if lib, _ := svc.Library(ctx, 10); len(lib) != 1 {
		t.Errorf("an SVG was stored")
	}

	r := latest(t, svc, 1)
	form(t, srv.URL, "/admin/cms/pages/1", c, url.Values{"base": {base(r)}, "op": {"add"}, "add": {"image"}})
	r = latest(t, svc, 1)
	id := r.Doc.Blocks[0].ID
	_, body := getWith(t, srv.URL, "/admin/cms/pages/1", c, false)
	wantContains(t, body, `name="m.`+id+`.image" value="`+lib[0].Hash+`"`)
	res = form(t, srv.URL, "/admin/cms/pages/1", c, url.Values{"base": {base(r)}, "m." + id + ".image": {lib[0].Hash},
		"t." + id + ".alt": {"A grey square"}, "op": {"save"}})
	wantStatus(t, res, http.StatusSeeOther)
	if got := latest(t, svc, 1).Doc.Blocks[0].Media["image"]; got != lib[0].Hash {
		t.Errorf("image block holds %q", got)
	}
	res = form(t, srv.URL, "/admin/cms/pages/1", c, url.Values{"base": {base(latest(t, svc, 1))}, "m." + id + ".image": {strings.Repeat("ab", 32)}, "op": {"save"}})
	wantStatus(t, res, http.StatusUnprocessableEntity)
}

func TestCMSHistoryRestore(t *testing.T) {
	srv, svc := cmsServer(t, editor)
	c := signUp(t, srv.URL, editor)
	form(t, srv.URL, "/admin/cms/pages", c, nil)
	first := latest(t, svc, 1)
	form(t, srv.URL, "/admin/cms/pages/1", c, url.Values{"base": {base(first)}, "title": {"Oops"}, "op": {"save"}})
	second := latest(t, svc, 1)

	_, body := getWith(t, srv.URL, "/admin/cms/pages/1/history", c, false)
	wantContains(t, body, `name="rev" value="`+base(first)+`"`, `name="base" value="`+base(second)+`"`)
	res := form(t, srv.URL, "/admin/cms/pages/1/restore", c, url.Values{"rev": {base(first)}, "base": {base(first)}})
	wantStatus(t, res, http.StatusSeeOther)
	if latest(t, svc, 1).ID != second.ID {
		t.Error("a restore from a stale base went through")
	}
	form(t, srv.URL, "/admin/cms/pages/1/restore", c, url.Values{"rev": {base(first)}, "base": {base(second)}})
	if got := latest(t, svc, 1); got.ID == second.ID || got.Doc.Title["en"] != "" {
		t.Errorf("after restore: revision %d, title %q", got.ID, got.Doc.Title["en"])
	}
}
