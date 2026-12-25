package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestSecret(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	const name = "TEST_CHAT_SECRET"

	t.Setenv(name, "from-env")
	t.Setenv(name+"_FILE", "")
	if got := secret(name, quiet); got != "from-env" {
		t.Fatalf("env fallback = %q, want %q", got, "from-env")
	}

	p := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(p, []byte("  from-file-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(name+"_FILE", p)
	if got := secret(name, quiet); got != "from-file-key" {
		t.Fatalf("file secret = %q, want %q", got, "from-file-key")
	}

	t.Setenv(name+"_FILE", filepath.Join(t.TempDir(), "missing"))
	if got := secret(name, quiet); got != "" {
		t.Fatalf("missing file = %q, want empty string", got)
	}
}
