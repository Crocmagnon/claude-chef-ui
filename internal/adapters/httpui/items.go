package httpui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// ItemWriter : les gestes de Gabriel sur le backlog (cartes, nouveau projet), que le domaine
// vérifie (transitions, acteur, identifiant libre).
type ItemWriter interface {
	AddItem(ctx context.Context, as string, it board.Item) error
	AddProject(ctx context.Context, as string, p board.Project) error
	MoveItem(ctx context.Context, id board.ID, to board.ItemState, as string, o board.MoveOpts) error
	RankItem(ctx context.Context, id board.ID, as string, pos int) error
	SetItem(ctx context.Context, id board.ID, as string, p board.ItemPatch) error
	MarkItemRead(ctx context.Context, id board.ID, as string, newAt time.Time) error
	SetPause(ctx context.Context, as string, p board.PauseLevel) error
	SetSessionLimit(ctx context.Context, as string, n int) error
}

const maxWriteBody = 16 << 10

// maxIdeaSuffix : au-delà, deux idées au même titre se départagent en changeant le titre.
const maxIdeaSuffix = 9

func (s *server) itemMove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To   string  `json:"to"`
		Note *string `json:"note"`
	}
	id := board.ID(r.PathValue("id"))
	s.write(w, r, "déplacement", &id, &body, func(ctx context.Context) error {
		return s.items.MoveItem(ctx, id, board.ItemState(body.To), board.Gabriel, board.MoveOpts{Note: body.Note})
	})
}

func (s *server) itemRank(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Rank int `json:"rank"`
	}
	id := board.ID(r.PathValue("id"))
	s.write(w, r, "rang", &id, &body, func(ctx context.Context) error {
		return s.items.RankItem(ctx, id, board.Gabriel, body.Rank)
	})
}

// itemRead marque lu le nouveau que la page montre, daté de newAt (le newAt de la carte) : du
// nouveau écrit depuis reste nouveau.
func (s *server) itemRead(w http.ResponseWriter, r *http.Request) {
	var body struct {
		NewAt string `json:"newAt"`
	}
	id := board.ID(r.PathValue("id"))
	s.write(w, r, "lu", &id, &body, func(ctx context.Context) error {
		at, err := time.Parse(time.RFC3339, body.NewAt)
		if err != nil {
			return fmt.Errorf("carte %s : newAt illisible (RFC 3339 attendu) : %w : %w", id, err, board.ErrInvalid)
		}
		return s.items.MarkItemRead(ctx, id, board.Gabriel, at)
	})
}

// pauseSet pose le niveau de pause du chef ("" le lève) ; le domaine refuse un niveau inconnu.
func (s *server) pauseSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Pause *string `json:"pause"`
	}
	id := board.ID("pause")
	s.write(w, r, "pause", &id, &body, func(ctx context.Context) error {
		if body.Pause == nil {
			return fmt.Errorf("pause : niveau attendu (\"\", \"start\" ou \"full\") : %w", board.ErrInvalid)
		}
		return s.items.SetPause(ctx, board.Gabriel, board.PauseLevel(*body.Pause))
	})
}

// sessionLimitSet pose la limite de sessions en cours ; le domaine refuse une valeur hors bornes.
func (s *server) sessionLimitSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Limit *int `json:"limit"`
	}
	id := board.ID("session-limit")
	s.write(w, r, "limite de sessions", &id, &body, func(ctx context.Context) error {
		if body.Limit == nil {
			return fmt.Errorf("limite de sessions : entier attendu : %w", board.ErrInvalid)
		}
		return s.items.SetSessionLimit(ctx, board.Gabriel, *body.Limit)
	})
}

// itemEdit change le titre et le texte d'une carte : la page envoie les deux, tels que Gabriel les
// a laissés dans le formulaire.
func (s *server) itemEdit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title *string `json:"title"`
		Text  *string `json:"text"`
	}
	id := board.ID(r.PathValue("id"))
	s.write(w, r, "modification", &id, &body, func(ctx context.Context) error {
		if body.Title == nil || body.Text == nil {
			return fmt.Errorf("carte %s : titre et texte attendus : %w", id, board.ErrInvalid)
		}
		if strings.TrimSpace(*body.Title) == "" {
			return fmt.Errorf("carte %s : titre vide : %w", id, board.ErrInvalid)
		}
		return s.items.SetItem(ctx, id, board.Gabriel, board.ItemPatch{Title: new(board.Title(*body.Title)), Text: body.Text})
	})
}

// itemAdd crée une idée « à valider ». Gabriel ne donne que le titre : l'identifiant
// <projet>-<titre> en vient, suffixé -2, -3… quand il est pris.
func (s *server) itemAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Project string `json:"project"`
		Title   string `json:"title"`
		Text    string `json:"text"`
	}
	var id board.ID
	s.write(w, r, "nouvelle idée", &id, &body, func(ctx context.Context) error {
		base := body.Project + "-" + slug(body.Title)
		var err error
		for n := 1; n <= maxIdeaSuffix; n++ {
			id = board.ID(base)
			if n > 1 {
				id = board.ID(fmt.Sprintf("%s-%d", base, n))
			}
			err = s.items.AddItem(ctx, board.Gabriel, board.Item{
				ID: id, Project: board.ID(body.Project), Title: board.Title(body.Title), Text: body.Text,
			})
			if err == nil {
				slog.Info("idée créée depuis la page", "carte", string(id))
			}
			if !errors.Is(err, board.ErrExists) {
				return err
			}
		}
		return err
	})
}

// projectAdd crée un projet : identifiant et titre, dépôt facultatif. Un identifiant pris est
// refusé (409), pas écrasé.
func (s *server) projectAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Repo  string `json:"repo"`
	}
	var id board.ID
	s.write(w, r, "nouveau projet", &id, &body, func(ctx context.Context) error {
		id = board.ID(body.ID)
		return s.items.AddProject(ctx, board.Gabriel, board.Project{ID: id, Title: board.Title(body.Title), Repo: body.Repo})
	})
}

// write refuse ce qu'un navigateur n'enverrait pas depuis la page (guard a déjà refusé une autre
// origine), lit le corps JSON dans body, écrit par fn, puis renvoie le tableau aux pages ouvertes
// sans attendre la sonde. *id est relu après fn, qui le donne à une nouvelle idée ou un nouveau
// projet.
func (s *server) write(w http.ResponseWriter, r *http.Request, what string, id *board.ID, body any, fn func(context.Context) error) {
	log := slog.With("geste", what, "id", string(*id))
	if r.Header.Get("Origin") == "" {
		log.Warn("écriture refusée : sans en-tête Origin")
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "écriture refusée : origine absente"})
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		log.Warn("écriture refusée : pas du JSON", "content_type", r.Header.Get("Content-Type"))
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "écriture refusée : corps JSON attendu"})
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxWriteBody))
	dec.DisallowUnknownFields()
	err := dec.Decode(body)
	if err == nil && dec.Decode(&struct{}{}) != io.EOF {
		err = errors.New("un seul objet JSON attendu")
	}
	if err != nil {
		code := http.StatusBadRequest
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			code = http.StatusRequestEntityTooLarge
		}
		log.Warn("écriture refusée : corps illisible", "statut", code, "err", err)
		msg := "corps illisible : " + err.Error()
		if code == http.StatusRequestEntityTooLarge {
			msg = fmt.Sprintf("trop long : %d Kio au plus", maxWriteBody>>10)
		}
		writeJSON(w, code, map[string]string{"error": msg})
		return
	}
	err = fn(r.Context())
	log = slog.With("geste", what, "id", string(*id))
	if err != nil {
		code := writeStatus(err)
		if code == http.StatusInternalServerError {
			log.Error("écriture en échec", "statut", code, "err", err)
		} else {
			log.Warn("écriture refusée par le domaine", "statut", code, "err", err)
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	log.Info("écriture depuis la page")
	s.boards.publish(readBoardEvent(r.Context(), s.board))
	w.WriteHeader(http.StatusNoContent)
}

func writeStatus(err error) int {
	switch {
	case errors.Is(err, board.ErrUnavailable):
		return http.StatusServiceUnavailable
	case errors.Is(err, board.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, board.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, board.ErrTransition), errors.Is(err, board.ErrExists), errors.Is(err, board.ErrClosed), errors.Is(err, board.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, board.ErrInvalid):
		return http.StatusBadRequest
	}
	// La base elle-même (occupée, E/S) : pas la faute de la requête.
	return http.StatusInternalServerError
}

// slug rend le titre en minuscules ASCII, mots joints par des tirets, accents français retirés,
// ß et ligatures décomposés ; « idee » quand il ne reste rien.
func slug(title string) string {
	const maxSlug = 60
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		s := string(r)
		if a, ok := unaccent[r]; ok {
			s = a
		}
		switch {
		case s[0] < unicode.MaxASCII && (unicode.IsLetter(rune(s[0])) || unicode.IsDigit(rune(s[0]))):
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteString(s)
			dash = false
		default:
			dash = true
		}
		if b.Len() >= maxSlug {
			break
		}
	}
	if b.Len() == 0 {
		return "idee"
	}
	// Une ligature décomposée peut dépasser la borne de deux lettres.
	return strings.TrimSuffix(b.String()[:min(b.Len(), maxSlug)], "-")
}

var unaccent = map[rune]string{
	'à': "a", 'â': "a", 'ä': "a", 'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'î': "i", 'ï': "i",
	'ô': "o", 'ö': "o", 'ù': "u", 'û': "u", 'ü': "u", 'ÿ': "y", 'ç': "c", 'œ': "oe", 'æ': "ae",
	'ß': "ss", 'ﬀ': "ff", 'ﬁ': "fi", 'ﬂ': "fl", 'ﬃ': "ffi", 'ﬄ': "ffl", 'ﬅ': "st", 'ﬆ': "st",
}
