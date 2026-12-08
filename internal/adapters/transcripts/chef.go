package transcripts

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

var _ board.ChefTranscripts = (*Store)(nil)

// chefMaxLine : la taille de ligne au-delà de laquelle la lecture échoue.
const chefMaxLine = 64 << 20

type chefLine struct {
	Type        string    `json:"type"`
	Subtype     string    `json:"subtype"`
	Timestamp   time.Time `json:"timestamp"`
	IsSidechain bool      `json:"isSidechain"`
	Origin      struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	CompactMetadata struct {
		Trigger string `json:"trigger"`
	} `json:"compactMetadata"`
	Message struct {
		Usage struct {
			Input         int64 `json:"input_tokens"`
			CacheCreation int64 `json:"cache_creation_input_tokens"`
			CacheRead     int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// ReadChef lit en un seul parcours du transcript de la session id : la taille de son contexte (la
// dernière requête d'usage non nul de la session principale), ses compactions automatiques et le
// dernier message de Gabriel. Seules les lignes datées d'après since comptent : un chef relevé
// commence par des lignes recopiées de l'ancien (compactions, messages, contexte de l'ancien).
// Une lecture qui n'aboutit pas en entier est une erreur ; une ligne qui ne se décode pas (la
// dernière, en cours d'écriture) est ignorée.
func (s *Store) ReadChef(ctx context.Context, id sessions.SessionID, since time.Time) (board.ChefTranscript, error) {
	var out board.ChefTranscript
	path, err := findTranscript(s.projectsDir, id)
	if err != nil {
		return out, err
	}
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	defer func() { _ = f.Close() }()

	maxLine := s.chefMaxLine
	if maxLine == 0 {
		maxLine = chefMaxLine
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, min(1<<20, maxLine)), maxLine)
	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			return board.ChefTranscript{}, err
		}
		raw := sc.Bytes()
		if !bytes.Contains(raw, []byte(`"compact_boundary"`)) && !bytes.Contains(raw, []byte(`"usage"`)) &&
			!bytes.Contains(raw, []byte(`"human"`)) {
			continue
		}
		var l chefLine
		if json.Unmarshal(raw, &l) != nil || l.IsSidechain || !l.Timestamp.After(since) {
			continue
		}
		switch {
		case l.Type == "system" && l.Subtype == "compact_boundary":
			if l.CompactMetadata.Trigger == "auto" {
				out.Compactions++
			}
		case l.Type == "user" && l.Origin.Kind == "human":
			if l.Timestamp.After(out.LastHumanAt) {
				out.LastHumanAt = l.Timestamp
			}
		case l.Type == "assistant":
			u := l.Message.Usage
			// Les messages synthétiques (erreurs, interruptions) ont un usage nul : sautés.
			if n := max(u.Input, 0) + max(u.CacheRead, 0) + max(u.CacheCreation, 0); n > 0 {
				out.ContextTokens = &n
			}
		}
	}
	if err := sc.Err(); err != nil {
		return board.ChefTranscript{}, fmt.Errorf("lecture de %s : %w", path, err)
	}
	return out, nil
}
