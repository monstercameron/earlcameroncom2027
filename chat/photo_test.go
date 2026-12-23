package chat

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"testing"
)

func TestPhotos(t *testing.T) {
	c, ctx := newChat(t), context.Background()
	b, err := os.ReadFile("testdata/photo.heic")
	if err != nil {
		t.Fatal(err)
	}
	if f, err := c.Attach(ctx, "IMG_1.HEIC", b); err != nil || !f.Image || f.Mime != "image/jpeg" {
		t.Errorf("%+v %v", f, err)
	}
	// A picture that is wide in the file and tall in the hand, red at its
	// left end, which is its top once turned.
	im := image.NewRGBA(image.Rect(0, 0, 80, 40))
	for i := range im.Pix {
		im.Pix[i] = 255
	}
	for y := range 40 {
		for x := range 20 {
			im.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	var j bytes.Buffer
	_ = jpeg.Encode(&j, im, nil)
	tiff := []byte("MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00")
	app := append([]byte("Exif\x00\x00"), tiff...)
	head := []byte{0xFF, 0xD8, 0xFF, 0xE1}
	head = binary.BigEndian.AppendUint16(head, uint16(len(app)+2))
	photo := append(append(head, app...), j.Bytes()[2:]...)
	f, err := c.Attach(ctx, "tall.jpg", photo)
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := image.Decode(bytes.NewReader(c.Pic(ctx, f.ID)))
	if err != nil {
		t.Fatal(err)
	}
	if s := out.Bounds().Size(); s.X != 40 || s.Y != 80 {
		t.Fatalf("size %v", s)
	}
	if r, g, _, _ := out.At(20, 5).RGBA(); r>>8 < 200 || g>>8 > 60 {
		t.Error("the top should be red")
	}
	for o, want := range map[int]image.Point{2: {7, 0}, 3: {7, 3}, 4: {0, 3}, 5: {0, 0}, 6: {3, 0}, 7: {3, 7}, 8: {0, 7}} {
		im := image.NewRGBA(image.Rect(0, 0, 8, 4))
		im.Set(0, 0, color.White)
		if got := upright(im, o); got.RGBAAt(want.X, want.Y).R != 255 {
			t.Errorf("orientation %d", o)
		}
	}
}

func TestRTF(t *testing.T) {
	d, err := ReadDoc("a.rtf", []byte(`{\rtf1\ansi{\fonttbl{\f0 Times;}}{\*\generator Riched;}\f0\fs24 Caf\'e9 costs \u8364?5\par{\b Bold} \{braces\}\par a\cell b\row \u-10179?\u-8704?}`))
	if want := "Café costs €5\nBold {braces}\na | b\n😀"; err != nil || d.Text != want {
		t.Errorf("%q, %v", d.Text, err)
	}
}
