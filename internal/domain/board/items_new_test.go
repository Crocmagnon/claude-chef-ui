package board_test

import (
	"context"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestAddItemByChefOrSessionIsNew(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	// Une création au milieu d'une seconde compte à la seconde, comme l'état et l'attente.
	f.c.now = t0.Add(1500 * time.Millisecond)
	cases := []struct {
		as string
		it board.Item
	}{
		{chef, board.Item{ID: "p-chef", Project: "p", Title: "T"}},
		{assignee, board.Item{ID: "p-session", Project: "p", Title: "T"}},
		{chef, board.Item{ID: "p-pret", Project: "p", Title: "T", Requested: "demandée dans le chat"}},
	}
	for _, c := range cases {
		if err := f.s.AddItem(ctx, c.as, c.it); err != nil {
			t.Fatal(err)
		}
		got := f.item(string(c.it.ID))
		if string(got.CreatedBy) != c.as || !got.IsNew() || !got.NewAt().Equal(t0.Add(time.Second)) {
			t.Errorf("%s par %s : auteur %q, nouvelle %v, NewAt %v", c.it.ID, c.as, got.CreatedBy, got.IsNew(), got.NewAt())
		}
	}
}

func TestAddItemByGabrielIsNotNew(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	f.c.now = t0.Add(1500 * time.Millisecond)
	for _, it := range []board.Item{
		{ID: "p-a", Project: "p", Title: "T"},
		{ID: "p-b", Project: "p", Title: "T", Waiting: "la CI"},
	} {
		if err := f.s.AddItem(ctx, gabriel, it); err != nil {
			t.Fatal(err)
		}
		if got := f.item(string(it.ID)); got.CreatedBy != gabriel || got.IsNew() {
			t.Errorf("%s : auteur %q, nouvelle %v", it.ID, got.CreatedBy, got.IsNew())
		}
	}
}

func TestEmptyCreatedByIsNotNew(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	if got := f.put("c", validate); got.IsNew() || !got.NewAt().IsZero() {
		t.Errorf("carte sans auteur : nouvelle %v, NewAt %v", got.IsNew(), got.NewAt())
	}
}

func TestMarkItemReadClearsCreationNew(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	f.c.now = t0.Add(1500 * time.Millisecond)
	if err := f.s.AddItem(ctx, chef, board.Item{ID: "p-a", Project: "p", Title: "T"}); err != nil {
		t.Fatal(err)
	}
	f.c.tick()
	if err := f.s.MarkItemRead(ctx, "p-a", gabriel, f.item("p-a").NewAt()); err != nil {
		t.Fatal(err)
	}
	if f.item("p-a").IsNew() {
		t.Error("lue, la carte reste nouvelle")
	}
}

func TestGabrielMoveMarksRead(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	if err := f.s.AddItem(ctx, chef, board.Item{ID: "p-a", Project: "p", Title: "T"}); err != nil {
		t.Fatal(err)
	}
	f.put("p-t", trial, func(it *board.Item) {
		it.Status, it.StatusAt, it.StatusBy = "à essayer", t0, assignee
	})
	f.c.tick()
	if err := f.s.MoveItem(ctx, "p-a", ready, gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.MoveItem(ctx, "p-t", done, gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"p-a", "p-t"} {
		if f.item(id).IsNew() {
			t.Errorf("%s : déplacée par Gabriel, elle reste nouvelle", id)
		}
	}
}

func TestChefMoveKeepsNew(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	if err := f.s.AddItem(ctx, chef, board.Item{ID: "p-a", Project: "p", Title: "T", Requested: "demandée dans le chat"}); err != nil {
		t.Fatal(err)
	}
	f.c.tick()
	if err := f.s.MoveItem(ctx, "p-a", build, chef, board.MoveOpts{Assignee: assignee}); err != nil {
		t.Fatal(err)
	}
	if !f.item("p-a").IsNew() {
		t.Error("déplacée par le chef, la carte n'est plus nouvelle")
	}
}
