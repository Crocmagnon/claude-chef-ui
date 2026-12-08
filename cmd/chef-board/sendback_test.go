package main

import (
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// Le chef et la session assignée renvoient une carte à tester sur un retour de Gabriel ; la carte
// dit qui a posé la note.
func TestItemSendbackByChefOrAssignee(t *testing.T) {
	t.Parallel()
	b := itemBoard(t)
	b.putItems(
		board.Item{ID: "p-1", Project: "p", Title: "Un", State: board.ItemTrial, Assignee: "worker"},
		board.Item{ID: "p-2", Project: "p", Title: "Deux", State: board.ItemTrial, Assignee: "worker"},
	)
	b.fails("--note", "item", "move", "p-1", "build", "--as", "chef")
	b.now = t0.Add(time.Hour)
	b.ok("item", "move", "p-1", "build", "--as", "chef", "--note", "le bouton déborde, voir capture")
	if r := b.get("items", "p-1"); r["state"] != "build" || r["noteBy"] != "chef" || r["noteSendback"] != true ||
		r["noteAt"] != "2026-12-04T10:00:00Z" || r["noteAt"] != r["stateAt"] {
		t.Errorf("renvoi du chef : %v", r)
	}
	b.ok("item", "move", "p-2", "build", "--as", "worker", "--note", "retour dans la session")
	if r := b.get("items", "p-2"); r["noteBy"] != "worker" || r["noteSendback"] != true {
		t.Errorf("renvoi de la session : %v", r)
	}
	if g := b.list("gestures"); len(g) != 0 {
		t.Errorf("gestes : %v, want aucun", g)
	}
}
