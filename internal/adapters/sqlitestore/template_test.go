package sqlitestore

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// migratedTemplate crée la base modèle au premier appel et la garde en mémoire : son dossier
// disparaît aussitôt, même si un test panique ensuite.
var migratedTemplate = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "sqlitestore-modele-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "state", "board.db")
	s, err := Open(context.Background(), path)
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
