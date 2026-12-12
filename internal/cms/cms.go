// Package cms is the optional content system: pages built from typed blocks,
// worded in every language the site offers, saved as immutable revisions and
// published by pointing a page at one. HTTP and HTML live elsewhere.
package cms

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"github.com/Adam-Evans/ghost-stack/internal/store"
)

// ErrNotFound means no page, revision or live address matches.
var ErrNotFound = errors.New("cms: not found")

// InvalidError is input the editor can fix. Message (marked with i18n.Mark)
// is shown translated, with Args filled into its placeholders.
type InvalidError struct {
	Message string
	Args    []any
}

func (e *InvalidError) Error() string { return fmt.Sprintf(e.Message, e.Args...) }

// ConflictError means someone saved the page after the revision the editor
// started from. Nothing was saved; Latest is what they saved.
type ConflictError struct{ Latest Revision }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("cms: page %d changed: revision %d is newer", e.Latest.PageID, e.Latest.ID)
}

// IncompleteError means the default language is missing wording, so the
// revision can't be published.
type IncompleteError struct {
	Lang    string
	Missing []Missing
}

func (e *IncompleteError) Error() string {
	return fmt.Sprintf("cms: %d fields have no %s wording", len(e.Missing), e.Lang)
}

// Revision is one saved version of a page.
type Revision struct {
	ID, PageID  int64
	BaseID      int64 // the revision it was edited from; 0 for a page's first
	AuthorEmail string
	CreatedAt   time.Time
	Doc         Doc
}

// RevisionInfo is a revision without its content, for the history list.
type RevisionInfo struct {
	ID, BaseID  int64
	AuthorEmail string
	CreatedAt   time.Time
}

// PageSummary is a page as the editor's list shows it.
type PageSummary struct {
	ID          int64
	Latest      Revision
	PublishedID int64 // 0 when unpublished
}

// Page is a published page as a reader gets it.
type Page struct {
	ID, RevisionID int64
	Doc            Doc
}

// Store is the storage the CMS needs; sqlc's *store.Queries satisfies it.
type Store interface {
	CreateCMSPage(ctx context.Context, createdAt int64) (int64, error)
	CMSPageExists(ctx context.Context, id int64) (int64, error)
	CMSPages(ctx context.Context) ([]store.CMSPagesRow, error)
	CMSPublishedRevision(ctx context.Context, id int64) (sql.NullInt64, error)
	CreateCMSRevision(ctx context.Context, arg store.CreateCMSRevisionParams) (store.CmsRevision, error)
	LatestCMSRevision(ctx context.Context, pageID int64) (store.CmsRevision, error)
	CMSRevision(ctx context.Context, arg store.CMSRevisionParams) (store.CmsRevision, error)
	CMSRevisions(ctx context.Context, pageID int64) ([]store.CMSRevisionsRow, error)
	SetCMSPublished(ctx context.Context, arg store.SetCMSPublishedParams) error
	DeleteCMSLive(ctx context.Context, pageID int64) error
	CreateCMSLive(ctx context.Context, arg store.CreateCMSLiveParams) error
	CMSLiveOwner(ctx context.Context, arg store.CMSLiveOwnerParams) (int64, error)
	CMSLivePage(ctx context.Context, arg store.CMSLivePageParams) (store.CMSLivePageRow, error)
	CMSLiveLanguages(ctx context.Context, pageID int64) ([]store.CMSLiveLanguagesRow, error)
	CreateCMSMedia(ctx context.Context, arg store.CreateCMSMediaParams) error
	CMSMedia(ctx context.Context, hash string) (store.CmsMedium, error)
	ListCMSMedia(ctx context.Context, limit int64) ([]store.CmsMedium, error)
}

// InTx runs fn with a Store whose calls make one transaction, committed
// when fn returns nil. Publishing and saving use it so their checks and
// writes can't interleave with another editor's.
type InTx func(ctx context.Context, fn func(Store) error) error

var _ Store = (*store.Queries)(nil)

// Config says which languages pages are worded in (the first is the default,
// which must be complete to publish) and which slugs belong to the app.
type Config struct {
	Languages []string
	Reserved  []string
	MediaDir  string // where uploaded images are kept; empty means no uploads
	Now       func() time.Time
}

// Service runs the CMS's use cases over SQLite.
type Service struct {
	q     Store
	inTx  InTx
	cfg   Config
	now   func() time.Time
	def   string
	media *os.Root
}

// NewService wires the real SQLite queries.
func NewService(db *sql.DB, cfg Config) (*Service, error) {
	inTx := func(ctx context.Context, fn func(Store) error) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := fn(store.New(tx)); err != nil {
			return err
		}
		return tx.Commit()
	}
	return New(store.New(db), inTx, cfg)
}

// New returns a Service over any Store. Languages must name at least one.
func New(st Store, inTx InTx, cfg Config) (*Service, error) {
	if len(cfg.Languages) == 0 {
		return nil, errors.New("cms: no languages")
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	s := &Service{q: st, inTx: inTx, cfg: cfg, now: now, def: cfg.Languages[0]}
	if cfg.MediaDir != "" {
		if err := os.MkdirAll(cfg.MediaDir, 0o755); err != nil {
			return nil, fmt.Errorf("cms: media folder: %w", err)
		}
		root, err := os.OpenRoot(cfg.MediaDir)
		if err != nil {
			return nil, fmt.Errorf("cms: media folder: %w", err)
		}
		s.media = root
	}
	return s, nil
}

// Languages are the codes pages are worded in, default first.
func (s *Service) Languages() []string { return s.cfg.Languages }

// Create makes a page with doc as its first revision.
func (s *Service) Create(ctx context.Context, author string, doc Doc) (Revision, error) {
	raw, err := s.check(ctx, s.q, 0, doc)
	if err != nil {
		return Revision{}, err
	}
	var rev Revision
	err = s.inTx(ctx, func(q Store) error {
		id, err := q.CreateCMSPage(ctx, s.now().Unix())
		if err != nil {
			return err
		}
		rev, err = s.insert(ctx, q, id, 0, author, raw)
		return err
	})
	return rev, err
}

// Save adds a revision edited from base. If base is no longer the latest,
// nothing is saved and a *ConflictError carries the newer revision.
func (s *Service) Save(ctx context.Context, author string, pageID, base int64, doc Doc) (Revision, error) {
	raw, err := s.check(ctx, s.q, pageID, doc)
	if err != nil {
		return Revision{}, err
	}
	return s.append(ctx, author, pageID, base, raw)
}

// Restore adds a revision copying old, edited from base: the old wording
// comes back as the newest draft and history is kept.
func (s *Service) Restore(ctx context.Context, author string, pageID, old, base int64) (Revision, error) {
	r, err := s.Revision(ctx, pageID, old)
	if err != nil {
		return Revision{}, err
	}
	raw, err := s.check(ctx, s.q, pageID, r.Doc)
	if err != nil {
		return Revision{}, err
	}
	return s.append(ctx, author, pageID, base, raw)
}

func (s *Service) append(ctx context.Context, author string, pageID, base int64, raw string) (Revision, error) {
	var rev Revision
	err := s.inTx(ctx, func(q Store) error {
		latest, err := q.LatestCMSRevision(ctx, pageID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if latest.ID != base {
			r, err := s.revision(latest)
			if err != nil {
				return err
			}
			return &ConflictError{Latest: r}
		}
		rev, err = s.insert(ctx, q, pageID, base, author, raw)
		return err
	})
	return rev, err
}

func (s *Service) insert(ctx context.Context, q Store, pageID, base int64, author, raw string) (Revision, error) {
	row, err := q.CreateCMSRevision(ctx, store.CreateCMSRevisionParams{
		PageID:         pageID,
		BaseRevisionID: sql.NullInt64{Int64: base, Valid: base != 0},
		AuthorEmail:    author,
		CreatedAt:      s.now().Unix(),
		Doc:            raw,
	})
	if err != nil {
		return Revision{}, err
	}
	return s.revision(row)
}

// check validates doc and rejects a slug another page already has live.
func (s *Service) check(ctx context.Context, q Store, pageID int64, doc Doc) (string, error) {
	raw, err := encode(doc, s.cfg.Languages)
	if err != nil {
		return "", err
	}
	for _, b := range doc.Blocks {
		for name, hash := range b.Media {
			if _, err := q.CMSMedia(ctx, hash); errors.Is(err, sql.ErrNoRows) {
				return "", invalid(i18n.Mark("%s isn't an uploaded image."), name)
			} else if err != nil {
				return "", err
			}
		}
	}
	for _, code := range s.cfg.Languages {
		slug := doc.Slug[code]
		if slug == "" {
			continue
		}
		if slices.Contains(s.cfg.Reserved, slug) {
			return "", invalid(i18n.Mark("The address %q is used by the app. Choose another."), slug)
		}
		owner, err := q.CMSLiveOwner(ctx, store.CMSLiveOwnerParams{Lang: code, Slug: slug})
		if err == nil && owner != pageID {
			return "", invalid(i18n.Mark("Another page already uses the %[1]s address %[2]q."), code, slug)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	return raw, nil
}

// Publish makes revision rev what readers see, in every language it is
// complete in. The default language must be complete.
func (s *Service) Publish(ctx context.Context, pageID, rev int64) error {
	return s.inTx(ctx, func(q Store) error {
		row, err := q.CMSRevision(ctx, store.CMSRevisionParams{ID: rev, PageID: pageID})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		doc, err := decode(row.Doc, s.cfg.Languages)
		if err != nil {
			return err
		}
		if m := doc.Complete(s.def, s.def); len(m) > 0 {
			return &IncompleteError{Lang: s.def, Missing: m}
		}
		if _, err := s.check(ctx, q, pageID, doc); err != nil {
			return err
		}
		if err := q.DeleteCMSLive(ctx, pageID); err != nil {
			return err
		}
		for _, code := range s.cfg.Languages {
			if len(doc.Complete(code, s.def)) > 0 {
				continue
			}
			if err := q.CreateCMSLive(ctx, store.CreateCMSLiveParams{Lang: code, Slug: doc.Slug[code], PageID: pageID}); err != nil {
				return err
			}
		}
		return q.SetCMSPublished(ctx, store.SetCMSPublishedParams{PublishedRevisionID: sql.NullInt64{Int64: rev, Valid: true}, ID: pageID})
	})
}

// Unpublish takes a page off the site. Its revisions are kept.
func (s *Service) Unpublish(ctx context.Context, pageID int64) error {
	return s.inTx(ctx, func(q Store) error {
		n, err := q.CMSPageExists(ctx, pageID)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		if err := q.DeleteCMSLive(ctx, pageID); err != nil {
			return err
		}
		return q.SetCMSPublished(ctx, store.SetCMSPublishedParams{ID: pageID})
	})
}

// Live returns the published page at lang/slug, if it is live in lang.
func (s *Service) Live(ctx context.Context, lang, slug string) (Page, error) {
	// A language taken off the site keeps its rows until the page is next
	// published; it is still never shown.
	if !slices.Contains(s.cfg.Languages, lang) {
		return Page{}, ErrNotFound
	}
	row, err := s.q.CMSLivePage(ctx, store.CMSLivePageParams{Lang: lang, Slug: slug})
	if errors.Is(err, sql.ErrNoRows) {
		return Page{}, ErrNotFound
	}
	if err != nil {
		return Page{}, err
	}
	doc, err := decode(row.Doc, s.cfg.Languages)
	return Page{ID: row.PageID, RevisionID: row.ID, Doc: doc}, err
}

// LiveLanguages maps each language a page is live in to its slug, for
// language links and hreflang.
func (s *Service) LiveLanguages(ctx context.Context, pageID int64) (map[string]string, error) {
	rows, err := s.q.CMSLiveLanguages(ctx, pageID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		if slices.Contains(s.cfg.Languages, r.Lang) {
			out[r.Lang] = r.Slug
		}
	}
	return out, nil
}

// Pages lists every page with its newest revision.
func (s *Service) Pages(ctx context.Context) ([]PageSummary, error) {
	rows, err := s.q.CMSPages(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PageSummary, 0, len(rows))
	for _, r := range rows {
		doc, err := decode(r.Doc, s.cfg.Languages)
		if err != nil {
			return nil, err
		}
		out = append(out, PageSummary{
			ID:          r.ID,
			PublishedID: r.PublishedRevisionID.Int64,
			Latest:      Revision{ID: r.LatestRevisionID, PageID: r.ID, AuthorEmail: r.AuthorEmail, CreatedAt: time.Unix(r.CreatedAt, 0), Doc: doc},
		})
	}
	return out, nil
}

// Latest returns a page's newest revision.
func (s *Service) Latest(ctx context.Context, pageID int64) (Revision, error) {
	row, err := s.q.LatestCMSRevision(ctx, pageID)
	if errors.Is(err, sql.ErrNoRows) {
		return Revision{}, ErrNotFound
	}
	if err != nil {
		return Revision{}, err
	}
	return s.revision(row)
}

// Revision returns one revision of a page.
func (s *Service) Revision(ctx context.Context, pageID, id int64) (Revision, error) {
	row, err := s.q.CMSRevision(ctx, store.CMSRevisionParams{ID: id, PageID: pageID})
	if errors.Is(err, sql.ErrNoRows) {
		return Revision{}, ErrNotFound
	}
	if err != nil {
		return Revision{}, err
	}
	return s.revision(row)
}

// History lists a page's revisions, newest first, and which is published.
func (s *Service) History(ctx context.Context, pageID int64) (revs []RevisionInfo, published int64, err error) {
	pub, err := s.q.CMSPublishedRevision(ctx, pageID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.q.CMSRevisions(ctx, pageID)
	if err != nil {
		return nil, 0, err
	}
	for _, r := range rows {
		revs = append(revs, RevisionInfo{ID: r.ID, BaseID: r.BaseRevisionID.Int64, AuthorEmail: r.AuthorEmail, CreatedAt: time.Unix(r.CreatedAt, 0)})
	}
	return revs, pub.Int64, nil
}

// Status lists, per language, what a revision still needs before it can be
// live in that language. An empty list means complete.
func (s *Service) Status(doc Doc) map[string][]Missing {
	out := make(map[string][]Missing, len(s.cfg.Languages))
	for _, code := range s.cfg.Languages {
		out[code] = doc.Complete(code, s.def)
	}
	return out
}

func (s *Service) revision(r store.CmsRevision) (Revision, error) {
	doc, err := decode(r.Doc, s.cfg.Languages)
	if err != nil {
		return Revision{}, err
	}
	return Revision{ID: r.ID, PageID: r.PageID, BaseID: r.BaseRevisionID.Int64, AuthorEmail: r.AuthorEmail, CreatedAt: time.Unix(r.CreatedAt, 0), Doc: doc}, nil
}
