package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestBlockerCommands(t *testing.T) {
	b := newBoard(t)
	b.ok("project", "set", "p", "--title", "P")
	b.ok("item", "add", "p-a", "--project", "p", "--title", "Carte A", "--as", "chef")
	svc := b.asPage(nil)
	finding := func(item, sit string) board.Finding {
		return board.Finding{Rule: board.BlockerUnattended, Subject: board.ID(item), Item: board.ID(item), Situation: sit}
	}
	if _, err := svc.SyncBlockers(context.Background(), board.BlockerSync{Check: board.BlockerCheck{Found: []board.Finding{
		finding("p-a", board.SituationHold), {Rule: board.BlockerPointUntriaged, Subject: "pt", Situation: board.SituationUntriaged},
	}}, Checked: true, Delay: 45 * time.Second}); err != nil {
		t.Fatal(err)
	}

	all := b.list("blockers")
	if len(all) != 2 || all[0]["id"] != float64(1) || all[0]["rule"] != "unattended" || all[0]["subject"] != "p-a" ||
		all[0]["itemTitle"] != "Carte A" || all[0]["situation"] != board.SituationHold || all[0]["open"] != true ||
		all[0]["startedAt"] == nil || all[0]["handledAt"] != nil {
		t.Fatalf("blockers = %v", all)
	}
	if text := b.ok("list", "blockers"); !strings.Contains(text, "ouvert · unattended · p-a") {
		t.Errorf("texte : %q", text)
	}
	if c := b.get("chef", ""); c["blockersDelay"] != float64(45) || c["blockersCheckedAt"] == nil {
		t.Errorf("get chef : %v", c)
	}

	b.fails("réservé au chef", "blocker", "done", "1", "--as", "w")
	b.fails("des identifiants entiers", "blocker", "done", "1,x", "--as", "chef")
	if out := b.ok("blocker", "done", "1,2", "--as", "chef"); out != "0 épisodes marqués traités\n" {
		t.Errorf("sans --listed, jamais rendus : %q", out)
	}
	if out := b.ok("blocker", "done", "1", "--listed", "--as", "chef"); out != "1 épisode marqué traité\n" {
		t.Errorf("--listed : %q", out)
	}
	b.stdin = "je regarde\n"
	b.ok("blocker", "note", "2", "--text", "-", "--as", "chef")
	got := b.list("blockers")
	if got[0]["handledAt"] == nil || got[0]["notifiedAt"] == nil || got[1]["note"] != "je regarde" || got[1]["handledAt"] == nil {
		t.Errorf("après marquage : %v", got)
	}
	b.fails("introuvable", "blocker", "done", "9", "--as", "chef")
	if open := b.list("blockers", "--open"); len(open) != 2 {
		t.Errorf("--open : %v", open)
	}
}

func TestWaitBoardBlockersThenDone(t *testing.T) {
	b := newBoard(t)
	b.ok("project", "set", "p", "--title", "P")
	b.ok("item", "add", "p-a", "--project", "p", "--title", "Carte A", "--as", "chef")
	if _, err := b.asPage(nil).SyncBlockers(context.Background(), board.BlockerSync{Check: board.BlockerCheck{Found: []board.Finding{
		{Rule: board.BlockerUnattended, Subject: "p-a", Item: "p-a", Situation: board.SituationHold},
	}}}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer func(old func() (context.Context, context.CancelFunc)) { waitContext = old }(waitContext)
	waitContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }
	done := runAsync(b, "wait", "board", "--interval", "100ms")
	select {
	case r := <-done:
		t.Fatalf("rendu sans --blockers : %+v", r)
	case <-time.After(300 * time.Millisecond):
	}
	cancel()
	awaitResult(t, done)

	waitContext = func() (context.Context, context.CancelFunc) { return t.Context(), func() {} }
	r := awaitResult(t, runAsync(b, "wait", "board", "--blockers", "--interval", "100ms"))
	if r.code != 0 || !strings.Contains(r.out, `"blockers":[{"id":1,"rule":"unattended","subject":"p-a","item":"p-a","itemTitle":"Carte A","situation":"`+board.SituationHold+`"`) {
		t.Fatalf("code %d, sortie %s, erreur %s", r.code, r.out, r.errOut)
	}
	if all := b.list("blockers"); all[0]["notifiedAt"] == nil || all[0]["handledAt"] != nil {
		t.Fatalf("après wait board : %v", all[0])
	}
	b.ok("blocker", "done", "1", "--as", "chef")
	if all := b.list("blockers"); all[0]["handledAt"] == nil {
		t.Errorf("après blocker done : %v", all[0])
	}
}
