package board

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// La limite de sessions en cours : au-delà, une carte prête ne démarre pas sur une session neuve.
const (
	DefaultSessionLimit = 3
	MinSessionLimit     = 1
	MaxSessionLimit     = 20
)

// Limit rend la limite de sessions en cours ; une limite jamais posée (0) vaut le défaut.
func (c ChefMeta) Limit() int {
	if c.SessionLimit == 0 {
		return DefaultSessionLimit
	}
	return c.SessionLimit
}

func checkSessionLimit(n int) error {
	if n < MinSessionLimit || n > MaxSessionLimit {
		return fmt.Errorf("limite de sessions %d hors de %d à %d", n, MinSessionLimit, MaxSessionLimit)
	}
	return nil
}

// ActiveSessions rend, triées, les sessions qui comptent pour la limite : chaque ligne qui n'est
// pas terminée, sauf celle du chef. Une ligne de relecteur se rattache à la session assignée de la
// carte qu'elle relit, terminée ou non : elle ne compte pas en plus, et deux relecteurs d'une même
// carte comptent pour un. Un relecteur sans carte, ou dont la carte n'a pas d'assignée, compte pour
// lui-même.
func ActiveSessions(lines []SessionLine, items []Item) []ID {
	assignees := make(map[ID]string, len(items))
	for _, it := range items {
		assignees[it.ID] = it.Assignee
	}
	keys := map[ID]bool{}
	for _, l := range lines {
		if l.State == "done" || l.Name == Chef {
			continue
		}
		key := l.Name
		if a := assignees[l.Item]; l.Role == RoleReviewer && l.Item != "" && a != "" {
			key = ID(a)
		}
		keys[key] = true
	}
	out := make([]ID, 0, len(keys))
	for k := range keys {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// checkStartWithinLimit refuse de démarrer la carte it sur la session to quand celle-ci est neuve (elle
// ne porte aucune autre carte en cours) et que la limite serait dépassée.
func checkStartWithinLimit(tx Tx, it Item, to string) error {
	items, err := tx.Items()
	if err != nil {
		return err
	}
	for _, o := range items {
		if o.ID != it.ID && o.Assignee == to && (o.State == ItemDesign || o.State == ItemBuild || o.State == ItemReview) {
			return nil
		}
	}
	lines, err := tx.Sessions()
	if err != nil {
		return err
	}
	c, err := tx.Chef()
	if err != nil {
		return err
	}
	active := ActiveSessions(lines, items)
	if !slices.Contains(active, ID(to)) {
		active = append(active, ID(to))
		slices.Sort(active)
	}
	if len(active) <= c.Limit() {
		return nil
	}
	names := make([]string, len(active))
	for i, a := range active {
		names[i] = string(a)
	}
	return fmt.Errorf("carte %s : limite de %d sessions atteinte (%d avec %s : %s) ; elle reste prête jusqu'à "+
		"ce qu'une session finisse, ou que Gabriel monte la limite depuis la page : %w",
		it.ID, c.Limit(), len(active), to, strings.Join(names, ", "), ErrTransition)
}

// SetSessionLimit pose la limite de sessions en cours au nom de as. Depuis la page (Gabriel), une
// hausse s'écrit au journal des gestes, pour réveiller le chef qui peut alors démarrer une carte ;
// une baisse n'arrête rien. Toute écriture de la page pose PageWriteAt.
func (s *Service) SetSessionLimit(ctx context.Context, as string, n int) error {
	if err := validate(checkID(as), checkSessionLimit(n)); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Chef()
		if err != nil {
			return err
		}
		now := s.nowUTC()
		if n != c.Limit() {
			raised := n > c.Limit()
			c.SessionLimit, c.UpdatedAt = n, now
			if raised {
				if err := journal(tx, as, Gesture{At: now, Kind: GestureLimit}); err != nil {
					return err
				}
			}
		}
		stampPageWrite(&c, as, now)
		return tx.PutChef(c)
	})
}
