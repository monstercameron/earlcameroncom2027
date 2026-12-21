//go:build !js || !wasm

package blog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gen2brain/webp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Uploads are re-encoded, never stored as sent: the server decodes the
// picture, applies its EXIF rotation, scales it to at most MaxImageWidth,
// and writes a WebP (served by default) and a JPEG (served only to clients
// that don't accept WebP). Wider pictures also get a DisplayWidth copy of
// each, for the text column; the full size is for the full-screen viewer.
// The name is a hash of the full-size WebP, so the files are immutable and
// cache forever.
const (
	MaxUploadBytes = 20 << 20 // 20 MB from the browser
	MaxImagePixels = 50e6     // refuse decompression bombs before decoding
	MaxImageWidth  = 2400     // sharp in the full-screen viewer on large screens
	webpQuality    = 82
	jpegQuality    = 85
)

// ErrNotImage is returned for uploads that aren't JPEG, PNG, GIF or WebP.
var ErrNotImage = errors.New("blog: that file isn't a JPEG, PNG, GIF or WebP picture")

// Image is an uploaded picture.
type Image struct {
	Name          string // abcdef….webp
	Width, Height int
	Bytes         int64
	Alt           string
}

// SaveImage processes and stores an upload.
func (s *Store) SaveImage(ctx context.Context, r io.Reader, alt string) (Image, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxUploadBytes+1))
	if err != nil {
		return Image{}, err
	}
	if len(raw) > MaxUploadBytes {
		return Image{}, fmt.Errorf("blog: the picture is larger than %d MB", MaxUploadBytes>>20)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return Image{}, ErrNotImage
	}
	if float64(cfg.Width)*float64(cfg.Height) > MaxImagePixels {
		return Image{}, errors.New("blog: the picture has too many pixels")
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return Image{}, ErrNotImage
	}
	img := orient(src, exifOrientation(raw))
	img = fit(img, MaxImageWidth)
	b := img.Bounds()

	wb, err := encodeWebP(img)
	if err != nil {
		return Image{}, err
	}
	sum := sha256.Sum256(wb)
	name := hex.EncodeToString(sum[:12]) + ".webp"
	dir := filepath.Join(s.dir, "images")
	if err := writePair(dir, name, img, wb); err != nil {
		return Image{}, err
	}
	if b.Dx() > DisplayWidth {
		small := fit(img, DisplayWidth)
		sb, err := encodeWebP(small)
		if err != nil {
			return Image{}, err
		}
		if err := writePair(dir, DisplayName(name), small, sb); err != nil {
			return Image{}, err
		}
	}
	if len(alt) > 300 {
		alt = alt[:300]
	}
	im := Image{Name: name, Width: b.Dx(), Height: b.Dy(), Bytes: int64(len(wb)), Alt: alt}
	_, err = s.db.ExecContext(ctx, `INSERT INTO images (name, width, height, bytes, alt, created_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET alt = CASE WHEN excluded.alt != '' THEN excluded.alt ELSE images.alt END`,
		im.Name, im.Width, im.Height, im.Bytes, im.Alt, s.now().Unix())
	return im, err
}

// Images lists uploaded pictures, newest first.
func (s *Store) Images(ctx context.Context) ([]Image, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, width, height, bytes, alt FROM images ORDER BY created_at DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Image
	for rows.Next() {
		var im Image
		if err := rows.Scan(&im.Name, &im.Width, &im.Height, &im.Bytes, &im.Alt); err != nil {
			return nil, err
		}
		out = append(out, im)
	}
	return out, rows.Err()
}

// ImageSizes maps image names to their dimensions, for width/height
// attributes in rendered posts.
func (s *Store) ImageSizes(ctx context.Context) (map[string][2]int, error) {
	ims, err := s.Images(ctx)
	if err != nil {
		return nil, err
	}
	m := make(map[string][2]int, len(ims))
	for _, im := range ims {
		m[im.Name] = [2]int{im.Width, im.Height}
	}
	return m, nil
}

// ImageDir is where image files live, for the file server.
func (s *Store) ImageDir() string { return filepath.Join(s.dir, "images") }

func encodeWebP(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	if err := webp.Encode(&b, img, webp.Options{Quality: webpQuality, Method: 6}); err != nil {
		return nil, fmt.Errorf("blog: webp: %w", err)
	}
	return b.Bytes(), nil
}

// writePair stores a picture as name (WebP) and the same name with .jpg.
func writePair(dir, name string, img image.Image, webpBytes []byte) error {
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, flatten(img), &jpeg.Options{Quality: jpegQuality}); err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, name), webpBytes); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, strings.TrimSuffix(name, ".webp")+".jpg"), jb.Bytes())
}

func writeAtomic(name string, data []byte) error {
	if _, err := os.Stat(name); err == nil {
		return nil // content-addressed: already there
	}
	tmp, err := os.CreateTemp(filepath.Dir(name), ".up-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), name)
}

// fit scales img down so it is at most maxW wide.
func fit(img image.Image, maxW int) image.Image {
	b := img.Bounds()
	if b.Dx() <= maxW {
		return img
	}
	h := int(float64(b.Dy()) * float64(maxW) / float64(b.Dx()))
	dst := image.NewRGBA(image.Rect(0, 0, maxW, max(h, 1)))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

// flatten puts the picture on the page's dark background for JPEG, which
// has no transparency.
func flatten(img image.Image) image.Image {
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.RGBA{0x1F, 0x24, 0x27, 0xFF}), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Over)
	return dst
}

// orient applies an EXIF orientation (1–8), so phone photos stand upright.
func orient(img image.Image, o int) image.Image {
	if o < 2 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if o >= 5 {
		w, h = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = b.Dx()-1-x, y
			case 3:
				dx, dy = b.Dx()-1-x, b.Dy()-1-y
			case 4:
				dx, dy = x, b.Dy()-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = b.Dy()-1-y, x
			case 7:
				dx, dy = b.Dy()-1-y, b.Dx()-1-x
			case 8:
				dx, dy = y, b.Dx()-1-x
			}
			dst.Set(dx, dy, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// exifOrientation reads the Orientation tag from a JPEG's APP1 Exif block.
// It returns 1 (upright) when there is none or the data is malformed.
func exifOrientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xFF {
			return 1
		}
		marker := b[i+1]
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		if marker == 0xDA || size < 2 || i+2+size > len(b) {
			return 1 // start of scan, or truncated
		}
		seg := b[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	off := int(bo.Uint32(t[4:]))
	if off+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[off:]))
	for e := 0; e < n; e++ {
		p := off + 2 + e*12
		if p+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[p:]) == 0x0112 {
			if v := int(bo.Uint16(t[p+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}
