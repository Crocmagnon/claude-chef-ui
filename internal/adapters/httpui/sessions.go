package httpui

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// entryJSON : une session rattachée à sa ligne du tableau, avec son état (board.Entry). Key vaut
// l'UUID de la session, sinon « line: » et le nom de la ligne (une ligne sans session).
type entryJSON struct {
	Key       string `json:"key"`
	SessionID string `json:"sessionId,omitempty"`
	Line      string `json:"line,omitempty"`
	State     string `json:"state"`
	LineSays  string `json:"lineSays,omitempty"`
}

// itemJoinJSON : l'assignée et les relecteurs d'une carte, par la clé de leur entrée.
type itemJoinJSON struct {
	Assignee  string   `json:"assignee,omitempty"`
	Reviewers []string `json:"reviewers,omitempty"`
}

// sessionsJSON : la réponse de GET /api/sessions. Error et StaleSince n'apparaissent que quand
// claude agents a échoué ; StaleSince seulement si une vue réussie existe (Sessions est alors cette
// vue, Known vrai).
type sessionsJSON struct {
	Known      bool                    `json:"known"`
	Error      string                  `json:"error,omitempty"`
	StaleSince string                  `json:"staleSince,omitempty"`
	Sessions   []sessionJSON           `json:"sessions"`
	Chef       *entryJSON              `json:"chef"`
	Live       []entryJSON             `json:"live"`
	Ended      []entryJSON             `json:"ended"`
	Items      map[string]itemJoinJSON `json:"items"`
}

func entryKey(e board.Entry) string {
	if e.Session != nil {
		return string(e.Session.ID)
	}
	return "line:" + string(e.Line.Name)
}

func toEntryJSON(e board.Entry) entryJSON {
	out := entryJSON{Key: entryKey(e), State: string(e.State), LineSays: string(e.LineSays)}
	if e.Session != nil {
		out.SessionID = string(e.Session.ID)
	}
	if e.Line != nil {
		out.Line = string(e.Line.Name)
	}
	return out
}

func toEntriesJSON(es []board.Entry) []entryJSON {
	out := make([]entryJSON, 0, len(es))
	for _, e := range es {
		out = append(out, toEntryJSON(e))
	}
	return out
}

// listView lit claude agents. Un échec rend la dernière vue réussie, périmée, avec l'erreur et
// l'heure de sa lecture ; sans vue réussie, la vue est inconnue. Le serveur journalise une fois la
// vue périmée servie, et une fois son retour.
func (s *server) listView(ctx context.Context) (view board.SessionView, errMsg string, staleSince time.Time) {
	list, err := s.lister.List(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.lastView, s.lastViewAt = slices.Clone(list), time.Now()
		if s.servingStale {
			s.servingStale = false
			slog.Info("liste des sessions : vue de nouveau à jour")
		}
		return board.SessionView{Known: true, Sessions: list}, "", time.Time{}
	}
	// Le Lister journalise lui-même ses échecs, seulement aux changements d'état.
	if s.lastViewAt.IsZero() {
		return board.SessionView{}, err.Error(), time.Time{}
	}
	if !s.servingStale && ctx.Err() == nil {
		s.servingStale = true
		slog.Warn("liste des sessions : vue périmée servie", "lue", s.lastViewAt, "âge", time.Since(s.lastViewAt).Round(time.Second))
	}
	return board.SessionView{Known: true, Sessions: slices.Clone(s.lastView)}, err.Error(), s.lastViewAt
}

func (s *server) sessions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var snap board.Snapshot
	if s.board != nil {
		var err error
		if snap, err = s.board.Read(ctx); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
	}
	view, errMsg, staleSince := s.listView(ctx)
	list := slices.Clone(view.Sessions)
	sessions.Sort(list)
	out := sessionsJSON{Known: view.Known, Error: errMsg, Sessions: make([]sessionJSON, 0, len(list))}
	if !staleSince.IsZero() {
		out.StaleSince = staleSince.UTC().Format(time.RFC3339)
	}
	failed := map[sessions.SessionID]bool{}
	for _, x := range list {
		out.Sessions = append(out.Sessions, sessionJSON{
			SessionID:  string(x.ID),
			ShortID:    string(x.ShortID),
			Name:       x.Name,
			Cwd:        x.Cwd,
			Kind:       string(x.Kind),
			State:      x.State,
			Status:     string(x.Status),
			WaitingFor: x.WaitingFor,
			StartedAt:  x.StartedAt.Format(time.RFC3339),
			Live:       x.Live(),
			Terminal:   s.term != nil && x.Background() && x.Live() && x.ShortID != "",
			Subagents:  s.runningSubagents(ctx, x, failed),
		})
	}
	// Un client parti n'a rien appris de l'état des sous-agents : l'état précédent reste.
	if ctx.Err() == nil {
		s.mu.Lock()
		s.subagentsFailed = failed
		s.mu.Unlock()
	}

	j := board.Join(snap, view, s.chefName)
	if j.Chef != nil {
		c := toEntryJSON(*j.Chef)
		out.Chef = &c
	}
	out.Live, out.Ended = toEntriesJSON(j.Live), toEntriesJSON(j.Ended)
	out.Items = map[string]itemJoinJSON{}
	for _, it := range snap.Items {
		if it.State == board.ItemDropped {
			continue
		}
		var ij itemJoinJSON
		if e, ok := j.Assignee(it); ok {
			ij.Assignee = entryKey(e)
		}
		for _, e := range j.Reviewers(it) {
			ij.Reviewers = append(ij.Reviewers, entryKey(e))
		}
		if ij.Assignee != "" || len(ij.Reviewers) > 0 {
			out.Items[string(it.ID)] = ij
		}
	}
	writeJSON(w, http.StatusOK, out)
}
