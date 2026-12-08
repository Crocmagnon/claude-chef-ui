package sqlitestore

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// templateDir garde la base modèle, migrée une fois pour tout le processus de test. Il survit aux
// tests : t.TempDir disparaîtrait avec le premier test qui le crée.
var templateDir string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "sqlitestore-modele-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	templateDir = dir
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// migratedTemplate crée la base modèle au premier appel.
var migratedTemplate = sync.OnceValues(func() ([]byte, error) {
	path := filepath.Join(templateDir, "state", "board.db")
	s, err := Open(path)
	if err != nil {
		return nil, err
	}
	if err := s.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// migratedPath rend le chemin d'une base neuve déjà au schéma courant, copiée du modèle : pour les
// tests qui ne testent pas la migration elle-même.
func migratedPath(t *testing.T) string {
	t.Helper()
	data, err := migratedTemplate()
	if err != nil {
		t.Fatal(err)
	}
	path := tempPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
