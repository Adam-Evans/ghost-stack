// Package assets serves static files. Release builds embed them; dev mode reads
// them from disk so a CSS rebuild shows up without restarting.
package assets

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"os"
	"strings"
)

//go:embed css js img vendor favicon.svg
var embedded embed.FS

// Assets maps names to cache-busting URLs and serves the files behind them.
type Assets struct {
	fsys   fs.FS
	hashes map[string]string // name -> short content hash; empty in dev mode
	dev    bool
}

// New uses the embedded files, or the assets folder on disk when dev is true.
func New(dev bool) (*Assets, error) {
	if dev {
		return &Assets{fsys: os.DirFS("assets"), dev: true}, nil
	}
	a := &Assets{fsys: embedded, hashes: map[string]string{}}
	err := fs.WalkDir(embedded, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(embedded, path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		a.hashes[path] = hex.EncodeToString(sum[:4])
		return nil
	})
	return a, err
}

// URL returns the public path for name, versioned by content so it can be cached forever.
func (a *Assets) URL(name string) string {
	if h, ok := a.hashes[name]; ok {
		return "/assets/" + name + "?v=" + h
	}
	return "/assets/" + name
}

// Handler serves files under /assets/.
func (a *Assets) Handler() http.Handler {
	files := http.StripPrefix("/assets/", http.FileServerFS(a.fsys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r) // no directory listings
			return
		}
		switch {
		case a.dev:
			w.Header().Set("Cache-Control", "no-cache")
		case r.URL.Query().Get("v") != "":
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		default:
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		files.ServeHTTP(w, r)
	})
}

// Size is the total bytes of files whose names start with prefix, e.g. "vendor/".
func (a *Assets) Size(prefix string) int {
	total := 0
	fs.WalkDir(a.fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(path, prefix) {
			return err
		}
		if info, err := d.Info(); err == nil {
			total += int(info.Size())
		}
		return nil
	})
	return total
}
