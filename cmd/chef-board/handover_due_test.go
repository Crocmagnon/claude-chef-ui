package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const dueChefUUID = "0ea02119-1111-4111-8111-111111111111"

// fakeClaude fait de `claude agents` un script qui rend agents : le test ne dépend ni du claude de
// la machine ni de son PATH (le script n'utilise que des commandes internes du shell).
func (b *fixture) fakeClaude(agents string) {
	b.t.Helper()
	bin := filepath.Join(b.t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' '"+agents+"'\n"), 0o755); err != nil {
		b.t.Fatal(err)
	}
	b.env["CHEF_BOARD_CLAUDE"] = bin
}

// dueFixture : un chef 0ea02119 parti depuis started, vivant pour un faux claude, avec le transcript
// donné ; la base le désigne comme chef.
func dueFixture(t *testing.T, started time.Time, transcript string) *fixture {
	t.Helper()
	b := newBoard(t)
	b.ok("chef", "set", "--session-id", "0ea02119")
	b.fakeClaude(fmt.Sprintf(`[{"id":"0ea02119","sessionId":%q,"name":"chef","kind":"background","state":"working","status":"idle","startedAt":%d}]`,
		dueChefUUID, started.UnixMilli()))
	p := filepath.Join(b.env["HOME"], ".claude", "projects", "-chef", dueChefUUID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestHandoverDueHeldByQuiet(t *testing.T) {
	t.Parallel()
	started := t0.Add(-152 * time.Minute)
	b := dueFixture(t, started, `{"type":"user","timestamp":"2026-12-04T08:53:00Z","origin":{"kind":"human"}}
{"type":"assistant","timestamp":"2026-12-04T08:54:00Z","message":{"usage":{"input_tokens":3,"cache_creation_input_tokens":1000,"cache_read_input_tokens":280000}}}
`)
	if out := b.ok("chef", "handover", "due"); out != "relève due (contexte 281k) : retenue (calme 7 min sur 19 exigées)\n" {
		t.Errorf("texte : %q", out)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(b.ok("chef", "handover", "due", "--json")), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"due": true, "canGo": false, "reasons": []any{"context"}, "ageMinutes": 152.0,
		"contextTokens": 281003.0, "compactions": 0.0, "quietNeededMinutes": 19.0, "quietMinutes": 7.0,
		"lastHumanAt": "2026-12-04T08:53:00Z", "blockedBy": []any{"quiet"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("JSON : %v\nattendu %v", got, want)
	}
}

func TestHandoverDueNotDueKeepsNullsAndEmptyLists(t *testing.T) {
	t.Parallel()
	b := dueFixture(t, t0.Add(-time.Hour), "")
	var got map[string]any
	if err := json.Unmarshal([]byte(b.ok("chef", "handover", "due", "--json")), &got); err != nil {
		t.Fatal(err)
	}
	if got["due"] != false || got["contextTokens"] != nil || got["lastHumanAt"] != nil {
		t.Errorf("%v", got)
	}
	if r, ok := got["reasons"].([]any); !ok || len(r) != 0 {
		t.Errorf("reasons : %v", got["reasons"])
	}
	if r, ok := got["blockedBy"].([]any); !ok || len(r) != 0 {
		t.Errorf("blockedBy : %v", got["blockedBy"])
	}
	if out := b.ok("chef", "handover", "due"); out != "relève pas due (âge 1 h 00, contexte inconnu)\n" {
		t.Errorf("texte : %q", out)
	}
}

func TestHandoverDueCanGoAfterCompaction(t *testing.T) {
	t.Parallel()
	b := dueFixture(t, t0.Add(-3*time.Hour), `{"type":"system","subtype":"compact_boundary","timestamp":"2026-12-04T08:55:00Z","compactMetadata":{"trigger":"auto"}}
`)
	if out := b.ok("chef", "handover", "due"); out != "relève due (1 compaction automatique) : peut partir\n" {
		t.Errorf("texte : %q", out)
	}
}

func TestHandoverDueEnvironmentSettings(t *testing.T) {
	t.Parallel()
	b := dueFixture(t, t0.Add(-3*time.Hour), `{"type":"assistant","timestamp":"2026-12-04T08:55:00Z","message":{"usage":{"input_tokens":3,"cache_read_input_tokens":120000}}}
`)
	b.env["CHEF_BOARD_HANDOVER_CONTEXT"] = "100000"
	b.env["CHEF_BOARD_HANDOVER_CONTEXT_CEILING"] = "110000"
	if out := b.ok("chef", "handover", "due"); out != "relève due (contexte 120k) : peut partir\n" {
		t.Errorf("texte : %q", out)
	}
	b.env["CHEF_BOARD_HANDOVER_CONTEXT_CEILING"] = "100000"
	b.fails("plafond", "chef", "handover", "due")
	b.env["CHEF_BOARD_HANDOVER_CONTEXT_CEILING"] = "beaucoup"
	b.fails("CHEF_BOARD_HANDOVER_CONTEXT_CEILING", "chef", "handover", "due")
}

func TestHandoverDueRefusesAChefThatIsNotAlive(t *testing.T) {
	t.Parallel()
	b := dueFixture(t, t0.Add(-time.Hour), "")
	b.ok("chef", "set", "--session-id", "f4f7204c")
	b.fails("n'est pas le chef vivant", "chef", "handover", "due")
}

func TestHandoverDueErrors(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.fakeClaude("[]")
	b.fails("aucun chef en base", "chef", "handover", "due")

	b = dueFixture(t, t0.Add(-time.Hour), "")
	if err := os.Remove(filepath.Join(b.env["HOME"], ".claude", "projects", "-chef", dueChefUUID+".jsonl")); err != nil {
		t.Fatal(err)
	}
	b.fails("transcript", "chef", "handover", "due")
	b.env["CHEF_BOARD_CLAUDE"] = filepath.Join(t.TempDir(), "absent")
	b.fails("claude agents", "chef", "handover", "due")
}
