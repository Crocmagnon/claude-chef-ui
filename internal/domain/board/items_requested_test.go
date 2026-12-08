package board_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestAddItemRequestedBornReady(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	const mention = "demandée dans le chat le 6/12 par Gabriel"
	if err := f.s.AddItem(ctx, chef, board.Item{ID: "p-a", Project: "p", Title: "T", Requested: board.Line(" " + mention + " ")}); err != nil {
		t.Fatal(err)
	}
	got := f.item("p-a")
	if got.State != ready || got.Requested != mention || got.Rank != 1 || !got.StateAt.Equal(t0) || got.Assignee != "" {
		t.Errorf("carte créée sur demande : %+v", got)
	}
	// L'état prêt écrit explicitement vaut l'état par défaut de la demande.
	if err := f.s.AddItem(ctx, chef, board.Item{ID: "p-b", Project: "p", Title: "T", Requested: mention, State: ready}); err != nil {
		t.Fatal(err)
	}
	if a, b := f.item("p-a").Rank, f.item("p-b").Rank; a != 2 || b != 1 {
		t.Errorf("rangs dans Prêt : %d et %d, want 2 et 1", a, b)
	}
}

func TestAddItemRequestedIsRefused(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	const mention = "demandée dans le chat le 6/12"
	for _, as := range []string{gabriel, assignee} {
		err := f.s.AddItem(ctx, as, board.Item{ID: "p-a", Project: "p", Title: "T", Requested: mention})
		if !errors.Is(err, board.ErrForbidden) {
			t.Errorf("%s : %v, want ErrForbidden", as, err)
		}
	}
	for name, it := range map[string]board.Item{
		"à valider avec mention":  {ID: "p-b", Project: "p", Title: "T", Requested: mention, State: validate},
		"autre état avec mention": {ID: "p-c", Project: "p", Title: "T", Requested: mention, State: build},
		"mention sur deux lignes": {ID: "p-d", Project: "p", Title: "T", Requested: "a\nb"},
		"prêt sans mention":       {ID: "p-e", Project: "p", Title: "T", State: ready},
		"mention blanche":         {ID: "p-f", Project: "p", Title: "T", Requested: " \t", State: ready},
	} {
		if err := f.s.AddItem(ctx, chef, it); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
	err := f.s.AddItem(ctx, chef, board.Item{ID: "p-g", Project: "p", Title: "T", Requested: mention, State: validate})
	if err == nil || !strings.Contains(err.Error(), "sans --state, ou --state ready") {
		t.Errorf("--requested avec --state validate : %v, want un message qui dit quoi faire", err)
	}
	for _, id := range []string{"p-a", "p-b", "p-c", "p-d", "p-e", "p-f"} {
		if _, found := f.m.d.items[board.ID(id)]; found {
			t.Errorf("carte %s créée malgré le refus", id)
		}
	}
}

// « Reprendre » renvoie la carte à valider ; la mention de la demande reste.
func TestRequestedSurvivesReprendre(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	if err := f.s.AddItem(ctx, chef, board.Item{ID: "p-a", Project: "p", Title: "T", Requested: "demandée dans le chat"}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.MoveItem(ctx, "p-a", validate, gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	if got := f.item("p-a"); got.State != validate || got.Requested != "demandée dans le chat" {
		t.Errorf("après Reprendre : %+v", got)
	}
}
