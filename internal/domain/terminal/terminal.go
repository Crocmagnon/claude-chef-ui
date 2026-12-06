// Package terminal décrit le terminal d'une session : un processus relié à un pseudo-terminal.
package terminal

import (
	"errors"
	"fmt"
	"io"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// Size est la taille d'un terminal en caractères, de 1 à MaxDimension de chaque côté.
type Size struct{ cols, rows uint16 }

// MaxDimension borne colonnes et lignes.
const MaxDimension = 1000

// ErrInvalidSize : colonnes ou lignes hors de 1..MaxDimension.
var ErrInvalidSize = errors.New("taille de terminal invalide")

// NewSize valide colonnes et lignes.
func NewSize(cols, rows int) (Size, error) {
	if cols < 1 || cols > MaxDimension || rows < 1 || rows > MaxDimension {
		return Size{}, fmt.Errorf("%w : %d×%d", ErrInvalidSize, cols, rows)
	}
	return Size{cols: uint16(cols), rows: uint16(rows)}, nil
}

func (s Size) Cols() uint16 { return s.cols }
func (s Size) Rows() uint16 { return s.rows }

// Process est un terminal ouvert : ce qu'il écrit se lit, ce qu'on lui écrit est tapé.
type Process interface {
	io.ReadWriter
	// Resize change la taille du pseudo-terminal.
	Resize(Size) error
	// Wait attend la fin du processus et rend son code de sortie (-1 si tué par un signal).
	Wait() (exitCode int, err error)
	// Close ferme le pseudo-terminal, tue le processus s'il vit encore après un délai et
	// l'attend : aucun zombie. Elle peut être appelée plusieurs fois.
	Close() error
}

// Spawner lance le terminal d'une session, repérée par son identifiant court.
type Spawner interface {
	Start(id sessions.ShortID, size Size) (Process, error)
}
