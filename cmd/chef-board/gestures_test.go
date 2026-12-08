package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/sqlitestore"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// asPage ouvre la base du test et rend le service de la page, qui écrit sous le nom de Gabriel,
// comme le serveur ; clock vaut la fixture si nil.
func (b *fixture) asPage(clock func() time.Time) *board.Service {
	b.t.Helper()
	st, err := sqlitestore.Open(b.db)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { _ = st.Close() })
	if clock == nil {
		clock = func() time.Time { return b.now }
	}
	return board.New(st, clock)
}

// gestureBoard : quatre gestes écrits par la page : validate p-a (1), validate p-c (2), renvoi de
// p-c (3), pause complète (4).
func gestureBoard(t *testing.T) *fixture {
	t.Helper()
	b := newBoard(t)
	b.ok("project", "set", "p", "--title", "P")
	b.ok("session", "set", "w", "--session-id", "0123abcd")
	b.ok("item", "add", "p-a", "--project", "p", "--title", "A", "--as", "chef")
	b.ok("item", "add", "p-c", "--project", "p", "--title", "C", "--as", "chef")
	ctx := context.Background()
	page := b.asPage(nil)
	step := func() { b.now = b.now.Add(time.Minute) }
	step()
	if err := page.MoveItem(ctx, "p-a", board.ItemReady, board.Gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	step()
	if err := page.MoveItem(ctx, "p-c", board.ItemReady, board.Gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	b.ok("item", "move", "p-c", "build", "--assignee", "w", "--as", "chef")
	b.ok("item", "move", "p-c", "trial", "--as", "chef")
	step()
	note := "le bouton ne répond pas"
	if err := page.MoveItem(ctx, "p-c", board.ItemBuild, board.Gabriel, board.MoveOpts{Note: &note}); err != nil {
		t.Fatal(err)
	}
	step()
	if err := page.SetPause(ctx, board.Gabriel, board.PauseFull); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestGestureCommands(t *testing.T) {
	b := gestureBoard(t)
	all := b.list("gestures")
	if len(all) != 4 {
		t.Fatalf("gestes : %v", all)
	}
	if all[0]["kind"] != "validate" || all[0]["item"] != "p-a" || all[0]["itemTitle"] != "A" ||
		all[2]["kind"] != "sendback" || all[2]["note"] != "le bouton ne répond pas" ||
		all[3]["kind"] != "pause" || all[3]["pauseTo"] != "full" || all[3]["pauseFrom"] != nil {
		t.Errorf("journal : %v", all)
	}
	if text := b.ok("list", "gestures"); !strings.Contains(text, "sendback") || !strings.Contains(text, "→full") {
		t.Errorf("texte : %q", text)
	}
	if got := b.list("gestures", "--pending"); len(got) != 4 {
		t.Errorf("non traités : %v", got)
	}

	b.fails("réservé au chef", "gesture", "done", "--upto", "2", "--as", "w")
	b.fails("hors de 1 à 4", "gesture", "done", "--upto", "5", "--as", "chef")
	if out := b.ok("gesture", "done", "--upto", "2", "--as", "chef"); out != "2 gestes marqués traités\n" {
		t.Errorf("sortie : %q", out)
	}
	if got := b.list("gestures", "--pending"); len(got) != 2 || got[0]["id"] != float64(3) {
		t.Errorf("non traités après done : %v", got)
	}
	if out := b.ok("gesture", "done", "--upto", "2", "--as", "chef"); out != "0 gestes marqués traités\n" {
		t.Errorf("rappel : %q", out)
	}

	if out := b.ok("gesture", "hold", "3", "--as", "chef"); out != "" {
		t.Errorf("hold écrit %q", out)
	}
	held := b.list("gestures")[2]
	if held["held"] != true || held["handledAt"] == nil {
		t.Errorf("geste retenu : %v", held)
	}
	if got := b.list("gestures", "--pending"); len(got) != 1 {
		t.Errorf("non traités après hold : %v", got)
	}
	b.fails("introuvable", "gesture", "hold", "9", "--as", "chef")
	b.fails("réservé au chef", "gesture", "release", "3", "--as", "w")
	if out := b.ok("gesture", "release", "3", "--as", "chef"); out != "" {
		t.Errorf("release écrit %q", out)
	}
	released := b.list("gestures")[2]
	if released["held"] != nil || released["handledAt"] == nil {
		t.Errorf("geste relâché : %v", released)
	}
}

func TestGetChefShowsHandling(t *testing.T) {
	b := gestureBoard(t)
	b.now = b.now.Add(time.Minute)
	svc := b.asPage(nil)
	ctx := context.Background()
	if err := svc.BeginBoardWait(ctx, false); err != nil {
		t.Fatal(err)
	}
	b.now = b.now.Add(time.Minute)
	replies := t0.Add(time.Hour)
	if err := svc.MarkHandling(ctx, board.Wake{GesturesUpto: 4, RepliesUpto: replies}); err != nil {
		t.Fatal(err)
	}
	got := b.get("chef", "")
	want := map[string]any{
		"pageWriteAt":            "2026-12-04T09:04:00Z",
		"gesturesListeningAt":    "2026-12-04T09:05:00Z",
		"gesturesListeningSince": "2026-12-04T09:05:00Z",
		"handlingAt":             "2026-12-04T09:06:00Z",
		"handlingUpto":           float64(4),
		"handlingRepliesUpto":    "2026-12-04T10:00:00Z",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}

func TestListItemsStateUsesColumnOrder(t *testing.T) {
	b := newBoard(t)
	b.ok("project", "set", "a", "--title", "A")
	b.ok("project", "set", "b", "--title", "B")
	b.ok("item", "add", "a-x", "--project", "a", "--title", "X", "--as", "chef")
	b.ok("item", "add", "b-y", "--project", "b", "--title", "Y", "--due", "2026-12-04", "--as", "chef")
	page := b.asPage(nil)
	for _, id := range []board.ID{"a-x", "b-y"} {
		if err := page.MoveItem(context.Background(), id, board.ItemReady, board.Gabriel, board.MoveOpts{}); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(flags ...string) string {
		var out []string
		for _, it := range b.list("items", flags...) {
			out = append(out, it["id"].(string))
		}
		return strings.Join(out, " ")
	}
	if got := ids("--state", "ready"); got != "b-y a-x" {
		t.Errorf("--state ready : %s, want l'ordre de la colonne (datée d'abord)", got)
	}
	if got := ids("--state", "ready", "--project", "a"); got != "a-x" {
		t.Errorf("--project : %s", got)
	}
	if got := ids(); got != "a-x b-y" {
		t.Errorf("sans --state : %s, want l'ordre par projet", got)
	}
	if got := ids("--due"); got != "b-y" {
		t.Errorf("--due : %s", got)
	}
}

// runReal lance chef-board avec l'horloge réelle.
func (b *fixture) runReal(args ...string) result {
	var out, errOut bytes.Buffer
	code := run(append([]string{"-db", b.db}, args...), func(k string) string { return b.env[k] }, time.Now,
		strings.NewReader(""), &out, &errOut)
	return result{code, out.String(), errOut.String()}
}

type boardWake struct {
	Gestures []struct {
		ID                 int
		Kind               string
		PauseFrom, PauseTo string
	}
	GesturesUpto int
}

func decodeBoardWake(t *testing.T, r result) boardWake {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("code %d, %s", r.code, r.errOut)
	}
	var w boardWake
	if err := json.Unmarshal([]byte(r.out), &w); err != nil {
		t.Fatalf("sortie : %v\n%s", err, r.out)
	}
	return w
}

// Une bascule de pause faite pendant que le chef traite la précédente le réveille, de bout en bout
// sur une vraie base.
func TestWaitBoardWakesOnPauseFlipDuringHandling(t *testing.T) {
	b := newBoard(t)
	b.ok("project", "set", "p", "--title", "P") // crée la base
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	defer func(old func() (context.Context, context.CancelFunc)) { waitContext = old }(waitContext)
	waitContext = func() (context.Context, context.CancelFunc) { return ctx, func() {} }
	page := b.asPage(time.Now)

	if err := page.SetPause(ctx, board.Gabriel, board.PauseFull); err != nil {
		t.Fatal(err)
	}
	done := make(chan result, 1)
	go func() { done <- b.runReal("wait", "board", "--quiet", "300ms", "--interval", "100ms") }()
	w := decodeBoardWake(t, awaitResult(t, done))
	if len(w.Gestures) != 1 || w.Gestures[0].ID != 1 || w.Gestures[0].PauseFrom != "" || w.Gestures[0].PauseTo != "full" || w.GesturesUpto != 1 {
		t.Fatalf("premier réveil : %+v", w)
	}

	// Le chef traite : la page bascule pendant ce temps.
	for _, p := range []board.PauseLevel{board.PauseStart, board.PauseFull} {
		if err := page.SetPause(ctx, board.Gabriel, p); err != nil {
			t.Fatal(err)
		}
	}
	lastWrite := time.Now()
	if out := b.runReal("gesture", "done", "--upto", "1", "--as", "chef"); out.code != 0 {
		t.Fatalf("gesture done : %s", out.errOut)
	}
	go func() { done <- b.runReal("wait", "board", "--quiet", "300ms", "--interval", "100ms") }()
	w = decodeBoardWake(t, awaitResult(t, done))
	if d := time.Since(lastWrite); d < 290*time.Millisecond || d > 3*time.Second {
		t.Errorf("réveil %v après la dernière écriture de la page, want entre 300 ms et 3 s", d)
	}
	if len(w.Gestures) != 2 || w.Gestures[0].ID != 2 || w.Gestures[0].PauseFrom != "full" || w.Gestures[0].PauseTo != "start" ||
		w.Gestures[1].ID != 3 || w.Gestures[1].PauseFrom != "start" || w.Gestures[1].PauseTo != "full" || w.GesturesUpto != 3 {
		t.Errorf("second réveil : %+v", w)
	}
}
