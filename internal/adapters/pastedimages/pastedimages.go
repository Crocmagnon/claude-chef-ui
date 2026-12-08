// Package pastedimages dépose les images collées dans le terminal de la page dans un dossier
// privé, d'où claude les lit par leur chemin : il fait d'un chemin d'image collé une image jointe,
// comme avec herdr --remote, qui dépose de la même façon l'image du poste sur le serveur.
package pastedimages

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/terminal"
)

// MaxAge : une image plus vieille est effacée au dépôt suivant. claude la lit dès le collage ;
// la garder un jour laisse relire un chemin resté dans l'historique.
const MaxAge = 24 * time.Hour

// Store dépose les images dans Dir.
type Store struct {
	dir string
}

// New rend un Store qui dépose dans dir, créé au premier dépôt.
func New(dir string) *Store { return &Store{dir: dir} }

// DefaultDir : un dossier par utilisateur dans le dossier temporaire du serveur.
func DefaultDir() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("claude-chef-ui-images-%d", os.Geteuid()))
}

// Save écrit l'image dans un fichier 0600 au nom unique et rend son chemin absolu.
func (s *Store) Save(img terminal.Image) (string, error) {
	if err := s.ensureDir(); err != nil {
		return "", err
	}
	s.removeOld()
	f, err := os.CreateTemp(s.dir, "image-*."+img.Ext())
	if err != nil {
		return "", fmt.Errorf("image collée : %w", err)
	}
	_, werr := f.Write(img.Data())
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("image collée : écriture de %s : %w", f.Name(), err)
	}
	return filepath.Abs(f.Name())
}

// ensureDir crée le dossier en 0700, ou vérifie que celui qui existe est un vrai dossier à nous
// (pas un lien posé par un autre utilisateur du dossier temporaire) et le remet en 0700.
func (s *Store) ensureDir() error {
	if err := os.Mkdir(s.dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("image collée : dossier %s : %w", s.dir, err)
	}
	fi, err := os.Lstat(s.dir)
	if err != nil {
		return fmt.Errorf("image collée : dossier %s : %w", s.dir, err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("image collée : %s n'est pas un dossier (lien symbolique ?)", s.dir)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Geteuid() {
		return fmt.Errorf("image collée : %s appartient à l'uid %d", s.dir, st.Uid)
	}
	if fi.Mode().Perm() != 0o700 {
		if err := os.Chmod(s.dir, 0o700); err != nil {
			return fmt.Errorf("image collée : dossier %s : %w", s.dir, err)
		}
	}
	return nil
}

func (s *Store) removeOld() {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		slog.Warn("images collées : lecture du dossier impossible", "dossier", s.dir, "erreur", err)
		return
	}
	for _, e := range entries {
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() || time.Since(fi.ModTime()) <= MaxAge {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, e.Name())); err != nil {
			slog.Warn("images collées : effacement impossible", "fichier", e.Name(), "erreur", err)
		}
	}
}
