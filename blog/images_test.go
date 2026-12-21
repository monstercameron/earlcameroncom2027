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
