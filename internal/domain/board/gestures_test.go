package board_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func journal(f itemFixture) []board.Gesture { return f.m.d.gestures }

func (f itemFixture) pageWriteAt() time.Time {
	if f.m.d.chef == nil {
		return time.Time{}
	}
	return f.m.d.chef.PageWriteAt
}

// gestureFixture : une base qui a n gestes `validate` non traités, écrits par la page.
func gestureFixture(t *testing.T, n int) itemFixture {
	t.Helper()
	f := newItems(t)
	ctx := context.Background()
	for i := range n {
		id := board.ID("c" + string(rune('1'+i)))
		f.put(string(id), validate)
		if err := f.s.MoveItem(ctx, id, ready, gabriel, board.MoveOpts{}); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func TestMoveItemJournalsValidate(t *testing.T) {
	f := newItems(t)
	f.put("c", validate)
	f.c.tick()
	if err := f.s.MoveItem(context.Background(), "c", ready, gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	want := []board.Gesture{{ID: 1, At: f.c.now, Kind: board.GestureValidate, Item: "c"}}
	if got := journal(f); !slices.Equal(got, want) {
		t.Fatalf("journal = %+v, want %+v", got, want)
	}
	if !journal(f)[0].Pending() {
		t.Error("le geste devrait être non traité")
	}
	if !f.pageWriteAt().Equal(f.c.now) {
		t.Errorf("PageWriteAt = %v, want %v", f.pageWriteAt(), f.c.now)
	}
}

func TestMoveItemValidateWithWaitingNotJournaled(t *testing.T) {
	f := newItems(t)
	f.put("c", validate, func(it *board.Item) { it.Waiting = "la PR de c" })
	f.c.tick()
	if err := f.s.MoveItem(context.Background(), "c", ready, gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	if got := journal(f); len(got) != 0 {
		t.Fatalf("journal = %+v, want vide", got)
	}
	if !f.pageWriteAt().Equal(f.c.now) {
		t.Errorf("PageWriteAt = %v, want %v", f.pageWriteAt(), f.c.now)
	}
}

func TestMoveItemJournalsSendback(t *testing.T) {
	f := newItems(t)
	f.put("c", trial)
	f.c.tick()
	note := "le bouton ne répond pas"
	if err := f.s.MoveItem(context.Background(), "c", build, gabriel, board.MoveOpts{Note: &note}); err != nil {
		t.Fatal(err)
	}
	want := []board.Gesture{{ID: 1, At: f.c.now, Kind: board.GestureSendback, Item: "c", Note: board.Line(note)}}
	if got := journal(f); !slices.Equal(got, want) {
		t.Fatalf("journal = %+v, want %+v", got, want)
	}
}

func TestMoveItemRefusedWritesNothing(t *testing.T) {
	f := newItems(t)
	f.put("c", trial)
	err := f.s.MoveItem(context.Background(), "c", build, gabriel, board.MoveOpts{})
	if !errors.Is(err, board.ErrTransition) {
		t.Fatalf("err = %v, want ErrTransition", err)
	}
	if len(journal(f)) != 0 || !f.pageWriteAt().IsZero() {
		t.Fatalf("un refus a écrit : journal %+v, PageWriteAt %v", journal(f), f.pageWriteAt())
	}
}

func TestSetPauseJournalsChange(t *testing.T) {
	f := newItems(t)
	ctx := context.Background()
	for _, p := range []board.PauseLevel{board.PauseFull, board.PauseFull, board.PauseStart} {
		f.c.tick()
		if err := f.s.SetPause(ctx, gabriel, p); err != nil {
			t.Fatal(err)
		}
	}
	got := journal(f)
	if len(got) != 2 {
		t.Fatalf("journal = %+v, want 2 gestes", got)
	}
	if g := got[0]; g.Kind != board.GesturePause || g.PauseFrom != board.PauseNone || g.PauseTo != board.PauseFull || g.Item != "" {
		t.Errorf("geste 1 = %+v", g)
	}
	if g := got[1]; g.Kind != board.GesturePause || g.PauseFrom != board.PauseFull || g.PauseTo != board.PauseStart {
		t.Errorf("geste 2 = %+v", g)
	}
}

func TestSetPauseRejectsUnknownLevelWithoutJournal(t *testing.T) {
	f := newItems(t)
	if err := f.s.SetPause(context.Background(), gabriel, "stop"); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
	if len(journal(f)) != 0 || !f.pageWriteAt().IsZero() {
		t.Fatalf("un refus a écrit : %+v", journal(f))
	}
}

func TestCLIWritesDoNotJournal(t *testing.T) {
	ctx := context.Background()
	for _, as := range []string{chef, assignee} {
		t.Run(as, func(t *testing.T) {
			f := newItems(t)
			f.put("r", ready)
			f.put("rv", review)
			f.put("b", build)
			full := board.PauseFull
			// La pause en dernier : elle refuserait le démarrage de la carte prête.
			steps := []struct {
				name  string
				write func() error
			}{
				{"MoveItem ready→build", func() error {
					return f.s.MoveItem(ctx, "r", build, chef, board.MoveOpts{Assignee: assignee})
				}},
				{"MoveItem review→trial", func() error { return f.s.MoveItem(ctx, "rv", trial, chef, board.MoveOpts{}) }},
				{"AddItem", func() error {
					return f.s.AddItem(ctx, as, board.Item{ID: "n", Project: "p", Title: "T"})
				}},
				{"SetItem", func() error {
					return f.s.SetItem(ctx, "b", as, board.ItemPatch{Title: new(board.Title("Autre"))})
				}},
				{"RankItem", func() error { return f.s.RankItem(ctx, "b", as, 1) }},
				{"SetItemStatus", func() error { return f.s.SetItemStatus(ctx, "b", as, "ça avance") }},
				{"SetChef pause", func() error { return f.s.SetChef(ctx, board.ChefPatch{Pause: &full}) }},
			}
			for _, st := range steps {
				if err := st.write(); err != nil {
					t.Fatalf("%s : %v", st.name, err)
				}
			}
			if len(journal(f)) != 0 {
				t.Errorf("journal = %+v, want vide", journal(f))
			}
			if !f.pageWriteAt().IsZero() {
				t.Errorf("PageWriteAt = %v, want nul", f.pageWriteAt())
			}
		})
	}
}

func TestPageWritesStampPageWriteAt(t *testing.T) {
	ctx := context.Background()
	f := newItems(t)
	f.put("a", validate)
	f.put("b", validate)
	f.put("t", trial)
	f.put("r", ready)
	f.put("n", build, func(it *board.Item) { it.Status, it.StatusAt = "état", t0 })
	if err := f.s.OpenPoint(ctx, assignee, question("q")); err != nil {
		t.Fatal(err)
	}
	f.c.tick()
	if err := f.s.SetChef(ctx, board.ChefPatch{Word: new("mot")}); err != nil {
		t.Fatal(err)
	}
	updated := f.c.now
	writes := []struct {
		name  string
		write func() error
	}{
		{"AddItem", func() error { return f.s.AddItem(ctx, gabriel, board.Item{ID: "x", Project: "p", Title: "T"}) }},
		{"SetItem", func() error {
			return f.s.SetItem(ctx, "a", gabriel, board.ItemPatch{Title: new(board.Title("Autre"))})
		}},
		{"RankItem", func() error { return f.s.RankItem(ctx, "a", gabriel, 1) }},
		{"validate→dropped", func() error { return f.s.MoveItem(ctx, "b", dropped, gabriel, board.MoveOpts{}) }},
		{"ready→validate", func() error { return f.s.MoveItem(ctx, "r", validate, gabriel, board.MoveOpts{}) }},
		{"trial→done", func() error { return f.s.MoveItem(ctx, "t", done, gabriel, board.MoveOpts{}) }},
		{"MarkItemRead", func() error { return f.s.MarkItemRead(ctx, "n", gabriel, f.item("n").NewAt()) }},
		{"MarkItemRead sans rien à marquer", func() error { return f.s.MarkItemRead(ctx, "a", gabriel, t0) }},
		{"ReplyPoint", func() error { return f.s.ReplyPoint(ctx, "q", gabriel, "oui") }},
		{"AddProject", func() error { return f.s.AddProject(ctx, gabriel, board.Project{ID: "np", Title: "Neuf"}) }},
		{"SetPause même niveau", func() error { return f.s.SetPause(ctx, gabriel, board.PauseNone) }},
	}
	for _, w := range writes {
		f.c.tick()
		if err := w.write(); err != nil {
			t.Fatalf("%s : %v", w.name, err)
		}
		if got := f.pageWriteAt(); !got.Equal(f.c.now) {
			t.Errorf("%s : PageWriteAt = %v, want %v", w.name, got, f.c.now)
		}
		if got := f.m.d.chef.UpdatedAt; !got.Equal(updated) {
			t.Errorf("%s : ChefMeta.UpdatedAt a bougé : %v, want %v", w.name, got, updated)
		}
	}
	if g := journal(f); len(g) != 0 {
		t.Errorf("journal = %+v, want vide", g)
	}
}

func TestPageWriteRefusedDoesNotStamp(t *testing.T) {
	ctx := context.Background()
	f := newItems(t)
	if err := f.s.ReplyPoint(ctx, "absent", gabriel, "oui"); !errors.Is(err, board.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if err := f.s.AddProject(ctx, gabriel, board.Project{ID: "p", Title: "Doublon"}); !errors.Is(err, board.ErrExists) {
		t.Fatalf("err = %v", err)
	}
	if !f.pageWriteAt().IsZero() {
		t.Fatalf("PageWriteAt = %v après des refus", f.pageWriteAt())
	}
}

func TestOtherActorOnPagePortsHasNoEffect(t *testing.T) {
	ctx := context.Background()
	f := newItems(t)
	if err := f.s.AddProject(ctx, chef, board.Project{ID: "np", Title: "Neuf"}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetPause(ctx, chef, board.PauseFull); err != nil {
		t.Fatal(err)
	}
	if len(journal(f)) != 0 || !f.pageWriteAt().IsZero() {
		t.Fatalf("journal %+v, PageWriteAt %v", journal(f), f.pageWriteAt())
	}
	if f.m.d.chef.Pause != board.PauseFull {
		t.Errorf("le niveau n'a pas été posé : %+v", f.m.d.chef)
	}
}

func TestSetPauseUpdatedAt(t *testing.T) {
	ctx := context.Background()
	f := newItems(t)
	if err := f.s.SetPause(ctx, gabriel, board.PauseStart); err != nil {
		t.Fatal(err)
	}
	first := f.c.now
	if got := f.m.d.chef.UpdatedAt; !got.Equal(first) {
		t.Fatalf("UpdatedAt = %v, want %v", got, first)
	}
	f.c.tick()
	if err := f.s.SetPause(ctx, gabriel, board.PauseStart); err != nil {
		t.Fatal(err)
	}
	if got := f.m.d.chef.UpdatedAt; !got.Equal(first) {
		t.Errorf("UpdatedAt a bougé à niveau identique : %v", got)
	}
	if !f.pageWriteAt().Equal(f.c.now) {
		t.Errorf("PageWriteAt = %v, want %v", f.pageWriteAt(), f.c.now)
	}
	f.c.tick()
	start := board.PauseStart
	if err := f.s.SetChef(ctx, board.ChefPatch{Pause: &start}); err != nil {
		t.Fatal(err)
	}
	if got := f.m.d.chef.UpdatedAt; !got.Equal(f.c.now) {
		t.Errorf("SetChef garde son comportement : UpdatedAt = %v, want %v", got, f.c.now)
	}
}

func TestGesturesDoneMarksUpto(t *testing.T) {
	f := gestureFixture(t, 3)
	ctx := context.Background()
	f.c.tick()
	n, err := f.s.MarkGesturesHandled(ctx, chef, 2)
	if err != nil || n != 2 {
		t.Fatalf("n = %d, err = %v, want 2", n, err)
	}
	for i, g := range journal(f) {
		if got, want := !g.Pending(), i < 2; got != want {
			t.Errorf("geste %d traité = %v, want %v", g.ID, got, want)
		}
	}
	if g := journal(f)[0]; !g.HandledAt.Equal(f.c.now) {
		t.Errorf("HandledAt = %v, want %v", g.HandledAt, f.c.now)
	}
	if n, err := f.s.MarkGesturesHandled(ctx, chef, 2); err != nil || n != 0 {
		t.Errorf("rappel : n = %d, err = %v, want 0", n, err)
	}
}

func TestGesturesDoneKeepsHandledGestures(t *testing.T) {
	f := newItems(t)
	ctx := context.Background()
	f.put("s", trial)
	note := "non"
	if err := f.s.MoveItem(ctx, "s", build, gabriel, board.MoveOpts{Note: &note}); err != nil { // geste 1
		t.Fatal(err)
	}
	f.put("v", validate)
	if err := f.s.MoveItem(ctx, "v", ready, gabriel, board.MoveOpts{}); err != nil { // geste 2
		t.Fatal(err)
	}
	f.put("w", validate)
	if err := f.s.MoveItem(ctx, "w", ready, gabriel, board.MoveOpts{}); err != nil { // geste 3
		t.Fatal(err)
	}
	t1 := f.c.now.Add(time.Minute)
	f.c.now = t1
	if err := f.s.HoldGesture(ctx, chef, 1); err != nil {
		t.Fatal(err)
	}
	if n, err := f.s.MarkGesturesHandled(ctx, chef, 2); err != nil || n != 1 { // marque seulement le 2
		t.Fatalf("n = %d, err = %v", n, err)
	}
	t2 := t1.Add(time.Minute)
	f.c.now = t2
	if n, err := f.s.MarkGesturesHandled(ctx, chef, 3); err != nil || n != 1 {
		t.Fatalf("n = %d, err = %v, want 1", n, err)
	}
	g := journal(f)
	if !g[0].Held || !g[0].HandledAt.Equal(t1) {
		t.Errorf("geste 1 = %+v, want retenu, traité à %v", g[0], t1)
	}
	if g[1].Held || !g[1].HandledAt.Equal(t1) {
		t.Errorf("geste 2 = %+v, want traité à %v", g[1], t1)
	}
	if !g[2].HandledAt.Equal(t2) {
		t.Errorf("geste 3 = %+v, want traité à %v", g[2], t2)
	}
}

func TestGesturesDoneRefusals(t *testing.T) {
	f := gestureFixture(t, 2)
	ctx := context.Background()
	if _, err := f.s.MarkGesturesHandled(ctx, "w", 1); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("as w : %v, want ErrForbidden", err)
	}
	if _, err := f.s.MarkGesturesHandled(ctx, chef, 0); !errors.Is(err, board.ErrInvalid) {
		t.Errorf("upto 0 : %v, want ErrInvalid", err)
	}
	_, err := f.s.MarkGesturesHandled(ctx, chef, 3)
	if !errors.Is(err, board.ErrInvalid) || !strings.Contains(err.Error(), "2") {
		t.Errorf("upto 3 : %v, want ErrInvalid qui donne le dernier ID (2)", err)
	}
	for _, g := range journal(f) {
		if !g.Pending() {
			t.Errorf("geste %d marqué par un refus", g.ID)
		}
	}
}

func TestHoldAndReleaseGesture(t *testing.T) {
	f := newItems(t)
	ctx := context.Background()
	f.put("s", trial)
	note := "non"
	if err := f.s.MoveItem(ctx, "s", build, gabriel, board.MoveOpts{Note: &note}); err != nil { // 1 sendback
		t.Fatal(err)
	}
	f.put("v", validate)
	if err := f.s.MoveItem(ctx, "v", ready, gabriel, board.MoveOpts{}); err != nil { // 2 validate
		t.Fatal(err)
	}
	f.c.tick()
	if err := f.s.HoldGesture(ctx, chef, 1); err != nil {
		t.Fatal(err)
	}
	if g := journal(f)[0]; !g.Held || !g.HandledAt.Equal(f.c.now) {
		t.Fatalf("geste 1 = %+v", g)
	}
	if err := f.s.HoldGesture(ctx, chef, 1); !errors.Is(err, board.ErrTransition) {
		t.Errorf("hold d'un geste déjà traité : %v, want ErrTransition", err)
	}
	if err := f.s.HoldGesture(ctx, chef, 2); !errors.Is(err, board.ErrTransition) {
		t.Errorf("hold d'un validate : %v, want ErrTransition", err)
	}
	if err := f.s.HoldGesture(ctx, chef, 9); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("hold d'un ID inconnu : %v, want ErrNotFound", err)
	}
	if err := f.s.HoldGesture(ctx, "w", 1); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("hold par w : %v, want ErrForbidden", err)
	}
	handled := journal(f)[0].HandledAt
	f.c.tick()
	for range 2 {
		if err := f.s.ReleaseGesture(ctx, chef, 1); err != nil {
			t.Fatal(err)
		}
		if g := journal(f)[0]; g.Held || !g.HandledAt.Equal(handled) {
			t.Fatalf("après release : %+v, want Held faux et HandledAt gardée", g)
		}
	}
	if err := f.s.ReleaseGesture(ctx, chef, 9); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("release d'un ID inconnu : %v, want ErrNotFound", err)
	}
	if err := f.s.ReleaseGesture(ctx, "w", 1); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("release par w : %v, want ErrForbidden", err)
	}
}

func TestPendingWake(t *testing.T) {
	quiet := time.Minute
	gesture := board.Gesture{ID: 1, At: t0, Kind: board.GestureValidate, Item: "c"}
	reply := func(id string, at time.Time) board.Point {
		return board.Point{ID: board.ID(id), CreatedAt: t0, Replies: []board.Reply{{At: at, Text: "oui"}}}
	}
	forwarded := reply("f", t0)
	forwarded.Replies[0].ForwardedAt = t0
	handled := gesture
	handled.HandledAt = t0
	cases := []struct {
		name      string
		snap      board.Snapshot
		now       time.Time
		ok        bool
		due       time.Time
		gestures  int
		upto      board.GestureID
		repliesAt time.Time
	}{
		{name: "rien en attente", snap: board.Snapshot{Chef: board.ChefMeta{PageWriteAt: t0}}, now: t0.Add(time.Hour)},
		{name: "geste traité et réponse transmise", now: t0.Add(time.Hour),
			snap: board.Snapshot{Gestures: []board.Gesture{handled}, Points: []board.Point{forwarded}}},
		{name: "geste, écriture à 59 s", now: t0.Add(59 * time.Second),
			snap: board.Snapshot{Gestures: []board.Gesture{gesture}, Chef: board.ChefMeta{PageWriteAt: t0}},
			due:  t0.Add(quiet)},
		{name: "geste, écriture à quiet", now: t0.Add(quiet), ok: true, gestures: 1, upto: 1,
			snap: board.Snapshot{Gestures: []board.Gesture{gesture}, Chef: board.ChefMeta{PageWriteAt: t0}}},
		{name: "réponse seule à 59 s", now: t0.Add(59 * time.Second),
			snap: board.Snapshot{Points: []board.Point{reply("r", t0)}, Chef: board.ChefMeta{PageWriteAt: t0}},
			due:  t0.Add(quiet)},
		{name: "réponse seule à quiet", now: t0.Add(quiet), ok: true, repliesAt: t0,
			snap: board.Snapshot{Points: []board.Point{reply("r", t0)}, Chef: board.ChefMeta{PageWriteAt: t0}}},
		{name: "PageWriteAt nulle : calme", now: t0, ok: true, gestures: 1, upto: 1,
			snap: board.Snapshot{Gestures: []board.Gesture{gesture}}},
		{name: "tout ensemble", now: t0.Add(time.Hour), ok: true, gestures: 2, upto: 5, repliesAt: t0.Add(30 * time.Second),
			snap: board.Snapshot{
				Gestures: []board.Gesture{gesture, handled, {ID: 5, At: t0, Kind: board.GestureValidate, Item: "d"}},
				Points:   []board.Point{reply("r1", t0), reply("r2", t0.Add(30*time.Second))},
				Chef:     board.ChefMeta{PageWriteAt: t0}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, due, ok := board.PendingWake(tc.snap, tc.now, quiet, false)
			if ok != tc.ok || !due.Equal(tc.due) {
				t.Fatalf("ok = %v, due = %v ; want %v, %v", ok, due, tc.ok, tc.due)
			}
			if !ok {
				return
			}
			if len(w.Gestures) != tc.gestures || w.GesturesUpto != tc.upto || !w.RepliesUpto.Equal(tc.repliesAt) {
				t.Errorf("wake = %+v ; want %d gestes, upto %d, repliesUpto %v", w, tc.gestures, tc.upto, tc.repliesAt)
			}
		})
	}
}

func wakeAt(t *testing.T, f itemFixture, at time.Time) (board.Wake, time.Time, bool) {
	t.Helper()
	return board.PendingWake(mustSnapshot(t, f), at, time.Minute, false)
}

func TestPendingWakeAnyPageWritePushesBack(t *testing.T) {
	ctx := context.Background()
	f := newItems(t)
	f.put("a", validate)
	f.put("r", ready)
	f.c.now = t0
	if err := f.s.MoveItem(ctx, "a", ready, gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	f.c.now = t0.Add(50 * time.Second)
	if err := f.s.RankItem(ctx, "r", gabriel, 1); err != nil {
		t.Fatal(err)
	}
	f.c.now = t0.Add(100 * time.Second)
	if err := f.s.RankItem(ctx, "r", gabriel, 1); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := wakeAt(t, f, t0.Add(130*time.Second)); ok {
		t.Error("réveil à t0 + 130 s, want attente")
	}
	if _, _, ok := wakeAt(t, f, t0.Add(160*time.Second)); !ok {
		t.Error("pas de réveil à t0 + 160 s")
	}
}

func TestPendingWakePauseFlipDuringHandling(t *testing.T) {
	ctx := context.Background()
	f := newItems(t)
	f.c.now = t0
	if err := f.s.SetPause(ctx, gabriel, board.PauseFull); err != nil {
		t.Fatal(err)
	}
	w, _, ok := wakeAt(t, f, t0.Add(time.Minute))
	if !ok || len(w.Gestures) != 1 || w.Gestures[0].ID != 1 {
		t.Fatalf("premier réveil : %+v, ok %v", w, ok)
	}
	f.c.now = t0.Add(time.Minute)
	if err := f.s.MarkHandling(ctx, w); err != nil {
		t.Fatal(err)
	}
	f.c.now = t0.Add(70 * time.Second)
	if err := f.s.SetPause(ctx, gabriel, board.PauseStart); err != nil {
		t.Fatal(err)
	}
	f.c.now = t0.Add(80 * time.Second)
	if err := f.s.SetPause(ctx, gabriel, board.PauseFull); err != nil {
		t.Fatal(err)
	}
	if n, err := f.s.MarkGesturesHandled(ctx, chef, 1); err != nil || n != 1 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
	if c := f.m.d.chef; !c.HandlingAt.IsZero() || c.HandlingUpto != 0 || !c.HandlingRepliesUpto.IsZero() {
		t.Errorf("le repère du traitement reste : %+v", c)
	}
	if _, _, ok := wakeAt(t, f, t0.Add(139*time.Second)); ok {
		t.Error("réveil à t0 + 139 s, want attente")
	}
	w, _, ok = wakeAt(t, f, t0.Add(140*time.Second))
	if !ok || len(w.Gestures) != 2 || w.GesturesUpto != 3 {
		t.Fatalf("réveil à t0 + 140 s : %+v, ok %v", w, ok)
	}
	if g := w.Gestures[0]; g.ID != 2 || g.PauseFrom != board.PauseFull || g.PauseTo != board.PauseStart {
		t.Errorf("geste 2 = %+v", g)
	}
	if g := w.Gestures[1]; g.ID != 3 || g.PauseFrom != board.PauseStart || g.PauseTo != board.PauseFull {
		t.Errorf("geste 3 = %+v", g)
	}
	if f.m.d.chef.Pause != board.PauseFull {
		t.Errorf("Chef.Pause = %q, want full", f.m.d.chef.Pause)
	}
}

func TestMarkHandlingAndBegin(t *testing.T) {
	ctx := context.Background()
	f := newItems(t)
	if err := f.s.SetChef(ctx, board.ChefPatch{Word: new("mot")}); err != nil {
		t.Fatal(err)
	}
	updated := f.m.d.chef.UpdatedAt
	f.c.tick()
	at := t0.Add(-time.Hour)
	w := board.Wake{GesturesUpto: 4, RepliesUpto: at}
	if err := f.s.MarkHandling(ctx, w); err != nil {
		t.Fatal(err)
	}
	c := *f.m.d.chef
	if !c.HandlingAt.Equal(f.c.now) || c.HandlingUpto != 4 || !c.HandlingRepliesUpto.Equal(at) {
		t.Fatalf("après MarkHandling : %+v", c)
	}
	f.c.tick()
	if err := f.s.BeginBoardWait(ctx, false); err != nil {
		t.Fatal(err)
	}
	c = *f.m.d.chef
	if !c.HandlingAt.IsZero() || c.HandlingUpto != 0 || !c.HandlingRepliesUpto.IsZero() {
		t.Errorf("BeginBoardWait n'efface pas le traitement : %+v", c)
	}
	if !c.GesturesListeningSince.Equal(f.c.now) || !c.ListeningAt.Equal(f.c.now) || !c.GesturesListeningAt.Equal(f.c.now) {
		t.Errorf("BeginBoardWait : %+v, want les trois à %v", c, f.c.now)
	}
	f.c.tick()
	if err := f.s.SetBoardListening(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	if c := *f.m.d.chef; !c.ListeningAt.Equal(f.c.now) || !c.GesturesListeningAt.Equal(f.c.now) {
		t.Errorf("battement : %+v", c)
	}
	since := f.m.d.chef.GesturesListeningSince
	if err := f.s.SetBoardListening(ctx, false, false); err != nil {
		t.Fatal(err)
	}
	c = *f.m.d.chef
	if !c.ListeningAt.IsZero() || !c.GesturesListeningAt.IsZero() || !c.GesturesListeningSince.Equal(since) {
		t.Errorf("après arrêt : %+v", c)
	}
	if !c.UpdatedAt.Equal(updated) {
		t.Errorf("UpdatedAt a bougé : %v, want %v", c.UpdatedAt, updated)
	}
}

func TestGesturesDoneClearsHandlingWhenNothingLeft(t *testing.T) {
	ctx := context.Background()
	f := gestureFixture(t, 2)
	if err := f.s.MarkHandling(ctx, board.Wake{GesturesUpto: 2}); err != nil {
		t.Fatal(err)
	}
	if n, err := f.s.MarkGesturesHandled(ctx, chef, 1); err != nil || n != 1 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
	if f.m.d.chef.HandlingAt.IsZero() {
		t.Error("le repère est effacé alors que le geste 2 reste à traiter")
	}
	// La passe a déjà traité les gestes 1 et 2 : `gesture done` ne marque plus rien, mais efface le repère.
	if n, err := f.s.MarkGesturesHandled(ctx, chef, 2); err != nil || n != 1 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
	if err := f.s.MarkHandling(ctx, board.Wake{GesturesUpto: 2}); err != nil {
		t.Fatal(err)
	}
	if n, err := f.s.MarkGesturesHandled(ctx, chef, 2); err != nil || n != 0 {
		t.Fatalf("n = %d, err = %v, want 0", n, err)
	}
	if c := f.m.d.chef; !c.HandlingAt.IsZero() || c.HandlingUpto != 0 {
		t.Errorf("le repère reste : %+v", c)
	}
}

func TestForwardedClearsHandlingIgnoringLaterReply(t *testing.T) {
	ctx := context.Background()
	f, _ := pointFixture(t)
	if err := f.s.ReplyPoint(ctx, "q", gabriel, "première"); err != nil {
		t.Fatal(err)
	}
	first := f.m.d.points["q"].Replies[0].At
	if err := f.s.MarkHandling(ctx, board.Wake{RepliesUpto: first}); err != nil {
		t.Fatal(err)
	}
	f.c.tick()
	if err := f.s.ReplyPoint(ctx, "q", gabriel, "seconde"); err != nil {
		t.Fatal(err)
	}
	if n, err := f.s.MarkForwarded(ctx, "q", chef, 1); err != nil || n != 1 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
	if c := f.m.d.chef; !c.HandlingAt.IsZero() || !c.HandlingRepliesUpto.IsZero() {
		t.Errorf("le repère reste : %+v", c)
	}
	if ps := board.PendingReplies(mustSnapshot(t, f)); len(ps) != 1 || len(ps[0].Replies) != 1 {
		t.Errorf("la seconde réponse devrait rester à transmettre : %+v", ps)
	}

	// Variante : un MarkForwarded qui ne marque rien efface aussi le repère.
	if err := f.s.MarkHandling(ctx, board.Wake{RepliesUpto: first}); err != nil {
		t.Fatal(err)
	}
	if n, err := f.s.MarkForwarded(ctx, "q", chef, 1); err != nil || n != 0 {
		t.Fatalf("n = %d, err = %v, want 0", n, err)
	}
	if c := f.m.d.chef; !c.HandlingAt.IsZero() {
		t.Errorf("le repère reste après une transmission vide : %+v", c)
	}
}

func mustSnapshot(t *testing.T, f itemFixture) board.Snapshot {
	t.Helper()
	snap, err := f.s.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestImportRefusedWhenGesturesExist(t *testing.T) {
	f := gestureFixture(t, 1)
	f.m.d.items = map[board.ID]board.Item{}
	f.m.d.projects = map[board.ID]board.Project{}
	f.m.d.sessions = map[board.ID]board.SessionLine{}
	f.m.d.chef = nil
	err := f.s.Import(context.Background(), board.Snapshot{Notes: []board.Note{{ID: "n", Title: "T"}}})
	if !errors.Is(err, board.ErrNotEmpty) {
		t.Fatalf("err = %v, want ErrNotEmpty", err)
	}
}

func TestGesturesDoneKeepsHandlingWhileBlockerUnhandled(t *testing.T) {
	ctx := context.Background()
	f := gestureFixture(t, 2)
	f.m.d.blockers = []board.Blocker{{ID: 1, Rule: board.BlockerUnattended, Subject: "c1", Item: "c1",
		Situation: board.SituationHold, StartedAt: f.c.now, NotifiedAt: f.c.now}}
	f.m.d.lastBlk = 1
	if err := f.s.MarkHandling(ctx, board.Wake{GesturesUpto: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.MarkGesturesHandled(ctx, chef, 2); err != nil {
		t.Fatal(err)
	}
	if f.m.d.chef.HandlingAt.IsZero() {
		t.Error("le repère est effacé alors qu'un épisode rendu n'est pas traité")
	}
	f.m.d.blockers[0].HandledAt = f.c.now
	if _, err := f.s.MarkGesturesHandled(ctx, chef, 2); err != nil {
		t.Fatal(err)
	}
	if !f.m.d.chef.HandlingAt.IsZero() {
		t.Error("l'épisode traité n'aurait plus dû retenir le repère")
	}
}

// dueBlocker : un épisode ouvert depuis start, dû 45 s plus tard (aucun chef vivant).
func dueBlocker(id board.BlockerID, start time.Time) board.Blocker {
	return board.Blocker{ID: id, Rule: board.BlockerUnattended, Subject: board.ID("c" + string(rune('0'+id))), Item: "c",
		Situation: board.SituationHold, StartedAt: start}
}

func TestPendingWakeBlockers(t *testing.T) {
	snap := board.Snapshot{Blockers: []board.Blocker{dueBlocker(1, t0)}}
	w, due, ok := board.PendingWake(snap, t0.Add(time.Minute), 15*time.Second, true)
	if !ok || len(w.Blockers) != 1 || !due.IsZero() {
		t.Fatalf("wake = %+v, due = %v, ok = %v", w, due, ok)
	}
}

func TestPendingWakeBlockersDuringQuiet(t *testing.T) {
	now := t0.Add(time.Minute)
	snap := board.Snapshot{
		Blockers: []board.Blocker{dueBlocker(1, t0)},
		Gestures: []board.Gesture{{ID: 3, At: t0, Kind: board.GestureValidate, Item: "a"}},
		Chef:     board.ChefMeta{PageWriteAt: now.Add(-5 * time.Second)},
	}
	w, _, ok := board.PendingWake(snap, now, 15*time.Second, true)
	if !ok || len(w.Blockers) != 1 || len(w.Gestures) != 0 || w.GesturesUpto != 0 || len(w.Replies) != 0 || !w.RepliesUpto.IsZero() {
		t.Fatalf("wake = %+v, ok = %v", w, ok)
	}
}

func TestPendingWakeBlockersWithCalmGestures(t *testing.T) {
	now := t0.Add(time.Minute)
	snap := board.Snapshot{
		Blockers: []board.Blocker{dueBlocker(1, t0)},
		Gestures: []board.Gesture{{ID: 3, At: t0, Kind: board.GestureValidate, Item: "a"}},
		Chef:     board.ChefMeta{PageWriteAt: now.Add(-20 * time.Second)},
	}
	w, _, ok := board.PendingWake(snap, now, 15*time.Second, true)
	if !ok || len(w.Blockers) != 1 || len(w.Gestures) != 1 || w.GesturesUpto != 3 {
		t.Fatalf("wake = %+v, ok = %v", w, ok)
	}
}

func TestPendingWakeWithoutBlockersFlag(t *testing.T) {
	snap := board.Snapshot{Blockers: []board.Blocker{dueBlocker(1, t0)}}
	w, due, ok := board.PendingWake(snap, t0.Add(time.Minute), 15*time.Second, false)
	if ok || !due.IsZero() || len(w.Blockers) != 0 {
		t.Fatalf("wake = %+v, due = %v, ok = %v", w, due, ok)
	}
}

func TestPendingWakeNextBlocker(t *testing.T) {
	snap := board.Snapshot{Blockers: []board.Blocker{dueBlocker(1, t0.Add(30*time.Second))}}
	_, due, ok := board.PendingWake(snap, t0.Add(45*time.Second), 15*time.Second, true)
	if ok || !due.Equal(t0.Add(75*time.Second)) {
		t.Fatalf("due = %v, ok = %v ; veut 75 s", due, ok)
	}
}

func TestPendingWakeEarliestOfQuietEndAndNextBlocker(t *testing.T) {
	now := t0.Add(time.Minute)
	snap := board.Snapshot{
		Blockers: []board.Blocker{dueBlocker(1, now.Add(-30*time.Second))},
		Gestures: []board.Gesture{{ID: 3, At: t0, Kind: board.GestureValidate, Item: "a"}},
		Chef:     board.ChefMeta{PageWriteAt: now.Add(-5 * time.Second)},
	}
	_, due, ok := board.PendingWake(snap, now, 15*time.Second, true)
	if ok || !due.Equal(now.Add(10*time.Second)) {
		t.Fatalf("due = %v, ok = %v ; veut la fin du calme, dans 10 s (l'épisode est dû dans 15 s)", due, ok)
	}
	snap.Blockers[0].StartedAt = now.Add(-38 * time.Second)
	_, due, ok = board.PendingWake(snap, now, 15*time.Second, true)
	if ok || !due.Equal(now.Add(7*time.Second)) {
		t.Fatalf("due = %v, ok = %v ; veut l'épisode, dans 7 s (avant la fin du calme)", due, ok)
	}
}

func TestMarkHandlingNotifiesBlockers(t *testing.T) {
	ctx := context.Background()
	f := newItems(t)
	first := t0.Add(-time.Minute)
	f.m.d.blockers = []board.Blocker{dueBlocker(1, t0), dueBlocker(2, t0), dueBlocker(3, t0), dueBlocker(4, t0)}
	f.m.d.blockers[1].NotifiedAt = first
	f.m.d.blockers[2].HandledAt = first
	f.m.d.blockers[3].EndedAt = first
	f.c.now = t0.Add(time.Minute)
	w := board.Wake{Blockers: f.m.d.blockers}
	if err := f.s.MarkHandling(ctx, w); err != nil {
		t.Fatal(err)
	}
	bs := f.m.d.blockers
	if !bs[0].NotifiedAt.Equal(f.c.now) || !bs[1].NotifiedAt.Equal(first) || !bs[2].NotifiedAt.IsZero() || !bs[3].NotifiedAt.IsZero() {
		t.Errorf("NotifiedAt = %v, %v, %v, %v", bs[0].NotifiedAt, bs[1].NotifiedAt, bs[2].NotifiedAt, bs[3].NotifiedAt)
	}
	if !f.m.d.chef.HandlingAt.Equal(f.c.now) {
		t.Errorf("HandlingAt = %v", f.m.d.chef.HandlingAt)
	}
}

func TestBoardListeningBlockers(t *testing.T) {
	ctx := context.Background()
	f := newItems(t)
	if err := f.s.BeginBoardWait(ctx, true); err != nil {
		t.Fatal(err)
	}
	if !f.m.d.chef.BlockersListeningAt.Equal(f.c.now) {
		t.Errorf("BeginBoardWait(true) : %v", f.m.d.chef.BlockersListeningAt)
	}
	f.c.tick()
	if err := f.s.SetBoardListening(ctx, true, true); err != nil {
		t.Fatal(err)
	}
	if !f.m.d.chef.BlockersListeningAt.Equal(f.c.now) {
		t.Errorf("battement avec --blockers : %v", f.m.d.chef.BlockersListeningAt)
	}
	if err := f.s.SetBoardListening(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	if !f.m.d.chef.BlockersListeningAt.IsZero() || f.m.d.chef.ListeningAt.IsZero() {
		t.Errorf("battement sans --blockers : %+v", *f.m.d.chef)
	}
	if err := f.s.SetBoardListening(ctx, true, true); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetBoardListening(ctx, false, true); err != nil {
		t.Fatal(err)
	}
	if !f.m.d.chef.BlockersListeningAt.IsZero() {
		t.Errorf("arrêt : %v", f.m.d.chef.BlockersListeningAt)
	}
	if err := f.s.BeginBoardWait(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := f.s.BeginBoardWait(ctx, false); err != nil {
		t.Fatal(err)
	}
	if !f.m.d.chef.BlockersListeningAt.IsZero() {
		t.Errorf("BeginBoardWait(false) : %v", f.m.d.chef.BlockersListeningAt)
	}
}
