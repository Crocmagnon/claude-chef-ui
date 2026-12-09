package board

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// GestureKind dit quel geste de Gabriel, sur la page, donne du travail au chef.
type GestureKind string

const (
	// GestureValidate : une carte sans attente passe de « à valider » à « prête ».
	GestureValidate GestureKind = "validate"
	// GestureSendback : une carte passe de « à tester » en construction, avec une note.
	GestureSendback GestureKind = "sendback"
	// GesturePause : le niveau de pause a changé.
	GesturePause GestureKind = "pause"
	// GestureLimit : la limite de sessions en cours a monté ; le chef peut démarrer une carte.
	GestureLimit GestureKind = "limit"
	// GestureHandover : Gabriel demande un nouveau chef ; le chef écrit la passation.
	GestureHandover GestureKind = "handover"
)

// GestureID est posé par la base, croissant, jamais réutilisé.
type GestureID int64

// Gesture est une ligne du journal des gestes de la page. Le journal dit où regarder, c'est
// l'état du tableau qui dit quoi faire ; un renvoi (sendback) est la seule exception : il est le
// seul repère de la note à transmettre.
type Gesture struct {
	ID   GestureID
	At   time.Time
	Kind GestureKind
	// Item : la carte concernée, vide pour une pause ou une limite.
	Item ID
	// Note : la note du renvoi, vide sinon.
	Note Line
	// PauseFrom et PauseTo : les niveaux d'avant et d'après, pour une pause.
	PauseFrom, PauseTo PauseLevel
	// Handover : la relève demandée, pour un geste handover.
	Handover HandoverID
	// HandledAt est nul tant que le chef n'a pas traité le geste.
	HandledAt time.Time
	// Held : un renvoi que le chef a retenu pendant une pause complète ; HandledAt est posé quand il
	// le retient, et la mention tient jusqu'à la reprise.
	Held bool
}

// Pending : le chef n'a pas encore traité le geste.
func (g Gesture) Pending() bool { return g.HandledAt.IsZero() }

// GestureShownFor : un geste traité depuis plus longtemps ne sert plus à dire « pris à » ; un
// renvoi retenu reste jusqu'à son gesture release.
const GestureShownFor = time.Hour

// ShownAt : la page montre le geste à now ; en attente, retenu, ou traité depuis moins de
// GestureShownFor.
func (g Gesture) ShownAt(now time.Time) bool {
	return g.Pending() || g.Held || now.Sub(g.HandledAt) < GestureShownFor
}

// stampPageWrite pose PageWriteAt quand l'écriture vient de la page. Elle ne touche pas UpdatedAt.
func stampPageWrite(c *ChefMeta, as string, now time.Time) {
	if as == Gabriel {
		c.PageWriteAt = now
	}
}

// pageWrite pose PageWriteAt dans la transaction d'une écriture de la page, après ses refus : une
// transaction qui échoue n'écrit rien. Un autre acteur que Gabriel ne laisse aucune trace.
func pageWrite(tx Tx, as string, now time.Time) error {
	if as != Gabriel {
		return nil
	}
	c, err := tx.Chef()
	if err != nil {
		return err
	}
	stampPageWrite(&c, as, now)
	return tx.PutChef(c)
}

// journal écrit le geste dans tx, au nom de la page seulement.
func journal(tx Tx, as string, g Gesture) error {
	if as != Gabriel {
		return nil
	}
	_, err := tx.AddGesture(g)
	return err
}

// MarkGesturesHandled pose HandledAt sur les gestes non traités d'ID <= upto et rend combien. Réservé
// au chef. Un geste arrivé pendant le traitement a un ID plus grand : il reste à traiter. Les
// gestes déjà traités, retenus compris, gardent leur date.
func (s *Service) MarkGesturesHandled(ctx context.Context, as string, upto GestureID) (int, error) {
	if err := validate(checkID(as)); err != nil {
		return 0, err
	}
	if as != Chef {
		return 0, fmt.Errorf("gestes : traitement réservé au chef, pas à %s : %w", as, ErrForbidden)
	}
	var marked int
	err := s.store.Update(ctx, func(tx Tx) error {
		marked = 0
		last, err := tx.LastGestureID()
		if err != nil {
			return err
		}
		if upto < 1 || upto > last {
			return validate(fmt.Errorf("gestes : --upto %d hors de 1 à %d (le dernier ID du journal)", upto, last))
		}
		pending, err := tx.PendingGestures()
		if err != nil {
			return err
		}
		now := s.nowUTC()
		for _, g := range pending {
			if g.ID > upto {
				continue
			}
			g.HandledAt = now
			if err := tx.PutGesture(g); err != nil {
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

// HoldGesture marque traité et retenu un renvoi non traité : le chef le retient pendant une pause
// complète, et la passation le porte jusqu'à la reprise. Réservé au chef.
func (s *Service) HoldGesture(ctx context.Context, as string, id GestureID) error {
	return s.editGesture(ctx, as, id, func(g *Gesture, now time.Time) error {
		if g.Kind != GestureSendback || !g.Pending() {
			return fmt.Errorf("geste %d : seul un renvoi non traité se retient : %w", g.ID, ErrTransition)
		}
		g.HandledAt, g.Held = now, true
		return nil
	})
}

// ReleaseGesture efface la mention « retenu » d'un renvoi, une fois transmis à la reprise ; sans
// effet sur un geste qui n'est pas retenu. Réservé au chef.
func (s *Service) ReleaseGesture(ctx context.Context, as string, id GestureID) error {
	return s.editGesture(ctx, as, id, func(g *Gesture, _ time.Time) error {
		g.Held = false
		return nil
	})
}

func (s *Service) editGesture(ctx context.Context, as string, id GestureID, fn func(*Gesture, time.Time) error) error {
	if err := validate(checkID(as)); err != nil {
		return err
	}
	if as != Chef {
		return fmt.Errorf("geste %d : réservé au chef, pas à %s : %w", id, as, ErrForbidden)
	}
	return s.store.Update(ctx, func(tx Tx) error {
		g, found, err := tx.Gesture(id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("geste %d : %w", id, ErrNotFound)
		}
		if err := fn(&g, s.nowUTC()); err != nil {
			return err
		}
		return tx.PutGesture(g)
	})
}

// Wake est ce que `wait board` rend au chef : tout ce qui attend, réponses, gestes et épisodes de
// blocage dus. GesturesUpto est le plus grand ID de geste rendu (0 sans geste), RepliesUpto la plus
// récente At des réponses rendues (nul sans réponse). HandoverStates : l'état actuel des relèves
// que les gestes handover rendus demandent, posé par WaitWake (nil s'il n'a pas pu être lu).
type Wake struct {
	Replies        []PendingReply
	Gestures       []Gesture
	Blockers       []Blocker
	GesturesUpto   GestureID
	RepliesUpto    time.Time
	HandoverStates map[HandoverID]HandoverState
}

// WakeQuiet : le calme de `wait board` par défaut, depuis la dernière écriture de la page. La page
// le lit du tableau (wakeQuietMs) pour dater le retard d'un geste.
const WakeQuiet = 15 * time.Second

// PendingWake dit si le chef doit être réveillé : une réponse non transmise ou un geste non traité
// attend, et la dernière écriture de la page a au moins quiet. Quand il attend le calme, dueAt est
// l'heure où il sera dû ; sans rien en attente, il est nul.
//
// Les épisodes de blocage dus (DueBlockers) réveillent le chef sans attendre le
// calme ; réponses et gestes ne sortent alors qu'avec lui si le calme est passé. dueAt est le plus
// tôt de la fin du calme (s'il attend une réponse ou un geste) et du prochain épisode à venir.
func PendingWake(s Snapshot, now time.Time, quiet time.Duration) (w Wake, dueAt time.Time, ok bool) {
	w.Replies = PendingReplies(s)
	for _, g := range s.Gestures {
		if g.Pending() {
			w.Gestures = append(w.Gestures, g)
		}
	}
	slices.SortFunc(w.Gestures, func(a, b Gesture) int { return int(a.ID - b.ID) })
	if n := len(w.Gestures); n > 0 {
		w.GesturesUpto = w.Gestures[n-1].ID
	}
	for _, r := range w.Replies {
		for _, rep := range r.Replies {
			if rep.At.After(w.RepliesUpto) {
				w.RepliesUpto = rep.At
			}
		}
	}
	var quietAt time.Time
	if !s.Chef.PageWriteAt.IsZero() {
		quietAt = s.Chef.PageWriteAt.Add(quiet)
	}
	calm := !now.Before(quietAt)
	var next time.Time
	w.Blockers, next = DueBlockers(s, now)
	hasWork := len(w.Replies) > 0 || len(w.Gestures) > 0
	switch {
	case len(w.Blockers) > 0:
		if !calm {
			w.Replies, w.Gestures, w.GesturesUpto, w.RepliesUpto = nil, nil, 0, time.Time{}
		}
		return w, time.Time{}, true
	case hasWork && calm:
		return w, time.Time{}, true
	}
	if hasWork {
		dueAt = quietAt
	}
	if !next.IsZero() && (dueAt.IsZero() || next.Before(dueAt)) {
		dueAt = next
	}
	return Wake{}, dueAt, false
}

// BeginBoardWait : `wait board` démarre. Elle efface le traitement d'un chef qui ne l'a pas
// terminé (il est mort ou a oublié `gesture done` : ses gestes sont rendus à nouveau) et pose les
// battements et l'heure de reprise de l'écoute.
func (s *Service) BeginBoardWait(ctx context.Context) error {
	return s.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Chef()
		if err != nil {
			return err
		}
		now := s.nowUTC()
		c.HandlingAt, c.HandlingUpto, c.HandlingRepliesUpto = time.Time{}, 0, time.Time{}
		c.GesturesListeningSince, c.ListeningAt, c.GesturesListeningAt = now, now, now
		c.BlockersListeningAt = now
		return tx.PutChef(c)
	})
}

// SetBoardListening pose les battements de `wait board` à maintenant (on), ou les efface (arrêt de
// l'attente) ; l'heure de reprise reste.
func (s *Service) SetBoardListening(ctx context.Context, on bool) error {
	return s.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Chef()
		if err != nil {
			return err
		}
		c.ListeningAt, c.GesturesListeningAt, c.BlockersListeningAt = time.Time{}, time.Time{}, time.Time{}
		if on {
			c.ListeningAt = s.nowUTC()
			c.GesturesListeningAt = c.ListeningAt
			c.BlockersListeningAt = c.ListeningAt
		}
		return tx.PutChef(c)
	})
}

// MarkHandling note que `wait board` a rendu w au chef : l'heure, le dernier geste et la dernière
// réponse rendus, jusqu'à ce que `gesture done` et `point forwarded` les marquent. Les épisodes de
// w encore ouverts, non traités et jamais rendus gardent l'heure de leur premier rendu.
func (s *Service) MarkHandling(ctx context.Context, w Wake) error {
	return s.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Chef()
		if err != nil {
			return err
		}
		now := s.nowUTC()
		c.HandlingAt, c.HandlingUpto, c.HandlingRepliesUpto = now, w.GesturesUpto, w.RepliesUpto
		if len(w.Blockers) > 0 {
			open, err := tx.OpenBlockers()
			if err != nil {
				return err
			}
			for _, b := range open {
				if b.NotifiedAt.IsZero() && b.HandledAt.IsZero() && slices.ContainsFunc(w.Blockers, func(x Blocker) bool { return x.ID == b.ID }) {
					b.NotifiedAt = now
					if err := tx.PutBlocker(b); err != nil {
						return err
					}
				}
			}
		}
		return tx.PutChef(c)
	})
}

// clearHandlingIfDone efface le traitement quand plus aucun geste rendu n'est non traité, plus
// aucune réponse rendue n'attend sa transmission et plus aucun épisode rendu n'est non traité.
func clearHandlingIfDone(tx Tx) error {
	c, err := tx.Chef()
	if err != nil {
		return err
	}
	if c.HandlingAt.IsZero() && c.HandlingUpto == 0 && c.HandlingRepliesUpto.IsZero() {
		return nil
	}
	pending, err := tx.PendingGestures()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(pending, func(g Gesture) bool { return g.ID <= c.HandlingUpto }) {
		return nil
	}
	if left, err := tx.AnyUnforwardedReplyUpTo(c.HandlingRepliesUpto); err != nil || left {
		return err
	}
	open, err := tx.OpenBlockers()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(open, func(b Blocker) bool { return !b.NotifiedAt.IsZero() && b.HandledAt.IsZero() }) {
		return nil
	}
	c.HandlingAt, c.HandlingUpto, c.HandlingRepliesUpto = time.Time{}, 0, time.Time{}
	return tx.PutChef(c)
}
