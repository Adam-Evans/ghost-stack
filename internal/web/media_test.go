package web_test

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/cms"
	"github.com/Adam-Evans/ghost-stack/internal/db"
	"github.com/Adam-Evans/ghost-stack/internal/web"
)

func TestMediaIsServedImmutableAndUncompressed(t *testing.T) {
	dir := t.TempDir()
	conn, err := db.Open(context.Background(), filepath.Join(dir, "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	svc, err := cms.NewService(conn, cms.Config{Languages: []string{"en"}, MediaDir: filepath.Join(dir, "media")})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 800, 600)), nil)
	m, err := svc.Upload(context.Background(), "ed@example.com", &b)
	if err != nil {
		t.Fatal(err)
	}
	srv := newServer(t, func(d *web.Deps) { d.CMS = svc })

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/media/"+m.File(640), nil)
	req.Header.Set("Accept-Encoding", "gzip")
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	wantStatus(t, res, http.StatusOK)
	for k, want := range map[string]string{
		"Content-Type":           "image/jpeg",
		"Cache-Control":          "public, max-age=31536000, immutable",
		"X-Content-Type-Options": "nosniff",
		"Content-Encoding":       "",
	} {
		if got := res.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}

	for _, name := range []string{
		strings.Repeat("0", 64) + ".jpg", "..%2fcms.db", "%2e%2e/cms.db", m.Hash + ".gif", m.File(0) + "x",
	} {
		res, _ := get(t, srv, "/media/"+name)
		wantStatus(t, res, http.StatusNotFound)
	}
}

func TestNoMediaRouteWithoutTheCMS(t *testing.T) {
	srv := newServer(t)
	res, _ := get(t, srv, "/media/"+strings.Repeat("a", 64)+".jpg")
	wantStatus(t, res, http.StatusNotFound)
}
