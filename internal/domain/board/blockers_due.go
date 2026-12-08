package board

import (
	"slices"
	"time"
)

// DueAt : l'heure où l'épisode est dû (§ 3 de la conception) ; faux s'il ne peut pas l'être : fermé,
// traité, pas vu à la dernière vérification, ou chef au travail. Le plus tardif de StartedAt et de
// ChefIdleSince (nul : StartedAt seul), plus le délai de c ; la règle 2 n'en a aucun.
func (b Blocker) DueAt(c ChefMeta) (time.Time, bool) {
	if !b.Open() || !b.HandledAt.IsZero() || !b.UnseenAt.IsZero() || c.ChefBusy {
		return time.Time{}, false
	}
	at := b.StartedAt
	if c.ChefIdleSince.After(at) {
		at = c.ChefIdleSince
	}
	if b.Rule == BlockerPRsClosed {
		return at, true
	}
	return at.Add(c.EffectiveBlockersDelay()), true
}

// DueBlockers : les épisodes dus à now, par ID croissant, et l'heure du prochain à venir (nul
// sans).
func DueBlockers(s Snapshot, now time.Time) (due []Blocker, nextAt time.Time) {
	for _, b := range s.Blockers {
		at, ok := b.DueAt(s.Chef)
		switch {
		case !ok:
		case !at.After(now):
			due = append(due, b)
		case nextAt.IsZero() || at.Before(nextAt):
			nextAt = at
		}
	}
	slices.SortFunc(due, func(a, b Blocker) int { return int(a.ID - b.ID) })
	return due, nextAt
}
