// Package blockers vérifie les blocages du tableau, qu'une page soit ouverte ou non : il juge les
// règles sur le tableau, la vue des sessions et l'état des PR, suit le repos du chef, puis écrit
// les épisodes et la ligne du chef.
package blockers

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// Board lit le tableau et y écrit les épisodes ; *board.Service l'implémente.
type Board interface {
	Snapshot(ctx context.Context) (board.Snapshot, error)
	SyncBlockers(ctx context.Context, in board.BlockerSync) (board.BlockerChanges, error)
}

// Config : le nom du chef, le rythme de vérification et le délai avant qu'un épisode soit dû.
type Config struct {
	// ChefName : le nom de la session du chef ; vide : chef.
	ChefName string
	// Every : le rythme de vérification ; zéro : 10 s.
	Every time.Duration
	// Delay : le délai écrit dans la ligne du chef ; zéro : board.BlockerDelay.
	Delay time.Duration
}

const defaultEvery = 10 * time.Second

// Runner vérifie les blocages. Une seule goroutine l'utilise : Run, ou un test qui appelle Check.
type Runner struct {
	b     Board
	l     sessions.Lister
	forge board.Forge
	rest  sessions.RestReader
	cfg   Config
	now   func() time.Time

	// Ce que le runner retient d'une vérification à l'autre, pour ne journaliser que les
	// changements.
	chef     chefPhase // "" : pas encore vu
	fallback bool      // le repos du chef se lit par repli (ou ne se lit pas)
	lastErr  string    // le dernier échec journalisé
}

// NewRunner : l doit faire son propre appel à claude agents, jamais rendre une vue périmée ; forge
// nil : aucune PR lue ; rest nil : le chef vivant est tenu au repos depuis le démarrage de sa
// session.
func NewRunner(b Board, l sessions.Lister, forge board.Forge, rest sessions.RestReader, cfg Config, now func() time.Time) *Runner {
	cfg.ChefName = cmp.Or(cfg.ChefName, board.Chef)
	cfg.Every = cmp.Or(cfg.Every, defaultEvery)
	cfg.Delay = cmp.Or(cfg.Delay, board.BlockerDelay)
	return &Runner{b: b, l: l, forge: forge, rest: rest, cfg: cfg, now: now}
}

// Run vérifie au départ, toutes les Every et à chaque changement du tableau, jusqu'à la fin de ctx.
func (r *Runner) Run(ctx context.Context, changes <-chan struct{}) {
	t := time.NewTicker(r.cfg.Every)
	defer t.Stop()
	for {
		r.logFailure(ctx, r.Check(ctx))
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-changes:
		}
	}
}

// logFailure journalise un échec de vérification, le même une seule fois de suite.
func (r *Runner) logFailure(ctx context.Context, err error) {
	if err == nil {
		r.lastErr = ""
		return
	}
	if msg := err.Error(); ctx.Err() == nil && msg != r.lastErr {
		slog.Warn("blocages : vérification impossible, aucun épisode écrit", "err", err)
		r.lastErr = msg
	}
}

// Check fait une vérification. Un tableau illisible n'écrit rien ; une vue des sessions illisible
// laisse non jugées les règles qui en dépendent.
func (r *Runner) Check(ctx context.Context) error {
	snap, err := r.b.Snapshot(ctx)
	if err != nil {
		return err
	}
	// Un échec de claude agents est déjà journalisé par le lister : la vue reste inconnue.
	agents, err := r.l.List(ctx)
	view := board.SessionView{Known: err == nil, Sessions: agents}
	j := board.Join(snap, view, r.cfg.ChefName)
	var prs map[string]board.PRState
	if urls := board.PRsInProgress(snap); r.forge != nil && len(urls) > 0 {
		prs = r.forge.PRStates(ctx, urls)
	}
	now := r.now()
	changes, err := r.b.SyncBlockers(ctx, board.BlockerSync{
		Check: board.Blockers(snap, j, prs), Chef: r.chefRest(ctx, j, now), Checked: view.Known, Delay: r.cfg.Delay,
	})
	if err != nil {
		return err
	}
	for _, b := range changes.Opened {
		slog.Info("blocage ouvert", "règle", b.Rule, "sujet", b.Subject, "situation", b.Situation)
	}
	for _, b := range changes.Closed {
		slog.Info("blocage fermé", "règle", b.Rule, "sujet", b.Subject, "situation", b.Situation,
			"durée", now.Sub(b.StartedAt).Round(time.Second))
	}
	return nil
}

type chefPhase string

const (
	chefAbsent chefPhase = "absent"
	chefBusy   chefPhase = "au travail"
	chefIdle   chefPhase = "au repos"
)

// note journalise le passage du chef d'une phase à l'autre ; la première vue ne journalise rien.
func (r *Runner) note(p chefPhase) {
	if r.chef != "" && r.chef != p {
		slog.Info("blocages : état du chef", "avant", r.chef, "maintenant", p)
	}
	r.chef = p
}

// chefRest dit où en est le chef : nil quand la vue est inconnue (rien à changer), aucun chef vivant
// quand il n'en existe pas, sinon son repos lu dans son transcript, ou, faute de le lire, au repos
// depuis le démarrage de sa session.
func (r *Runner) chefRest(ctx context.Context, j board.Joined, now time.Time) *board.ChefRest {
	if !j.Known {
		return nil
	}
	if j.Chef == nil || j.Chef.Session == nil || !j.Chef.Session.Live() {
		r.note(chefAbsent)
		return &board.ChefRest{}
	}
	sess := j.Chef.Session
	fallback := func(msg string, err error) *board.ChefRest {
		if !r.fallback {
			slog.Warn("blocages : repos du chef illisible, repli sur le démarrage de sa session", "raison", msg, "err", err)
			r.fallback = true
		}
		r.note(chefIdle)
		return &board.ChefRest{IdleSince: sess.StartedAt}
	}
	if r.rest == nil {
		return fallback("aucun lecteur de transcript", nil)
	}
	rest, err := r.rest.Rest(ctx, sess.ID, now)
	switch {
	case errors.Is(err, sessions.ErrNoTranscript):
		return fallback("transcript introuvable", err)
	case err != nil:
		return fallback("lecture en échec", err)
	case rest.Fallback:
		if !r.fallback {
			slog.Warn("blocages : fin de tour du chef illisible, repli sur la dernière écriture de son transcript")
			r.fallback = true
		}
	case r.fallback:
		slog.Info("blocages : repos du chef lu de nouveau dans son transcript")
		r.fallback = false
	}
	if rest.Idle {
		r.note(chefIdle)
	} else {
		r.note(chefBusy)
	}
	return &board.ChefRest{Busy: !rest.Idle, IdleSince: rest.Since}
}
