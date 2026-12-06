package main

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/sqlitestore"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// runAsync lance la commande à l'heure réelle : le calme de wait board se mesure à l'horloge.
func runAsync(b *fixture, args ...string) <-chan result {
	done := make(chan result, 1)
	go func() { done <- b.runReal(args...) }()
	return done
}

func awaitResult(t *testing.T, done <-chan result) result {
	t.Helper()
	select {
	case r := <-done:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("la commande ne rend pas la main")
		return result{}
	}
}

// reply écrit une réponse de Gabriel comme le serveur de la page.
func (b *fixture) reply(id, text string) {
	b.t.Helper()
	st, err := sqlitestore.Open(b.db)
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if err := board.New(st, func() time.Time { return b.now }).ReplyPoint(context.Background(), board.ID(id), board.Gabriel, text); err != nil {
		b.t.Fatal(err)
	}
}

func TestWaitBoardRepliesThenForwarded(t *testing.T) {
	b := newBoard(t)
	b.ok("project", "set", "p", "--title", "P")
	b.ok("item", "add", "p-a", "--project", "p", "--title", "T", "--as", "chef")
	b.ok(openPoint("w-q", "w", "--item", "p-a")...)
	if got := b.get("points", "w-q"); got["item"] != "p-a" {
		t.Fatalf("point : %v", got)
	}

	done := runAsync(b, "wait", "board", "--quiet", "100ms", "--interval", "100ms")
	select {
	case r := <-done:
		t.Fatalf("rendu sans réponse : %+v", r)
	case <-time.After(300 * time.Millisecond):
	}
	b.now = t0.Add(time.Minute)
	b.reply("w-q", "oui, sur le port 8080")
	r := awaitResult(t, done)
	if r.code != 0 {
		t.Fatalf("code %d, %s", r.code, r.errOut)
	}
	var woke struct {
		Replies []struct {
			Point, Item, Session string
			Upto                 int
			Replies              []struct {
				Pos  int
				At   string
				Text string
			}
		}
	}
	if err := json.Unmarshal([]byte(r.out), &woke); err != nil {
		t.Fatalf("sortie : %v\n%s", err, r.out)
	}
	got := woke.Replies
	if len(got) != 1 || got[0].Point != "w-q" || got[0].Item != "p-a" || got[0].Session != "w" || got[0].Upto != 1 ||
		len(got[0].Replies) != 1 || got[0].Replies[0].Text != "oui, sur le port 8080" ||
		got[0].Replies[0].At != "2026-12-04T09:01:00Z" {
		t.Fatalf("sortie : %+v", got)
	}

	b.fails("réservée au chef", "point", "forwarded", "w-q", "--upto", "1", "--as", "w")
	b.fails("hors de 0 à 1", "point", "forwarded", "w-q", "--upto", "2", "--as", "chef")
	b.now = t0.Add(2 * time.Minute)
	b.ok("point", "forwarded", "w-q", "--upto", strconv.Itoa(got[0].Upto), "--as", "chef")
	p := b.get("points", "w-q")
	replies, _ := p["replies"].([]any)
	if len(replies) != 1 || replies[0].(map[string]any)["forwardedAt"] != "2026-12-04T09:02:00Z" {
		t.Errorf("réponses après transmission : %v", p["replies"])
	}

	// Plus rien à transmettre : la commande attend de nouveau.
	ctx, cancel := context.WithCancel(t.Context())
	defer func(old func() (context.Context, context.CancelFunc)) { waitContext = old }(waitContext)
	waitContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }
	done = runAsync(b, "wait", "board", "--quiet", "100ms", "--interval", "100ms")
	select {
	case r := <-done:
		t.Fatalf("rendu alors que tout est transmis : %+v", r)
	case <-time.After(300 * time.Millisecond):
	}
	cancel()
	awaitResult(t, done)
}

func TestWaitBoardWithoutBaseStopsOnCancelAndCreatesNothing(t *testing.T) {
	b := newBoard(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer func(old func() (context.Context, context.CancelFunc)) { waitContext = old }(waitContext)
	waitContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }
	done := runAsync(b, "wait", "board", "--quiet", "100ms", "--interval", "100ms")
	select {
	case r := <-done:
		t.Fatalf("rendu sans base : %+v", r)
	case <-time.After(300 * time.Millisecond):
	}
	cancel()
	r := awaitResult(t, done)
	if r.code != 1 || r.out != "" || !strings.Contains(r.errOut, "attente interrompue : context canceled") {
		t.Errorf("code %d, sortie %q, stderr %q", r.code, r.out, r.errOut)
	}
	if _, err := os.Stat(b.db); !os.IsNotExist(err) {
		t.Errorf("wait board a créé la base (%v)", err)
	}
}

func TestPointOpenItemMustExistAndItemRmWaits(t *testing.T) {
	b := newBoard(t)
	b.ok("project", "set", "p", "--title", "P")
	b.ok("item", "add", "p-a", "--project", "p", "--title", "T", "--as", "chef")
	b.fails("p-absente", openPoint("w-q", "w", "--item", "p-absente")...)
	b.ok(openPoint("w-q", "w", "--item", "p-a")...)
	b.fails("w-q", "item", "rm", "p-a", "--as", "chef")
	b.ok("point", "edit", "w-q", "--as", "w", "--item", "")
	if got := b.get("points", "w-q"); got["item"] != nil {
		t.Errorf("point détaché : %v", got)
	}
	b.ok("point", "edit", "w-q", "--as", "w", "--item", "p-a")
	b.ok("point", "close", "w-q", "--as", "w", "--outcome", "fait")
	b.ok("item", "rm", "p-a", "--as", "chef")
}
