package main

import (
	"testing"
	"time"
)

// Le chef et la session assignée renvoient une carte à tester sur un retour de Gabriel ; la carte
// dit qui a posé la note, et l'import relit ce que l'export écrit.
func TestItemSendbackByChefOrAssignee(t *testing.T) {
	t.Parallel()
	b := itemBoard(t)
	b.ok("import", writeExport(t, `{"items": [
		{"id": "p-1", "data": {"project": "p", "title": "Un", "state": "trial", "assignee": "worker"}},
		{"id": "p-2", "data": {"project": "p", "title": "Deux", "state": "trial", "assignee": "worker"}},
		{"id": "p-3", "data": {"project": "p", "title": "Trois", "state": "build", "assignee": "worker", "note": "n",
			"noteBy": "gabriel", "noteAt": "2026-12-04T08:00:00Z", "noteSendback": true, "stateAt": "2026-12-04T08:00:00Z"}}
	]}`))
	if r := b.get("items", "p-3"); r["noteBy"] != "gabriel" || r["noteAt"] != "2026-12-04T08:00:00Z" || r["noteSendback"] != true {
		t.Errorf("note importée : %v", r)
	}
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
