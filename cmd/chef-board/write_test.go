package main

import "testing"

// TestWriteOptionsCoverage : les options de write qu'aucun autre test n'essaie.
func TestWriteOptionsCoverage(t *testing.T) {
	t.Parallel()
	b := itemBoard(t)
	b.ok("item", "add", "p-a", "--project", "p", "--title", "A", "--as", "chef")

	b.ok("item", "set", "p-a", "--more-prs", "true", "--as", "chef")
	if got := b.get("items", "p-a")["morePrs"]; got != true {
		t.Errorf("--more-prs true : %v", got)
	}
	b.ok("item", "set", "p-a", "--more-prs", "false", "--as", "chef")
	if got := b.get("items", "p-a")["morePrs"]; got != nil {
		t.Errorf("--more-prs false : %v", got)
	}
	b.fails(`--more-prs "peut-être" : true ou false`, "item", "set", "p-a", "--more-prs", "peut-être", "--as", "chef")

	b.ok("item", "status", "p-a", "--text", "en cours", "--as", "chef")
	if got := b.get("items", "p-a")["status"]; got != "en cours" {
		t.Errorf("item status : %v", got)
	}

	b.fails("--session-id : ", "session", "set", "w", "--session-id", "pas-un-id")
	b.fails("--at : ", "done", "add", "d", "--title", "D", "--at", "hier")
}
