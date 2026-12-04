// Package transcripts lit les transcripts .jsonl de Claude Code et les suit pendant qu'ils grandissent.
package transcripts

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// findTranscript cherche projectsDir/*/<id>.jsonl (jamais calculé depuis le cwd) ; si deux projets
// ont le même nom de fichier, le plus récemment modifié l'emporte. Les sous-agents
// (<id>/subagents/…) ne correspondent pas. Le parcours (liens symboliques suivis, Stat filtre les non-dossiers) se fait par ReadDir plutôt que par Glob :
// un projectsDir contenant des métacaractères ne casserait pas la recherche.
func findTranscript(projectsDir string, id sessions.SessionID) (string, error) {
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", sessions.ErrNoTranscript
		}
		return "", err
	}
	var best string
	var bestMod int64
	for _, e := range entries {
		p := filepath.Join(projectsDir, e.Name(), string(id)+".jsonl")
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if mod := info.ModTime().UnixNano(); best == "" || mod > bestMod {
			best, bestMod = p, mod
		}
	}
	if best == "" {
		return "", sessions.ErrNoTranscript
	}
	return best, nil
}
