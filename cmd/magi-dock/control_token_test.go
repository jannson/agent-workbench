package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadControlTokenRequiresPrivateStrongFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control-token")
	if err := os.WriteFile(path, []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if token, err := readControlToken(path); err != nil || token != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("token=%q err=%v", token, err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readControlToken(path); err == nil {
		t.Fatal("accepted a public token file")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("too-short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readControlToken(path); err == nil {
		t.Fatal("accepted a short token")
	}
}
