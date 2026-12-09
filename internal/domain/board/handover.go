package board

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// HandoverID est posé par la base, croissant.
type HandoverID int64

// HandoverState : où en est une relève du chef.
type HandoverState string

const (
	HandoverRequested HandoverState = "requested"
	HandoverReady     HandoverState = "ready"
	HandoverStopping  HandoverState = "stopping"
	HandoverLaunching HandoverState = "launching"
	HandoverDone      HandoverState = "done"
	HandoverFailed    HandoverState = "failed"
)

// Open : ni terminée ni échouée.
func (s HandoverState) Open() bool { return s != HandoverDone && s != HandoverFailed }

// HandoverTrigger : ce qui a déclenché la relève.
type HandoverTrigger string

const (
	TriggerAuto    HandoverTrigger = "auto"    // le chef
	TriggerPage    HandoverTrigger = "page"    // « Nouveau chef »
	TriggerLaunch  HandoverTrigger = "launch"  // « Lancer un chef »
	TriggerRestart HandoverTrigger = "restart" // « Arrêter et relancer »
	// TriggerSeed n'est plus écrit (chef handover seed est retiré), mais une base qui a servi à la
	// bascule depuis l'ancien artifact garde cette ligne : la reprise unique de `## Passation`,
	// qui n'est pas une relève à annoncer.
	TriggerSeed HandoverTrigger = "seed"
)

// Handover est une relève du chef. OldID est posé par le runner, jamais par le domaine. Stale : le
// texte n'a pas été écrit pour cette relève ; TextAt dit quand il l'a été. LaunchStartedAt est
// écrit avant l'appel à `claude --bg`, LaunchEndedAt dès qu'il rend, NewID et LaunchedAt s'il a
// rendu un id : LaunchStartedAt sans LaunchEndedAt veut dire « lancement interrompu »,
// LaunchEndedAt sans NewID « lancement refusé net ».
type Handover struct {
	ID                                                               HandoverID
	Trigger                                                          HandoverTrigger
	State                                                            HandoverState
	Text                                                             string
	TextAt                                                           time.Time
	Stale                                                            bool
	OldID, NewID                                                     sessions.ShortID
	LaunchStartedAt, LaunchEndedAt, LaunchedAt, CreatedAt, UpdatedAt time.Time
	Reason                                                           string
}

// HandoverPatch ne change que ses champs non nil.
type HandoverPatch struct {
	OldID, NewID                               *sessions.ShortID
	LaunchStartedAt, LaunchEndedAt, LaunchedAt *time.Time
	Reason                                     *string
}

// FailedHandoverLookback : la fenêtre où une relève échouée peut encore avoir un chef à nettoyer.
const FailedHandoverLookback = time.Hour

// handoverCooldown : garde anti-boucle depuis le dernier LaunchStartedAt.
const handoverCooldown = 5 * time.Minute

// inCooldown refuse une relève trop proche du dernier lancement.
func (s *Service) inCooldown(tx Tx, now time.Time) error {
	last, err := tx.LastLaunchStartedAt()
	if err != nil {
		return err
	}
	if !last.IsZero() && now.Sub(last) < handoverCooldown {
		return fmt.Errorf("relève : un lancement a démarré il y a moins de %s : %w", handoverCooldown, ErrConflict)
	}
	return nil
}

// RequestHandover : Gabriel demande un nouveau chef ; le chef écrit alors la passation.
func (s *Service) RequestHandover(ctx context.Context, as string) (HandoverID, error) {
	if as != Gabriel {
		return 0, fmt.Errorf("relève : demande réservée à Gabriel, pas à %s : %w", as, ErrForbidden)
	}
	var id HandoverID
	err := s.store.Update(ctx, func(tx Tx) error {
		if _, open, err := tx.OpenHandover(); err != nil || open {
			if err != nil {
				return err
			}
			return fmt.Errorf("relève : une relève est déjà ouverte : %w", ErrConflict)
		}
		now := s.nowUTC()
		if err := s.inCooldown(tx, now); err != nil {
			return err
		}
		var err error
		id, err = tx.AddHandover(Handover{Trigger: TriggerPage, State: HandoverRequested, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			return err
		}
		if err := journal(tx, as, Gesture{At: now, Kind: GestureHandover, Handover: id}); err != nil {
			return err
		}
		return pageWrite(tx, as, now)
	})
	return id, err
}

// HandoverStatesOf rend l'état actuel des relèves que gs demandent (gestes handover) ; une relève
// inconnue est absente.
func (s *Service) HandoverStatesOf(ctx context.Context, gs []Gesture) (map[HandoverID]HandoverState, error) {
	out := map[HandoverID]HandoverState{}
	err := s.store.Update(ctx, func(tx Tx) error {
		clear(out)
		for _, g := range gs {
			if g.Kind != GestureHandover {
				continue
			}
			h, found, err := tx.Handover(g.Handover)
			if err != nil {
				return err
			}
			if found {
				out[g.Handover] = h.State
			}
		}
		return nil
	})
	return out, err
}

// ReadyHandover : le chef remet sa passation. Elle répond à la demande ouverte, ou crée une relève
// automatique.
func (s *Service) ReadyHandover(ctx context.Context, as, text string) (HandoverID, error) {
	if as != Chef {
		return 0, fmt.Errorf("relève : passation réservée au chef, pas à %s : %w", as, ErrForbidden)
	}
	if strings.TrimSpace(text) == "" {
		return 0, validate(fmt.Errorf("relève : passation vide"))
	}
	var id HandoverID
	err := s.store.Update(ctx, func(tx Tx) error {
		now := s.nowUTC()
		h, open, err := tx.OpenHandover()
		if err != nil {
			return err
		}
		switch {
		case !open:
			if err := s.inCooldown(tx, now); err != nil {
				return err
			}
			id, err = tx.AddHandover(Handover{Trigger: TriggerAuto, State: HandoverReady, Text: text, TextAt: now, CreatedAt: now, UpdatedAt: now})
			return err
		case h.State != HandoverRequested:
			return fmt.Errorf("relève %d déjà %s : %w", h.ID, h.State, ErrConflict)
		}
		h.State, h.Text, h.TextAt, h.UpdatedAt = HandoverReady, text, now, now
		id = h.ID
		return tx.PutHandover(h)
	})
	return id, err
}

// StartLaunch : Gabriel lance un chef (launch) ou arrête et relance (restart) sans passation neuve.
// Elle ne lance rien : seul le runner lance.
func (s *Service) StartLaunch(ctx context.Context, as string, trigger HandoverTrigger) (HandoverID, error) {
	if as != Gabriel {
		return 0, fmt.Errorf("relève : lancement réservé à Gabriel, pas à %s : %w", as, ErrForbidden)
	}
	if trigger != TriggerLaunch && trigger != TriggerRestart {
		return 0, validate(fmt.Errorf("relève : déclencheur %q ni launch ni restart", trigger))
	}
	var id HandoverID
	err := s.store.Update(ctx, func(tx Tx) error {
		now := s.nowUTC()
		if h, open, err := tx.OpenHandover(); err != nil {
			return err
		} else if open {
			if h.State != HandoverRequested && h.State != HandoverReady {
				return fmt.Errorf("relève en cours (%d, %s) : %w", h.ID, h.State, ErrConflict)
			}
			if trigger == TriggerRestart {
				if err := s.inCooldown(tx, now); err != nil {
					return err
				}
			}
			h.State, h.Reason, h.UpdatedAt = HandoverFailed, "remplacée par un lancement direct", now
			if err := tx.PutHandover(h); err != nil {
				return err
			}
		} else if trigger == TriggerRestart {
			if err := s.inCooldown(tx, now); err != nil {
				return err
			}
		}
		text, at, _, err := tx.LatestHandoverText()
		if err != nil {
			return err
		}
		h := Handover{Trigger: trigger, State: HandoverLaunching, Text: text, TextAt: at, Stale: true, CreatedAt: now, UpdatedAt: now}
		if trigger == TriggerRestart {
			h.State = HandoverStopping
		}
		id, err = tx.AddHandover(h)
		return err
	})
	return id, err
}

// HandoverView rend la relève ouverte et la dernière fermée (done ou failed), nil si absentes.
func (s *Service) HandoverView(ctx context.Context) (open, last *Handover, err error) {
	err = s.store.Update(ctx, func(tx Tx) error {
		open, last = nil, nil
		if h, ok, err := tx.OpenHandover(); err != nil {
			return err
		} else if ok {
			open = &h
		}
		for _, st := range []HandoverState{HandoverDone, HandoverFailed} {
			h, ok, err := tx.LastHandover(st)
			if err != nil {
				return err
			}
			if ok && (last == nil || h.ID > last.ID) {
				last = &h
			}
		}
		return nil
	})
	return open, last, err
}

// CurrentHandover rend la relève à montrer, nil sans elle : l'ouverte ; sinon la dernière fermée,
// si elle a échoué (elle reste visible jusqu'à la suivante : l'ancien chef, resté vivant, la
// trouve ainsi) ou s'est terminée depuis moins de recentDone (le bandeau de la page). La reprise
// unique de l'ancien `## Passation` (TriggerSeed) n'est pas une relève à annoncer.
func CurrentHandover(open, last *Handover, now time.Time, recentDone time.Duration) *Handover {
	h := open
	if h == nil {
		h = last
	}
	if h == nil || h.Trigger == TriggerSeed {
		return nil
	}
	if h.State.Open() || h.State == HandoverFailed || now.Sub(h.UpdatedAt) < recentDone {
		return h
	}
	return nil
}

// CurrentHandover applique CurrentHandover à la vue, à l'horloge du Service.
func (s *Service) CurrentHandover(ctx context.Context, recentDone time.Duration) (*Handover, error) {
	open, last, err := s.HandoverView(ctx)
	if err != nil {
		return nil, err
	}
	return CurrentHandover(open, last, s.now(), recentDone), nil
}

// ResumeHandover rend la passation à reprendre, nil sans elle : celle de la relève en lancement,
// sinon de la dernière terminée. Le chef lancé lit sa passation dès son démarrage, souvent avant
// que le runner le voie vivant et termine la relève ; son texte ne change plus une fois en
// lancement, et si le lancement échoue, la dernière terminée redevient la passation.
func (s *Service) ResumeHandover(ctx context.Context) (*Handover, error) {
	var out *Handover
	err := s.store.Update(ctx, func(tx Tx) error {
		out = nil
		if h, ok, err := tx.OpenHandover(); err != nil {
			return err
		} else if ok && h.State == HandoverLaunching {
			out = &h
			return nil
		}
		h, ok, err := tx.LastHandover(HandoverDone)
		if ok {
			out = &h
		}
		return err
	})
	return out, err
}

// FailedHandoversSince rend les relèves échouées depuis t (par UpdatedAt).
func (s *Service) FailedHandoversSince(ctx context.Context, t time.Time) ([]Handover, error) {
	var out []Handover
	err := s.store.Update(ctx, func(tx Tx) (err error) {
		out, err = tx.HandoversFailedSince(t)
		return err
	})
	return out, err
}

// AdvanceHandover : réservé au runner. Passer to == l'état courant ne fait qu'appliquer le patch.
func (s *Service) AdvanceHandover(ctx context.Context, id HandoverID, to HandoverState, patch HandoverPatch) error {
	return s.store.Update(ctx, func(tx Tx) error {
		h, ok, err := tx.Handover(id)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("relève %d : %w", id, ErrNotFound)
		}
		if !h.State.Open() || !transitionAllowed(h.State, to) {
			return fmt.Errorf("relève %d : %s → %s : %w", id, h.State, to, ErrTransition)
		}
		if to == HandoverFailed && (patch.Reason == nil || strings.TrimSpace(*patch.Reason) == "") {
			return validate(fmt.Errorf("relève %d : une relève échouée dit pourquoi", id))
		}
		set(&h.OldID, patch.OldID)
		set(&h.NewID, patch.NewID)
		set(&h.LaunchStartedAt, patch.LaunchStartedAt)
		set(&h.LaunchEndedAt, patch.LaunchEndedAt)
		set(&h.LaunchedAt, patch.LaunchedAt)
		set(&h.Reason, patch.Reason)
		h.State, h.UpdatedAt = to, s.nowUTC()
		return tx.PutHandover(h)
	})
}

func transitionAllowed(from, to HandoverState) bool {
	switch {
	case from == to:
		return true
	case to == HandoverFailed:
		return true
	case from == HandoverReady && (to == HandoverStopping || to == HandoverLaunching):
		return true
	case from == HandoverStopping && to == HandoverLaunching:
		return true
	case from == HandoverLaunching && to == HandoverDone:
		return true
	}
	return false
}
