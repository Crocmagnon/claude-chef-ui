package httpui

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestLoadSigningKeyCreatesWith0600AndReuses(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	key := []byte("0123456789abcdef0123456789abcdef")
	c := newSessionCodec(key)
	m := hmac.New(sha256.New, key)
	m.Write([]byte("session"))
	if !bytes.Equal(c.key, m.Sum(nil)) {
		t.Fatal("la clé du cookie n'est pas HMAC(clé, \"session\")")
	}
	if bytes.Equal(c.key, derive(key, "basic-pw")) || bytes.Equal(c.key, key) {
		t.Fatal("clé partagée avec un autre usage")
	}
}

// Une signature n'a qu'une écriture : les bits de bourrage du dernier caractère ne la changent pas.
func TestSessionCodecRejectsNonCanonicalSignature(t *testing.T) {
	t.Parallel()
	c := newSessionCodec([]byte("0123456789abcdef0123456789abcdef"))
	value := c.seal(sessionClaims{V: sessionVersion, User: "gabriel"})
	if _, reason := c.open(value); reason != "" {
		t.Fatal(reason)
	}
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	last := value[len(value)-1]
	i := strings.IndexByte(alphabet, last)
	altered := value[:len(value)-1] + string(alphabet[i^1]) // seul le dernier bit de bourrage change
	if _, reason := c.open(altered); reason == "" {
		t.Fatal("signature non canonique acceptée")
	}
}

func TestLoadSigningKeyNeverExposesAnEmptyFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const n = 32
	keys := make([][]byte, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { keys[i], errs[i] = LoadSigningKey(dir) })
	}
	wg.Wait()
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("appel %d : %v", i, errs[i])
		}
		if !bytes.Equal(keys[i], keys[0]) {
			t.Fatalf("appel %d : clé différente", i)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("dossier : %v, %v", entries, err)
	}
}
