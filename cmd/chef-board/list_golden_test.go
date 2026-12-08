package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

var update = flag.Bool("update", false, "réécrit les fichiers golden de testdata")

// goldenBoard : un tableau qui remplit chaque collection, filtres de list compris (un point fermé,
// un fait de la veille, un geste traité, une carte échue, un blocage clos).
func goldenBoard(t *testing.T) *fixture {
	t.Helper()
	b := newBoard(t)
	ctx := context.Background()
	b.ok("project", "set", "p", "--title", "Projet P", "--repo", "github.com/x/p", "--phase", "phase 2")
	b.ok("project", "set", "q", "--title", "Projet Q")
	b.ok("session", "set", "w", "--session-id", "0123abcd", "--role", "worker", "--state", "run",
		"--label", "phase 6", "--now", "découpe\nen deux", "--pr", "https://x/pr/1")
	b.ok("resource", "set", "port", "--name", "Port 8080", "--holder", "w", "--queue", "a,b", "--note", "local")
	b.ok("note", "set", "n", "--title", "Une note", "--text", "deux\nlignes")
	b.ok("done", "add", "d-hier", "--title", "Hier", "--at", "2026-12-03")
	b.ok("done", "add", "d-jour", "--title", "Aujourd'hui", "--text", "fait", "--at", "2026-12-04T08:30:00Z")
	b.ok("rule", "set", "r", "--title", "Une règle", "--text", "texte", "--given", "le 04/12")
	b.ok("friction", "add", "f", "--as", "w", "--text", "le board rame", "--at", "2026-12-04")
	b.putItems(
		board.Item{ID: "p-a", Project: "p", Title: "Carte A", State: board.ItemBuild, Assignee: "w",
			Status: "en cours\ndétails", Waiting: "la CI", Due: "2026-12-04", PRs: []string{"https://x/pr/1"}},
		board.Item{ID: "p-b", Project: "p", Title: "Carte B", State: board.ItemValidate, Due: "2026-12-10"},
		board.Item{ID: "p-c", Project: "p", Title: "Carte C", State: board.ItemDone, Due: "2026-12-01"},
		board.Item{ID: "q-a", Project: "q", Title: "Carte QA", State: board.ItemBuild, Due: "2026-12-02",
			Note: "un renvoi"},
	)
	b.ok("point", "open", "w-ouvert", "--as", "w", "--kind", "question", "--title", "Ouvert ?",
		"--context", "contexte", "--item", "p-a")
	b.ok("point", "priority", "w-ouvert", "1")
	b.ok("point", "open", "w-ferme", "--as", "w", "--kind", "decision", "--title", "Fermé", "--context", "c")
	b.ok("point", "close", "w-ferme", "--as", "w", "--outcome", "tranché")

	page := b.asPage(nil)
	b.now = b.now.Add(time.Minute)
	if err := page.MoveItem(ctx, "p-b", board.ItemReady, board.Gabriel, board.MoveOpts{}); err != nil {
		t.Fatal(err)
	}
	b.now = b.now.Add(time.Minute)
	if err := page.SetPause(ctx, board.Gabriel, board.PauseStart); err != nil {
		t.Fatal(err)
	}
	b.ok("gesture", "done", "--upto", "1", "--as", "chef")
	if _, err := page.SyncBlockers(ctx, board.BlockerSync{Check: board.BlockerCheck{Found: []board.Finding{
		{Rule: board.BlockerUnattended, Subject: "p-a", Item: "p-a", Situation: board.SituationHold},
		{Rule: board.BlockerPointUntriaged, Subject: "w-ouvert", Situation: board.SituationUntriaged},
	}}, Checked: true, Delay: 45 * time.Second}); err != nil {
		t.Fatal(err)
	}
	b.ok("blocker", "note", "2", "--text", "vu", "--as", "chef")
	// Le blocage du point, absent de deux passes espacées de BlockerCloseAfter, se clôt.
	for _, step := range []time.Duration{time.Minute, board.BlockerCloseAfter} {
		b.now = b.now.Add(step)
		if _, err := page.SyncBlockers(ctx, board.BlockerSync{Check: board.BlockerCheck{Found: []board.Finding{
			{Rule: board.BlockerUnattended, Subject: "p-a", Item: "p-a", Situation: board.SituationHold},
		}}, Checked: true, Delay: 45 * time.Second}); err != nil {
			t.Fatal(err)
		}
	}
	b.ok("chef", "set", "--word", "en route", "--checked", "--session-limit", "4")
	return b
}

// TestListAndGetGolden fige les sorties texte de list et get, que le chef lit, et quelques
// sorties JSON filtrées. go test ./cmd/chef-board -run Golden -update les réécrit.
func TestListAndGetGolden(t *testing.T) {
	t.Parallel()
	b := goldenBoard(t)
	var out strings.Builder
	for _, args := range [][]string{
		{"list", "points"}, {"list", "points", "--open"},
		{"list", "sessions"}, {"list", "resources"}, {"list", "notes"},
		{"list", "done"}, {"list", "done", "--today"},
		{"list", "rules"}, {"list", "projects"}, {"list", "frictions"},
		{"list", "items"}, {"list", "items", "--due"}, {"list", "items", "--project", "q"},
		{"list", "items", "--state", "build"}, {"list", "items", "--state", "build", "--project", "p"},
		{"list", "gestures"}, {"list", "gestures", "--pending"},
		{"list", "blockers"}, {"list", "blockers", "--open"},
		{"list", "chef"},
		{"get", "points", "w-ouvert"}, {"get", "items", "p-a"}, {"get", "sessions", "w"},
		{"get", "gestures", "2"}, {"get", "blockers", "1"}, {"get", "chef"},
		{"list", "items", "--due", "--json"}, {"list", "gestures", "--pending", "--json"},
		{"list", "done", "--today", "--json"}, {"list", "blockers", "--open", "--json"},
	} {
		fmt.Fprintf(&out, "$ chef-board %s\n", strings.Join(args, " "))
		out.WriteString(b.ok(args...))
		out.WriteString("\n")
	}
	path := filepath.Join("testdata", "list.golden")
	if *update {
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != string(want) {
		t.Errorf("sorties changées (-update les réécrit) :\n%s", got)
	}
}
