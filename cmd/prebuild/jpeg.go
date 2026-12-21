package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/webp"
)

// jpegQuality is high enough that screenshots keep crisp text; the JPEGs
// are only sent to browsers that don't accept WebP, so size matters less.
const jpegQuality = 86

// jpegFallbacks writes name.jpg next to every name.webp under dir. The
// server sends it in place of the WebP, at the same URL, only when the
// request's Accept header doesn't list image/webp.
func jpegFallbacks(dir string) (n int, raw, out int64, err error) {
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".webp") {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		img, err := webp.Decode(bytes.NewReader(src))
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		// JPEG has no alpha: flatten onto the page's dark background.
		flat := image.NewRGBA(img.Bounds())
		draw.Draw(flat, flat.Bounds(), image.NewUniform(color.RGBA{0x1F, 0x24, 0x27, 0xFF}), image.Point{}, draw.Src)
		draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, flat, &jpeg.Options{Quality: jpegQuality}); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if err := os.WriteFile(strings.TrimSuffix(p, ".webp")+".jpg", buf.Bytes(), 0o644); err != nil {
			return err
		}
		n++
		raw += int64(len(src))
		out += int64(buf.Len())
		return nil
	})
	return n, raw, out, err
}
