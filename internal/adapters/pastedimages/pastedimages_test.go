package pastedimages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/terminal"
)

func png(t *testing.T) terminal.Image {
	t.Helper()
	img, err := terminal.NewImage([]byte("\x89PNG\r\n\x1a\nreste"))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestSaveWritesAPrivateFileInAPrivateDir(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "images")
	path, err := New(dir).Save(png(t))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != dir || !strings.HasSuffix(path, ".png") || !filepath.IsAbs(path) {
		t.Fatalf("chemin %q", path)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "\x89PNG\r\n\x1a\nreste" {
		t.Fatalf("%q %v", got, err)
	}
	for p, want := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != want {
			t.Errorf("%s : %v, attendu %v", p, fi.Mode().Perm(), want)
		}
	}
	second, err := New(dir).Save(png(t))
	if err != nil || second == path {
		t.Fatalf("deuxième image : %q %v", second, err)
	}
}

func TestSaveTightensAnExistingDirOfOurs(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "images")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir).Save(png(t)); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Fatalf("%v", fi.Mode().Perm())
	}
}

func TestSaveRefusesASymlinkedDir(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	target := filepath.Join(root, "ailleurs")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "images")
	if err := os.Symlink(target, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir).Save(png(t)); err == nil {
		t.Fatal("un lien symbolique à la place du dossier est accepté")
	}
	if entries, _ := os.ReadDir(target); len(entries) != 0 {
		t.Fatalf("fichier écrit à travers le lien : %v", entries)
	}
}

func TestSaveRemovesImagesOlderThanMaxAge(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "images")
	s := New(dir)
	old, err := s.Save(png(t))
	if err != nil {
		t.Fatal(err)
	}
	recent, err := s.Save(png(t))
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-MaxAge - time.Minute)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(png(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("l'image de plus de %v reste : %v", MaxAge, err)
	}
	if _, err := os.Stat(recent); err != nil {
		t.Errorf("l'image récente a disparu : %v", err)
	}
}

func TestDefaultDirIsPerUserUnderTheTempDir(t *testing.T) {
	t.Parallel()
	d := DefaultDir()
	if filepath.Dir(d) != os.TempDir() || !strings.HasPrefix(filepath.Base(d), "claude-chef-ui-images-") {
		t.Fatalf("%q", d)
	}
}
