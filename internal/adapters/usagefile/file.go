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

// Bornes de plausibilité des epochs : au-delà, le fichier est écrit avec une autre unité (des
// millisecondes) ou par une horloge fausse, et il est refusé plutôt qu'affiché.
const (
	maxWrittenAtSkew = 5 * time.Minute
	maxResetsAhead   = 8 * 24 * time.Hour
)

// File lit le fichier à chaque appel : plusieurs sessions l'écrivent, la dernière gagne.
type File struct {
	path string
	now  func() time.Time
}

func New(path string) *File {
	return &File{path: path, now: time.Now}
}

// Format : {"written_at": <secondes epoch, fraction tolérée>, "rate_limits": <objet rate_limits de la statusline>}.
type fileJSON struct {
	WrittenAt  float64 `json:"written_at"`
	RateLimits struct {
		FiveHour *windowJSON `json:"five_hour"`
		SevenDay *windowJSON `json:"seven_day"`
	} `json:"rate_limits"`
}

type windowJSON struct {
	UsedPercentage float64 `json:"used_percentage"`
	ResetsAt       float64 `json:"resets_at"`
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
	if raw.WrittenAt < 1 {
		return usage.Snapshot{}, fmt.Errorf("%s : written_at absent", f.path)
	}
	now := f.now()
	// La comparaison se fait en flottants : convertir une valeur hors de portée en int64 dépend de
	// la plateforme.
	if raw.WrittenAt > float64(now.Add(maxWrittenAtSkew).Unix()) {
		return usage.Snapshot{}, fmt.Errorf("%s : written_at non plausible (%v)", f.path, raw.WrittenAt)
	}
	writtenAt := time.Unix(int64(raw.WrittenAt), 0)
	five, err := f.window(raw.RateLimits.FiveHour, now)
	if err != nil {
		return usage.Snapshot{}, fmt.Errorf("%s : five_hour : %w", f.path, err)
	}
	seven, err := f.window(raw.RateLimits.SevenDay, now)
	if err != nil {
		return usage.Snapshot{}, fmt.Errorf("%s : seven_day : %w", f.path, err)
	}
	snap := usage.Snapshot{FiveHour: five, SevenDay: seven, WrittenAt: writtenAt}
	if snap.FiveHour == nil && snap.SevenDay == nil {
		return usage.Snapshot{}, usage.ErrNoUsage
	}
	return snap, nil
}

func (f *File) window(w *windowJSON, now time.Time) (*usage.Window, error) {
	if w == nil {
		return nil, nil
	}
	if w.ResetsAt > float64(now.Add(maxResetsAhead).Unix()) {
		return nil, fmt.Errorf("resets_at non plausible (%v)", w.ResetsAt)
	}
	resets := time.Unix(int64(w.ResetsAt), 0)
	if !resets.After(now) {
		return nil, nil
	}
	return &usage.Window{UsedPercent: w.UsedPercentage, ResetsAt: resets}, nil
}
