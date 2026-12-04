// Package usagefile lit les quotas d'usage que la statusline de Claude Code écrit dans un fichier.
package usagefile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/usage"
)

// File lit le fichier à chaque appel : plusieurs sessions l'écrivent, la dernière gagne.
type File struct {
	path string
	now  func() time.Time
}

func New(path string) *File {
	return &File{path: path, now: time.Now}
}

// Format : {"written_at": <secondes epoch>, "rate_limits": <objet rate_limits de la statusline>}.
type fileJSON struct {
	WrittenAt  int64 `json:"written_at"`
	RateLimits struct {
		FiveHour *windowJSON `json:"five_hour"`
		SevenDay *windowJSON `json:"seven_day"`
	} `json:"rate_limits"`
}

type windowJSON struct {
	UsedPercentage float64 `json:"used_percentage"`
	ResetsAt       int64   `json:"resets_at"`
}

// Read rend ErrNoUsage si le fichier est absent ou n'a aucune fenêtre encore valide ; une
// fenêtre dont la remise à zéro est passée est écartée (sa valeur ne dit plus rien).
func (f *File) Read(context.Context) (usage.Snapshot, error) {
	data, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return usage.Snapshot{}, usage.ErrNoUsage
	}
	if err != nil {
		return usage.Snapshot{}, err
	}
	var raw fileJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return usage.Snapshot{}, fmt.Errorf("%s : %w", f.path, err)
	}
	if raw.WrittenAt <= 0 {
		return usage.Snapshot{}, fmt.Errorf("%s : written_at absent", f.path)
	}
	now := f.now()
	snap := usage.Snapshot{
		FiveHour:  f.window(raw.RateLimits.FiveHour, now),
		SevenDay:  f.window(raw.RateLimits.SevenDay, now),
		WrittenAt: time.Unix(raw.WrittenAt, 0),
	}
	if snap.FiveHour == nil && snap.SevenDay == nil {
		return usage.Snapshot{}, usage.ErrNoUsage
	}
	return snap, nil
}

func (f *File) window(w *windowJSON, now time.Time) *usage.Window {
	if w == nil {
		return nil
	}
	resets := time.Unix(w.ResetsAt, 0)
	if !resets.After(now) {
		return nil
	}
	return &usage.Window{UsedPercent: w.UsedPercentage, ResetsAt: resets}
}
