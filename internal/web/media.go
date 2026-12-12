package web

import (
	"errors"
	"net/http"
	"path"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/cms"
)

// media serves an uploaded CMS image. Names are content hashes, so a file
// never changes and browsers may keep it for a year.
func (s *server) media(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	f, err := s.CMS.OpenMedia(name)
	if errors.Is(err, cms.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	if path.Ext(name) == ".png" {
		h.Set("Content-Type", "image/png")
	} else {
		h.Set("Content-Type", "image/jpeg")
	}
	http.ServeContent(w, r, name, time.Time{}, f)
}
