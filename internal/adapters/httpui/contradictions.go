package httpui

import (
	"net/http"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

type contradictionJSON struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// contradictions rend, par carte, ce qui contredit son état (session assignée arrêtée, PR
// fusionnée, autre session dessus). La page l'interroge à son rythme : la vue des sessions et la
// forge changent sans que le tableau change.
func (s *server) contradictions(w http.ResponseWriter, r *http.Request) {
	snap, err := s.board.Read(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	// Un échec de claude agents est déjà journalisé par le lister : la vue reste inconnue.
	agents, err := s.lister.List(r.Context())
	view := board.SessionView{Known: err == nil, Sessions: agents}
	out := map[string][]contradictionJSON{}
	for id, cs := range board.Contradictions(r.Context(), snap, view, s.forge) {
		for _, c := range cs {
			out[string(id)] = append(out[string(id)], contradictionJSON{Kind: string(c.Kind), Text: c.Text})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}
