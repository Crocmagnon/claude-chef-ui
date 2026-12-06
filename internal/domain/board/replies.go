package board

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// maxReplyRunes : au-delà, c'est un message à écrire dans la session.
const maxReplyRunes = 2000

// ReplyPoint ajoute la réponse de Gabriel (depuis la page) à un point ouvert qui n'est pas un
// accord. Le texte est rogné ; vide ou trop long, il est refusé.
func (s *Service) ReplyPoint(ctx context.Context, id ID, as, text string) error {
	text = strings.TrimSpace(text)
	var bad error
	switch n := utf8.RuneCountInString(text); {
	case n == 0:
		bad = errors.New("réponse vide")
	case n > maxReplyRunes:
		bad = fmt.Errorf("réponse de %d caractères, au plus %d : écris le reste dans la session", n, maxReplyRunes)
	}
	if err := validate(checkID(string(id)), checkID(as), bad); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		p, err := mustGet(tx.Point, "point", id)
		if err != nil {
			return err
		}
		if !p.Open {
			return fmt.Errorf("point %s : %w", id, ErrClosed)
		}
		if p.Kind == KindApproval {
			where := ""
			if p.Where != "" {
				where = " (" + p.Where + ")"
			}
			return validate(fmt.Errorf("point %s : un accord se donne dans la session qui le demande%s", id, where))
		}
		now := s.nowUTC()
		p.Replies = append(slices.Clone(p.Replies), Reply{At: now, Text: text})
		p.UpdatedAt = now
		if err := tx.PutPoint(p); err != nil {
			return err
		}
		return pageWrite(tx, as, now)
	})
}

// MarkForwarded marque transmises les réponses du point de position < upto (à partir de 0, celles
// que `wait replies` a rendues) et rend combien ne l'étaient pas encore. Réservé au chef ; il
// marche aussi sur un point fermé. Une réponse arrivée pendant la transmission (position >= upto)
// reste à transmettre.
func (s *Service) MarkForwarded(ctx context.Context, id ID, as string, upto int) (int, error) {
	if err := validate(checkID(string(id)), checkID(as)); err != nil {
		return 0, err
	}
	if as != Chef {
		return 0, fmt.Errorf("point %s : transmission réservée au chef, pas à %s : %w", id, as, ErrForbidden)
	}
	var marked int
	err := s.store.Update(ctx, func(tx Tx) error {
		marked = 0
		p, err := mustGet(tx.Point, "point", id)
		if err != nil {
			return err
		}
		if upto < 0 || upto > len(p.Replies) {
			return validate(fmt.Errorf("point %s : --upto %d hors de 0 à %d (les réponses que wait replies a rendues)",
				id, upto, len(p.Replies)))
		}
		p.Replies = slices.Clone(p.Replies)
		now := s.nowUTC()
		for i := range p.Replies[:upto] {
			if p.Replies[i].ForwardedAt.IsZero() {
				p.Replies[i].ForwardedAt = now
				marked++
			}
		}
		if marked > 0 {
			if err := tx.PutPoint(p); err != nil {
				return err
			}
		}
		return clearHandlingIfDone(tx)
	})
	if err != nil {
		return 0, err
	}
	return marked, nil
}

// PendingReply : un point et ses réponses pas encore transmises, qui sont les dernières du point
// et commencent à la position First.
type PendingReply struct {
	Point   Point
	First   int
	Replies []Reply
}

// Upto est la position qui suit la dernière réponse : la valeur de MarkForwarded.
func (r PendingReply) Upto() int { return r.First + len(r.Replies) }

// PendingReplies rend les points qui ont des réponses non transmises, ouverts ou non, du plus
// ancien au plus récent.
func PendingReplies(s Snapshot) []PendingReply {
	var out []PendingReply
	for _, p := range s.Points {
		first := len(p.Replies)
		for i, r := range p.Replies {
			if r.ForwardedAt.IsZero() {
				first = i
				break
			}
		}
		if first < len(p.Replies) {
			out = append(out, PendingReply{Point: p, First: first, Replies: slices.Clone(p.Replies[first:])})
		}
	}
	slices.SortStableFunc(out, func(a, b PendingReply) int {
		if c := a.Point.CreatedAt.Compare(b.Point.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(string(a.Point.ID), string(b.Point.ID))
	})
	return out
}

// checkOptionalID accepte l'identifiant vide (pas de carte, ou détacher).
func checkOptionalID[T ~string](id T) error {
	if id == "" {
		return nil
	}
	return checkID(string(id))
}

// ptrOr rend la valeur pointée, ou la valeur zéro d'un pointeur nil.
func ptrOr[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// checkReplies : texte non vide, date présente, transmises avant les non transmises.
func checkReplies(rs []Reply) error {
	var errs []error
	seenPending := false
	for i, r := range rs {
		switch {
		case strings.TrimSpace(r.Text) == "":
			errs = append(errs, fmt.Errorf("réponse %d : texte vide", i))
		case utf8.RuneCountInString(r.Text) > maxReplyRunes:
			errs = append(errs, fmt.Errorf("réponse %d : plus de %d caractères", i, maxReplyRunes))
		}
		if r.At.IsZero() {
			errs = append(errs, fmt.Errorf("réponse %d : at absent", i))
		}
		if r.ForwardedAt.IsZero() {
			seenPending = true
		} else if seenPending {
			errs = append(errs, fmt.Errorf("réponse %d : transmise après une réponse non transmise", i))
		}
	}
	return errors.Join(errs...)
}
