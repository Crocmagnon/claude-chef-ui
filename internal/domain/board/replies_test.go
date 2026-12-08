package board_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// pointFixture : les cartes de newItems, et un point question ouvert par worker-a.
func pointFixture(t *testing.T, with ...func(*board.Point)) (itemFixture, board.Point) {
	t.Helper()
	f := newItems(t)
	p := question("q")
	for _, w := range with {
		w(&p)
	}
	if err := f.s.OpenPoint(context.Background(), assignee, p); err != nil {
		t.Fatal(err)
	}
	return f, f.m.d.points["q"]
}

func TestOpenPointWithItem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	f.put("c", build)
	p := question("q")
	p.Item = "c"
	if err := f.s.OpenPoint(ctx, assignee, p); err != nil {
		t.Fatal(err)
	}
	if got := f.m.d.points["q"]; got.Item != "c" {
		t.Errorf("point : %+v", got)
	}
	p = question("r")
	p.Item = "absente"
	err := f.s.OpenPoint(ctx, assignee, p)
	if !errors.Is(err, board.ErrNotFound) || !strings.Contains(err.Error(), "absente") {
		t.Errorf("carte absente : %v", err)
	}
	if _, ok := f.m.d.points["r"]; ok {
		t.Error("point écrit malgré le refus")
	}
	// EditPoint : même contrôle.
	if err := f.s.EditPoint(ctx, "q", assignee, board.PointEdit{Item: new(board.ID("absente"))}); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("edit, carte absente : %v", err)
	}
	f.put("d", build)
	if err := f.s.EditPoint(ctx, "q", assignee, board.PointEdit{Item: new(board.ID("d"))}); err != nil || f.m.d.points["q"].Item != "d" {
		t.Errorf("edit : %v, %+v", err, f.m.d.points["q"])
	}
}

func TestEditPointDetachesWithEmptyItem(t *testing.T) {
	t.Parallel()
	f, _ := pointFixture(t, func(p *board.Point) { p.Item = "" })
	f.put("c", build)
	ctx := context.Background()
	if err := f.s.EditPoint(ctx, "q", assignee, board.PointEdit{Item: new(board.ID("c"))}); err != nil {
		t.Fatal(err)
	}
	delete(f.m.d.items, "c") // la carte a disparu : détacher ne la consulte pas
	if err := f.s.EditPoint(ctx, "q", assignee, board.PointEdit{Item: new(board.ID(""))}); err != nil {
		t.Fatal(err)
	}
	if got := f.m.d.points["q"]; got.Item != "" {
		t.Errorf("point : %+v", got)
	}
}

func TestReplyPointAppends(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _ := pointFixture(t)
	f.c.tick()
	if err := f.s.ReplyPoint(ctx, "q", board.Gabriel, "  oui, le port 8080 \n"); err != nil {
		t.Fatal(err)
	}
	t1 := f.c.now
	f.c.tick()
	if err := f.s.ReplyPoint(ctx, "q", board.Gabriel, "et pas de TLS"); err != nil {
		t.Fatal(err)
	}
	got := f.m.d.points["q"]
	if len(got.Replies) != 2 || got.Replies[0].Text != "oui, le port 8080" || !got.Replies[0].At.Equal(t1) ||
		got.Replies[1].Text != "et pas de TLS" || !got.Replies[1].At.Equal(f.c.now) ||
		!got.Replies[0].ForwardedAt.IsZero() || !got.Replies[1].ForwardedAt.IsZero() || !got.UpdatedAt.Equal(f.c.now) {
		t.Errorf("réponses : %+v (UpdatedAt %v)", got, got.UpdatedAt)
	}
}

func TestReplyPointRefusesClosedAndApproval(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _ := pointFixture(t)
	if err := f.s.OpenPoint(ctx, assignee, board.Point{ID: "a", Kind: board.KindApproval, Title: "Je pousse ?"}); err != nil {
		t.Fatal(err)
	}
	err := f.s.ReplyPoint(ctx, "a", board.Gabriel, "oui")
	if !errors.Is(err, board.ErrInvalid) || !strings.Contains(err.Error(), "session") || strings.Contains(err.Error(), "()") {
		t.Errorf("approval : %v (doit dire de répondre dans la session, sans parenthèses vides)", err)
	}
	withWhere := board.Point{ID: "b", Kind: board.KindApproval, Title: "Je pousse ?", SessionID: "aaaaaaaa"}
	if err := f.s.OpenPoint(ctx, assignee, withWhere); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReplyPoint(ctx, "b", board.Gabriel, "oui"); err == nil || !strings.Contains(err.Error(), "claude attach aaaaaaaa") {
		t.Errorf("approval avec session : %v (doit citer où répondre)", err)
	}
	for name, text := range map[string]string{"vide": "", "blanc": " \t\n", "2 001 runes": strings.Repeat("é", 2001)} {
		if err := f.s.ReplyPoint(ctx, "q", board.Gabriel, text); !errors.Is(err, board.ErrInvalid) {
			t.Errorf("%s : %v", name, err)
		}
	}
	if err := f.s.ReplyPoint(ctx, "q", board.Gabriel, strings.Repeat("é", 2000)); err != nil {
		t.Errorf("2 000 runes : %v", err)
	}
	if err := f.s.ClosePoint(ctx, "q", assignee, "fait"); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReplyPoint(ctx, "q", board.Gabriel, "trop tard"); !errors.Is(err, board.ErrClosed) {
		t.Errorf("point fermé : %v", err)
	}
	if err := f.s.ReplyPoint(ctx, "absent", board.Gabriel, "x"); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("point absent : %v", err)
	}
	if n := len(f.m.d.points["q"].Replies); n != 1 {
		t.Errorf("réponses gardées : %d", n)
	}
}

func TestMarkForwardedOnlyChef(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _ := pointFixture(t)
	for _, text := range []string{"un", "deux"} {
		if err := f.s.ReplyPoint(ctx, "q", board.Gabriel, text); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.s.MarkForwarded(ctx, "q", assignee, 2); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("session : %v", err)
	}
	if _, err := f.s.MarkForwarded(ctx, "q", board.Gabriel, 2); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("Gabriel : %v", err)
	}
	for _, upto := range []int{-1, 3} {
		if _, err := f.s.MarkForwarded(ctx, "q", chef, upto); !errors.Is(err, board.ErrInvalid) {
			t.Errorf("upto %d : %v", upto, err)
		}
	}
	f.c.tick()
	first := f.c.now
	n, err := f.s.MarkForwarded(ctx, "q", chef, 1)
	if err != nil || n != 1 {
		t.Fatalf("une réponse : %d, %v", n, err)
	}
	f.c.tick()
	n, err = f.s.MarkForwarded(ctx, "q", chef, 2)
	if err != nil || n != 1 {
		t.Fatalf("la seconde : %d, %v", n, err)
	}
	got := f.m.d.points["q"].Replies
	if !got[0].ForwardedAt.Equal(first) || !got[1].ForwardedAt.Equal(f.c.now) {
		t.Errorf("la première garde sa date : %+v", got)
	}
	if n, err = f.s.MarkForwarded(ctx, "q", chef, 2); err != nil || n != 0 {
		t.Errorf("rien de neuf : %d, %v", n, err)
	}
	if _, err := f.s.MarkForwarded(ctx, "absent", chef, 0); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("point absent : %v", err)
	}
}

func TestMarkForwardedLeavesLaterReplies(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _ := pointFixture(t)
	for _, text := range []string{"un", "deux"} {
		if err := f.s.ReplyPoint(ctx, "q", board.Gabriel, text); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.s.MarkForwarded(ctx, "q", chef, 1); err != nil {
		t.Fatal(err)
	}
	snap, err := f.s.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pending := board.PendingReplies(snap)
	if len(pending) != 1 || pending[0].First != 1 || len(pending[0].Replies) != 1 || pending[0].Replies[0].Text != "deux" {
		t.Errorf("en attente : %+v", pending)
	}
}

func TestPendingRepliesIncludesClosedPoints(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _ := pointFixture(t)
	if err := f.s.ReplyPoint(ctx, "q", board.Gabriel, "oui"); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ClosePoint(ctx, "q", assignee, "fait"); err != nil {
		t.Fatal(err)
	}
	snap, err := f.s.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pending := board.PendingReplies(snap)
	if len(pending) != 1 || pending[0].Point.ID != "q" || pending[0].Point.Open || len(pending[0].Replies) != 1 {
		t.Fatalf("en attente : %+v", pending)
	}
	if n, err := f.s.MarkForwarded(ctx, "q", chef, 1); err != nil || n != 1 {
		t.Errorf("transmettre sur un point fermé : %d, %v", n, err)
	}
	snap, _ = f.s.Snapshot(ctx)
	if got := board.PendingReplies(snap); len(got) != 0 {
		t.Errorf("après transmission : %+v", got)
	}
}

func TestPendingRepliesOrderedByCreation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	for _, id := range []string{"b", "a", "c"} {
		f.c.now = f.c.now.Add(time.Minute)
		if err := f.s.OpenPoint(ctx, assignee, question(id)); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []board.ID{"c", "a"} {
		if err := f.s.ReplyPoint(ctx, id, board.Gabriel, "x"); err != nil {
			t.Fatal(err)
		}
	}
	snap, _ := f.s.Snapshot(ctx)
	var ids []board.ID
	for _, p := range board.PendingReplies(snap) {
		ids = append(ids, p.Point.ID)
	}
	if len(ids) != 2 || ids[0] != "a" || ids[1] != "c" {
		t.Errorf("ordre : %v", ids)
	}
}

func TestRemoveItemRefusedWhileOpenPointCarriesIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newItems(t)
	f.put("c", build)
	p := question("q")
	p.Item = "c"
	if err := f.s.OpenPoint(ctx, assignee, p); err != nil {
		t.Fatal(err)
	}
	err := f.s.RemoveItem(ctx, "c", chef)
	if !errors.Is(err, board.ErrTransition) || !strings.Contains(err.Error(), "q") {
		t.Errorf("point ouvert : %v (doit nommer le point)", err)
	}
	if err := f.s.ClosePoint(ctx, "q", assignee, "fait"); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RemoveItem(ctx, "c", chef); err != nil {
		t.Errorf("après la fermeture : %v", err)
	}
	if got := f.m.d.points["q"]; got.Item != "" {
		t.Errorf("le point fermé garde la carte retirée : %+v", got)
	}
}

func TestImportPointRepliesChecked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	at := t0.Add(-time.Hour)
	good := board.Point{ID: "g", Kind: "question", Title: "Q", Replies: []board.Reply{
		{At: at, Text: "a", ForwardedAt: at}, {At: at, Text: "b"}}}
	s, m, _ := newService(t)
	if err := s.Import(ctx, board.Snapshot{Points: []board.Point{good}}); err != nil {
		t.Fatal(err)
	}
	if got := m.d.points["g"]; len(got.Replies) != 2 || !got.Replies[0].ForwardedAt.Equal(at) {
		t.Errorf("import : %+v", got)
	}
	for name, replies := range map[string][]board.Reply{
		"texte vide":              {{At: at, Text: " "}},
		"At nul":                  {{Text: "a"}},
		"transmise après une non": {{At: at, Text: "a"}, {At: at, Text: "b", ForwardedAt: at}},
	} {
		s2, _, _ := newService(t)
		bad := board.Point{ID: "b", Kind: "question", Title: "Q", Replies: replies}
		if err := s2.Import(ctx, board.Snapshot{Points: []board.Point{bad}}); !errors.Is(err, board.ErrInvalid) {
			t.Errorf("%s : %v", name, err)
		}
	}
}
