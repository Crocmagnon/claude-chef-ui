package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/sqlitestore"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// itemBoard : un projet p et la session worker, avec son id court.
func itemBoard(t *testing.T) *fixture {
	t.Helper()
	b := newBoard(t)
	b.ok("project", "set", "p", "--title", "Projet")
	b.ok("session", "set", "worker", "--session-id", "0123abcd", "--role", "worker")
	return b
}

// putItems écrit les cartes dans la base du test, dans l'état donné, ce que seule une suite de
// gestes ferait sinon. Rang : l'ordre de l'appel ; dates : maintenant ; assigné : l'id court de
// sa ligne de session.
func (b *fixture) putItems(items ...board.Item) {
	b.t.Helper()
	st, err := sqlitestore.Open(b.t.Context(), b.db)
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	err = st.Update(context.Background(), func(tx board.Tx) error {
		for i, it := range items {
			if it.Rank == 0 {
				it.Rank = i + 1
			}
			it.CreatedAt, it.StateAt, it.UpdatedAt = b.now, b.now, b.now
			if it.Assignee != "" {
				l, _, err := tx.Session(board.ID(it.Assignee))
				if err != nil {
					return err
				}
				it.AssigneeID = l.SessionID
			}
			if err := tx.PutItem(it); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		b.t.Fatal(err)
	}
}

func ids(l []map[string]any) []string {
	var out []string
	for _, m := range l {
		out = append(out, m["id"].(string))
	}
	return out
}

func TestItemLifecycle(t *testing.T) {
	t.Parallel()
	b := itemBoard(t)
	if out := b.ok("item", "add", "p-a", "--project", "p", "--title", "Une fonctionnalité", "--as", "worker"); out != "item p-a : ajoutée à valider\n" {
		t.Errorf("confirmation : %q", out)
	}
	b.stdin = "Plan : docs/plans/x.md\nsur deux lignes\n"
	b.ok("item", "add", "p-b", "--project", "p", "--title", "Une autre", "--text", "-", "--as", "chef", "--state", "validate")
	b.stdin = ""
	a := b.get("items", "p-a")
	if a["state"] != "validate" || a["project"] != "p" || a["rank"] != float64(2) || a["stateAt"] != "2026-12-04T09:00:00Z" {
		t.Errorf("carte : %v", a)
	}
	if got := b.get("items", "p-b")["rank"]; got != float64(1) {
		t.Errorf("la dernière créée en haut de la colonne : rang %v, want 1", got)
	}
	if got := b.get("items", "p-b")["text"]; got != "Plan : docs/plans/x.md\nsur deux lignes" {
		t.Errorf("texte lu sur l'entrée standard : %q", got)
	}

	// Une demande de Gabriel dans le chat : le chef seul crée la carte prête, avec la mention.
	if out := b.ok("item", "add", "p-r", "--project", "p", "--title", "Demandée", "--requested", "chat du 6/12", "--as", "chef"); out != "item p-r : ajoutée prête\n" {
		t.Errorf("confirmation : %q", out)
	}
	// Créée par le chef : nouvelle pour Gabriel depuis sa création.
	if r := b.get("items", "p-r"); r["state"] != "ready" || r["requested"] != "chat du 6/12" || r["createdBy"] != "chef" ||
		r["newAt"] != r["createdAt"] {
		t.Errorf("carte demandée : %v", r)
	}
	b.fails("réservé au chef", "item", "add", "p-s", "--project", "p", "--title", "T", "--requested", "chat", "--as", "worker")
	b.fails("une seule ligne", "item", "add", "p-s", "--project", "p", "--title", "T", "--requested", "a\nb", "--as", "chef")
	b.fails("prête seulement sur une demande", "item", "add", "p-s", "--project", "p", "--title", "T", "--state", "ready", "--as", "chef")

	b.fails("existe déjà", "item", "add", "p-a", "--project", "p", "--title", "T", "--as", "chef")
	b.fails("introuvable", "item", "add", "x", "--project", "nope", "--title", "T", "--as", "chef")

	// Gabriel valide depuis la page seule : la CLI refuse son nom, et une session ne sort pas la carte.
	b.fails("n'existe que sur la page", "item", "move", "p-a", "ready", "--as", "gabriel")
	b.fails("à faire par Gabriel", "item", "move", "p-a", "ready", "--as", "chef")
	b.fails("à faire par Gabriel", "item", "move", "p-a", "ready", "--as", "worker")
	if a := b.get("items", "p-a"); a["state"] != "validate" {
		t.Fatalf("carte déplacée malgré le refus : %v", a)
	}
}

func TestItemMoveAssignRankAndPRs(t *testing.T) {
	t.Parallel()
	b := itemBoard(t)
	b.putItems(
		board.Item{ID: "p-1", Project: "p", Title: "Un", State: board.ItemReady},
		board.Item{ID: "p-2", Project: "p", Title: "Deux", State: board.ItemReady},
		board.Item{ID: "p-3", Project: "p", Title: "Trois", State: board.ItemReady},
	)
	b.fails("--assignee", "item", "move", "p-1", "build", "--as", "chef")
	b.fails("assigné fantome", "item", "move", "p-1", "build", "--as", "chef", "--assignee", "fantome")
	b.now = t0.Add(time.Hour)
	b.ok("item", "move", "p-1", "build", "--as", "chef", "--assignee", "worker")
	one := b.get("items", "p-1")
	if one["state"] != "build" || one["assignee"] != "worker" || one["assigneeId"] != "0123abcd" ||
		one["stateAt"] != "2026-12-04T10:00:00Z" {
		t.Errorf("carte assignée : %v", one)
	}

	b.ok("session", "set", "worker", "--item", "p-1")
	if got := b.get("sessions", "worker")["item"]; got != "p-1" {
		t.Errorf("item de la ligne : %v", got)
	}
	b.fails("introuvable", "session", "set", "worker", "--item", "nope")
	b.ok("item", "pr", "add", "p-1", "https://github.com/o/r/pull/7", "--as", "worker")
	b.ok("item", "pr", "add", "p-1", "https://github.com/o/r/pull/8", "--as", "worker")
	b.fails("URL de PR invalide", "item", "pr", "add", "p-1", "pas-une-url", "--as", "worker")
	b.ok("item", "move", "p-1", "review", "--as", "worker")
	b.ok("item", "set", "p-1", "--text", "Plan : https://x.test/plan", "--as", "chef")
	b.ok("item", "set", "p-1", "--assignee", "worker", "--as", "chef")
	b.fails("réservé au chef", "item", "set", "p-1", "--assignee", "worker", "--as", "worker")
	b.ok("item", "move", "p-1", "trial", "--as", "chef", "--note", "à essayer sur la page")
	one = b.get("items", "p-1")
	prs, _ := one["prs"].([]any)
	if one["state"] != "trial" || one["note"] != "à essayer sur la page" || one["assignee"] != "worker" ||
		len(prs) != 2 || prs[0] != "https://github.com/o/r/pull/7" || one["text"] != "Plan : https://x.test/plan" {
		t.Errorf("carte à tester : %v", one)
	}

	b.fails("n'existe que sur la page", "item", "move", "p-1", "done", "--as", "gabriel")
	b.fails("à faire par Gabriel", "item", "move", "p-1", "done", "--as", "chef")

	b.ok("item", "rank", "p-3", "1", "--as", "chef")
	ready := b.list("items", "--state", "ready")
	if got := ids(ready); !slices.Equal(got, []string{"p-3", "p-2"}) {
		t.Errorf("colonne prête : %v", got)
	}
	b.fails("rang", "item", "rank", "p-3", "0", "--as", "chef")
	b.fails("rang invalide", "item", "rank", "p-3", "x", "--as", "chef")

	b.ok("item", "move", "p-2", "dropped", "--as", "chef", "--note", "doublon")
	b.fails("transition impossible", "item", "move", "p-2", "ready", "--as", "chef")
	b.fails("réservé au chef", "item", "rm", "p-2", "--as", "worker")
	b.ok("item", "rm", "p-2", "--as", "chef")
	b.fails("introuvable", "get", "items", "p-2")
	b.fails("cartes", "project", "rm", "p")
}

func TestListItemsFilters(t *testing.T) {
	t.Parallel()
	b := itemBoard(t)
	b.ok("project", "set", "q", "--title", "Autre")
	b.ok("item", "add", "p-a", "--project", "p", "--title", "A", "--as", "chef")
	b.ok("item", "add", "q-a", "--project", "q", "--title", "Q", "--as", "chef")
	if got := ids(b.list("items", "--project", "q")); !slices.Equal(got, []string{"q-a"}) {
		t.Errorf("--project : %v", got)
	}
	if got := ids(b.list("items", "--state", "ready")); len(got) != 0 {
		t.Errorf("--state ready : %v", got)
	}
	if got := ids(b.list("items")); !slices.Equal(got, []string{"p-a", "q-a"}) {
		t.Errorf("tous : %v", got)
	}
	b.fails("valeurs", "list", "items", "--state", "fini")
	b.fails("ne vaut que pour list items", "list", "points", "--project", "p")
	text := b.ok("list", "items", "--project", "p")
	if !strings.Contains(text, "p-a · p · validate") {
		t.Errorf("sortie texte : %q", text)
	}
	if out := b.ok("list", "projects"); !strings.Contains(out, "0/2") && !strings.Contains(out, "0/1") {
		t.Errorf("avancement sur les cartes : %q", out)
	}
}

func TestListProjectsProgressCountsItems(t *testing.T) {
	t.Parallel()
	b := itemBoard(t)
	b.ok("item", "add", "p-a", "--project", "p", "--title", "A", "--as", "chef")
	b.ok("item", "add", "p-b", "--project", "p", "--title", "B", "--as", "chef")
	if out := b.ok("list", "projects"); !strings.Contains(out, "p · Projet · 0/2") {
		t.Errorf("avant : %q", out)
	}
	b.putItems(board.Item{ID: "p-c", Project: "p", Title: "C", State: board.ItemDone})
	if out := b.ok("list", "projects"); !strings.Contains(out, "p · Projet · 1/3") {
		t.Errorf("après : %q", out)
	}
}

func TestItemWaitingAndDue(t *testing.T) {
	t.Parallel()
	b := itemBoard(t)
	b.ok("item", "add", "p-a", "--project", "p", "--title", "A", "--as", "chef",
		"--waiting", "la réception de la X4 Pro", "--due", "2026-12-07")
	a := b.get("items", "p-a")
	if a["waiting"] != "la réception de la X4 Pro" || a["due"] != "2026-12-07" {
		t.Errorf("carte : %v", a)
	}
	b.fails("AAAA-MM-JJ", "item", "set", "p-a", "--due", "7/12", "--as", "chef")
	b.ok("item", "set", "p-a", "--waiting", "", "--due", "", "--as", "chef")
	if a := b.get("items", "p-a"); a["waiting"] != nil || a["due"] != nil {
		t.Errorf("vidés : %v", a)
	}

	b.putItems(
		board.Item{ID: "p-w", Project: "p", Title: "Attend", State: board.ItemReady, Waiting: "la X4 Pro"},
		board.Item{ID: "p-d", Project: "p", Title: "Datée", State: board.ItemReady, Due: "2026-12-04"},
		board.Item{ID: "p-later", Project: "p", Title: "Plus loin", State: board.ItemReady, Due: "2026-12-05"},
		board.Item{ID: "p-done", Project: "p", Title: "Faite", State: board.ItemDone, Due: "2026-12-01"},
		board.Item{ID: "p-x", Project: "p", Title: "Attend aussi", State: board.ItemReady, Waiting: "un retour"},
		board.Item{ID: "p-plain", Project: "p", Title: "Ordinaire", State: board.ItemReady},
	)
	// L'ordre de la page : à lancer avant en attente, datées d'abord, puis le rang.
	want := []string{"p-d", "p-later", "p-plain", "p-w", "p-x"}
	if got := ids(b.list("items", "--state", "ready")); !slices.Equal(got, want) {
		t.Errorf("ordre de Prêt : %v, want %v", got, want)
	}
	if w := b.get("items", "p-w"); w["waiting"] != "la X4 Pro" {
		t.Errorf("carte en attente : %v", w)
	}
	b.fails("lève l'attente d'abord", "item", "move", "p-w", "build", "--as", "chef", "--assignee", "worker")
	b.ok("item", "set", "p-w", "--waiting", "", "--as", "chef")
	b.ok("item", "move", "p-w", "build", "--as", "chef", "--assignee", "worker")

	// --due : les échéances atteintes à Paris, ni faites ni écartées.
	if got := ids(b.list("items", "--due")); !slices.Equal(got, []string{"p-d"}) {
		t.Errorf("--due : %v", got)
	}
	b.fails("--due ne vaut que pour list items", "list", "points", "--due")
	if text := b.ok("list", "items", "--due"); !strings.Contains(text, "2026-12-04") {
		t.Errorf("sortie texte sans l'échéance : %q", text)
	}
	if text := b.ok("list", "items", "--state", "ready"); !strings.Contains(text, "en attente : un retour") {
		t.Errorf("sortie texte sans l'attente : %q", text)
	}

	// À 0 h 30 à Paris le 5/12 (23 h 30 UTC le 4), l'échéance du 5 est atteinte ; une carte écartée
	// n'est jamais listée.
	b.ok("item", "move", "p-d", "dropped", "--as", "chef")
	b.now = time.Date(2026, 12, 4, 23, 30, 0, 0, time.UTC)
	if got := ids(b.list("items", "--due")); !slices.Equal(got, []string{"p-later"}) {
		t.Errorf("--due à minuit et demie à Paris : %v", got)
	}
}
