package board

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type BlockerID int64

// Blocker : un épisode de blocage (§ 2 de la conception). Identifié par Rule, Subject et
// Situation ; au plus un épisode ouvert par (Rule, Subject).
type Blocker struct {
	ID            BlockerID
	Rule          BlockerRule
	Subject, Item ID
	Situation     string
	StartedAt     time.Time
	UnseenAt      time.Time // première vérification qui ne l'a plus vu ou n'a pas pu le juger
	Unjudged      bool      // UnseenAt vient d'une vérification qui n'a pas pu le juger
	EndedAt       time.Time
	NotifiedAt    time.Time // posé par wait board ou blocker done --listed
	HandledAt     time.Time
	Note          Line
}

// Open : l'épisode n'est pas fermé.
func (b Blocker) Open() bool { return b.EndedAt.IsZero() }

// BlockerShownFor : un épisode fermé depuis plus longtemps ne sert plus à dire « réglé à ».
const BlockerShownFor = 2 * time.Minute

// ShownAt : la page montre l'épisode à now ; ouvert, ou fermé depuis moins de BlockerShownFor.
func (b Blocker) ShownAt(now time.Time) bool { return b.Open() || now.Sub(b.EndedAt) < BlockerShownFor }

const (
	// BlockerCloseAfter : un épisode non revu pendant ce temps se ferme.
	BlockerCloseAfter = 30 * time.Second
	// BlockerDelay : le délai avant qu'un épisode soit dû, quand le serveur n'en écrit pas d'autre.
	BlockerDelay = 45 * time.Second
	// BlockerBeat : le battement de la vérification s'écrit au plus une fois par ce temps.
	BlockerBeat = time.Minute
)

// EffectiveBlockersDelay : le délai avant qu'un épisode soit dû, BlockerDelay quand le serveur n'en a
// écrit aucun.
func (c ChefMeta) EffectiveBlockersDelay() time.Duration {
	if c.BlockersDelay <= 0 {
		return BlockerDelay
	}
	return c.BlockersDelay
}

// ChefRest : l'état du chef à écrire. Busy faux et IdleSince nul : aucun chef vivant.
type ChefRest struct {
	Busy      bool
	IdleSince time.Time
}

// BlockerSync : ce que le serveur écrit après une vérification.
type BlockerSync struct {
	Check BlockerCheck
	Chef  *ChefRest // nil : ne rien changer (vue inconnue)
	// Checked : la vérification a réussi (tableau, claude agents) ; le battement n'est posé que
	// dans ce cas, au plus une fois par BlockerBeat.
	Checked bool
	// Delay : le délai que le serveur applique, écrit dès qu'il diffère de celui en base.
	Delay time.Duration
}

// BlockerChanges : les épisodes que la synchronisation a ouverts et fermés.
type BlockerChanges struct{ Opened, Closed []Blocker }

type blockerKey struct {
	rule    BlockerRule
	subject ID
}

// SyncBlockers met les épisodes ouverts en accord avec ce que la vérification a jugé, puis écrit la
// ligne du chef. Appelée par le seul serveur, sans acteur. Elle n'écrit que ce qui change : deux
// vérifications de suite sur le même état n'écrivent rien la seconde fois.
func (s *Service) SyncBlockers(ctx context.Context, in BlockerSync) (BlockerChanges, error) { //nolint:gocognit // se découpera quand la boucle des blocages passera dans le domaine (phase 8 du plan qualité)
	var ch BlockerChanges
	err := s.store.Update(ctx, func(tx Tx) error {
		ch = BlockerChanges{}
		now := s.nowUTC()
		open, err := tx.OpenBlockers()
		if err != nil {
			return err
		}
		openBy := map[blockerKey]Blocker{}
		for _, b := range open {
			openBy[blockerKey{b.Rule, b.Subject}] = b
		}
		seen := map[blockerKey]bool{}
		for _, f := range in.Check.Found {
			k := blockerKey{f.Rule, f.Subject}
			if seen[k] {
				continue
			}
			seen[k] = true
			cur, ok := openBy[k]
			switch {
			case !ok:
				if err := s.openBlocker(tx, &ch, f, now); err != nil {
					return err
				}
			case cur.Situation == f.Situation:
				if cur.UnseenAt.IsZero() && !cur.Unjudged && cur.Item == f.Item {
					continue
				}
				cur.UnseenAt, cur.Unjudged, cur.Item = time.Time{}, false, f.Item
				if err := tx.PutBlocker(cur); err != nil {
					return err
				}
			default:
				cur.EndedAt = now
				if err := tx.PutBlocker(cur); err != nil {
					return err
				}
				ch.Closed = append(ch.Closed, cur)
				start := now
				if cur.HandledAt.IsZero() {
					start = cur.StartedAt
				}
				if err := s.openBlocker(tx, &ch, f, start); err != nil {
					return err
				}
			}
		}
		for _, cur := range open {
			if seen[blockerKey{cur.Rule, cur.Subject}] {
				continue
			}
			if err := s.settleUnseen(tx, &ch, cur, in.Check, now); err != nil {
				return err
			}
		}
		if err := syncChef(tx, in, now); err != nil {
			return err
		}
		if len(ch.Closed) > 0 {
			return clearHandlingIfDone(tx)
		}
		return nil
	})
	if err != nil {
		return BlockerChanges{}, err
	}
	return ch, nil
}

func (s *Service) openBlocker(tx Tx, ch *BlockerChanges, f Finding, start time.Time) error {
	b := Blocker{Rule: f.Rule, Subject: f.Subject, Item: f.Item, Situation: f.Situation, StartedAt: start}
	id, err := tx.AddBlocker(b)
	if err != nil {
		return err
	}
	b.ID = id
	ch.Opened = append(ch.Opened, b)
	return nil
}

// settleUnseen traite un épisode ouvert que la vérification n'a pas trouvé.
func (s *Service) settleUnseen(tx Tx, ch *BlockerChanges, cur Blocker, check BlockerCheck, now time.Time) error {
	if unjudgedKey(check, cur) {
		if cur.Unjudged {
			return nil
		}
		cur.Unjudged = true
		if cur.UnseenAt.IsZero() {
			cur.UnseenAt = now
		}
		return tx.PutBlocker(cur)
	}
	switch {
	case cur.UnseenAt.IsZero() || cur.Unjudged:
		cur.UnseenAt, cur.Unjudged = now, false
	case now.Sub(cur.UnseenAt) >= BlockerCloseAfter:
		cur.EndedAt = now
		ch.Closed = append(ch.Closed, cur)
	default:
		return nil
	}
	return tx.PutBlocker(cur)
}

// unjudgedKey : la vérification n'a pas pu juger la règle de l'épisode, ou, pour la règle 2, sa carte.
func unjudgedKey(check BlockerCheck, b Blocker) bool {
	for _, r := range check.UnjudgedRules {
		if r == b.Rule {
			return true
		}
	}
	if b.Rule == BlockerPRsClosed {
		for _, id := range check.UnjudgedItems {
			if id == b.Subject {
				return true
			}
		}
	}
	return false
}

// syncChef écrit la ligne du chef seulement si un champ change. Les heures se comparent par Equal :
// après un passage par la base, une heure revient à une autre précision.
func syncChef(tx Tx, in BlockerSync, now time.Time) error {
	c, err := tx.Chef()
	if err != nil {
		return err
	}
	changed := false
	if r := in.Chef; r != nil && (c.ChefBusy != r.Busy || !c.ChefIdleSince.Equal(r.IdleSince)) {
		c.ChefBusy, c.ChefIdleSince = r.Busy, r.IdleSince
		changed = true
	}
	if in.Checked && (c.BlockersCheckedAt.IsZero() || c.BlockersCheckedAt.After(now) || now.Sub(c.BlockersCheckedAt) >= BlockerBeat) {
		c.BlockersCheckedAt = now
		changed = true
	}
	if c.BlockersDelay != in.Delay {
		c.BlockersDelay = in.Delay
		changed = true
	}
	if !changed {
		return nil
	}
	return tx.PutChef(c)
}

func blockerForbidden(what, as string) error {
	return fmt.Errorf("%s : réservé au chef, pas à %s : %w", what, as, ErrForbidden)
}

// MarkBlockersHandled marque traités les épisodes ids et rend combien. Réservé au chef. Un épisode
// fermé ou déjà traité est ignoré ; un épisode jamais rendu au chef aussi, sauf listed (la passe, où
// le chef les a lus dans la liste) : il est alors marqué rendu puis traité.
func (s *Service) MarkBlockersHandled(ctx context.Context, as string, ids []BlockerID, listed bool) (int, error) {
	if err := validate(checkID(as)); err != nil {
		return 0, err
	}
	if as != Chef {
		return 0, blockerForbidden("blocages", as)
	}
	if len(ids) == 0 {
		return 0, validate(fmt.Errorf("blocages : aucun identifiant"))
	}
	var marked int
	err := s.store.Update(ctx, func(tx Tx) error {
		marked = 0
		now := s.nowUTC()
		var found []Blocker
		dup := map[BlockerID]bool{}
		for _, id := range ids {
			if dup[id] {
				continue
			}
			dup[id] = true
			b, ok, err := tx.Blocker(id)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("blocage %d : %w", id, ErrNotFound)
			}
			found = append(found, b)
		}
		for _, b := range found {
			if !b.Open() || !b.HandledAt.IsZero() || b.NotifiedAt.IsZero() && !listed {
				continue
			}
			if b.NotifiedAt.IsZero() {
				b.NotifiedAt = now
			}
			b.HandledAt = now
			if err := tx.PutBlocker(b); err != nil {
				return err
			}
			marked++
		}
		return clearHandlingIfDone(tx)
	})
	if err != nil {
		return 0, err
	}
	return marked, nil
}

// NoteBlocker pose la note du chef sur un épisode ouvert et le marque traité s'il ne l'était pas.
// Réservé au chef. Pas d'exigence de NotifiedAt : le chef l'a jugé.
func (s *Service) NoteBlocker(ctx context.Context, as string, id BlockerID, note Line) error {
	if err := validate(checkID(as), checkLine("note", note)); err != nil {
		return err
	}
	if as != Chef {
		return blockerForbidden("blocage", as)
	}
	if strings.TrimSpace(string(note)) == "" {
		return validate(fmt.Errorf("blocage %d : note vide", id))
	}
	return s.store.Update(ctx, func(tx Tx) error {
		b, ok, err := tx.Blocker(id)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("blocage %d : %w", id, ErrNotFound)
		}
		if !b.Open() {
			return fmt.Errorf("blocage %d : épisode fini : rien à noter : %w", id, ErrTransition)
		}
		b.Note = note
		if b.HandledAt.IsZero() {
			b.HandledAt = s.nowUTC()
		}
		if err := tx.PutBlocker(b); err != nil {
			return err
		}
		return clearHandlingIfDone(tx)
	})
}
