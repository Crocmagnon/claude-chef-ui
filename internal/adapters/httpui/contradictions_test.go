package httpui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

type fakeForge map[string]board.PRState

func (f fakeForge) PRStates(context.Context, []string) map[string]board.PRState { return f }

const prURL = "https://github.com/o/r/pull/1"

func contradictionsBoard() *fakeBoard {
	return &fakeBoard{snap: board.Snapshot{
		Items: []board.Item{
			{ID: "arretee", State: board.ItemBuild, Assignee: "w", AssigneeID: "aaaaaaa1"},
			{ID: "fusionnee", State: board.ItemReview, Assignee: "v", AssigneeID: "bbbbbbb2", PRs: []string{prURL}},
			{ID: "calme", State: board.ItemReady},
		},
	}}
}

func TestContradictionsRoute(t *testing.T) {
	l := &fakeLister{sessions: []sessions.Session{
		{ID: "bbbbbbb2-1111-4111-8111-111111111111", ShortID: "bbbbbbb2", State: "working", Status: "busy"},
	}}
	h := New(t.Context(), Deps{Lister: l, Transcripts: &fakeTranscripts{}, Board: contradictionsBoard(),
		Forge: fakeForge{prURL: board.PRMerged}, Backlog: 300})
	rec := get(t, h, "/api/board/contradictions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d : %s", rec.Code, rec.Body)
	}
	var got map[string]map[string][]map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string][]map[string]string{"items": {
		"arretee":   {{"kind": "session-ended", "text": "session arrêtée"}},
		"fusionnee": {{"kind": "all-merged", "text": "fusionnée, à passer À tester"}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("réponse = %v, want %v", got, want)
	}
}

// Sans vue des sessions ni forge, rien n'est signalé : l'absence d'une session ne prouve rien.
func TestContradictionsRouteWithoutSessionsNorForge(t *testing.T) {
	h := New(t.Context(), Deps{Lister: &fakeLister{err: errors.New("claude a échoué")}, Transcripts: &fakeTranscripts{},
		Board: contradictionsBoard(), Backlog: 300})
	rec := get(t, h, "/api/board/contradictions", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"items\":{}}\n" {
		t.Errorf("code = %d, corps = %q", rec.Code, rec.Body)
	}
}

func TestContradictionsRouteBoardUnreadable(t *testing.T) {
	h := New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{},
		Board: &fakeBoard{err: errors.New("base absente")}, Backlog: 300})
	if rec := get(t, h, "/api/board/contradictions", nil); rec.Code != http.StatusBadGateway {
		t.Errorf("code = %d, want 502", rec.Code)
	}
}
