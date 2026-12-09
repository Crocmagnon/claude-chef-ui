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

const pollEvery = 5 * time.Second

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
		case !s.Background():
			return nil, TerminalChef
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
		case !old.Busy():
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
			if s.Live() && s.Background() {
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
			reason = launchRefused
		}
		return r.fail(ctx, h, reason)
	}
	return r.prepareAndLaunch(ctx, h, list)
}

// TerminalChef : la raison d'un refus quand un chef vit dans un terminal, que la page n'arrête pas.
const TerminalChef = "un chef tourne dans un terminal : relève impossible depuis la page"

// LiveChef rend la première session vivante nommée name, hors skip : celle qui empêche de lancer
// un chef. Le runner et le refus de la page l'appellent tous deux ; skip nil n'écarte rien.
func LiveChef(list []sessions.Session, name string, skip map[sessions.ShortID]bool) (sessions.Session, bool) {
	for _, s := range list {
		if s.Name == name && s.Live() && !skip[s.ShortID] {
			return s, true
		}
	}
	return sessions.Session{}, false
}

// launchRefused : la raison d'échec d'un lancement sans session ni erreur.
const launchRefused = "claude --bg a refusé de lancer le chef"

// prepareAndLaunch : le ménage des essais précédents et des anciens chefs morts, la vérification
// qu'aucun chef ne vit, puis le lancement. Chaque étape peut arrêter le pas (stop) : une attente,
// ou une relève échouée.
func (r *Runner) prepareAndLaunch(ctx context.Context, h board.Handover, list []sessions.Session) error {
	pending, stop, err := r.cleanupFailedTrials(ctx, h, list)
	if stop || err != nil {
		return err
	}
	// Les sessions que le ménage a touchées sont toutes dans pending : la liste d'avant suffit.
	if stop, err := r.removeDeadChefs(ctx, h, list, pending); stop || err != nil {
		return err
	}
	if stop, err := r.ensureNoLiveChef(ctx, h, pending); stop || err != nil {
		return err
	}
	return r.launch(ctx, h)
}

// cleanupFailedTrials arrête et retire les chefs des relèves échouées récentes, et rend leurs ids
// (pending) : arrêtés à l'instant, ils peuvent encore être listés vivants.
func (r *Runner) cleanupFailedTrials(ctx context.Context, h board.Handover, list []sessions.Session) (map[sessions.ShortID]bool, bool, error) {
	now := r.now()
	failed, err := r.b.FailedHandoversSince(ctx, now.Add(-board.FailedHandoverLookback))
	if err != nil {
		return nil, true, err
	}
	pending := map[sessions.ShortID]bool{}
	for _, f := range failed {
		if stop, err := r.cleanupTrial(ctx, h, f, list, pending, now); stop || err != nil {
			return nil, true, err
		}
	}
	return pending, false, nil
}

// cleanupTrial : un essai échoué. Un lancement récent, pas encore listé ou sans fin notée, fait
// attendre ; le chef d'un essai encore listé est arrêté et retiré.
func (r *Runner) cleanupTrial(ctx context.Context, h, f board.Handover, list []sessions.Session,
	pending map[sessions.ShortID]bool, now time.Time) (bool, error) {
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
				return true, nil
			}
		case found.Name == r.cfg.Name:
			pending[f.NewID] = true
			return r.removeTrial(ctx, h, *found)
		}
	case f.LaunchEndedAt.IsZero() && !f.LaunchStartedAt.IsZero():
		return now.Sub(f.LaunchStartedAt) < r.cfg.UnknownStartWait, nil
	}
	return false, nil
}

func (r *Runner) removeTrial(ctx context.Context, h board.Handover, s sessions.Session) (bool, error) {
	if s.Live() {
		if err := r.c.Stop(ctx, s.ShortID); err != nil {
			return true, r.fail(ctx, h, fmt.Sprintf("arrêt de l'essai précédent %s : %v", s.ShortID, err))
		}
	}
	if s.Background() {
		if err := r.c.Remove(ctx, s.ShortID); err != nil {
			return true, r.fail(ctx, h, fmt.Sprintf("suppression de l'essai précédent %s : %v", s.ShortID, err))
		}
	}
	return false, nil
}

// removeDeadChefs retire les anciens chefs en arrière-plan morts, hors essais en cours.
func (r *Runner) removeDeadChefs(ctx context.Context, h board.Handover, list []sessions.Session, pending map[sessions.ShortID]bool) (bool, error) {
	for _, s := range r.named(list) {
		if s.Background() && !s.Live() && !pending[s.ShortID] {
			if err := r.c.Remove(ctx, s.ShortID); err != nil {
				return true, r.fail(ctx, h, fmt.Sprintf("suppression de l'ancien chef %s : %v", s.ShortID, err))
			}
		}
	}
	return false, nil
}

// ensureNoLiveChef relit les sessions : jamais deux chefs vivants. Un essai arrêté à l'instant et
// encore listé vivant fait attendre le pas suivant.
func (r *Runner) ensureNoLiveChef(ctx context.Context, h board.Handover, pending map[sessions.ShortID]bool) (bool, error) {
	list, err := r.l.List(ctx)
	if err != nil {
		return true, fmt.Errorf("liste des sessions : %w", err)
	}
	s, ok := LiveChef(list, r.cfg.Name, nil)
	switch {
	case !ok:
		return false, nil
	case pending[s.ShortID]:
		return true, nil
	case !s.Background():
		return true, r.fail(ctx, h, TerminalChef)
	default:
		return true, r.fail(ctx, h, "un chef vit encore")
	}
}

// launch lance le nouveau chef et note le lancement, avant et après : un lancement interrompu se
// reconnaît au pas suivant.
func (r *Runner) launch(ctx context.Context, h board.Handover) error {
	now := r.now()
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
		reason := launchRefused
		if lerr != nil {
			reason = lerr.Error()
		}
		return r.fail(ctx, h, reason)
	}
	return nil
}
