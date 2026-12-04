package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListenRefusesOpenDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if ln, err := listen(filepath.Join(dir, "ui.sock")); err == nil {
		_ = ln.Close()
		t.Fatal("dossier 0755 accepté")
	}
}

func TestListenReplacesStaleSocket(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ui.sock")
	stale, err := listen(path)
	if err != nil {
		t.Fatal(err)
	}
	// Un processus tué laisse son socket derrière lui.
	stale.(interface{ SetUnlinkOnClose(bool) }).SetUnlinkOnClose(false)
	_ = stale.Close()

	ln, err := listen(path)
	if err != nil {
		t.Fatalf("socket périmé non remplacé : %v", err)
	}
	defer func() { _ = ln.Close() }()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Type() != os.ModeSocket || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
}

func TestListenKeepsNonSocket(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ui.sock")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ln, err := listen(path); err == nil {
		_ = ln.Close()
		t.Fatal("fichier ordinaire remplacé")
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("fichier ordinaire supprimé : %v", err)
	}
}
