package httpui

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// defaultBlockersEvery : le rythme de vérification des blocages quand Deps ne le donne pas.
const defaultBlockersEvery = 10 * time.Second

// BlockerWriter écrit les épisodes de blocage et l'état du chef ; *board.Service l'implémente.
type BlockerWriter interface {
	SyncBlockers(ctx context.Context, in board.BlockerSync) (board.BlockerChanges, error)
}

// blockersState : ce que la boucle retient d'une vérification à l'autre pour ne journaliser que les
// changements. Seule la boucle y touche.
type blockersState struct {
	chef     chefPhase // "" : pas encore vu
	fallback bool      // le repos du chef se lit par repli (ou ne se lit pas)
}

type chefPhase string

const (
	chefAbsent chefPhase = "absent"
	chefBusy   chefPhase = "au travail"
	chefIdle   chefPhase = "au repos"
)

// note journalise le passage du chef d'une phase à l'autre ; la première vue ne journalise rien.
func (st *blockersState) note(p chefPhase) {
	if st.chef != "" && st.chef != p {
		slog.Info("blocages : état du chef", "avant", st.chef, "maintenant", p)
	}
	st.chef = p
}

// kickBlockers demande une vérification sans attendre le rythme.
func (s *server) kickBlockers() {
	select {
	case s.recheckBlockers <- struct{}{}:
	default:
	}
}

// watchBlockers vérifie les blocages au démarrage, toutes les every et dès que kickBlockers l'y
// invite (le tableau a changé), jusqu'à la fin de ctx, qu'une page soit ouverte ou non.
func (s *server) watchBlockers(ctx context.Context, every time.Duration) {
	var lastErr string
	check := func() {
		err := s.checkBlockers(ctx)
		if err == nil {
			lastErr = ""
			return
		}
		// Le même échec, toutes les every, n'est journalisé qu'une fois.
		if msg := err.Error(); ctx.Err() == nil && msg != lastErr {
			slog.Warn("blocages : vérification impossible, aucun épisode écrit", "err", err)
			lastErr = msg
		}
	}
	check()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.recheckBlockers:
		}
		check()
	}
}

// checkBlockers juge les règles sur le tableau, la vue des sessions (son propre appel au lister,
// jamais la dernière vue réussie de /api/sessions) et l'état des PR, puis synchronise les épisodes
// et la ligne du chef. Un tableau illisible n'écrit rien.
func (s *server) checkBlockers(ctx context.Context) error {
	snap, err := s.board.Read(ctx)
	if err != nil {
		return err
	}
	// Un échec de claude agents est déjà journalisé par le lister : la vue reste inconnue.
	agents, err := s.lister.List(ctx)
	view := board.SessionView{Known: err == nil, Sessions: agents}
	j := board.Join(snap, view, s.chefName)
	var prs map[string]board.PRState
	if urls := board.PRsInProgress(snap); s.forge != nil && len(urls) > 0 {
		prs = s.forge.PRStates(ctx, urls)
	}
	now := time.Now()
	check := board.Blockers(snap, j, prs)
	changes, err := s.blockers.SyncBlockers(ctx, board.BlockerSync{
		Check: check, Chef: s.chefRest(ctx, j, now), Checked: view.Known, Delay: s.blockersDelay,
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

// chefRest dit où en est le chef : nil quand la vue est inconnue (rien à changer), aucun chef vivant
// quand il n'en existe pas, sinon son repos lu dans son transcript, ou, faute de le lire, au repos
// depuis le démarrage de sa session.
func (s *server) chefRest(ctx context.Context, j board.Joined, now time.Time) *board.ChefRest {
	st := &s.blockersState
	if !j.Known {
		return nil
	}
	if j.Chef == nil || j.Chef.Session == nil || !j.Chef.Session.Live() {
		st.note(chefAbsent)
		return &board.ChefRest{}
	}
	sess := j.Chef.Session
	fallback := func(msg string, err error) *board.ChefRest {
		if !st.fallback {
			slog.Warn("blocages : repos du chef illisible, repli sur le démarrage de sa session", "raison", msg, "err", err)
			st.fallback = true
		}
		st.note(chefIdle)
		return &board.ChefRest{IdleSince: sess.StartedAt}
	}
	if s.rest == nil {
		return fallback("aucun lecteur de transcript", nil)
	}
	r, err := s.rest.Rest(ctx, sess.ID, now)
	switch {
	case errors.Is(err, sessions.ErrNoTranscript):
		return fallback("transcript introuvable", err)
	case err != nil:
		return fallback("lecture en échec", err)
	case r.Fallback:
		if !st.fallback {
			slog.Warn("blocages : fin de tour du chef illisible, repli sur la dernière écriture de son transcript")
			st.fallback = true
		}
	case st.fallback:
		slog.Info("blocages : repos du chef lu de nouveau dans son transcript")
		st.fallback = false
	}
	if r.Idle {
		st.note(chefIdle)
	} else {
		st.note(chefBusy)
	}
	return &board.ChefRest{Busy: !r.Idle, IdleSince: r.Since}
}

// blockersConfig : ce que New tire de Deps pour la vérification des blocages.
func blockersConfig(d Deps) (every, delay time.Duration) {
	return cmp.Or(d.BlockersEvery, defaultBlockersEvery), cmp.Or(d.BlockersDelay, board.BlockerDelay)
}
