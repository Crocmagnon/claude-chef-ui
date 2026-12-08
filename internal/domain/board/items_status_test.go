package board_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestSetItemStatusWritesWholeStatus(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", build)
	f.c.tick()
	if err := f.s.SetItemStatus(context.Background(), "c", assignee, "Ligne 1\nLigne 2\n"); err != nil {
		t.Fatal(err)
	}
	got := f.item("c")
	if got.Status != "Ligne 1\nLigne 2" || !got.StatusAt.Equal(f.c.now) || got.StatusBy != assignee || !got.StateAt.Equal(t0) {
		t.Errorf("après écriture : %+v", got)
	}
	if !got.IsNew() {
		t.Error("un état jamais lu doit être nouveau")
	}
}

func TestSetItemStatusRefusesTooLong(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", build)
	ctx := context.Background()
	err := f.s.SetItemStatus(ctx, "c", assignee, strings.Repeat("é", 1201))
	if !errors.Is(err, board.ErrInvalid) || !strings.Contains(err.Error(), "1200") {
		t.Errorf("1 201 runes : %v", err)
	}
	err = f.s.SetItemStatus(ctx, "c", assignee, strings.Repeat("é", 121)+"\nsuite")
	if !errors.Is(err, board.ErrInvalid) || !strings.Contains(err.Error(), "120") {
		t.Errorf("première ligne de 121 runes : %v", err)
	}
	// 12 lignes de 99 runes, leurs 11 sauts et un dernier rune : 1 200 runes.
	atLimit := strings.TrimSuffix(strings.Repeat(strings.Repeat("é", 99)+"\n", 12), "\n") + "é"
	if n := len([]rune(atLimit)); n != 1200 {
		t.Fatalf("test mal écrit : %d runes", n)
	}
	if err := f.s.SetItemStatus(ctx, "c", assignee, atLimit); err != nil {
		t.Errorf("1 200 runes en lignes courtes : %v", err)
	}
}

func TestSetItemStatusEmptyClears(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", build)
	ctx := context.Background()
	if err := f.s.SetItemStatus(ctx, "c", assignee, "un état"); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetItemStatus(ctx, "c", assignee, "  \n"); err != nil {
		t.Fatal(err)
	}
	got := f.item("c")
	if got.Status != "" || !got.StatusAt.IsZero() || got.StatusBy != "" || got.IsNew() {
		t.Errorf("après effacement : %+v", got)
	}
}

func TestSetItemStatusRefusesGabrielAndDropped(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", build)
	f.put("d", dropped)
	ctx := context.Background()
	if err := f.s.SetItemStatus(ctx, "c", gabriel, "x"); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("Gabriel : %v", err)
	}
	if err := f.s.SetItemStatus(ctx, "d", chef, "x"); !errors.Is(err, board.ErrTransition) {
		t.Errorf("carte écartée : %v", err)
	}
	if err := f.s.SetItemStatus(ctx, "absente", chef, "x"); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("carte absente : %v", err)
	}
}

func TestMarkItemReadKeepsNewerStatusNew(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", build)
	ctx := context.Background()
	f.c.tick()
	t1 := f.c.now
	if err := f.s.SetItemStatus(ctx, "c", assignee, "premier"); err != nil {
		t.Fatal(err)
	}
	if err := f.s.MarkItemRead(ctx, "c", board.Gabriel, t1); err != nil {
		t.Fatal(err)
	}
	if got := f.item("c"); got.IsNew() || !got.ReadAt.Equal(t1) {
		t.Errorf("après « lu » : %+v", got)
	}
	f.c.tick()
	if err := f.s.SetItemStatus(ctx, "c", assignee, "second"); err != nil {
		t.Fatal(err)
	}
	if err := f.s.MarkItemRead(ctx, "c", board.Gabriel, t1); err != nil {
		t.Fatal(err)
	}
	if got := f.item("c"); !got.IsNew() || !got.ReadAt.Equal(t1) {
		t.Errorf("« lu » sur un état périmé : %+v", got)
	}
}

func TestStatusAtIsWholeSeconds(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", build)
	ctx := context.Background()
	f.c.now = time.Date(2026, 12, 5, 12, 0, 0, 700_000_000, time.UTC)
	if err := f.s.SetItemStatus(ctx, "c", assignee, "x"); err != nil {
		t.Fatal(err)
	}
	got := f.item("c")
	if want := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC); !got.StatusAt.Equal(want) {
		t.Fatalf("StatusAt = %v, want %v", got.StatusAt, want)
	}
	served, err := time.Parse(time.RFC3339, got.StatusAt.UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.MarkItemRead(ctx, "c", board.Gabriel, served); err != nil {
		t.Fatal(err)
	}
	if f.item("c").IsNew() {
		t.Error("l'heure servie à la seconde doit éteindre la carte")
	}
}

func TestMarkItemReadRefusesDropped(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", dropped, func(it *board.Item) { it.Status, it.StatusAt = "x", t0 })
	err := f.s.MarkItemRead(context.Background(), "c", board.Gabriel, t0)
	if !errors.Is(err, board.ErrTransition) || !f.item("c").ReadAt.IsZero() {
		t.Errorf("err = %v, carte %+v", err, f.item("c"))
	}
	if err := f.s.MarkItemRead(context.Background(), "absente", board.Gabriel, t0); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("carte absente : %v", err)
	}
}

func TestMarkItemReadIgnoresFutureAndOlder(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	t1, t2 := t0.Add(time.Minute), t0.Add(2*time.Minute)
	f.put("c", build, func(it *board.Item) { it.Status, it.StatusAt, it.StatusBy, it.ReadAt = "x", t1, assignee, t1 })
	ctx := context.Background()
	if err := f.s.MarkItemRead(ctx, "c", board.Gabriel, t2); !errors.Is(err, board.ErrInvalid) {
		t.Errorf("statusAt après celui de l'état : %v", err)
	}
	if err := f.s.MarkItemRead(ctx, "c", board.Gabriel, t0); err != nil || !f.item("c").ReadAt.Equal(t1) {
		t.Errorf("statusAt plus ancien : err %v, ReadAt %v", err, f.item("c").ReadAt)
	}
	if !f.item("c").UpdatedAt.Equal(t0) {
		t.Errorf("« lu » ne modifie pas la carte : UpdatedAt %v", f.item("c").UpdatedAt)
	}
}

func TestImportItemsKeepsStatusAndChecksLengths(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	ctx := context.Background()
	f.c.tick()
	ok := board.Item{ID: "i-a", Project: "p", Title: "T", State: validate, Status: "état", StatusAt: t0, StatusBy: "w", ReadAt: t0}
	bad := board.Item{ID: "i-b", Project: "p", Title: "T", State: validate, Status: strings.Repeat("a", 1201), StatusAt: t0, StatusBy: "w"}
	if err := f.s.Import(ctx, importSnap(bad)); !errors.Is(err, board.ErrInvalid) {
		t.Errorf("état trop long à l'import : %v", err)
	}
	if err := f.s.Import(ctx, importSnap(ok)); err != nil {
		t.Fatal(err)
	}
	if got := f.item("i-a"); got.Status != "état" || !got.StatusAt.Equal(t0) || got.StatusBy != "w" || !got.ReadAt.Equal(t0) {
		t.Errorf("import : %+v", got)
	}
}

// Le cas du point de vigilance : « Lu » sur s1 alors que s2 vient d'être écrit, s1 n'ayant jamais été lu.
func TestMarkItemReadOnStaleStatusNeverReadKeepsCardNew(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", build)
	ctx := context.Background()
	f.c.tick()
	t1 := f.c.now
	if err := f.s.SetItemStatus(ctx, "c", assignee, "s1"); err != nil {
		t.Fatal(err)
	}
	f.c.tick()
	if err := f.s.SetItemStatus(ctx, "c", assignee, "s2"); err != nil {
		t.Fatal(err)
	}
	if err := f.s.MarkItemRead(ctx, "c", board.Gabriel, t1); err != nil {
		t.Fatal(err)
	}
	if got := f.item("c"); !got.IsNew() || !got.ReadAt.Equal(t1) {
		t.Errorf("« Lu » sur s1 : %+v, la carte doit rester nouvelle", got)
	}
}

func TestMarkItemReadAfterClearIsHarmless(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", build, func(it *board.Item) { it.Status, it.StatusAt, it.StatusBy = "x", t0, assignee })
	ctx := context.Background()
	if err := f.s.SetItemStatus(ctx, "c", assignee, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.s.MarkItemRead(ctx, "c", board.Gabriel, t0); err != nil || !f.item("c").ReadAt.IsZero() {
		t.Errorf("« Lu » sur un état effacé : %v, %+v", err, f.item("c"))
	}
}

func TestMarkItemReadErrorIsReadable(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", build, func(it *board.Item) { it.Status, it.StatusAt, it.StatusBy = "x", t0, assignee })
	err := f.s.MarkItemRead(context.Background(), "c", board.Gabriel, t0.Add(time.Hour))
	if !errors.Is(err, board.ErrInvalid) || !strings.Contains(err.Error(), "2026-12-04T10:00:00Z") {
		t.Errorf("err = %v", err)
	}
}

func TestSetItemWaitingChangeMakesCardNew(t *testing.T) {
	t.Parallel()
	f := newItems(t)
	f.put("c", build)
	ctx := context.Background()
	f.c.now = t0.Add(1500 * time.Millisecond)
	if err := f.s.SetItem(ctx, "c", chef, board.ItemPatch{Waiting: new(board.Line("la X4 Pro"))}); err != nil {
		t.Fatal(err)
	}
	got := f.item("c")
	if !got.WaitingAt.Equal(t0.Add(time.Second)) || !got.IsNew() || got.Status != "" || !got.StatusAt.IsZero() {
		t.Fatalf("après pose : %+v (WaitingAt à la seconde, état intact)", got)
	}
	if err := f.s.MarkItemRead(ctx, "c", board.Gabriel, got.NewAt()); err != nil || f.item("c").IsNew() {
		t.Fatalf("« Lu » : %v, %+v", err, f.item("c"))
	}
	// Même attente reposée : rien ne change.
	f.c.tick()
	if err := f.s.SetItem(ctx, "c", chef, board.ItemPatch{Waiting: new(board.Line("la X4 Pro"))}); err != nil || f.item("c").IsNew() {
		t.Errorf("attente inchangée : %v, %+v", err, f.item("c"))
	}
	// Levée : nouvelle de nouveau.
	if err := f.s.SetItem(ctx, "c", chef, board.ItemPatch{Waiting: new(board.Line(""))}); err != nil || !f.item("c").IsNew() {
		t.Errorf("attente levée : %v, %+v", err, f.item("c"))
	}
	// Un autre champ ne touche pas WaitingAt.
	if err := f.s.MarkItemRead(ctx, "c", board.Gabriel, f.item("c").NewAt()); err != nil {
		t.Fatal(err)
	}
	f.c.tick()
	if err := f.s.SetItem(ctx, "c", chef, board.ItemPatch{Text: new("autre")}); err != nil || f.item("c").IsNew() {
		t.Errorf("texte changé : %v, %+v", err, f.item("c"))
	}
}

func TestNewAtIsLatestOfStatusAndWaiting(t *testing.T) {
	t.Parallel()
	t1, t2 := t0.Add(time.Minute), t0.Add(2*time.Minute)
	for name, tt := range map[string]struct {
		it   board.Item
		want time.Time
	}{
		"rien":              {board.Item{}, time.Time{}},
		"état":              {board.Item{StatusAt: t1}, t1},
		"attente":           {board.Item{WaitingAt: t2}, t2},
		"état puis attente": {board.Item{StatusAt: t1, WaitingAt: t2}, t2},
		"attente puis état": {board.Item{StatusAt: t2, WaitingAt: t1}, t2},
	} {
		if got := tt.it.NewAt(); !got.Equal(tt.want) {
			t.Errorf("%s : NewAt %v, want %v", name, got, tt.want)
		}
	}
}
