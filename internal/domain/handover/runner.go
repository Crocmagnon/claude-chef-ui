// Package handover mène la relève du chef : il arrête l'ancien, lance le nouveau, jamais deux
// vivants. Il fait avancer la relève selon son état, pas selon ce qui l'a déclenchée.
package handover

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// Claude agit sur les sessions `claude`. Launch rend l'id affiché, même quand la commande échoue
// ensuite.
type Claude interface {
	Stop(ctx context.Context, id sessions.ShortID) error
	Remove(ctx context.Context, id sessions.ShortID) error
	Launch(ctx context.Context) (sessions.ShortID, error)
}

// Config : le nom du chef et les délais.
type Config struct {
	Name                                           string
	IdleWait, StopWait, LiveWait, UnknownStartWait time.Duration
}

func (c Config) withDefaults() Config {
	if c.Name == "" {
		c.Name = "chef"
	}
	for _, d := range []struct {
		v *time.Duration
		d time.Duration
	}{{&c.IdleWait, 2 * time.Minute}, {&c.StopWait, 2 * time.Minute}, {&c.LiveWait, 2 * time.Minute}, {&c.UnknownStartWait, 5 * time.Minute}} {
		if *d.v == 0 {
			*d.v = d.d
		}
	}
	return c
}

const (
	failedLookback = time.Hour
	pollEvery      = 5 * time.Second
)

// Runner fait avancer la relève ouverte.
type Runner struct {
	b   *board.Service
	l   sessions.Lister
	c   Claude
	cfg Config
	now func() time.Time
}

// NewRunner : l doit lire sans cache, pour que « aucun chef vivant » ne repose jamais sur une
// liste périmée.
func NewRunner(b *board.Service, l sessions.Lister, c Claude, cfg Config, now func() time.Time) *Runner {
	return &Runner{b: b, l: l, c: c, cfg: cfg.withDefaults(), now: now}
}

// Run fait un pas au départ (la réconciliation), puis à chaque changement de la base et toutes les 5 s.
func (r *Runner) Run(ctx context.Context, changes <-chan struct{}) {
	t := time.NewTicker(pollEvery)
	defer t.Stop()
	for {
		if err := r.Step(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("relève : pas en échec", "erreur", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-changes:
		}
	}
}

// Step fait un pas, idempotent.
func (r *Runner) Step(ctx context.Context) error {
	open, _, err := r.b.HandoverView(ctx)
	if err != nil || open == nil {
		return err
	}
	list, err := r.l.List(ctx)
	if err != nil {
		return fmt.Errorf("liste des sessions : %w", err)
	}
	if open.State == board.HandoverLaunching {
		return r.stepLaunching(ctx, *open, list)
	}
	return r.stepOld(ctx, *open, list)
}

func (r *Runner) named(list []sessions.Session) (out []sessions.Session) {
	for _, s := range list {
		if s.Name == r.cfg.Name {
			out = append(out, s)
		}
	}
	return out
}

// oldChef rend l'ancien chef : la session en arrière-plan vivante de ce nom. Une session
// interactive vivante, ou plusieurs vivantes, rendent une raison d'échec.
func (r *Runner) oldChef(list []sessions.Session) (*sessions.Session, string) {
	var old *sessions.Session
	for _, s := range r.named(list) {
		switch {
		case !s.Live():
		case s.Kind != "background":
			return nil, "un chef tourne dans un terminal : relève impossible depuis la page"
		case old != nil:
			return nil, "plusieurs chefs vivants"
		default:
			old = &s
		}
	}
	return old, ""
}

func (r *Runner) advance(ctx context.Context, h board.Handover, to board.HandoverState, p board.HandoverPatch) error {
	if err := r.b.AdvanceHandover(ctx, h.ID, to, p); err != nil {
		return err
	}
	if to != h.State {
		newID := h.NewID
		if p.NewID != nil {
			newID = *p.NewID
		}
		attrs := []any{"releve", int64(h.ID), "declencheur", string(h.Trigger), "etat", string(to), "ancien", string(h.OldID),
			"nouveau", string(newID), "duree", r.now().Sub(h.CreatedAt).Round(time.Second)}
		if p.Reason != nil {
			attrs = append(attrs, "raison", *p.Reason)
		}
		slog.Info("relève", attrs...)
	}
	return nil
}

// noReason efface la raison d'une erreur de lancement notée mais sans suite : une relève `done` n'en garde pas.
var noReason = ""

func (r *Runner) fail(ctx context.Context, h board.Handover, reason string) error {
	return r.advance(ctx, h, board.HandoverFailed, board.HandoverPatch{Reason: &reason})
}

func (r *Runner) stepOld(ctx context.Context, h board.Handover, list []sessions.Session) error {
	old, problem := r.oldChef(list)
	if problem != "" {
		return r.fail(ctx, h, problem)
	}
	if old != nil && h.OldID == "" {
		if err := r.advance(ctx, h, h.State, board.HandoverPatch{OldID: &old.ShortID}); err != nil {
			return err
		}
		h.OldID = old.ShortID
	}
	now := r.now()
	switch h.State {
	case board.HandoverRequested:
		if old == nil {
			return r.fail(ctx, h, "chef absent")
		}
	case board.HandoverReady:
		switch {
		case old == nil:
			return r.advance(ctx, h, board.HandoverLaunching, board.HandoverPatch{})
		case old.Status != "busy":
			if err := r.advance(ctx, h, board.HandoverStopping, board.HandoverPatch{}); err != nil {
				return err
			}
			return r.c.Stop(ctx, old.ShortID)
		case now.Sub(h.UpdatedAt) > r.cfg.IdleWait:
			return r.fail(ctx, h, "l'ancien chef est resté occupé")
		}
	case board.HandoverStopping:
		switch {
		case old == nil:
			return r.advance(ctx, h, board.HandoverLaunching, board.HandoverPatch{})
		case now.Sub(h.UpdatedAt) >= r.cfg.StopWait:
			return r.fail(ctx, h, "l'ancien chef ne s'arrête pas")
		default:
			return r.c.Stop(ctx, old.ShortID)
		}
	case board.HandoverLaunching, board.HandoverDone, board.HandoverFailed: // stepLaunching, ou relève close
	}
	return nil
}

func (r *Runner) stepLaunching(ctx context.Context, h board.Handover, list []sessions.Session) error {
	now := r.now()
	switch {
	case h.NewID != "":
		for _, s := range list {
			if s.ShortID == h.NewID && s.Live() {
				return r.advance(ctx, h, board.HandoverDone, board.HandoverPatch{Reason: &noReason})
			}
		}
		if now.Sub(h.LaunchedAt) > r.cfg.LiveWait {
			return r.fail(ctx, h, "le nouveau chef n'est pas apparu vivant")
		}
		return nil
	case h.LaunchEndedAt.IsZero() && !h.LaunchStartedAt.IsZero():
		for _, s := range r.named(list) {
			if s.Live() && s.Kind == "background" {
				return r.advance(ctx, h, board.HandoverDone, board.HandoverPatch{Reason: &noReason, NewID: &s.ShortID, LaunchEndedAt: &now, LaunchedAt: &now})
			}
		}
		if now.Sub(h.LaunchStartedAt) >= r.cfg.UnknownStartWait {
			return r.fail(ctx, h, "lancement interrompu")
		}
		return nil
	case !h.LaunchEndedAt.IsZero():
		reason := h.Reason
		if reason == "" {
			reason = "claude --bg a refusé de lancer le chef"
		}
		return r.fail(ctx, h, reason)
	}
	return r.prepareAndLaunch(ctx, h, list)
}

// prepareAndLaunch : le ménage des essais précédents, la vérification qu'aucun chef ne vit, puis
// le lancement.
func (r *Runner) prepareAndLaunch(ctx context.Context, h board.Handover, list []sessions.Session) error {
	now := r.now()
	failed, err := r.b.FailedHandoversSince(ctx, now.Add(-failedLookback))
	if err != nil {
		return err
	}
	pending := map[sessions.ShortID]bool{}
	acted := false
	for _, f := range failed {
		switch {
		case f.NewID != "":
			var found *sessions.Session
			for _, s := range list {
				if s.ShortID == f.NewID {
					found = &s
				}
			}
			switch {
			case found == nil:
				if now.Sub(f.LaunchStartedAt) < r.cfg.UnknownStartWait {
					slog.Info("relève : un lancement récent n'est pas encore listé", "releve", int64(h.ID), "id", string(f.NewID))
					return nil
				}
			case found.Name != r.cfg.Name:
			default:
				pending[f.NewID] = true
				if found.Live() {
					if err := r.c.Stop(ctx, f.NewID); err != nil {
						return r.fail(ctx, h, fmt.Sprintf("arrêt de l'essai précédent %s : %v", f.NewID, err))
					}
					acted = true
				}
				if found.Kind == "background" {
					if err := r.c.Remove(ctx, f.NewID); err != nil {
						return r.fail(ctx, h, fmt.Sprintf("suppression de l'essai précédent %s : %v", f.NewID, err))
					}
					acted = true
				}
			}
		case f.LaunchEndedAt.IsZero() && !f.LaunchStartedAt.IsZero():
			if now.Sub(f.LaunchStartedAt) < r.cfg.UnknownStartWait {
				return nil
			}
		}
	}
	if acted {
		if list, err = r.l.List(ctx); err != nil {
			return fmt.Errorf("liste des sessions : %w", err)
		}
	}
	for _, s := range r.named(list) {
		if s.Kind == "background" && !s.Live() && !pending[s.ShortID] {
			if err := r.c.Remove(ctx, s.ShortID); err != nil {
				return r.fail(ctx, h, fmt.Sprintf("suppression de l'ancien chef %s : %v", s.ShortID, err))
			}
		}
	}
	if list, err = r.l.List(ctx); err != nil {
		return fmt.Errorf("liste des sessions : %w", err)
	}
	for _, s := range r.named(list) {
		switch {
		case !s.Live():
		case pending[s.ShortID]:
			return nil // arrêté à l'instant : le pas suivant le voit parti
		case s.Kind != "background":
			return r.fail(ctx, h, "un chef tourne dans un terminal : relève impossible depuis la page")
		default:
			return r.fail(ctx, h, "un chef vit encore")
		}
	}
	if err := r.advance(ctx, h, board.HandoverLaunching, board.HandoverPatch{LaunchStartedAt: &now}); err != nil {
		return err
	}
	id, lerr := r.c.Launch(ctx)
	end := r.now()
	p := board.HandoverPatch{LaunchEndedAt: &end}
	if id != "" {
		p.NewID, p.LaunchedAt = &id, &end
	}
	if lerr != nil {
		msg := lerr.Error()
		p.Reason = &msg
	}
	if err := r.advance(ctx, h, board.HandoverLaunching, p); err != nil {
		return err
	}
	if id == "" {
		reason := "claude --bg a refusé de lancer le chef"
		if lerr != nil {
			reason = lerr.Error()
		}
		return r.fail(ctx, h, reason)
	}
	return nil
}
