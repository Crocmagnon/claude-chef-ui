package httpui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSigningKeyCreatesWith0600AndReuses(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "etat", "claude-chef-ui")
	a, err := LoadSigningKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 32 {
		t.Fatalf("%d octets", len(a))
	}
	info, err := os.Stat(filepath.Join(dir, "session-signing.key"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v, %v", info, err)
	}
	b, err := LoadSigningKey(dir)
	if err != nil || string(a) != string(b) {
		t.Fatalf("clé non réutilisée : %v", err)
	}
}

func TestLoadSigningKeyRefusesOpenOrWrongSizedFile(t *testing.T) {
	for _, mode := range []os.FileMode{0o640, 0o604, 0o644, 0o660} {
		dir := t.TempDir()
		if _, err := LoadSigningKey(dir); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "session-signing.key")
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadSigningKey(dir); err == nil {
			t.Errorf("fichier en %#o accepté", mode)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "session-signing.key"), []byte("court"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSigningKey(dir); err == nil {
		t.Error("clé de 5 octets acceptée")
	}
}

func TestSessionCodecKeysAreDerivedPerUse(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	c := newSessionCodec(key)
	if string(c.key) == string(key) {
		t.Fatal("le cookie est signé par la clé brute")
	}
}
