package sqlitestore

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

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
	t.Parallel()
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
	t.Parallel()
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

func TestOpenBacksUpOncePerMigration(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeOldBase(t, path, schemaVersion-1, func(board.Tx) error { return nil })
	// Une copie de la même migration existe déjà (migration refusée aux appels précédents).
	prev := path + ".avant-mig" + strconv.Itoa(schemaVersion) + "-20000101-000000"
	if err := os.WriteFile(prev, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(prev, future, future); err != nil {
		t.Fatal(err)
	}
	if err := open(t, path).Close(); err != nil {
		t.Fatal(err)
	}
	if got := backups(t, path); len(got) != 1 {
		t.Fatalf("copies %v, want la seule existante", got)
	}
}

// Après une restauration, la base a été réécrite : l'ancienne copie ne couvre plus ce qui s'y
// trouve, la migration en veut une nouvelle.
func TestOpenBacksUpAgainWhenCopyIsStale(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeOldBase(t, path, schemaVersion-1, func(board.Tx) error { return nil })
	prev := path + ".avant-mig" + strconv.Itoa(schemaVersion) + "-20000101-000000"
	if err := os.WriteFile(prev, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(prev, past, past); err != nil {
		t.Fatal(err)
	}
	if err := open(t, path).Close(); err != nil {
		t.Fatal(err)
	}
	if got := backups(t, path); len(got) != 2 {
		t.Fatalf("copies %v, want une nouvelle en plus de la périmée", got)
	}
}

func TestOpenRefusesMigrationWhenBackupFails(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	from := schemaVersion - 1
	writeOldBase(t, path, from, func(board.Tx) error { return nil })
	// Une connexion ouverte garde les fichiers -wal et -shm : le dossier peut passer en lecture
	// seule sans gêner SQLite.
	held, err := connect(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	if _, err := held.db.Exec(`SELECT 1`); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if os.Geteuid() == 0 {
		t.Skip("root ignore les droits du dossier")
	}

	if s, err := Open(t.Context(), path); err == nil {
		_ = s.Close()
		t.Fatal("Open a migré sans copie")
	} else if !strings.Contains(err.Error(), "sauvegarde avant migration") {
		t.Errorf("erreur %v", err)
	}
	v, err := readVersion(t.Context(), held.db)
	if err != nil || v != from {
		t.Errorf("version %d, %v ; want %d (base intacte)", v, err, from)
	}
}

// Un -wal vide, que toute connexion peut créer, ne contient aucune écriture : il ne doit pas faire
// passer la copie précédente pour périmée, sans quoi chaque refus de migration en refait une.
func TestRefusedMigrationBacksUpOnce(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeV6Base(t, path, 1, "Ensuite")
	// Le nom de la copie compte les secondes : chaque Open a la sienne, sans quoi un Open qui refait
	// une copie la nommerait comme la précédente et le test passerait à tort.
	clock := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for range 3 {
		clock = clock.Add(time.Second)
		if s, err := openWithClock(t.Context(), path, func() time.Time { return clock }); err == nil {
			_ = s.Close()
			t.Fatal("base avec une étape migrée sans erreur")
		}
	}
	if got := backups(t, path); len(got) != 1 {
		t.Fatalf("copies %v, want une seule pour trois refus", got)
	}
}
