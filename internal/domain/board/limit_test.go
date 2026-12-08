package board_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

func TestActiveSessions(t *testing.T) {
	t.Parallel()
	run, done := board.SessionState("run"), board.SessionState("done")
	lines := []board.SessionLine{
		{Name: "a", State: run, Role: "worker"},
		{Name: "b", State: done, Role: "worker"},
		{Name: "c"}, // sans état : vivante
		{Name: "d", State: "you", Role: "worker"},
		{Name: "e", State: done},
		{Name: board.Chef, State: run},
		{Name: "rev-a", State: "hold", Role: board.RoleReviewer, Item: "on-a"},
		{Name: "rev-b1", State: run, Role: board.RoleReviewer, Item: "on-b"},
		{Name: "rev-b2", State: run, Role: board.RoleReviewer, Item: "on-b"},
		{Name: "rev-none", State: run, Role: board.RoleReviewer, Item: "unassigned"},
		{Name: "rev-nocard", State: run, Role: board.RoleReviewer},
		{Name: "rev-done", State: done, Role: board.RoleReviewer, Item: "on-e"},
	}
	items := []board.Item{
		{ID: "on-a", State: review, Assignee: "a"},
		{ID: "on-b", State: review, Assignee: "b"},
		{ID: "on-e", State: review, Assignee: "e"},
		{ID: "unassigned", State: review},
	}
	got := board.ActiveSessions(lines, items)
	want := []board.ID{"a", "b", "c", "d", "rev-nocard", "rev-none"}
	if !slices.Equal(got, want) {
		t.Fatalf("ActiveSessions = %v, want %v", got, want)
	}
}

func TestChefLimitDefault(t *testing.T) {
	t.Parallel()
	if got := (board.ChefMeta{}).Limit(); got != 3 {
		t.Errorf("Limit() sans valeur = %d, want 3", got)
	}
	if got := (board.ChefMeta{SessionLimit: 5}).Limit(); got != 5 {
		t.Errorf("Limit() = %d, want 5", got)
	}
}

// fourSessions : les trois lignes de newItems plus worker-d, sans carte.
func fourSessions(t *testing.T) itemFixture {
	t.Helper()
	f := newItems(t)
	if err := f.s.SetSession(context.Background(), "worker-d", board.SessionPatch{SessionID: new(sessions.ShortID("dddddddd"))}); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestMoveItemRefusedOverSessionLimit(t *testing.T) {
	t.Parallel()
	for _, to := range []board.ItemState{design, build} {
		t.Run(string(to), func(t *testing.T) {
			t.Parallel()
			f := fourSessions(t)
			f.put("c", ready)
			err := f.s.MoveItem(context.Background(), "c", to, chef, board.MoveOpts{Assignee: "worker-d"})
			if !errors.Is(err, board.ErrTransition) || !strings.Contains(err.Error(), "limite de 3 sessions atteinte") ||
				!strings.Contains(err.Error(), "worker-a, worker-b, worker-c, worker-d") {
				t.Fatalf("err = %v", err)
			}
			if got := f.item("c"); got.State != ready || got.Assignee != "" {
				t.Fatalf("carte changée : %+v", got)
			}
		})
	}
}

func TestMoveItemAtSessionLimitAllowed(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", ready)
	if err := f.s.MoveItem(context.Background(), "c", build, chef, board.MoveOpts{Assignee: assignee}); err != nil {
		t.Fatal(err)
	}
}

func TestMoveItemToBusySessionIgnoresLimit(t *testing.T) {
	t.Parallel()
	f := fourSessions(t)
	f.put("b1", build) // portée par worker-a
	f.put("c", ready)
	if err := f.s.MoveItem(context.Background(), "c", design, chef, board.MoveOpts{Assignee: assignee}); err != nil {
		t.Fatalf("une session qui porte déjà une carte en reçoit une autre : %v", err)
	}
}

func TestMoveItemRaisedLimitAllows(t *testing.T) {
	t.Parallel()
	f := fourSessions(t)
	ctx := context.Background()
	if err := f.s.SetSessionLimit(ctx, gabriel, 4); err != nil {
		t.Fatal(err)
	}
	f.put("c", ready)
	if err := f.s.MoveItem(ctx, "c", build, chef, board.MoveOpts{Assignee: "worker-d"}); err != nil {
		t.Fatal(err)
	}
}

func TestMoveItemSendbackIgnoresLimit(t *testing.T) {
	t.Parallel()
	f := fourSessions(t)
	f.put("t", trial)
	if err := f.s.MoveItem(context.Background(), "t", build, gabriel, board.MoveOpts{Note: new("ça casse")}); err != nil {
		t.Fatal(err)
	}
}

func TestSetSessionLimitBounds(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	for _, n := range []int{0, -1, 21} {
		if err := f.s.SetSessionLimit(ctx, gabriel, n); !errors.Is(err, board.ErrInvalid) {
			t.Errorf("SetSessionLimit(%d) = %v, want ErrInvalid", n, err)
		}
	}
	for _, n := range []int{1, 20} {
		if err := f.s.SetSessionLimit(ctx, gabriel, n); err != nil {
			t.Errorf("SetSessionLimit(%d) = %v", n, err)
		}
		if got := f.m.d.chef.SessionLimit; got != n {
			t.Errorf("limite = %d, want %d", got, n)
		}
	}
}

func TestSetSessionLimitJournalsRaiseFromPage(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	limits := func() int {
		n := 0
		for _, g := range f.m.d.gestures {
			if g.Kind == board.GestureLimit {
				n++
			}
		}
		return n
	}
	steps := []struct {
		as   string
		n    int
		want int
	}{
		{gabriel, 5, 1}, // 3 → 5 : hausse
		{gabriel, 5, 1}, // inchangée
		{gabriel, 4, 1}, // baisse
		{chef, 6, 1},    // hausse par le chef : rien à lui dire
		{gabriel, 7, 2},
	}
	for _, s := range steps {
		if err := f.s.SetSessionLimit(ctx, s.as, s.n); err != nil {
			t.Fatal(err)
		}
		if got := limits(); got != s.want {
			t.Fatalf("après %s → %d : %d gestes limit, want %d", s.as, s.n, got, s.want)
		}
	}
	if f.m.d.chef.PageWriteAt.IsZero() {
		t.Error("PageWriteAt non posé par la page")
	}
}

func TestSetChefSessionLimit(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	if err := f.s.SetChef(ctx, board.ChefPatch{SessionLimit: new(7)}); err != nil {
		t.Fatal(err)
	}
	if got := f.m.d.chef.SessionLimit; got != 7 {
		t.Errorf("limite = %d, want 7", got)
	}
	if err := f.s.SetChef(ctx, board.ChefPatch{SessionLimit: new(0)}); !errors.Is(err, board.ErrInvalid) {
		t.Errorf("SetChef(0) = %v, want ErrInvalid", err)
	}
}

func TestImportRefusesSessionLimitOutOfBounds(t *testing.T) {
	t.Parallel()
	s, _, _ := newService(t)
	err := s.Import(context.Background(), board.Snapshot{Chef: board.ChefMeta{SessionLimit: 21, UpdatedAt: t0}})
	if !errors.Is(err, board.ErrInvalid) || !strings.Contains(err.Error(), "limite") {
		t.Fatalf("err = %v", err)
	}
}
