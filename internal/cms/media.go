package cms

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"regexp"
	"strconv"
	"sync"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // decode only: uploads are re-encoded as JPEG or PNG

	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"github.com/Adam-Evans/ghost-stack/internal/store"
)

// Media is an uploaded image.
type Media struct {
	Hash          string
	Format        string // "jpeg" or "png"
	Width, Height int
	Bytes         int64
	UploadedBy    string
	CreatedAt     time.Time
}

const (
	// MaxUpload is the largest file an editor can upload.
	MaxUpload = 15 << 20
	// maxPixels refuses decompression bombs before they're decoded: a
	// 50-megapixel image takes 200 MB decoded, more than most phone photos.
	maxPixels   = 50_000_000
	jpegQuality = 82
)

// widths are the resized copies made of an upload, where it is wider.
var widths = []int{640, 1280, 1920}

// Widths lists the resized copies an image has, narrowest first. The
// original (width 0 in File) is always there too.
func (m Media) Widths() []int {
	var out []int
	for _, w := range widths {
		if w < m.Width {
			out = append(out, w)
		}
	}
	return out
}

// File names a copy of the image in the media folder; width 0 is the original.
func (m Media) File(width int) string {
	ext := ".jpg"
	if m.Format == "png" {
		ext = ".png"
	}
	if width == 0 {
		return m.Hash + ext
	}
	return m.Hash + "-" + strconv.Itoa(width) + ext
}

// mediaFile is every name File can return: nothing else is ever opened.
var mediaFile = regexp.MustCompile(`^[0-9a-f]{64}(-(640|1280|1920))?\.(jpg|png)$`)

// One upload decodes at a time, so a burst of large images can't run the
// server out of memory.
var decoding sync.Mutex

// Upload checks, re-encodes and stores an image. The re-encode drops
// metadata (EXIF, GPS) and anything appended to the file; the original's
// rotation is applied first. Uploading the same picture twice stores it once.
func (s *Service) Upload(ctx context.Context, author string, r io.Reader) (Media, error) {
	if s.media == nil {
		return Media{}, errors.New("cms: no media folder configured")
	}
	raw, err := io.ReadAll(io.LimitReader(r, MaxUpload+1))
	if err != nil {
		return Media{}, err
	}
	if len(raw) > MaxUpload {
		return Media{}, invalid(i18n.Mark("Images can be at most %d MB."), MaxUpload>>20)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png" && format != "webp") {
		return Media{}, invalid(i18n.Mark("Upload a JPEG, PNG or WebP image."))
	}
	if cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return Media{}, invalid(i18n.Mark("Images can be at most %d megapixels."), maxPixels/1_000_000)
	}

	decoding.Lock()
	defer decoding.Unlock()
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return Media{}, invalid(i18n.Mark("That image is damaged or incomplete."))
	}
	if format == "jpeg" {
		img = orient(img, jpegOrientation(raw))
	}
	m := Media{Format: "jpeg", Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), UploadedBy: author, CreatedAt: s.now()}
	if o, ok := img.(interface{ Opaque() bool }); ok && !o.Opaque() {
		m.Format = "png"
	}
	original, err := encodeImage(img, m.Format)
	if err != nil {
		return Media{}, err
	}
	sum := sha256.Sum256(original)
	m.Hash, m.Bytes = hex.EncodeToString(sum[:]), int64(len(original))
	if existing, err := s.Media(ctx, m.Hash); err == nil {
		return existing, nil
	}

	if err := s.writeMedia(m.File(0), original); err != nil {
		return Media{}, err
	}
	for _, w := range m.Widths() {
		h := max(1, m.Height*w/m.Width)
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
		b, err := encodeImage(dst, m.Format)
		if err != nil {
			return Media{}, err
		}
		if err := s.writeMedia(m.File(w), b); err != nil {
			return Media{}, err
		}
	}
	// The row goes last: a crash before it leaves unused files, never a row
	// pointing at missing ones.
	err = s.q.CreateCMSMedia(ctx, store.CreateCMSMediaParams{
		Hash: m.Hash, Format: m.Format, Width: int64(m.Width), Height: int64(m.Height),
		Bytes: m.Bytes, UploadedBy: author, CreatedAt: m.CreatedAt.Unix(),
	})
	return m, err
}

func encodeImage(img image.Image, format string) ([]byte, error) {
	var b bytes.Buffer
	var err error
	if format == "png" {
		err = png.Encode(&b, img)
	} else {
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: jpegQuality})
	}
	return b.Bytes(), err
}

// writeMedia writes a file whole or not at all: a temporary name, synced,
// then renamed into place.
func (s *Service) writeMedia(name string, b []byte) error {
	tmp := fmt.Sprintf(".%s.%s.tmp", name, rand.Text()[:8])
	f, err := s.media.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = s.media.Rename(tmp, name)
	}
	if err != nil {
		s.media.Remove(tmp)
	}
	return err
}

// Media returns an uploaded image by hash.
func (s *Service) Media(ctx context.Context, hash string) (Media, error) {
	row, err := s.q.CMSMedia(ctx, hash)
	if errors.Is(err, sql.ErrNoRows) {
		return Media{}, ErrNotFound
	}
	if err != nil {
		return Media{}, err
	}
	return media(row), nil
}

// Library lists the newest uploads, for the editor's picker.
func (s *Service) Library(ctx context.Context, limit int) ([]Media, error) {
	rows, err := s.q.ListCMSMedia(ctx, int64(limit))
	if err != nil {
		return nil, err
	}
	out := make([]Media, len(rows))
	for i, r := range rows {
		out[i] = media(r)
	}
	return out, nil
}

func media(r store.CmsMedium) Media {
	return Media{Hash: r.Hash, Format: r.Format, Width: int(r.Width), Height: int(r.Height), Bytes: r.Bytes,
		UploadedBy: r.UploadedBy, CreatedAt: time.Unix(r.CreatedAt, 0)}
}

// OpenMedia opens a stored image file by the name File gave it. Any other
// name is ErrNotFound, and the folder is opened as an os.Root, so nothing
// outside it can be reached.
func (s *Service) OpenMedia(name string) (*os.File, error) {
	if s.media == nil || !mediaFile.MatchString(name) {
		return nil, ErrNotFound
	}
	f, err := s.media.Open(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}
