package httpui

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/handover"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// HandoverControl : la relève du chef vue par le serveur. Il lit et demande ; seul le runner
// lance.
type HandoverControl interface {
	RequestHandover(ctx context.Context, as string) (board.HandoverID, error)
	StartLaunch(ctx context.Context, as string, trigger board.HandoverTrigger) (board.HandoverID, error)
	CurrentHandover(ctx context.Context, recentDone time.Duration) (*board.Handover, error)
	LastDoneHandover(ctx context.Context) (*board.Handover, error)
	FailedHandoversSince(ctx context.Context, t time.Time) ([]board.Handover, error)
}

// ChefConfig active les gestes de relève de la page. Lister doit lire sans cache : « aucun chef ne
// vit » ne repose jamais sur une liste périmée.
type ChefConfig struct {
	Name    string
	Lister  sessions.Lister
	Control HandoverControl
	// Due rend le verdict de relève due du chef (nil : la page ne montre ni sa taille ni son
	// verdict) ; DueConfig, les seuils qui le produisent, que la page affiche.
	Due       func(ctx context.Context) (board.HandoverVerdict, error)
	DueConfig board.HandoverDueConfig
}

// handoverRequestTimeout : le délai que le chef a pour écrire la passation d'une relève demandée,
// que la page affiche.
const handoverRequestTimeout = 10 * time.Minute

// doneBannerFor : combien de temps le bandeau annonce « Nouveau chef lancé ».
const doneBannerFor = time.Hour

// dueTTL : le verdict de relève due lit tout le transcript du chef et n'a pas besoin d'être plus
// frais que le battement de la page (les minutes de calme).
const dueTTL = 10 * time.Second

// dueCache garde le dernier verdict, recalculé hors du chemin de lecture du tableau : `claude agents`
// et la lecture du transcript peuvent durer, et une lecture du tableau ne les attend jamais. Tant
// que le premier calcul n'a pas abouti, ou après un échec, il n'y a pas de verdict.
type dueCache struct {
	mu      sync.Mutex
	verdict *board.HandoverVerdict
}

func (c *dueCache) get() *board.HandoverVerdict {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.verdict
}

func (c *dueCache) set(v *board.HandoverVerdict) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.verdict = v
}

// refresh recalcule le verdict toutes les dueTTL jusqu'à la fin de ctx (celui du serveur, pas celui
// d'une requête). L'échec n'est journalisé qu'au changement d'état.
func (c *dueCache) refresh(ctx context.Context, f func(context.Context) (board.HandoverVerdict, error)) {
	failing := false
	for {
		v, err := f(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			if !failing {
				slog.Warn("relève due : verdict impossible, la page ne montre pas la taille du contexte", "erreur", err)
			}
			failing = true
			c.set(nil)
		default:
			failing = false
			c.set(&v)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(dueTTL):
		}
	}
}

// handoverView : la relève du chef que la page montre à côté du tableau. current : la relève à
// montrer (board.CurrentHandover) ; lastDone : la dernière terminée, dont le texte est la
// passation à reprendre ; due : le verdict de relève due avec les seuils qui l'ont produit, nil
// quand il n'a pas pu être calculé (aucun chef vivant, transcript illisible).
type handoverView struct {
	chef              string // le nom de la session du chef (-chef-name)
	current, lastDone *board.Handover
	due               *board.HandoverVerdict
	dueConfig         board.HandoverDueConfig
}

// handoverSource lit la relève à chaque lecture du tableau : ses lectures et le flux la portent.
type handoverSource struct {
	ctrl    HandoverControl
	name    string
	due     func(context.Context) (board.HandoverVerdict, error)
	cfg     board.HandoverDueConfig
	verdict *dueCache
}

// read rend nil quand la relève n'est pas activée (h nil) ou illisible : le tableau reste lisible
// sans elle, et la page n'affiche alors ni bouton ni bandeau.
func (h *handoverSource) read(ctx context.Context) *handoverView {
	if h == nil {
		return nil
	}
	current, err := h.ctrl.CurrentHandover(ctx, doneBannerFor)
	var lastDone *board.Handover
	if err == nil {
		lastDone, err = h.ctrl.LastDoneHandover(ctx)
	}
	if err != nil {
		slog.Warn("relève : lecture impossible, le tableau part sans elle", "erreur", err)
		return nil
	}
	v := &handoverView{chef: h.name, current: current, lastDone: lastDone}
	if h.due != nil {
		v.due, v.dueConfig = h.verdict.get(), h.cfg
	}
	return v
}

type relayJSON struct {
	ID        int64  `json:"id"`
	Trigger   string `json:"trigger"`
	State     string `json:"state"`
	Reason    string `json:"reason,omitempty"`
	OldID     string `json:"oldId,omitempty"`
	NewID     string `json:"newId,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type passationJSON struct {
	Text   string `json:"text"`
	TextAt string `json:"textAt,omitempty"`
	// Stale : le texte vient d'une relève précédente, pas de celle-ci.
	Stale bool `json:"stale,omitempty"`
}

// dueJSON : le verdict de relève due, ses chiffres et les seuils ; la page ne calcule rien.
type dueJSON struct {
	Due                bool     `json:"due"`
	CanGo              bool     `json:"canGo"`
	Reasons            []string `json:"reasons"`
	AgeMinutes         int      `json:"ageMinutes"`
	ContextTokens      *int64   `json:"contextTokens"`
	Compactions        int      `json:"compactions"`
	QuietNeededMinutes int      `json:"quietNeededMinutes"`
	QuietMinutes       int      `json:"quietMinutes"`
	BlockedBy          []string `json:"blockedBy"`
	ContextThreshold   int64    `json:"contextThreshold"`
	ContextCeiling     int64    `json:"contextCeiling"`
}

type handoverJSON struct {
	// Name : le nom de la session du chef, que la page cherche parmi les sessions vivantes.
	Name          string         `json:"name"`
	Current       *relayJSON     `json:"current,omitempty"`
	LastPassation *passationJSON `json:"lastPassation,omitempty"`
	// RequestTimeoutMs : le délai du chef pour remettre une passation demandée.
	RequestTimeoutMs int64 `json:"requestTimeoutMs"`
	// Due : absent quand le verdict n'a pas pu être calculé.
	Due *dueJSON `json:"due,omitempty"`
}

// toHandoverJSON : nil sans relève (non activée ou illisible).
func toHandoverJSON(s *handoverView) *handoverJSON {
	if s == nil {
		return nil
	}
	out := &handoverJSON{Name: s.chef, RequestTimeoutMs: handoverRequestTimeout.Milliseconds()}
	if h := s.current; h != nil {
		out.Current = &relayJSON{
			ID: int64(h.ID), Trigger: string(h.Trigger), State: string(h.State), Reason: h.Reason,
			OldID: string(h.OldID), NewID: string(h.NewID), CreatedAt: stamp(h.CreatedAt), UpdatedAt: stamp(h.UpdatedAt),
		}
	}
	if v := s.due; v != nil {
		d := &dueJSON{Due: v.Due, CanGo: v.CanGo, Reasons: []string{}, AgeMinutes: v.AgeMinutes, ContextTokens: v.ContextTokens,
			Compactions: v.Compactions, QuietNeededMinutes: v.QuietNeededMinutes, QuietMinutes: v.QuietMinutes, BlockedBy: []string{},
			ContextThreshold: s.dueConfig.ContextThreshold, ContextCeiling: s.dueConfig.ContextCeiling}
		for _, r := range v.Reasons {
			d.Reasons = append(d.Reasons, string(r))
		}
		for _, b := range v.BlockedBy {
			d.BlockedBy = append(d.BlockedBy, string(b))
		}
		out.Due = d
	}
	if h := s.lastDone; h != nil && h.Text != "" {
		out.LastPassation = &passationJSON{Text: h.Text, TextAt: stamp(h.TextAt), Stale: h.Stale}
	}
	return out
}

// chefLaunch : « Lancer un chef ». Il ne lance rien : il crée la relève, que le runner mène.
func (s *server) chefLaunch(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireFreshAuth(w, r); !ok {
		return
	}
	var body struct{}
	id := board.ID("chef")
	s.write(w, r, "lancer un chef", &id, &body, func(ctx context.Context) error {
		if err := s.checkNoLiveChef(ctx); err != nil {
			return err
		}
		_, err := s.chef.Control.StartLaunch(ctx, board.Gabriel, board.TriggerLaunch)
		return err
	})
}

// chefHandover : « Nouveau chef ». Il demande la passation au chef, que le runner attend.
func (s *server) chefHandover(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireFreshAuth(w, r); !ok {
		return
	}
	var body struct{}
	id := board.ID("chef")
	s.write(w, r, "nouveau chef", &id, &body, func(ctx context.Context) error {
		_, err := s.chef.Control.RequestHandover(ctx, board.Gabriel)
		return err
	})
}

// chefRestart : « Arrêter et relancer ». Il remplace une relève restée ouverte ou échouée par un
// lancement qui arrête l'ancien chef ; ce que l'ancien savait sans l'avoir écrit est perdu.
func (s *server) chefRestart(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireFreshAuth(w, r); !ok {
		return
	}
	var body struct{}
	id := board.ID("chef")
	s.write(w, r, "arrêter et relancer le chef", &id, &body, func(ctx context.Context) error {
		_, err := s.chef.Control.StartLaunch(ctx, board.Gabriel, board.TriggerRestart)
		return err
	})
}

// checkNoLiveChef refuse (409) quand une session du nom du chef vit, sauf le chef démarré en retard
// d'une relève échouée, que le runner arrête avant de lancer. Contrôle de confort : le runner
// revérifie.
func (s *server) checkNoLiveChef(ctx context.Context) error {
	list, err := s.chef.Lister.List(ctx)
	if err != nil {
		return fmt.Errorf("liste des sessions : %w", err)
	}
	failed, err := s.chef.Control.FailedHandoversSince(ctx, time.Now().Add(-board.FailedHandoverLookback))
	if err != nil {
		return err
	}
	late := map[sessions.ShortID]bool{}
	for _, f := range failed {
		if f.NewID != "" {
			late[f.NewID] = true
		}
	}
	x, ok := handover.LiveChef(list, s.chef.Name, late)
	switch {
	case !ok:
		return nil
	case !x.Background():
		return fmt.Errorf("%s : %w", handover.TerminalChef, board.ErrConflict)
	default:
		return fmt.Errorf("un chef vit déjà (%s) : %w", x.ShortID, board.ErrConflict)
	}
}
