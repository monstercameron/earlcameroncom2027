//go:build !js || !wasm

package blog

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveImage(t *testing.T) {
	s := testStore(t)
	src := image.NewRGBA(image.Rect(0, 0, 4800, 1000))
	for x := 0; x < 4800; x++ {
		src.Set(x, 10, color.RGBA{255, 0, 0, 255})
	}
	var buf bytes.Buffer
	png.Encode(&buf, src)
	im, err := s.SaveImage(context.Background(), &buf, "A red line")
	if err != nil {
		t.Fatal(err)
	}
	if im.Width != MaxImageWidth || im.Height != 500 || !ValidImageName(im.Name) {
		t.Fatalf("%+v", im)
	}
	if !ValidImageFile(DisplayName(im.Name)) {
		t.Fatalf("display name %q", DisplayName(im.Name))
	}
	for _, f := range []string{im.Name, im.Name[:24] + ".jpg", DisplayName(im.Name), im.Name[:24] + "-1200.jpg"} {
		if fi, err := os.Stat(filepath.Join(s.ImageDir(), f)); err != nil || fi.Size() == 0 {
			t.Fatalf("%s: %v", f, err)
		}
	}
	if _, err := s.SaveImage(context.Background(), bytes.NewReader([]byte("not a picture")), ""); err != ErrNotImage {
		t.Fatalf("text accepted: %v", err)
	}
	list, _ := s.Images(context.Background())
	if len(list) != 1 || list[0].Alt != "A red line" {
		t.Fatalf("list %+v", list)
	}
}

func TestImagePaginationSearchAndTags(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	// Re-open the store to confirm ensureImageColumns is idempotent.
	if err := s.ensureImageColumns(ctx); err != nil {
		t.Fatalf("idempotent ensureImageColumns: %v", err)
	}

	makeImg := func(r uint8, alt string) Image {
		t.Helper()
		src := image.NewRGBA(image.Rect(0, 0, 8, 8))
		src.Set(0, 0, color.RGBA{r, 10, 20, 255})
		var buf bytes.Buffer
		if err := png.Encode(&buf, src); err != nil {
			t.Fatal(err)
		}
		im, err := s.SaveImage(ctx, &buf, alt)
		if err != nil {
			t.Fatal(err)
		}
		return im
	}

	im1 := makeImg(10, "Harbor sunrise")
	im2 := makeImg(20, "City alley")
	im3 := makeImg(30, "Mountain pass")

	// Update metadata with mixed case, duplicates, comma-joined entry, and whitespace.
	u1, err := s.UpdateImageMeta(ctx, im1.Name, "  Galicia   Coast 100%  ", []string{"Galicia", "coast, travel", "COAST", "Travel"})
	if err != nil {
		t.Fatal(err)
	}
	if u1.Label != "Galicia Coast 100%" {
		t.Fatalf("label = %q", u1.Label)
	}
	if len(u1.Tags) != 3 || u1.Tags[0] != "coast" || u1.Tags[1] != "galicia" || u1.Tags[2] != "travel" {
		t.Fatalf("tags = %#v", u1.Tags)
	}
	if _, err := s.UpdateImageMeta(ctx, im2.Name, "Porto_Tram", []string{"city", "travel"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateImageMeta(ctx, im3.Name, "Picos Ridge", []string{"mountains", "galicia"}); err != nil {
		t.Fatal(err)
	}

	// Missing or invalid image names return ErrNotFound.
	if _, err := s.UpdateImageMeta(ctx, "bad-name", "x", nil); err != ErrNotFound {
		t.Fatalf("invalid name err = %v", err)
	}
	if _, err := s.UpdateImageMeta(ctx, "000000000000000000000000.webp", "x", nil); err != ErrNotFound {
		t.Fatalf("missing name err = %v", err)
	}

	// Pagination: limit=2 returns 2 on page 1, 1 on page 2, total=3, pages=2.
	p1, err := s.ListImages(ctx, ImageQuery{Page: 1, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if p1.Total != 3 || p1.Page != 1 || p1.Pages != 2 || len(p1.Images) != 2 {
		t.Fatalf("page 1 = %+v", p1)
	}
	p2, err := s.ListImages(ctx, ImageQuery{Page: 2, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if p2.Total != 3 || p2.Page != 2 || p2.Pages != 2 || len(p2.Images) != 1 {
		t.Fatalf("page 2 = %+v", p2)
	}
	// Out-of-range page clamps to last page.
	p99, err := s.ListImages(ctx, ImageQuery{Page: 99, Limit: 2})
	if err != nil || p99.Page != 2 || len(p99.Images) != 1 {
		t.Fatalf("clamped page = %+v err=%v", p99, err)
	}

	// LIKE search matches label, tags, alt, and escapes % and _.
	resPct, err := s.ListImages(ctx, ImageQuery{Query: "100%"})
	if err != nil || resPct.Total != 1 || resPct.Images[0].Name != im1.Name {
		t.Fatalf("percent search = %+v err=%v", resPct, err)
	}
	resUnder, err := s.ListImages(ctx, ImageQuery{Query: "porto_tram"})
	if err != nil || resUnder.Total != 1 || resUnder.Images[0].Name != im2.Name {
		t.Fatalf("underscore search = %+v err=%v", resUnder, err)
	}
	resWildcard, err := s.ListImages(ctx, ImageQuery{Query: "%"})
	if err != nil || resWildcard.Total != 1 || resWildcard.Images[0].Name != im1.Name {
		t.Fatalf("escaped %% search = %+v err=%v", resWildcard, err)
	}
	// Multi-word AND search across label + alt.
	resMulti, err := s.ListImages(ctx, ImageQuery{Query: "galicia ridge"})
	if err != nil || resMulti.Total != 1 || resMulti.Images[0].Name != im3.Name {
		t.Fatalf("multi-word search = %+v err=%v", resMulti, err)
	}

	// Exact tag filter does not match partial tag substrings.
	resTag, err := s.ListImages(ctx, ImageQuery{Tag: "galicia"})
	if err != nil || resTag.Total != 2 {
		t.Fatalf("tag galicia = %+v err=%v", resTag, err)
	}
	resPartialTag, err := s.ListImages(ctx, ImageQuery{Tag: "gal"})
	if err != nil || resPartialTag.Total != 0 {
		t.Fatalf("partial tag gal = %+v err=%v", resPartialTag, err)
	}

	// Library tag counts include all images (galicia:2, travel:2, city:1, coast:1, mountains:1).
	if len(p1.Tags) != 5 || p1.Tags[0].Tag != "galicia" || p1.Tags[0].Count != 2 || p1.Tags[1].Tag != "travel" || p1.Tags[1].Count != 2 {
		t.Fatalf("tag counts = %+v", p1.Tags)
	}
}

func TestOrientation(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	src.Set(0, 0, color.RGBA{255, 0, 0, 255}) // top-left red
	out := orient(src, 6)                     // rotate 90° clockwise
	if b := out.Bounds(); b.Dx() != 2 || b.Dy() != 4 {
		t.Fatalf("bounds %v", b)
	}
	if r, _, _, _ := out.At(1, 0).RGBA(); r>>8 != 255 {
		t.Fatal("red pixel should move to the top-right")
	}
	// A JPEG without Exif is upright.
	var buf bytes.Buffer
	jpeg.Encode(&buf, src, nil)
	if o := exifOrientation(buf.Bytes()); o != 1 {
		t.Fatalf("orientation %d", o)
	}
	// Minimal APP1 with Orientation = 6, big-endian TIFF.
	tiff := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, 6, 0, 0, 0, 0, 0, 0, 0, 0}
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	j := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, byte((len(app1) + 2) >> 8), byte(len(app1) + 2)}, app1...)
	if o := exifOrientation(append(j, 0xFF, 0xDA, 0, 2)); o != 6 {
		t.Fatalf("orientation %d, want 6", o)
	}
}

func TestSaveVideo(t *testing.T) {
	s := testStore(t)
	mp4 := append([]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte{1}, 4096)...)
	v, err := s.SaveVideo(context.Background(), bytes.NewReader(mp4))
	if err != nil || !ValidVideoName(v.Name) || v.Bytes != int64(len(mp4)) || filepath.Ext(v.Name) != ".mp4" {
		t.Fatalf("%+v %v", v, err)
	}
	if b, err := os.ReadFile(filepath.Join(s.VideoDir(), v.Name)); err != nil || !bytes.Equal(b, mp4) {
		t.Fatalf("stored file differs: %v", err)
	}
	if _, err := s.SaveVideo(context.Background(), bytes.NewReader([]byte("<html>not a video"))); err != ErrNotVideo {
		t.Fatalf("html accepted: %v", err)
	}
	list, _ := s.Videos(context.Background())
	if len(list) != 1 || list[0].Name != v.Name {
		t.Fatalf("list %+v", list)
	}
}
