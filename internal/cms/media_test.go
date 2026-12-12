package cms_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/cms"
	"github.com/Adam-Evans/ghost-stack/internal/db"
)

func mediaService(t *testing.T) (*cms.Service, string) {
	t.Helper()
	dir := t.TempDir()
	conn, err := db.Open(context.Background(), filepath.Join(dir, "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	media := filepath.Join(dir, "media")
	s, err := cms.NewService(conn, cms.Config{Languages: []string{"en"}, MediaDir: media})
	if err != nil {
		t.Fatal(err)
	}
	return s, media
}

// photo is a w×h JPEG: red on the left half, blue on the right.
func photo(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{220, 20, 20, 255}
			if x >= w/2 {
				c = color.RGBA{20, 20, 220, 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, &jpeg.Options{Quality: 95})
	return b.Bytes()
}

// withExif inserts an EXIF block after the JPEG's start marker, holding an
// orientation and a GPS pointer, the way phones write them.
func withExif(jpg []byte, orientation uint16) []byte {
	var t bytes.Buffer
	t.WriteString("II")
	binary.Write(&t, binary.LittleEndian, uint16(42))
	binary.Write(&t, binary.LittleEndian, uint32(8))
	binary.Write(&t, binary.LittleEndian, uint16(2))
	for _, e := range [][4]uint32{{0x0112, 3, 1, uint32(orientation)}, {0x8825, 4, 1, 0}} {
		binary.Write(&t, binary.LittleEndian, uint16(e[0]))
		binary.Write(&t, binary.LittleEndian, uint16(e[1]))
		binary.Write(&t, binary.LittleEndian, e[2])
		binary.Write(&t, binary.LittleEndian, e[3])
	}
	binary.Write(&t, binary.LittleEndian, uint32(0))
	t.WriteString("GPS 51.5007N 0.1246W") // stands in for location data
	seg := append([]byte("Exif\x00\x00"), t.Bytes()...)
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1, byte((len(seg) + 2) >> 8), byte(len(seg) + 2)}
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestUploadMakesResizedCopies(t *testing.T) {
	ctx := context.Background()
	s, dir := mediaService(t)
	m, err := s.Upload(ctx, ed, bytes.NewReader(photo(t, 2000, 1000)))
	if err != nil {
		t.Fatal(err)
	}
	if m.Format != "jpeg" || m.Width != 2000 || m.Height != 1000 || len(m.Hash) != 64 {
		t.Fatalf("media = %+v", m)
	}
	if want := []int{640, 1280, 1920}; !slices.Equal(m.Widths(), want) {
		t.Errorf("widths = %v, want %v", m.Widths(), want)
	}
	for _, w := range append([]int{0}, m.Widths()...) {
		f, err := s.OpenMedia(m.File(w))
		if err != nil {
			t.Fatalf("OpenMedia(%s): %v", m.File(w), err)
		}
		cfg, format, err := image.DecodeConfig(f)
		f.Close()
		wantW := w
		if w == 0 {
			wantW = 2000
		}
		if err != nil || format != "jpeg" || cfg.Width != wantW || cfg.Height != wantW/2 {
			t.Errorf("%s: %s %dx%d, %v", m.File(w), format, cfg.Width, cfg.Height, err)
		}
	}
	again, err := s.Upload(ctx, "other@example.com", bytes.NewReader(photo(t, 2000, 1000)))
	if err != nil || again.Hash != m.Hash || again.UploadedBy != ed {
		t.Errorf("same picture again = %+v, %v; want the first upload back", again, err)
	}
	if n := len(files(t, dir)); n != 4 {
		t.Errorf("%d files in the media folder, want 4: %v", n, files(t, dir))
	}
	if lib, _ := s.Library(ctx, 10); len(lib) != 1 {
		t.Errorf("library has %d images, want 1", len(lib))
	}
}

func TestUploadKeepsTransparencyAsPNG(t *testing.T) {
	s, _ := mediaService(t)
	img := image.NewNRGBA(image.Rect(0, 0, 800, 400))
	img.Set(10, 10, color.NRGBA{255, 0, 0, 128})
	var b bytes.Buffer
	png.Encode(&b, img)
	m, err := s.Upload(context.Background(), ed, &b)
	if err != nil || m.Format != "png" || m.File(640) != m.Hash+"-640.png" {
		t.Fatalf("transparent PNG = %+v, %v; want png with a 640 copy", m, err)
	}

	opaque := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for i := 3; i < len(opaque.Pix); i += 4 {
		opaque.Pix[i] = 255
	}
	b.Reset()
	png.Encode(&b, opaque)
	if m, err := s.Upload(context.Background(), ed, &b); err != nil || m.Format != "jpeg" || len(m.Widths()) != 0 {
		t.Errorf("opaque 100px PNG = %+v, %v; want a jpeg with no resized copies", m, err)
	}
}

func TestUploadAcceptsWebP(t *testing.T) {
	s, _ := mediaService(t)
	f, err := os.Open("testdata/small.webp")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if m, err := s.Upload(context.Background(), ed, f); err != nil || m.Format != "jpeg" {
		t.Errorf("WebP = %+v, %v; want it re-encoded as jpeg", m, err)
	}
}

// A phone photo taken in portrait is stored sideways with orientation 6.
// After upload it is upright, and the EXIF block, GPS included, is gone.
func TestUploadAppliesRotationAndDropsMetadata(t *testing.T) {
	s, _ := mediaService(t)
	m, err := s.Upload(context.Background(), ed, bytes.NewReader(withExif(photo(t, 400, 200), 6)))
	if err != nil {
		t.Fatal(err)
	}
	if m.Width != 200 || m.Height != 400 {
		t.Fatalf("rotated photo is %dx%d, want 200x400", m.Width, m.Height)
	}
	f, _ := s.OpenMedia(m.File(0))
	raw, _ := io.ReadAll(f)
	f.Close()
	if bytes.Contains(raw, []byte("Exif")) || bytes.Contains(raw, []byte("GPS")) {
		t.Error("stored file still holds EXIF or GPS data")
	}
	img, _ := jpeg.Decode(bytes.NewReader(raw))
	// Rotating 90° clockwise puts the red left half on top.
	if r, _, b, _ := img.At(100, 50).RGBA(); r < b {
		t.Errorf("top of the rotated photo isn't red: the rotation is wrong")
	}
}

func TestUploadRejectsBadFiles(t *testing.T) {
	big := make([]byte, cms.MaxUpload+1)
	copy(big, photo(t, 10, 10))

	// A real PNG header claiming 10000×10000 pixels, with no image data.
	var huge bytes.Buffer
	png.Encode(&huge, image.NewGray(image.Rect(0, 0, 1, 1)))
	bomb := huge.Bytes()[:33]
	binary.BigEndian.PutUint32(bomb[16:], 10000)
	binary.BigEndian.PutUint32(bomb[20:], 10000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29]))

	var g bytes.Buffer
	gif.Encode(&g, image.NewPaletted(image.Rect(0, 0, 4, 4), []color.Color{color.Black, color.White}), nil)

	full := photo(t, 300, 300)
	for _, tc := range []struct {
		name string
		body []byte
		want string
	}{
		{"over 15 MB", big, "at most 15 MB"},
		{"over 50 megapixels", bomb, "at most 50 megapixels"},
		{"truncated JPEG", full[:len(full)/2], "damaged"},
		{"SVG", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`), "JPEG, PNG or WebP"},
		{"HTML", []byte(`<!doctype html><script>alert(1)</script>`), "JPEG, PNG or WebP"},
		{"GIF", g.Bytes(), "JPEG, PNG or WebP"},
		{"empty", nil, "JPEG, PNG or WebP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, dir := mediaService(t)
			_, err := s.Upload(context.Background(), ed, bytes.NewReader(tc.body))
			if inv, ok := errors.AsType[*cms.InvalidError](err); !ok || !strings.Contains(inv.Error(), tc.want) {
				t.Errorf("Upload = %v, want %q", err, tc.want)
			}
			if f := files(t, dir); len(f) != 0 {
				t.Errorf("rejected upload left files: %v", f)
			}
		})
	}
}

// A JPEG with a script appended (a polyglot) is stored without it.
func TestUploadDropsAppendedData(t *testing.T) {
	s, _ := mediaService(t)
	body := append(photo(t, 50, 50), []byte("<script>alert(1)</script>")...)
	m, err := s.Upload(context.Background(), ed, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	f, _ := s.OpenMedia(m.File(0))
	raw, _ := io.ReadAll(f)
	f.Close()
	if bytes.Contains(raw, []byte("script")) {
		t.Error("appended script survived the re-encode")
	}
}

func TestOpenMediaOnlyOpensMediaFiles(t *testing.T) {
	s, dir := mediaService(t)
	os.WriteFile(filepath.Join(filepath.Dir(dir), "secret.txt"), []byte("x"), 0o644)
	hash := strings.Repeat("a", 64)
	for _, name := range []string{
		"../secret.txt", "..%2fsecret.txt", "/etc/passwd", hash + ".gif", hash + "-999.jpg",
		strings.Repeat("A", 64) + ".jpg", hash + ".jpg/../../secret.txt", "", ".", hash + ".jpg",
	} {
		if f, err := s.OpenMedia(name); !errors.Is(err, cms.ErrNotFound) {
			if f != nil {
				f.Close()
			}
			t.Errorf("OpenMedia(%q) = %v, want ErrNotFound", name, err)
		}
	}
}

func TestPagesCanOnlyUseUploadedImages(t *testing.T) {
	ctx := context.Background()
	s, _ := mediaService(t)
	page := func(hash string) cms.Doc {
		d := about()
		d.Blocks = append(d.Blocks, cms.Block{ID: cms.NewBlockID(), Type: "image",
			Media: map[string]string{"image": hash}, Text: map[string]cms.Text{"alt": {"en": "A workbench"}}})
		return d
	}
	if _, err := s.Create(ctx, ed, page(strings.Repeat("ab", 32))); !isInvalid(err, "isn't an uploaded image") {
		t.Errorf("page with a made-up image = %v", err)
	}
	m, err := s.Upload(ctx, ed, bytes.NewReader(photo(t, 100, 100)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, ed, page(m.Hash)); err != nil {
		t.Errorf("page with an uploaded image: %v", err)
	}
}
