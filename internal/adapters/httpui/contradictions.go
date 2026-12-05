package httpui

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// defaultContradictionsEvery : le rythme de relecture quand Deps ne le donne pas. Le cache de la
// forge garde chaque PR 2 minutes : relire plus souvent ne lit pas plus la forge, et fait
// apparaître une fusion moins de 2 minutes et demie après qu'elle a eu lieu.
const defaultContradictionsEvery = 30 * time.Second

type contradictionJSON struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// contradictionsEvent calcule, par carte, ce qui contredit son état (session assignée arrêtée, PR
// fusionnée, autre session dessus) et le sérialise en événement SSE. La vue des sessions et la
// forge changent sans que le tableau change : le serveur relit, la page n'interroge pas.
func (s *server) contradictionsEvent(ctx context.Context) (boardEvent, error) {
	snap, err := s.board.Read(ctx)
	if err != nil {
		return boardEvent{}, err
	}
	// Un échec de claude agents est déjà journalisé par le lister : la vue reste inconnue.
	agents, err := s.lister.List(ctx)
	view := board.SessionView{Known: err == nil, Sessions: agents}
	out := map[string][]contradictionJSON{}
	for id, cs := range board.Contradictions(ctx, snap, view, s.forge) {
		for _, c := range cs {
			out[string(id)] = append(out[string(id)], contradictionJSON{Kind: string(c.Kind), Text: c.Text})
		}
	}
	data, err := json.Marshal(map[string]any{"items": out})
	if err != nil {
		return boardEvent{}, err
	}
	return boardEvent{name: "contradictions", data: data}, nil
}

// watchContradictions recalcule les contradictions toutes les every, et dès que recheck reçoit
// (le tableau a changé), jusqu'à la fin de ctx. Il ne publie que quand le résultat change : à
// l'ouverture, un résultat vide n'est pas publié, c'est l'état que la page suppose. La lecture
// des PR des cartes en cours est celle de la forge, et elle ne touche à rien d'autre : sans carte
// en cours qui porte une PR, la forge n'est pas appelée.
func (s *server) watchContradictions(ctx context.Context, every time.Duration, recheck <-chan struct{}) {
	last := []byte(`{"items":{}}`)
	refresh := func() {
		ev, err := s.contradictionsEvent(ctx)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("contradictions : rafraîchissement impossible, les précédentes restent affichées", "err", err)
			}
			return
		}
		if bytes.Equal(ev.data, last) {
			return
		}
		last = ev.data
		slog.Info("contradictions changées", "octets", len(ev.data))
		s.contradictions.publish(ev)
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	refresh()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-recheck:
		}
		refresh()
	}
}
