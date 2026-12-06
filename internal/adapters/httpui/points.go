package httpui

import (
	"context"
	"net/http"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// PointWriter : la réponse de Gabriel à un point, que le domaine vérifie (point ouvert, pas un
// accord, texte non vide et borné).
type PointWriter interface {
	ReplyPoint(ctx context.Context, id board.ID, as, text string) error
}

// pointReply ajoute la réponse de Gabriel au point. Le chef la transmet à la session : la page ne
// parle jamais à la session elle-même.
func (s *server) pointReply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	id := board.ID(r.PathValue("id"))
	s.write(w, r, "réponse", &id, &body, func(ctx context.Context) error {
		return s.points.ReplyPoint(ctx, id, board.Gabriel, body.Text)
	})
}
