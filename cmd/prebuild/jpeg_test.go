package main

import (
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func TestJPEGFallbacks(t *testing.T) {
	dir := t.TempDir()
	src, err := os.ReadFile("../../public/img/CashFlux-phone.webp")
	if err != nil {
		t.Skip("no sample picture:", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "work", "a.webp"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	n, _, _, err := jpegFallbacks(dir)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	f, err := os.Open(filepath.Join(dir, "work", "a.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, err := jpeg.DecodeConfig(f)
	if err != nil || cfg.Width != 720 || cfg.Height != 450 {
		t.Fatalf("jpeg %dx%d, err %v", cfg.Width, cfg.Height, err)
	}
}
