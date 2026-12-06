package sqlitestore

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func backups(t *testing.T, path string) []string {
	t.Helper()
	m, err := filepath.Glob(path + ".avant-mig*")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestOpenBacksUpBeforeMigrating(t *testing.T) {
	path := tempPath(t)
	from := schemaVersion - 1
	writeOldBase(t, path, from, func(board.Tx) error { return nil })

	if err := open(t, path).Close(); err != nil {
		t.Fatal(err)
	}

	got := backups(t, path)
	if len(got) != 1 {
		t.Fatalf("copies %v, want une", got)
	}
	wantPrefix := path + ".avant-mig" + strconv.Itoa(from+1) + "-"
	if !strings.HasPrefix(got[0], wantPrefix) {
		t.Errorf("nom %q, want préfixe %q", got[0], wantPrefix)
	}
	if fi, err := os.Stat(got[0]); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("droits de la copie : %v, %v", fi, err)
	}
	c, err := connect(got[0], true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	v, err := readVersion(t.Context(), c.db)
	if err != nil || v != from {
		t.Errorf("version de la copie %d, %v ; want %d", v, err, from)
	}
}

func TestOpenNoBackupWithoutMigration(t *testing.T) {
	path := tempPath(t)
	if err := open(t, path).Close(); err != nil { // base neuve : rien à sauvegarder
		t.Fatal(err)
	}
	if got := backups(t, path); len(got) != 0 {
		t.Fatalf("base neuve : copies %v", got)
	}
	if err := open(t, path).Close(); err != nil { // déjà à jour
		t.Fatal(err)
	}
	if got := backups(t, path); len(got) != 0 {
		t.Fatalf("base à jour : copies %v", got)
	}
}
