package board_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

const (
	validate = board.ItemValidate
	ready    = board.ItemReady
	design   = board.ItemDesign
	build    = board.ItemBuild
	review   = board.ItemReview
	trial    = board.ItemTrial
	done     = board.ItemDone
	dropped  = board.ItemDropped
)

// Les acteurs d'une carte assignée à worker-a.
const (
	gabriel  = board.Gabriel
	chef     = board.Chef
	assignee = "worker-a"
	other    = "worker-b"
)

var allStates = []board.ItemState{validate, ready, design, build, review, trial, done, dropped}

// allowed écrit la table des transitions du plan, indépendamment du code : (de, vers) → qui peut.
var allowed = map[[2]board.ItemState][]string{
	{validate, ready}:   {gabriel},
	{validate, dropped}: {gabriel},
	{ready, validate}:   {gabriel},
	{ready, design}:     {chef},
	{ready, build}:      {chef},
	{ready, dropped}:    {gabriel, chef},
	{design, build}:     {chef, assignee},
	{design, ready}:     {chef},
	{design, trial}:     {chef},
	{design, dropped}:   {gabriel},
	{build, review}:     {chef, assignee},
	{build, ready}:      {chef},
	{build, trial}:      {chef},
	{build, dropped}:    {gabriel},
	{review, build}:     {chef, assignee},
	{review, ready}:     {chef},
	{review, trial}:     {chef},
	{review, dropped}:   {gabriel},
	{trial, done}:       {gabriel},
	{trial, build}:      {gabriel, chef, assignee},
	{trial, dropped}:    {gabriel},
	{done, dropped}:     {gabriel},
}

// itemFixture : un projet p, deux sessions avec leur sessionId, un service.
type itemFixture struct {
	s *board.Service
	m *memStore
	c *clock
}

func newItems(t *testing.T) itemFixture {
	t.Helper()
	s, m, c := newService(t)
	ctx := context.Background()
	if err := s.SetProject(ctx, "p", board.ProjectPatch{Title: new(board.Title("Projet"))}); err != nil {
		t.Fatal(err)
	}
	for name, sid := range map[board.ID]sessions.ShortID{assignee: "aaaaaaaa", other: "bbbbbbbb", "worker-c": ""} {
		if err := s.SetSession(ctx, name, board.SessionPatch{SessionID: new(sid)}); err != nil {
			t.Fatal(err)
		}
	}
	return itemFixture{s, m, c}
}

// put pose une carte dans l'état st, sans passer par une commande.
func (f itemFixture) put(id string, st board.ItemState, with ...func(*board.Item)) board.Item {
	it := board.Item{ID: board.ID(id), Project: "p", Title: "Titre", State: st, Rank: 1,
		CreatedAt: t0, StateAt: t0, UpdatedAt: t0}
	if st == design || st == build || st == review || st == trial {
		it.Assignee, it.AssigneeID = assignee, "aaaaaaaa"
	}
	for _, w := range with {
		w(&it)
	}
	f.m.d.items[it.ID] = it
	return it
}

func (f itemFixture) item(id string) board.Item { return f.m.d.items[board.ID(id)] }

func TestMoveItemEveryTransitionForEveryActor(t *testing.T) {
	t.Parallel()
	for _, from := range allStates {
		for _, to := range allStates {
			for _, who := range []string{gabriel, chef, assignee, other} {
				t.Run(fmt.Sprintf("%s→%s par %s", from, to, who), func(t *testing.T) {
					t.Parallel()
					f := newItems(t)
					f.put("c", from)
					f.c.tick()
					opts := board.MoveOpts{Note: new("pourquoi")}
					if who == chef && (to == design || to == build) {
						opts.Assignee = assignee
					}
					err := f.s.MoveItem(context.Background(), "c", to, who, opts)
					rights, exists := allowed[[2]board.ItemState{from, to}]
					switch {
					case !exists:
						if !errors.Is(err, board.ErrTransition) {
							t.Fatalf("err = %v, want ErrTransition", err)
						}
					case !slices.Contains(rights, who):
						if !errors.Is(err, board.ErrForbidden) {
							t.Fatalf("err = %v, want ErrForbidden", err)
						}
						for _, r := range rights {
							// Le message dit qui peut.
							want := map[string]string{gabriel: "Gabriel", chef: "chef", assignee: "session assignée"}[r]
							if !strings.Contains(err.Error(), want) {
								t.Errorf("message %q ne dit pas qui peut (%s)", err, want)
							}
						}
					default:
						if err != nil {
							t.Fatal(err)
						}
						if got := f.item("c"); got.State != to || !got.StateAt.Equal(f.c.now) {
							t.Errorf("carte : %+v, want état %s à %v", got, to, f.c.now)
						}
						return
					}
					if got := f.item("c"); got.State != from || !got.StateAt.Equal(t0) {
						t.Errorf("carte refusée changée : %+v", got)
					}
				})
			}
		}
	}
}

func TestAddItem(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	for _, as := range []string{gabriel, chef, assignee} {
		if err := f.s.AddItem(ctx, as, board.Item{ID: board.ID("p-" + as), Project: "p", Title: "Une idée", Text: "Le détail\nsur deux lignes"}); err != nil {
			t.Fatalf("%s : %v", as, err)
		}
	}
	got := f.item("p-" + chef)
	if got.State != validate || got.Rank != 2 || !got.StateAt.Equal(t0) || !got.CreatedAt.Equal(t0) ||
		got.Text != "Le détail\nsur deux lignes" || got.Assignee != "" {
		t.Errorf("carte créée : %+v", got)
	}
	if a, g := f.item("p-"+assignee).Rank, f.item("p-"+gabriel).Rank; a != 1 || g != 3 {
		t.Errorf("la dernière créée en haut de la colonne : rangs %d et %d, want 1 et 3", a, g)
	}
	for _, st := range []board.ItemState{ready, done, build, "inconnu"} {
		err := f.s.AddItem(ctx, chef, board.Item{ID: "p-x", Project: "p", Title: "T", State: st})
		if err == nil || (st != "inconnu" && !errors.Is(err, board.ErrTransition)) {
			t.Errorf("état %s à la création : %v", st, err)
		}
	}
	if err := f.s.AddItem(ctx, chef, board.Item{ID: "p-x", Project: "p", Title: "T", State: validate}); err != nil {
		t.Errorf("--state validate : %v", err)
	}
	cases := map[string]struct {
		it   board.Item
		want error
	}{
		"projet inconnu": {board.Item{ID: "x1", Project: "nope", Title: "T"}, board.ErrNotFound},
		"id existant":    {board.Item{ID: "p-gabriel", Project: "p", Title: "T"}, board.ErrExists},
		"titre vide":     {board.Item{ID: "x2", Project: "p"}, nil},
		"titre 2 lignes": {board.Item{ID: "x3", Project: "p", Title: "a\nb"}, nil},
		"id avec /":      {board.Item{ID: "a/b", Project: "p", Title: "T"}, nil},
	}
	for name, c := range cases {
		err := f.s.AddItem(ctx, chef, c.it)
		if err == nil || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("%s : %v, want %v", name, err, c.want)
		}
	}
}

func TestAddItemIgnoresWhatOnlyImportMayWrite(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	err := f.s.AddItem(context.Background(), chef, board.Item{ID: "p-a", Project: "p", Title: "T",
		Assignee: assignee, PRs: []string{"https://x.test/1"}, Note: "n", Rank: 9})
	if err != nil {
		t.Fatal(err)
	}
	got := f.item("p-a")
	if got.Assignee != "" || got.PRs != nil || got.Note != "" || got.Rank != 1 {
		t.Errorf("carte : %+v", got)
	}
}

func TestAddItemGoesOnTopAndLeavesOtherColumnsAlone(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	if err := f.s.SetProject(ctx, "q", board.ProjectPatch{Title: new(board.Title("Autre"))}); err != nil {
		t.Fatal(err)
	}
	f.put("v1", validate, func(i *board.Item) { i.Rank = 3 })
	f.put("v2", validate, func(i *board.Item) { i.Rank = 7 })
	f.put("r1", ready, func(i *board.Item) { i.Rank = 1 })
	f.put("q1", validate, func(i *board.Item) { i.Project, i.Rank = "q", 1 })
	f.c.now = t0.Add(time.Hour)
	if err := f.s.AddItem(ctx, gabriel, board.Item{ID: "neuve", Project: "p", Title: "Neuve"}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int{"neuve": 1, "v1": 2, "v2": 3, "r1": 1, "q1": 1} {
		if got := f.item(id).Rank; got != want {
			t.Errorf("%s : rang %d, want %d", id, got, want)
		}
	}
	t1 := t0.Add(time.Hour)
	for id, want := range map[string]time.Time{"r1": t0, "q1": t0, "v1": t1, "v2": t1, "neuve": t1} {
		if got := f.item(id).UpdatedAt; !got.Equal(want) {
			t.Errorf("%s : UpdatedAt %v, want %v", id, got, want)
		}
	}
	if n := f.item("neuve"); !n.CreatedAt.Equal(t1) || !n.StateAt.Equal(t1) {
		t.Errorf("dates de la carte créée : %+v", n)
	}
	for _, refused := range []board.Item{{ID: "neuve", Project: "p", Title: "T"}, {ID: "x", Project: "nope", Title: "T"}} {
		if err := f.s.AddItem(ctx, gabriel, refused); err == nil {
			t.Fatalf("%s accepté", refused.ID)
		}
	}
	if a, b := f.item("neuve").Rank, f.item("v1").Rank; a != 1 || b != 2 {
		t.Errorf("colonne changée par un ajout refusé : rangs %d et %d", a, b)
	}
}

func TestMoveItemRankGoesToEndOfDestinationColumn(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("a", ready, func(i *board.Item) { i.Rank = 1 })
	f.put("b", ready, func(i *board.Item) { i.Rank = 4 })
	f.put("v", validate)
	if err := f.s.MoveItem(context.Background(), "v", ready, gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	if got := f.item("v").Rank; got != 5 {
		t.Errorf("rang = %d, want 5 (après le plus grand)", got)
	}
	// Une colonne d'un autre projet ne compte pas.
	if err := f.s.SetProject(context.Background(), "q", board.ProjectPatch{Title: new(board.Title("Autre"))}); err != nil {
		t.Fatal(err)
	}
	f.put("z", ready, func(i *board.Item) { i.Project, i.Rank = "q", 40 })
	f.put("w", validate)
	if err := f.s.MoveItem(context.Background(), "w", ready, gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	if got := f.item("w").Rank; got != 6 {
		t.Errorf("rang = %d, want 6", got)
	}
}

func TestMoveItemAssignee(t *testing.T) {
	ctx := context.Background()
	t.Run("copie le sessionId de la ligne", func(t *testing.T) {
		f := newItems(t)
		f.put("c", ready)
		if err := f.s.MoveItem(ctx, "c", build, chef, board.MoveOpts{Assignee: other}); err != nil {
			t.Fatal(err)
		}
		if got := f.item("c"); got.Assignee != other || got.AssigneeID != "bbbbbbbb" {
			t.Errorf("assigné : %q %q", got.Assignee, got.AssigneeID)
		}
	})
	t.Run("exigé quand la carte n'en a pas", func(t *testing.T) {
		f := newItems(t)
		f.put("c", ready)
		err := f.s.MoveItem(ctx, "c", design, chef, board.MoveOpts{})
		if !errors.Is(err, board.ErrTransition) || !strings.Contains(err.Error(), "--assignee") {
			t.Errorf("err = %v", err)
		}
		if f.item("c").State != ready {
			t.Error("carte déplacée malgré le refus")
		}
	})
	t.Run("renvoi d'une carte à tester sans assigné", func(t *testing.T) {
		f := newItems(t)
		f.put("c", trial, func(it *board.Item) { it.Assignee, it.AssigneeID = "", "" })
		err := f.s.MoveItem(ctx, "c", build, gabriel, board.MoveOpts{Note: new("à reprendre")})
		if !errors.Is(err, board.ErrTransition) {
			t.Errorf("err = %v, want ErrTransition", err)
		}
		if f.item("c").State != trial {
			t.Error("carte déplacée malgré le refus")
		}
	})
	t.Run("ligne absente ou sans sessionId", func(t *testing.T) {
		f := newItems(t)
		f.put("c", ready)
		if err := f.s.MoveItem(ctx, "c", design, chef, board.MoveOpts{Assignee: "fantome"}); !errors.Is(err, board.ErrNotFound) {
			t.Errorf("sans ligne : %v", err)
		}
		err := f.s.MoveItem(ctx, "c", design, chef, board.MoveOpts{Assignee: "worker-c"})
		if err == nil || !strings.Contains(err.Error(), "sessionId") {
			t.Errorf("sans sessionId : %v", err)
		}
	})
	t.Run("refusé à une autre session que le chef, ou hors design et build", func(t *testing.T) {
		f := newItems(t)
		f.put("c", design)
		if err := f.s.MoveItem(ctx, "c", build, assignee, board.MoveOpts{Assignee: other}); !errors.Is(err, board.ErrForbidden) {
			t.Errorf("par la session : %v", err)
		}
		if err := f.s.MoveItem(ctx, "c", ready, chef, board.MoveOpts{Assignee: other}); !errors.Is(err, board.ErrTransition) {
			t.Errorf("vers ready : %v", err)
		}
	})
	t.Run("ready et done le vident, trial le garde", func(t *testing.T) {
		f := newItems(t)
		f.put("a", review)
		f.put("b", trial)
		f.put("c", review)
		if err := f.s.MoveItem(ctx, "a", ready, chef, board.MoveOpts{}); err != nil {
			t.Fatal(err)
		}
		if err := f.s.MoveItem(ctx, "b", done, gabriel, board.MoveOpts{}); err != nil {
			t.Fatal(err)
		}
		if err := f.s.MoveItem(ctx, "c", trial, chef, board.MoveOpts{}); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"a", "b"} {
			if got := f.item(id); got.Assignee != "" || got.AssigneeID != "" {
				t.Errorf("%s garde %q %q", id, got.Assignee, got.AssigneeID)
			}
		}
		if got := f.item("c"); got.Assignee != assignee || got.AssigneeID != "aaaaaaaa" {
			t.Errorf("trial : %q %q", got.Assignee, got.AssigneeID)
		}
	})
	t.Run("un renvoi revient à la même session", func(t *testing.T) {
		f := newItems(t)
		f.put("c", trial)
		if err := f.s.MoveItem(ctx, "c", build, gabriel, board.MoveOpts{Note: new("le bouton ne répond pas")}); err != nil {
			t.Fatal(err)
		}
		if got := f.item("c"); got.Assignee != assignee || got.AssigneeID != "aaaaaaaa" || got.Note != "le bouton ne répond pas" {
			t.Errorf("carte renvoyée : %+v", got)
		}
	})
}

func TestMoveItemNote(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	f.put("c", trial)
	for _, note := range []*string{nil, new("")} {
		err := f.s.MoveItem(ctx, "c", build, gabriel, board.MoveOpts{Note: note})
		if !errors.Is(err, board.ErrTransition) || !strings.Contains(err.Error(), "--note") {
			t.Errorf("renvoi sans note (%v) : %v", note, err)
		}
	}
	if err := f.s.MoveItem(ctx, "c", build, gabriel, board.MoveOpts{Note: new("a\nb")}); err == nil {
		t.Error("note sur deux lignes acceptée")
	}
	f.put("d", validate, func(i *board.Item) { i.Note = "ancienne" })
	if err := f.s.MoveItem(ctx, "d", ready, gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	if got := f.item("d").Note; got != "ancienne" {
		t.Errorf("la note change sans --note : %q", got)
	}
	f.put("e", review)
	if err := f.s.MoveItem(ctx, "e", trial, chef, board.MoveOpts{Note: new("à essayer sur la page Backlog")}); err != nil {
		t.Fatal(err)
	}
	if got := f.item("e").Note; got != "à essayer sur la page Backlog" {
		t.Errorf("note du chef : %q", got)
	}
}

func TestMoveItemUnknownOrInvalid(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	if err := f.s.MoveItem(ctx, "nope", ready, chef, board.MoveOpts{}); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("carte inconnue : %v", err)
	}
	f.put("c", validate)
	// ErrInvalid sépare une donnée refusée d'une erreur de la base : la page en fait un 400.
	if err := f.s.MoveItem(ctx, "c", "fini", gabriel, board.MoveOpts{}); !errors.Is(err, board.ErrInvalid) || !strings.Contains(err.Error(), "valeurs") {
		t.Errorf("état inconnu : %v", err)
	}
	if err := f.s.MoveItem(ctx, "c", ready, "", board.MoveOpts{}); !errors.Is(err, board.ErrInvalid) {
		t.Errorf("acteur vide : %v", err)
	}
	if err := f.s.MoveItem(ctx, "c", "dropped", gabriel, board.MoveOpts{Note: new("a\nb")}); !errors.Is(err, board.ErrInvalid) {
		t.Errorf("note sur deux lignes : %v", err)
	}
	if err := f.s.RankItem(ctx, "c", gabriel, 0); !errors.Is(err, board.ErrInvalid) {
		t.Errorf("rang 0 : %v", err)
	}
	if err := f.s.AddItem(ctx, gabriel, board.Item{ID: "d", Project: "p"}); !errors.Is(err, board.ErrInvalid) {
		t.Errorf("idée sans titre : %v", err)
	}
}

func TestSetItem(t *testing.T) {
	ctx := context.Background()
	f := newItems(t)
	f.put("c", build)
	f.c.tick()
	if err := f.s.SetItem(ctx, "c", assignee, board.ItemPatch{Title: new(board.Title("Nouveau")), Text: new("Plan : docs/plans/x.md")}); err != nil {
		t.Fatal(err)
	}
	got := f.item("c")
	if got.Title != "Nouveau" || got.Text != "Plan : docs/plans/x.md" || !got.StateAt.Equal(t0) || !got.UpdatedAt.Equal(f.c.now) {
		t.Errorf("carte : %+v", got)
	}
	if err := f.s.SetItem(ctx, "c", assignee, board.ItemPatch{Title: new(board.Title(""))}); err == nil {
		t.Error("titre vide accepté")
	}

	t.Run("réassigne : chef seul, sans toucher StateAt, id recopié", func(t *testing.T) {
		if err := f.s.SetItem(ctx, "c", assignee, board.ItemPatch{Assignee: new(other)}); !errors.Is(err, board.ErrForbidden) {
			t.Errorf("par la session : %v", err)
		}
		if err := f.s.SetItem(ctx, "c", gabriel, board.ItemPatch{Assignee: new(other)}); !errors.Is(err, board.ErrForbidden) {
			t.Errorf("par Gabriel : %v", err)
		}
		if err := f.s.SetItem(ctx, "c", chef, board.ItemPatch{Assignee: new(other)}); err != nil {
			t.Fatal(err)
		}
		if got := f.item("c"); got.Assignee != other || got.AssigneeID != "bbbbbbbb" || !got.StateAt.Equal(t0) {
			t.Errorf("carte : %+v", got)
		}
		if err := f.s.SetItem(ctx, "c", chef, board.ItemPatch{Assignee: new("fantome")}); !errors.Is(err, board.ErrNotFound) {
			t.Errorf("sans ligne : %v", err)
		}
	})
	t.Run("refusé hors design, build et review", func(t *testing.T) {
		for _, st := range []board.ItemState{validate, ready, trial, done} {
			f.put("s-"+string(st), st)
			err := f.s.SetItem(ctx, board.ID("s-"+string(st)), chef, board.ItemPatch{Assignee: new(other)})
			if !errors.Is(err, board.ErrTransition) {
				t.Errorf("%s : %v", st, err)
			}
		}
		for _, st := range []board.ItemState{design, review} {
			f.put("s-"+string(st), st)
			if err := f.s.SetItem(ctx, board.ID("s-"+string(st)), chef, board.ItemPatch{Assignee: new(other)}); err != nil {
				t.Errorf("%s : %v", st, err)
			}
		}
	})
	t.Run("une carte écartée ne change plus", func(t *testing.T) {
		f.put("x", dropped)
		if err := f.s.SetItem(ctx, "x", chef, board.ItemPatch{Text: new("t")}); !errors.Is(err, board.ErrTransition) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestAddItemPR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	f.put("c", build)
	f.c.tick()
	for _, u := range []string{"https://github.com/o/r/pull/1", "https://stash.example.test/projects/P/repos/r/pull-requests/2", "https://github.com/o/r/pull/1"} {
		if err := f.s.AddItemPR(ctx, "c", u, assignee); err != nil {
			t.Fatal(err)
		}
	}
	got := f.item("c")
	if want := []string{"https://github.com/o/r/pull/1", "https://stash.example.test/projects/P/repos/r/pull-requests/2"}; !slices.Equal(got.PRs, want) {
		t.Errorf("PR : %v, want %v (dans l'ordre d'ajout, sans doublon)", got.PRs, want)
	}
	if !got.StateAt.Equal(t0) {
		t.Error("StateAt a bougé")
	}
	for _, bad := range []string{"", "pas une url", "ftp://x.test/1", "https:///x", "https://x.test/a b", "javascript:alert(1)"} {
		if err := f.s.AddItemPR(ctx, "c", bad, assignee); err == nil {
			t.Errorf("%q acceptée", bad)
		}
	}
	f.put("x", dropped)
	if err := f.s.AddItemPR(ctx, "x", "https://x.test/1", chef); !errors.Is(err, board.ErrTransition) {
		t.Errorf("carte écartée : %v", err)
	}
}

// « D'autres PR à venir » se pose et se lève par SetItem, et se lève de lui-même à l'ajout d'une PR.
func TestMorePRs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	f.put("c", build)
	f.c.tick()
	if err := f.s.SetItem(ctx, "c", assignee, board.ItemPatch{MorePRs: new(true)}); err != nil {
		t.Fatal(err)
	}
	if !f.item("c").MorePRs {
		t.Fatal("drapeau non posé")
	}
	if err := f.s.SetItem(ctx, "c", assignee, board.ItemPatch{Title: new(board.Title("T"))}); err != nil || !f.item("c").MorePRs {
		t.Errorf("un autre champ a levé le drapeau : %v", err)
	}
	if err := f.s.AddItemPR(ctx, "c", "https://github.com/o/r/pull/1", assignee); err != nil {
		t.Fatal(err)
	}
	if f.item("c").MorePRs {
		t.Error("l'ajout d'une PR n'a pas levé le drapeau")
	}
	if err := f.s.SetItem(ctx, "c", assignee, board.ItemPatch{MorePRs: new(true)}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.AddItemPR(ctx, "c", "https://github.com/o/r/pull/1", assignee); err != nil || !f.item("c").MorePRs {
		t.Errorf("une PR déjà listée a levé le drapeau : %v", err)
	}
	if err := f.s.SetItem(ctx, "c", assignee, board.ItemPatch{MorePRs: new(false)}); err != nil || f.item("c").MorePRs {
		t.Errorf("drapeau non levé : %v", err)
	}
}

// Une carte qui passe à tester, faite ou écartée n'attend plus de PR ; en relecture, le drapeau reste.
func TestMoveItemLowersMorePRsWhenFinished(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		from, to board.ItemState
		by       string
		wantFlag bool
	}{
		{build, review, assignee, true}, {review, build, assignee, true},
		{build, trial, chef, false}, {review, trial, chef, false},
		{build, dropped, gabriel, false}, {trial, done, gabriel, false}, {done, dropped, gabriel, false},
	} {
		f := newItems(t)
		f.put("c", tc.from, func(it *board.Item) { it.MorePRs = true })
		if err := f.s.MoveItem(ctx, "c", tc.to, tc.by, board.MoveOpts{}); err != nil {
			t.Fatalf("%s → %s : %v", tc.from, tc.to, err)
		}
		if got := f.item("c").MorePRs; got != tc.wantFlag {
			t.Errorf("%s → %s : MorePRs = %v, want %v", tc.from, tc.to, got, tc.wantFlag)
		}
	}
}

func TestRankItem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	for i, id := range []string{"a", "b", "c", "d"} {
		f.put(id, ready, func(it *board.Item) { it.Rank = (i + 1) * 10 })
	}
	f.put("autre-colonne", validate, func(it *board.Item) { it.Rank = 1 })
	f.c.tick()
	order := func() string {
		var ids []string
		for _, it := range f.m.d.items {
			if it.State == ready {
				ids = append(ids, fmt.Sprintf("%02d%s", it.Rank, it.ID))
			}
		}
		slices.Sort(ids)
		return strings.Join(ids, " ")
	}
	steps := []struct {
		id   string
		pos  int
		want string
	}{
		{"d", 1, "01d 02a 03b 04c"},
		{"d", 3, "01a 02b 03d 04c"},
		{"a", 99, "01b 02d 03c 04a"}, // hors borne : en fin
		{"b", 1, "01b 02d 03c 04a"},  // déjà là : rien ne change
	}
	for _, st := range steps {
		if err := f.s.RankItem(ctx, board.ID(st.id), chef, st.pos); err != nil {
			t.Fatal(err)
		}
		if got := order(); got != st.want {
			t.Fatalf("après %s → %d : %s, want %s", st.id, st.pos, got, st.want)
		}
	}
	for _, it := range f.m.d.items {
		if !it.StateAt.Equal(t0) {
			t.Errorf("%s : StateAt a bougé", it.ID)
		}
	}
	if got := f.item("autre-colonne"); got.Rank != 1 || !got.UpdatedAt.Equal(t0) {
		t.Errorf("une autre colonne a changé : %+v", got)
	}
	for _, pos := range []int{0, -1} {
		if err := f.s.RankItem(ctx, "a", chef, pos); err == nil {
			t.Errorf("rang %d accepté", pos)
		}
	}
	f.put("x", dropped)
	if err := f.s.RankItem(ctx, "x", chef, 1); !errors.Is(err, board.ErrTransition) {
		t.Errorf("carte écartée : %v", err)
	}
	if err := f.s.RankItem(ctx, "nope", chef, 1); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("carte inconnue : %v", err)
	}
}

func TestRemoveItem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	f.put("c", validate)
	for _, as := range []string{gabriel, assignee} {
		if err := f.s.RemoveItem(ctx, "c", as); !errors.Is(err, board.ErrForbidden) {
			t.Errorf("par %s : %v", as, err)
		}
	}
	if err := f.s.RemoveItem(ctx, "c", chef); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RemoveItem(ctx, "c", chef); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("deuxième retrait : %v", err)
	}
}

func TestRemoveProjectRefusesWhileItHasItems(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	f.put("c", validate)
	if err := f.s.RemoveProject(ctx, "p"); !errors.Is(err, board.ErrHasItems) {
		t.Fatalf("err = %v", err)
	}
	if err := f.s.RemoveItem(ctx, "c", chef); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RemoveProject(ctx, "p"); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RemoveProject(ctx, "p"); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("projet déjà retiré : %v", err)
	}
}

func TestSetSessionItem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	f.put("c", build)
	set := func(item string) error {
		return f.s.SetSession(ctx, assignee, board.SessionPatch{Item: new(board.ID(item))})
	}
	if err := set("nope"); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("carte inconnue : %v", err)
	}
	if err := set("a/b"); err == nil {
		t.Error("id invalide accepté")
	}
	if err := set("c"); err != nil {
		t.Fatal(err)
	}
	if got := f.m.d.sessions[assignee].Item; got != "c" {
		t.Errorf("item = %q", got)
	}
	// Une autre commande sur la ligne ne la touche pas ; un changement d'assigné non plus.
	if err := f.s.SetSession(ctx, assignee, board.SessionPatch{Now: new("travaille")}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetItem(ctx, "c", chef, board.ItemPatch{Assignee: new(other)}); err != nil {
		t.Fatal(err)
	}
	if got := f.m.d.sessions[assignee].Item; got != "c" {
		t.Errorf("item après autres écritures = %q", got)
	}
	if err := set(""); err != nil {
		t.Fatal(err)
	}
	if got := f.m.d.sessions[assignee].Item; got != "" {
		t.Errorf("item vidé = %q", got)
	}
}

func TestProgressCountsItems(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	for st, n := range map[board.ItemState]int{validate: 1, ready: 1, build: 2, done: 3, dropped: 4} {
		for i := range n {
			f.put(fmt.Sprintf("%s-%d", st, i), st)
		}
	}
	snap := func() (board.Snapshot, board.Project) {
		s, err := f.s.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range s.Projects {
			if p.ID == "p" {
				return s, p
			}
		}
		t.Fatal("projet p absent")
		return s, board.Project{}
	}
	s, p := snap()
	if d, total := s.Progress(p); d != 3 || total != 7 {
		t.Errorf("%d/%d, want 3/7 (écartées exclues)", d, total)
	}
	// Une carte d'un autre projet ne compte pas.
	if err := f.s.SetProject(ctx, "q", board.ProjectPatch{Title: new(board.Title("Q"))}); err != nil {
		t.Fatal(err)
	}
	s, _ = snap()
	if d, total := s.Progress(board.Project{ID: "q"}); d != 0 || total != 0 {
		t.Errorf("projet sans rien : %d/%d", d, total)
	}
}

func importSnap(items ...board.Item) board.Snapshot { return board.Snapshot{Items: items} }

func TestImportItemsIntoNonEmptyBase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	f.c.tick()
	stateAt := t0.Add(-48 * time.Hour)
	err := f.s.Import(ctx, importSnap(
		board.Item{ID: "i-done", Project: "p", Title: "Faite", State: done, StateAt: stateAt, CreatedAt: stateAt.Add(-time.Hour)},
		board.Item{ID: "i-ready", Project: "p", Title: "Prête", State: ready},
		board.Item{ID: "i-ready2", Project: "p", Title: "Prête aussi", State: ready},
		board.Item{ID: "i-build", Project: "p", Title: "En cours", State: build, Assignee: assignee, PRs: []string{"https://x.test/1"}, Note: "n"},
		board.Item{ID: "i-ranked", Project: "p", Title: "Rang donné", State: validate, Rank: 7},
		board.Item{ID: "i-after", Project: "p", Title: "Après", State: validate},
	))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.item("i-done"); got.State != done || !got.StateAt.Equal(stateAt) || !got.CreatedAt.Equal(stateAt.Add(-time.Hour)) || !got.UpdatedAt.Equal(f.c.now) {
		t.Errorf("faite : %+v (StateAt du fichier gardé, UpdatedAt maintenant)", got)
	}
	if got := f.item("i-ready"); !got.StateAt.Equal(got.CreatedAt) || !got.CreatedAt.Equal(f.c.now) {
		t.Errorf("dates absentes : %+v, want maintenant", got)
	}
	if a, b := f.item("i-ready").Rank, f.item("i-ready2").Rank; a != 1 || b != 2 {
		t.Errorf("rangs absents : %d, %d, want 1, 2 (ordre du fichier)", a, b)
	}
	if got := f.item("i-build"); got.AssigneeID != "aaaaaaaa" || got.State != build || !slices.Equal(got.PRs, []string{"https://x.test/1"}) {
		t.Errorf("en cours : %+v", got)
	}
	if got := f.item("i-ranked").Rank; got != 7 {
		t.Errorf("rang donné : %d", got)
	}
	if got := f.item("i-after").Rank; got != 8 {
		t.Errorf("rang après un rang donné : %d, want 8", got)
	}
	if err := f.s.Import(ctx, importSnap(board.Item{ID: "i-ready", Project: "p", Title: "Doublon", State: ready})); !errors.Is(err, board.ErrExists) {
		t.Errorf("id existant : %v", err)
	}
	if got := f.item("i-ready"); got.Title != "Prête" {
		t.Errorf("la carte existante a été remplacée : %+v", got)
	}
}

func TestImportItemsIsAllOrNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	err := f.s.Import(ctx, importSnap(
		board.Item{ID: "i-ok", Project: "p", Title: "Bonne", State: ready},
		board.Item{ID: "i-orphan", Project: "nope", Title: "Sans projet", State: ready},
	))
	if !errors.Is(err, board.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if _, ok := f.m.d.items["i-ok"]; ok {
		t.Error("une carte écrite malgré l'échec")
	}
	err = f.s.Import(ctx, importSnap(
		board.Item{ID: "i-same", Project: "p", Title: "A", State: ready},
		board.Item{ID: "i-same", Project: "p", Title: "B", State: ready},
	))
	if !errors.Is(err, board.ErrExists) {
		t.Errorf("deux fois le même id : %v", err)
	}
	if len(f.m.d.items) != 0 {
		t.Error("cartes écrites malgré l'échec")
	}
}

func TestImportItemsValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	future := t0.Add(time.Hour)
	cases := map[string]board.Item{
		"état inconnu":               {ID: "a", Project: "p", Title: "T", State: "fini"},
		"titre vide":                 {ID: "b", Project: "p", State: ready},
		"en cours sans assigné":      {ID: "c", Project: "p", Title: "T", State: build},
		"à valider avec assigné":     {ID: "d", Project: "p", Title: "T", State: validate, Assignee: assignee},
		"faite avec assigné":         {ID: "e", Project: "p", Title: "T", State: done, Assignee: assignee},
		"assigné sans ligne":         {ID: "f", Project: "p", Title: "T", State: build, Assignee: "fantome"},
		"assigné sans sessionId":     {ID: "g", Project: "p", Title: "T", State: build, Assignee: "worker-c"},
		"PR invalide":                {ID: "h", Project: "p", Title: "T", State: ready, PRs: []string{"x"}},
		"PR en double":               {ID: "i", Project: "p", Title: "T", State: ready, PRs: []string{"https://x.test/1", "https://x.test/1"}},
		"note sur deux lignes":       {ID: "j", Project: "p", Title: "T", State: ready, Note: "a\nb"},
		"rang négatif":               {ID: "k", Project: "p", Title: "T", State: ready, Rank: -1},
		"stateAt dans le futur":      {ID: "l", Project: "p", Title: "T", State: ready, StateAt: future},
		"createdAt dans le futur":    {ID: "m", Project: "p", Title: "T", State: ready, CreatedAt: future},
		"updatedAt dans le futur":    {ID: "o", Project: "p", Title: "T", State: ready, UpdatedAt: future},
		"identifiant avec une barre": {ID: "a/b", Project: "p", Title: "T", State: ready},
		"projet avec une barre":      {ID: "n", Project: "a/b", Title: "T", State: ready},
		"attente sur deux lignes":    {ID: "q", Project: "p", Title: "T", State: ready, Waiting: "a\nb"},
		"échéance invalide":          {ID: "r", Project: "p", Title: "T", State: ready, Due: "7/12"},
		"demande sur deux lignes":    {ID: "s", Project: "p", Title: "T", State: ready, Requested: "a\nb"},
	}
	for name, it := range cases {
		if err := f.s.Import(ctx, importSnap(it)); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
	if len(f.m.d.items) != 0 {
		t.Errorf("cartes écrites : %v", f.m.d.items)
	}
	if err := f.s.Import(ctx, importSnap(board.Item{ID: "t", Project: "p", Title: "T", State: trial})); err == nil {
		t.Error("trial sans assigné accepté : un renvoi n'aurait personne à qui revenir")
	}
	if err := f.s.Import(ctx, importSnap(board.Item{ID: "t", Project: "p", Title: "T", State: trial, Assignee: assignee})); err != nil {
		t.Errorf("trial assigné : %v", err)
	}
}

func TestImportWithOtherCollectionsStillNeedsEmptyBase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	snap := importSnap(board.Item{ID: "i", Project: "p", Title: "T", State: ready})
	snap.Notes = []board.Note{{ID: "n", Title: "Note"}}
	if err := f.s.Import(ctx, snap); !errors.Is(err, board.ErrNotEmpty) {
		t.Errorf("err = %v, want ErrNotEmpty", err)
	}
	// Dans une base neuve, un import complet verse ses projets, ses lignes puis ses cartes.
	fresh, _, _ := newService(t)
	full := board.Snapshot{
		Projects: []board.Project{{ID: "p", Title: "P"}},
		Sessions: []board.SessionLine{{Name: assignee, SessionID: "aaaaaaaa"}},
		Items:    []board.Item{{ID: "i", Project: "p", Title: "T", State: review, Assignee: assignee}},
	}
	if err := fresh.Import(ctx, full); err != nil {
		t.Fatal(err)
	}
	s, err := fresh.Snapshot(ctx)
	if err != nil || len(s.Items) != 1 || s.Items[0].AssigneeID != "aaaaaaaa" {
		t.Errorf("après import : %+v, %v", s.Items, err)
	}
	// Un export sans carte ne gagne pas la dérogation des cartes seules.
	if err := f.s.Import(ctx, board.Snapshot{}); !errors.Is(err, board.ErrNotEmpty) {
		t.Errorf("export vide dans une base remplie : %v, want ErrNotEmpty", err)
	}
}

func TestItemWaitingAndDue(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	if err := f.s.AddItem(ctx, chef, board.Item{ID: "p-a", Project: "p", Title: "T",
		Waiting: "la réception de la X4 Pro", Due: "2026-12-07"}); err != nil {
		t.Fatal(err)
	}
	if got := f.item("p-a"); got.Waiting != "la réception de la X4 Pro" || got.Due != "2026-12-07" {
		t.Errorf("à la création : %+v", got)
	}
	if got := f.item("p-a"); !got.WaitingAt.Equal(t0) || !got.IsNew() {
		t.Errorf("une carte née en attente date son attente et est nouvelle : %+v", got)
	}
	for name, it := range map[string]board.Item{
		"attente sur deux lignes": {ID: "p-b", Project: "p", Title: "T", Waiting: "a\nb"},
		"échéance invalide":       {ID: "p-c", Project: "p", Title: "T", Due: "7/12"},
	} {
		if err := f.s.AddItem(ctx, chef, it); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}

	f.put("c", build)
	f.c.tick()
	if err := f.s.SetItem(ctx, "c", assignee, board.ItemPatch{Waiting: new(board.Line("un retour de Gabriel")),
		Due: new(board.Due("2026-12-10"))}); err != nil {
		t.Fatal(err)
	}
	got := f.item("c")
	if got.Waiting != "un retour de Gabriel" || got.Due != "2026-12-10" || !got.StateAt.Equal(t0) ||
		!got.UpdatedAt.Equal(f.c.now) {
		t.Errorf("après set : %+v", got)
	}
	if err := f.s.SetItem(ctx, "c", chef, board.ItemPatch{Waiting: new(board.Line("")), Due: new(board.Due(""))}); err != nil {
		t.Fatal(err)
	}
	if got := f.item("c"); got.Waiting != "" || got.Due != "" {
		t.Errorf("vidés : %+v", got)
	}
	// Une attente blanche est une attente levée : la carte ne resterait pas bloquée par un texte vide.
	if err := f.s.SetItem(ctx, "c", chef, board.ItemPatch{Waiting: new(board.Line("  "))}); err != nil {
		t.Fatal(err)
	}
	if got := f.item("c"); got.Waiting != "" {
		t.Errorf("attente blanche gardée : %q", got.Waiting)
	}
	if err := f.s.SetItem(ctx, "c", chef, board.ItemPatch{Waiting: new(board.Line("  la X4 Pro "))}); err != nil {
		t.Fatal(err)
	}
	if got := f.item("c"); got.Waiting != "la X4 Pro" {
		t.Errorf("attente non rognée : %q", got.Waiting)
	}
	if err := f.s.AddItem(ctx, chef, board.Item{ID: "p-blanc", Project: "p", Title: "T", Waiting: " \t"}); err != nil {
		t.Fatal(err)
	}
	if got := f.item("p-blanc"); got.Waiting != "" {
		t.Errorf("attente blanche à la création : %q", got.Waiting)
	}
	if err := f.s.SetItem(ctx, "c", chef, board.ItemPatch{Due: new(board.Due("demain"))}); err == nil {
		t.Error("échéance invalide acceptée")
	}
	if err := f.s.SetItem(ctx, "c", chef, board.ItemPatch{Waiting: new(board.Line("a\nb"))}); err == nil {
		t.Error("attente sur deux lignes acceptée")
	}
}

// Dans une colonne : les cartes à lancer avant celles en attente, et dans chaque groupe les datées
// d'abord, par échéance, puis les autres par rang.
func TestCompareItemsInColumn(t *testing.T) {
	t.Parallel()
	items := []board.Item{
		{ID: "w-rank1", Rank: 1, Waiting: "x"},
		{ID: "w-due", Rank: 5, Waiting: "x", Due: "2026-12-20"},
		{ID: "rank2", Rank: 2},
		{ID: "due-late", Rank: 3, Due: "2026-12-10"},
		{ID: "rank1", Rank: 1},
		{ID: "due-soon", Rank: 4, Due: "2026-12-07"},
	}
	slices.SortStableFunc(items, board.CompareItemsInColumn)
	var got []string
	for _, it := range items {
		got = append(got, string(it.ID))
	}
	want := []string{"due-soon", "due-late", "rank1", "rank2", "w-due", "w-rank1"}
	if !slices.Equal(got, want) {
		t.Errorf("ordre : %v, want %v", got, want)
	}
}

// Une carte en attente ne se lance pas : le chef lève l'attente d'abord.
func TestMoveItemRefusesLaunchingWaitingCard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, to := range []board.ItemState{design, build} {
		f := newItems(t)
		f.put("w", ready, func(i *board.Item) { i.Waiting = "la X4 Pro" })
		err := f.s.MoveItem(ctx, "w", to, chef, board.MoveOpts{Assignee: other})
		if !errors.Is(err, board.ErrTransition) || !strings.Contains(err.Error(), "--waiting") {
			t.Errorf("vers %s : %v", to, err)
		}
		if got := f.item("w"); got.State != ready {
			t.Errorf("vers %s : carte déplacée : %+v", to, got)
		}
	}
	f := newItems(t)
	f.put("w", ready, func(i *board.Item) { i.Waiting = "la X4 Pro" })
	if err := f.s.MoveItem(ctx, "w", validate, gabriel, board.MoveOpts{}); err != nil {
		t.Errorf("reprise d'une carte en attente : %v", err)
	}
	f.put("d", ready, func(i *board.Item) { i.Due = "2026-12-07" })
	if err := f.s.MoveItem(ctx, "d", build, chef, board.MoveOpts{Assignee: other}); err != nil {
		t.Errorf("une échéance seule ne bloque pas : %v", err)
	}
	// Une carte déjà lancée garde ses allers-retours malgré une attente posée en route.
	waits := func(i *board.Item) { i.Waiting = "la PR amont" }
	f.put("r", review, waits)
	if err := f.s.MoveItem(ctx, "r", build, assignee, board.MoveOpts{}); err != nil {
		t.Errorf("review → build en attente : %v", err)
	}
	f.put("g", design, waits)
	if err := f.s.MoveItem(ctx, "g", build, assignee, board.MoveOpts{}); err != nil {
		t.Errorf("design → build en attente : %v", err)
	}
	f.put("t", trial, waits)
	if err := f.s.MoveItem(ctx, "t", build, gabriel, board.MoveOpts{Note: new("ne marche pas")}); err != nil {
		t.Errorf("renvoi trial → build en attente : %v", err)
	}
}

// CompareItems : par projet, puis dans l'ordre des colonnes, puis comme dans une colonne.
func TestCompareItems(t *testing.T) {
	t.Parallel()
	items := []board.Item{
		{ID: "q-ready", Project: "q", State: ready},
		{ID: "p-done-due", Project: "p", State: done, Due: "2026-12-01"},
		{ID: "p-build-wait", Project: "p", State: build, Waiting: "x"},
		{ID: "p-ready-2", Project: "p", State: ready, Rank: 2},
		{ID: "p-validate", Project: "p", State: validate},
		{ID: "p-ready-1", Project: "p", State: ready, Rank: 1},
	}
	slices.SortStableFunc(items, board.CompareItems)
	var got []string
	for _, it := range items {
		got = append(got, string(it.ID))
	}
	want := []string{"p-validate", "p-ready-1", "p-ready-2", "p-build-wait", "p-done-due", "q-ready"}
	if !slices.Equal(got, want) {
		t.Errorf("ordre : %v, want %v", got, want)
	}
}

func pausedItems(t *testing.T, level board.PauseLevel) itemFixture {
	t.Helper()
	f := newItems(t)
	if err := f.s.SetPause(context.Background(), board.Gabriel, level); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestMoveItemRefusedDuringPause(t *testing.T) {
	t.Parallel()
	for level, label := range map[board.PauseLevel]string{board.PauseStart: "pause démarrage", board.PauseFull: "pause complète"} {
		for _, to := range []board.ItemState{design, build} {
			t.Run(fmt.Sprintf("%s→%s", level, to), func(t *testing.T) {
				t.Parallel()
				f := pausedItems(t, level)
				f.put("c", ready)
				err := f.s.MoveItem(context.Background(), "c", to, chef, board.MoveOpts{Assignee: assignee})
				if !errors.Is(err, board.ErrTransition) || !strings.Contains(err.Error(), label) ||
					!strings.Contains(err.Error(), "chef-board chef set --resume") {
					t.Fatalf("err = %v", err)
				}
				if got := f.item("c"); got.State != ready || got.Assignee != "" {
					t.Fatalf("carte changée : %+v", got)
				}
			})
		}
	}
}

func TestMoveItemDuringPauseOtherMovesAllowed(t *testing.T) {
	t.Parallel()
	f := pausedItems(t, board.PauseFull)
	ctx := context.Background()
	f.put("v", validate)
	f.put("d", design)
	f.put("b", build)
	f.put("r1", ready)
	f.put("r2", ready)
	for _, m := range []struct {
		id string
		to board.ItemState
		as string
	}{{"v", ready, gabriel}, {"d", build, chef}, {"b", review, assignee}, {"r1", validate, gabriel}, {"r2", dropped, chef}} {
		if err := f.s.MoveItem(ctx, board.ID(m.id), m.to, m.as, board.MoveOpts{}); err != nil {
			t.Errorf("%s → %s : %v", m.id, m.to, err)
		}
	}
	if err := f.s.SetItem(ctx, "b", chef, board.ItemPatch{Assignee: new(other)}); err != nil {
		t.Errorf("item set --assignee : %v", err)
	}
}

func TestMoveItemNoChefRowNotPaused(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", ready)
	if f.m.d.chef != nil {
		t.Fatal("la base de l'essai a une ligne chef")
	}
	if err := f.s.MoveItem(context.Background(), "c", build, chef, board.MoveOpts{Assignee: assignee}); err != nil {
		t.Fatal(err)
	}
}
