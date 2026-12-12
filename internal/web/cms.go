package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/Adam-Evans/ghost-stack/internal/cms"
	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"github.com/Adam-Evans/ghost-stack/internal/view"
)

// libraryPageSize is how many recent uploads the image picker offers.
const libraryPageSize = 48

func (s *server) cmsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/cms", s.editorOnly(s.cmsPages))
	mux.HandleFunc("POST /admin/cms/pages", s.editorOnly(s.cmsCreate))
	mux.HandleFunc("GET /admin/cms/pages/{id}", s.editorOnly(s.cmsEdit))
	mux.HandleFunc("POST /admin/cms/pages/{id}", s.editorOnly(s.cmsSave))
	mux.HandleFunc("POST /admin/cms/pages/{id}/publish", s.editorOnly(s.cmsPublish))
	mux.HandleFunc("POST /admin/cms/pages/{id}/unpublish", s.editorOnly(s.cmsUnpublish))
	mux.HandleFunc("GET /admin/cms/pages/{id}/history", s.editorOnly(s.cmsHistory))
	mux.HandleFunc("POST /admin/cms/pages/{id}/restore", s.editorOnly(s.cmsRestore))
	mux.HandleFunc("GET /admin/cms/pages/{id}/preview", s.editorOnly(s.cmsPreview))
	mux.HandleFunc("POST /admin/cms/media", s.editorOnly(s.cmsUpload))
}

// isEditor says whether the signed-in user is on EDITOR_EMAILS.
func (s *server) isEditor(ctx context.Context) (string, bool) {
	u, ok := currentUser(ctx)
	if !ok {
		return "", false
	}
	email := strings.ToLower(u.Email)
	return email, slices.Contains(s.Editors, email)
}

// editorOnly answers 404 to everyone but editors, signed in or not, so the
// editor isn't advertised. Its pages are never cached.
func (s *server) editorOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.isEditor(r.Context()); !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		h(w, r)
	}
}

func pageID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

func formInt(r *http.Request, name string) int64 {
	n, _ := strconv.ParseInt(r.FormValue(name), 10, 64)
	return n
}

// cmsFail answers a CMS error: 404 for a missing page or revision, the error
// page for anything unexpected.
func (s *server) cmsFail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, cms.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	s.fail(w, r, err)
}

// langs lists every language's state for a page, given its newest revision
// and the languages it is live in.
func (s *server) langs(ctx context.Context, latest cms.Revision, published int64, live map[string]string) []view.CMSLang {
	status := s.CMS.Status(latest.Doc)
	out := make([]view.CMSLang, 0, len(status))
	for _, code := range s.CMS.Languages() {
		l := view.CMSLang{Code: code, Name: code, Missing: len(status[code])}
		if loc, ok := s.I18n.Lookup(code); ok {
			l.Name = loc.Name
		}
		_, isLive := live[code]
		switch {
		case isLive && published == latest.ID:
			l.State = "live"
		case isLive:
			l.State = "draft"
		case l.Missing == 0:
			l.State = "ready"
		default:
			l.State = "missing"
		}
		out = append(out, l)
	}
	return out
}

func (s *server) cmsPages(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pages, err := s.CMS.Pages(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	def := s.CMS.Languages()[0]
	rows := make([]view.CMSPageRow, 0, len(pages))
	for _, p := range pages {
		live, err := s.CMS.LiveLanguages(ctx, p.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		rows = append(rows, view.CMSPageRow{ID: p.ID, Title: p.Latest.Doc.Title[def], Langs: s.langs(ctx, p.Latest, p.PublishedID, live)})
	}
	s.render(w, r, http.StatusOK, view.CMSPages(rows))
}

func (s *server) cmsCreate(w http.ResponseWriter, r *http.Request) {
	email, _ := s.isEditor(r.Context())
	rev, err := s.CMS.Create(r.Context(), email, cms.Doc{})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/admin/cms/pages/"+strconv.FormatInt(rev.PageID, 10), http.StatusSeeOther)
}

// editorLang is the language being edited: ?lang= or the form's, if the
// site offers it, else the default.
func (s *server) editorLang(r *http.Request) string {
	if l := r.FormValue("lang"); slices.Contains(s.CMS.Languages(), l) {
		return l
	}
	return s.CMS.Languages()[0]
}

func (s *server) cmsEdit(w http.ResponseWriter, r *http.Request) {
	latest, err := s.CMS.Latest(r.Context(), pageID(r))
	if err != nil {
		s.cmsFail(w, r, err)
		return
	}
	s.renderEditor(w, r, http.StatusOK, latest.ID, latest.Doc, "", "")
}

// renderEditor shows doc, edited from revision base, with an error or a
// conflict notice when a save didn't go through.
func (s *server) renderEditor(w http.ResponseWriter, r *http.Request, status int, base int64, doc cms.Doc, errMsg, conflict string) {
	ctx := r.Context()
	id := pageID(r)
	_, published, err := s.CMS.History(ctx, id)
	if err != nil {
		s.cmsFail(w, r, err)
		return
	}
	live, err := s.CMS.LiveLanguages(ctx, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	library, err := s.CMS.Library(ctx, libraryPageSize)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	used, err := s.usedMedia(ctx, doc)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	langs := s.langs(ctx, cms.Revision{ID: base, Doc: doc}, published, live)
	code := s.editorLang(r)
	e := view.CMSEditor{
		PageID: id, BaseID: base, PublishedID: published, Langs: langs, Doc: doc,
		Missing: s.CMS.Status(doc)[code], Error: errMsg, Conflict: conflict, Library: library, Media: used,
	}
	for _, l := range langs {
		if l.Code == code {
			e.Lang = l
		}
		if l.Code == s.CMS.Languages()[0] {
			e.Default = l
		}
	}
	s.render(w, r, status, view.CMSEdit(e))
}

func (s *server) usedMedia(ctx context.Context, doc cms.Doc) (map[string]cms.Media, error) {
	out := map[string]cms.Media{}
	for _, b := range doc.Blocks {
		for _, hash := range b.Media {
			m, err := s.CMS.Media(ctx, hash)
			if errors.Is(err, cms.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			out[hash] = m
		}
	}
	return out, nil
}

// cmsSave applies the form to the revision it was loaded from, then the
// button's op (save, add, up:<id>, down:<id>, remove:<id>), and saves.
func (s *server) cmsSave(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email, _ := s.isEditor(ctx)
	id, base := pageID(r), formInt(r, "base")
	rev, err := s.CMS.Revision(ctx, id, base)
	if err != nil {
		s.cmsFail(w, r, err)
		return
	}
	lang := s.editorLang(r)
	structure := lang == s.CMS.Languages()[0]
	doc := applyForm(r, rev.Doc.Clone(), lang, structure)
	if structure {
		doc = applyOp(doc, r.FormValue("op"), r.FormValue("add"))
	}

	saved, err := s.CMS.Save(ctx, email, id, base, doc)
	var conflict *cms.ConflictError
	var invalid *cms.InvalidError
	switch {
	case errors.As(err, &conflict):
		// Their form is shown again on top of the newer revision, so saving
		// again is a deliberate choice to replace it.
		msg := i18n.T(ctx, "%[1]s saved a newer version at %[2]s. Your changes are below and not saved yet: saving again replaces theirs.",
			conflict.Latest.AuthorEmail, i18n.DateTime(ctx, conflict.Latest.CreatedAt))
		s.renderEditor(w, r, http.StatusConflict, conflict.Latest.ID, doc, "", msg)
	case errors.As(err, &invalid):
		s.renderEditor(w, r, http.StatusUnprocessableEntity, base, doc, i18n.Translate(ctx, invalid.Message, invalid.Args...), "")
	case err != nil:
		s.cmsFail(w, r, err)
	default:
		s.setFlash(w, i18n.T(ctx, "Saved."))
		u := view.CMSEditURL(id, lang, s.CMS.Languages()[0])
		if strings.HasPrefix(r.FormValue("op"), "add") && len(saved.Doc.Blocks) > 0 {
			u += "#block-" + saved.Doc.Blocks[len(saved.Doc.Blocks)-1].ID
		}
		http.Redirect(w, r, u, http.StatusSeeOther)
	}
}

// applyForm copies the submitted wording for lang into doc. Only fields the
// form carried change, so other languages' wording is kept.
func applyForm(r *http.Request, doc cms.Doc, lang string, structure bool) cms.Doc {
	set := func(t cms.Text, key string, plain bool) cms.Text {
		v, ok := r.PostForm[key]
		if !ok {
			return t
		}
		if t == nil {
			t = cms.Text{}
		}
		text := strings.ReplaceAll(v[0], "\r\n", "\n")
		if plain {
			text = strings.TrimSpace(text)
		}
		if text == "" {
			delete(t, lang)
		} else {
			t[lang] = text
		}
		return t
	}
	doc.Slug = set(doc.Slug, "slug", true)
	doc.Title = set(doc.Title, "title", true)
	doc.Description = set(doc.Description, "description", true)
	for i, b := range doc.Blocks {
		if b.Text == nil {
			b.Text = map[string]cms.Text{}
		}
		for _, f := range cms.BlockTypes[b.Type].Text {
			if t := set(b.Text[f.Name], "t."+b.ID+"."+f.Name, f.Kind == cms.Plain); t != nil {
				b.Text[f.Name] = t
			}
		}
		if structure {
			for _, name := range cms.BlockTypes[b.Type].Media {
				if v := r.PostForm.Get("m." + b.ID + "." + name); v != "" {
					if b.Media == nil {
						b.Media = map[string]string{}
					}
					b.Media[name] = v
				}
			}
		}
		doc.Blocks[i] = b
	}
	return doc
}

func applyOp(doc cms.Doc, op, add string) cms.Doc {
	verb, id, _ := strings.Cut(op, ":")
	i := slices.IndexFunc(doc.Blocks, func(b cms.Block) bool { return b.ID == id })
	switch {
	case verb == "add":
		doc.Blocks = append(doc.Blocks, cms.Block{ID: cms.NewBlockID(), Type: add})
	case verb == "up" && i > 0:
		doc.Blocks[i-1], doc.Blocks[i] = doc.Blocks[i], doc.Blocks[i-1]
	case verb == "down" && i >= 0 && i < len(doc.Blocks)-1:
		doc.Blocks[i], doc.Blocks[i+1] = doc.Blocks[i+1], doc.Blocks[i]
	case verb == "remove" && i >= 0:
		doc.Blocks = slices.Delete(doc.Blocks, i, i+1)
	}
	return doc
}

func (s *server) cmsPublish(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, rev := pageID(r), formInt(r, "rev")
	err := s.CMS.Publish(ctx, id, rev)
	var incomplete *cms.IncompleteError
	var invalid *cms.InvalidError
	switch {
	case errors.As(err, &incomplete):
		s.renderPublishError(w, r, rev, i18n.T(ctx, "Fill in every field in the default language before publishing."))
	case errors.As(err, &invalid):
		s.renderPublishError(w, r, rev, i18n.Translate(ctx, invalid.Message, invalid.Args...))
	case err != nil:
		s.cmsFail(w, r, err)
	default:
		s.setFlash(w, i18n.T(ctx, "Published. Languages that are complete are live."))
		http.Redirect(w, r, view.CMSEditURL(id, s.editorLang(r), s.CMS.Languages()[0]), http.StatusSeeOther)
	}
}

func (s *server) renderPublishError(w http.ResponseWriter, r *http.Request, rev int64, msg string) {
	doc, err := s.CMS.Revision(r.Context(), pageID(r), rev)
	if err != nil {
		s.cmsFail(w, r, err)
		return
	}
	s.renderEditor(w, r, http.StatusUnprocessableEntity, rev, doc.Doc, msg, "")
}

func (s *server) cmsUnpublish(w http.ResponseWriter, r *http.Request) {
	id := pageID(r)
	if err := s.CMS.Unpublish(r.Context(), id); err != nil {
		s.cmsFail(w, r, err)
		return
	}
	s.setFlash(w, i18n.T(r.Context(), "Unpublished. Readers can't reach this page now."))
	http.Redirect(w, r, view.CMSEditURL(id, "", ""), http.StatusSeeOther)
}

func (s *server) cmsHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := pageID(r)
	revs, published, err := s.CMS.History(ctx, id)
	if err != nil {
		s.cmsFail(w, r, err)
		return
	}
	latest, err := s.CMS.Latest(ctx, id)
	if err != nil {
		s.cmsFail(w, r, err)
		return
	}
	def := s.CMS.Languages()[0]
	s.render(w, r, http.StatusOK, view.CMSHistoryPage(view.CMSHistory{
		PageID: id, Published: published, Latest: latest.ID, Title: latest.Doc.Title[def], Default: def, Revisions: revs,
	}))
}

func (s *server) cmsRestore(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email, _ := s.isEditor(ctx)
	id := pageID(r)
	_, err := s.CMS.Restore(ctx, email, id, formInt(r, "rev"), formInt(r, "base"))
	var conflict *cms.ConflictError
	var invalid *cms.InvalidError
	switch {
	case errors.As(err, &conflict):
		s.setFlash(w, i18n.T(ctx, "Someone saved since you opened the history. Nothing was restored; check the list and try again."))
		http.Redirect(w, r, "/admin/cms/pages/"+strconv.FormatInt(id, 10)+"/history", http.StatusSeeOther)
	case errors.As(err, &invalid):
		s.setFlash(w, i18n.Translate(ctx, invalid.Message, invalid.Args...))
		http.Redirect(w, r, "/admin/cms/pages/"+strconv.FormatInt(id, 10)+"/history", http.StatusSeeOther)
	case err != nil:
		s.cmsFail(w, r, err)
	default:
		s.setFlash(w, i18n.T(ctx, "Restored as the newest version. Publish it to show it to readers."))
		http.Redirect(w, r, view.CMSEditURL(id, "", ""), http.StatusSeeOther)
	}
}

func (s *server) cmsPreview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rev, err := s.CMS.Revision(ctx, pageID(r), formInt(r, "rev"))
	if err != nil {
		s.cmsFail(w, r, err)
		return
	}
	used, err := s.usedMedia(ctx, rev.Doc)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	s.render(w, r, http.StatusOK, view.CMSPreviewPage(view.CMSPreview{
		PageID: rev.PageID, RevisionID: rev.ID, Lang: s.editorLang(r), Doc: rev.Doc, Media: used,
	}))
}

// cmsUpload streams the multipart body's "image" part into the media
// store: no temporary files, so it works on a read-only filesystem.
func (s *server) cmsUpload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	email, _ := s.isEditor(ctx)
	next := safeNext(r.URL.Query().Get("next"))
	if !strings.HasPrefix(next, "/admin/cms") {
		next = "/admin/cms"
	}
	r.Body = http.MaxBytesReader(w, r.Body, cms.MaxUpload+64<<10)
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "expected a multipart form", http.StatusBadRequest)
		return
	}
	msg := i18n.T(ctx, "Choose an image to upload.")
	for {
		part, err := mr.NextPart()
		if err != nil {
			break
		}
		if part.FormName() != "image" {
			continue
		}
		_, err = s.CMS.Upload(ctx, email, part)
		var invalid *cms.InvalidError
		var tooBig *http.MaxBytesError
		switch {
		case errors.As(err, &invalid):
			msg = i18n.Translate(ctx, invalid.Message, invalid.Args...)
		case errors.As(err, &tooBig):
			msg = i18n.Translate(ctx, i18n.Mark("Images can be at most %d MB."), cms.MaxUpload>>20)
		case err != nil:
			s.fail(w, r, err)
			return
		default:
			msg = i18n.T(ctx, "Uploaded. Choose it in an image block.")
		}
		break
	}
	s.setFlash(w, msg)
	http.Redirect(w, r, next, http.StatusSeeOther)
}
