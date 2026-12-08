package board_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// noteFields : les trois champs qui décrivent la note en place.
type noteFields struct {
	by       string
	at       time.Time
	sendback bool
}

func noteOf(it board.Item) noteFields { return noteFields{it.NoteBy, it.NoteAt, it.NoteSendback} }

func TestMoveItemSendbackNoteFields(t *testing.T) {
	t.Parallel()
	for _, who := range []string{gabriel, chef, assignee} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			f := newItems(t)
			f.put("c", trial)
			f.c.tick()
			if err := f.s.MoveItem(context.Background(), "c", build, who, board.MoveOpts{Note: new("le bouton déborde")}); err != nil {
				t.Fatal(err)
			}
			got := f.item("c")
			if want := (noteFields{who, f.c.now, true}); noteOf(got) != want || !got.StateAt.Equal(f.c.now) {
				t.Errorf("note %+v, StateAt %v ; want %+v, StateAt %v", noteOf(got), got.StateAt, want, f.c.now)
			}
		})
	}
	f := newItems(t)
	f.put("c", trial)
	if err := f.s.MoveItem(context.Background(), "c", build, other, board.MoveOpts{Note: new("x")}); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("une autre session : err = %v, want ErrForbidden", err)
	}
	for _, who := range []string{chef, assignee} {
		if err := f.s.MoveItem(context.Background(), "c", build, who, board.MoveOpts{}); !errors.Is(err, board.ErrTransition) {
			t.Errorf("%s sans note : err = %v, want ErrTransition", who, err)
		}
		for _, blank := range []string{"", "   "} {
			if err := f.s.MoveItem(context.Background(), "c", build, who, board.MoveOpts{Note: new(blank)}); !errors.Is(err, board.ErrTransition) {
				t.Errorf("%s avec la note %q : err = %v, want ErrTransition", who, blank, err)
			}
		}
	}
	if got := f.item("c"); got.State != trial {
		t.Errorf("carte déplacée malgré les refus : %s", got.State)
	}
}

// Une note blanche hors renvoi vaut une note vide : elle efface la note et ses trois champs.
func TestMoveItemBlankNoteClearsNote(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", build, func(it *board.Item) { it.Note, it.NoteBy, it.NoteAt, it.NoteSendback = "n", gabriel, t0, true })
	if err := f.s.MoveItem(context.Background(), "c", ready, chef, board.MoveOpts{Note: new("   ")}); err != nil {
		t.Fatal(err)
	}
	if got := f.item("c"); got.Note != "" || noteOf(got) != (noteFields{}) {
		t.Errorf("note blanche : %q %+v, want tout vide", got.Note, noteOf(got))
	}
}

// Le chef et la session ont déjà le retour de Gabriel : leur renvoi ne réveille personne.
func TestMoveItemSendbackByChefOrAssigneeWritesNoGesture(t *testing.T) {
	t.Parallel()
	for _, who := range []string{chef, assignee} {
		f := newItems(t)
		f.put("c", trial)
		if err := f.s.MoveItem(context.Background(), "c", build, who, board.MoveOpts{Note: new("retour du chat")}); err != nil {
			t.Fatal(err)
		}
		if got := journal(f); len(got) != 0 {
			t.Errorf("%s : journal = %+v, want vide", who, got)
		}
		if !f.pageWriteAt().IsZero() {
			t.Errorf("%s : PageWriteAt posé", who)
		}
	}
}

func TestMoveItemNoteFieldsFollowNote(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	f.put("c", trial)
	f.c.tick()
	if err := f.s.MoveItem(ctx, "c", build, gabriel, board.MoveOpts{Note: new("n")}); err != nil {
		t.Fatal(err)
	}
	sent := noteOf(f.item("c"))
	// Un aller-retour par la relecture, sans note : la note et ses champs restent, StateAt avance.
	for _, to := range []board.ItemState{review, build} {
		f.c.tick()
		if err := f.s.MoveItem(ctx, "c", to, assignee, board.MoveOpts{}); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.item("c"); noteOf(got) != sent || got.Note != "n" || !got.StateAt.Equal(f.c.now) {
		t.Errorf("après review → build : note %q %+v, StateAt %v ; want %q %+v, %v", got.Note, noteOf(got), got.StateAt, "n", sent, f.c.now)
	}
	// Une note posée par un autre déplacement les réécrit.
	f.c.tick()
	if err := f.s.MoveItem(ctx, "c", review, assignee, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.MoveItem(ctx, "c", trial, chef, board.MoveOpts{Note: new("sur la page")}); err != nil {
		t.Fatal(err)
	}
	if got, want := noteOf(f.item("c")), (noteFields{chef, f.c.now, false}); got != want {
		t.Errorf("note du chef : %+v, want %+v", got, want)
	}
	// Une note vide les efface.
	if err := f.s.MoveItem(ctx, "c", build, gabriel, board.MoveOpts{Note: new("encore")}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.MoveItem(ctx, "c", ready, chef, board.MoveOpts{Note: new("")}); err != nil {
		t.Fatal(err)
	}
	if got := f.item("c"); got.Note != "" || noteOf(got) != (noteFields{}) {
		t.Errorf("note vide : %q %+v, want tout vide", got.Note, noteOf(got))
	}
}

func TestImportItemNoteFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	f.c.tick()
	at := t0
	cases := map[string]board.Item{
		"note vide avec auteur":          {ID: "a", Project: "p", Title: "T", State: ready, NoteBy: chef, NoteAt: at},
		"renvoi sans auteur":             {ID: "b", Project: "p", Title: "T", State: ready, Note: "n", NoteAt: at, NoteSendback: true},
		"date de note seule":             {ID: "c", Project: "p", Title: "T", State: ready, Note: "n", NoteAt: at},
		"auteur sans date":               {ID: "d", Project: "p", Title: "T", State: ready, Note: "n", NoteBy: chef},
		"auteur invalide":                {ID: "e", Project: "p", Title: "T", State: ready, Note: "n", NoteBy: "a/b", NoteAt: at},
		"date de note dans le futur":     {ID: "g", Project: "p", Title: "T", State: ready, Note: "n", NoteBy: chef, NoteAt: f.c.now.Add(time.Hour)},
		"renvoi vide, champs posés tous": {ID: "h", Project: "p", Title: "T", State: ready, NoteBy: chef, NoteAt: at, NoteSendback: true},
	}
	for name, it := range cases {
		if err := f.s.Import(ctx, importSnap(it)); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
	if len(f.m.d.items) != 0 {
		t.Fatalf("cartes écrites : %v", f.m.d.items)
	}
	// Une carte d'avant ce changement : une note sans les champs.
	if err := f.s.Import(ctx, importSnap(board.Item{ID: "old", Project: "p", Title: "T", State: ready, Note: "n"})); err != nil {
		t.Errorf("note sans champs : %v", err)
	}
	// Un renvoi légèrement futur garde NoteAt égal à StateAt : il reste en cours.
	soon := f.c.now.Add(time.Second)
	sent := board.Item{ID: "sent", Project: "p", Title: "T", State: build, Assignee: assignee, Note: "n",
		NoteBy: gabriel, NoteAt: soon, NoteSendback: true, StateAt: soon, CreatedAt: t0}
	if err := f.s.Import(ctx, importSnap(sent)); err != nil {
		t.Fatal(err)
	}
	if got := f.item("sent"); !got.NoteAt.Equal(got.StateAt) || !got.NoteAt.Equal(f.c.now) || got.NoteBy != gabriel || !got.NoteSendback {
		t.Errorf("renvoi importé : NoteAt %v, StateAt %v, %+v ; want tous deux %v", got.NoteAt, got.StateAt, noteOf(got), f.c.now)
	}
}
