package transcripts

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTokenSource(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	proj := filepath.Join(dir, "-home-x")
	// msg_1 est écrite sur deux lignes (un bloc chacune) : le compte de sortie partiel de la
	// première ne doit pas s'additionner à celui de la seconde.
	writeFile(t, filepath.Join(proj, "sess-1.jsonl"),
		`{"type":"agent-name","agentName":"chef","sessionId":"sess-1"}
{"type":"assistant","timestamp":"2026-12-05T10:00:00Z","message":{"id":"msg_1","model":"claude-opus-5-5","usage":{"input_tokens":3,"output_tokens":10,"cache_creation_input_tokens":500,"cache_read_input_tokens":7000,"cache_creation":{"ephemeral_5m_input_tokens":100,"ephemeral_1h_input_tokens":400}}}}
{"type":"assistant","timestamp":"2026-12-05T10:00:01Z","message":{"id":"msg_1","model":"claude-opus-5-5","usage":{"input_tokens":3,"output_tokens":200,"cache_creation_input_tokens":500,"cache_read_input_tokens":7000,"cache_creation":{"ephemeral_5m_input_tokens":100,"ephemeral_1h_input_tokens":400}}}}
{"type":"assistant","timestamp":"2026-12-05T10:01:00Z","message":{"id":"msg_2","model":"<synthetic>","usage":{"input_tokens":0,"output_tokens":0}}}
{"type":"assistant","timestamp":"2026-12-05T10:02:00Z","message":{"id":"msg_3","model":"claude-sonnet-5-5","usage":{"input_tokens":1,"output_tokens":5,"cache_creation_input_tokens":50}}}
{"type":"user","message":{"content":"salut"}}
`)
	writeFile(t, filepath.Join(proj, "sess-1", "subagents", "agent-a1.jsonl"),
		`{"type":"assistant","timestamp":"2026-12-05T10:03:00Z","message":{"id":"msg_9","model":"claude-sonnet-5-5","usage":{"input_tokens":2,"output_tokens":20,"speed":"fast"}}}
`)
	writeFile(t, filepath.Join(proj, "sess-1", "subagents", "agent-a1.meta.json"), `{"description":"Relecture PR #4"}`)

	// sess-2 est une reprise qui recopie msg_1 : elle ne doit pas la compter une seconde fois.
	writeFile(t, filepath.Join(proj, "sess-2.jsonl"),
		`{"type":"assistant","timestamp":"2026-12-05T10:00:01Z","message":{"id":"msg_1","model":"claude-opus-5-5","usage":{"input_tokens":3,"output_tokens":200}}}
`)

	got, _, err := NewTokenSource(dir).Sessions(context.Background(), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("%d sessions, attendu 1 (sess-2 n'a que la copie de msg_1)", len(got))
	}
	s := got[0]
	if s.ID != "sess-1" || s.Name != "chef" {
		t.Errorf("session : %q %q", s.ID, s.Name)
	}
	if len(s.Main.Requests) != 2 {
		t.Fatalf("%d requêtes, attendu 2 (msg_1 dédoublonnée, synthétique ignorée) : %+v", len(s.Main.Requests), s.Main.Requests)
	}
	u := s.Main.Requests[0].Usage
	if u.Input != 3 || u.Output != 200 || u.CacheWrite5m != 100 || u.CacheWrite1h != 400 || u.CacheRead != 7000 {
		t.Errorf("usage de msg_1 : %+v", u)
	}
	if u := s.Main.Requests[1].Usage; u.CacheWrite5m != 50 || u.CacheWrite1h != 0 {
		t.Errorf("sans détail de cache, l'écriture compte en 5 min : %+v", u)
	}
	if s.Main.Requests[0].Fast || s.Subagents[0].Requests[0].Fast != true {
		t.Errorf("mode rapide mal lu : %+v / %+v", s.Main.Requests[0], s.Subagents[0].Requests[0])
	}
	if len(s.Subagents) != 1 || s.Subagents[0].Description != "Relecture PR #4" || s.Subagents[0].Requests[0].Usage.Output != 20 {
		t.Errorf("sous-agents : %+v", s.Subagents)
	}
}

func TestTokenSourceSkipsOldFilesAndMissingDir(t *testing.T) {
	t.Parallel()
	if got, _, err := NewTokenSource(filepath.Join(t.TempDir(), "absent")).Sessions(context.Background(), time.Time{}); err != nil || got != nil {
		t.Errorf("dossier absent : %v, %v", got, err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "p", "old.jsonl")
	writeFile(t, path, `{"type":"assistant","timestamp":"2026-01-01T00:00:00Z","message":{"id":"m","model":"claude-opus-5-5","usage":{"output_tokens":1}}}`+"\n")
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	got, _, err := NewTokenSource(dir).Sessions(context.Background(), old.Add(24*time.Hour))
	if err != nil || len(got) != 0 {
		t.Errorf("fichier ancien : %v, %v", got, err)
	}
}

func TestTokenSourceSkipsUnreadableFileAndClampsNegatives(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := NewTokenSource(dir)
	src.maxLine = 1 << 20
	proj := filepath.Join(dir, "p")
	writeFile(t, filepath.Join(proj, "good.jsonl"),
		`{"type":"assistant","timestamp":"2026-12-05T10:00:00Z","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":-5,"output_tokens":-1000000,"cache_read_input_tokens":7}}}
`)
	// Ligne plus longue que ce que le lecteur accepte : le fichier est sauté en entier.
	writeFile(t, filepath.Join(proj, "huge.jsonl"), `{"type":"assistant","x":"`+strings.Repeat("a", src.maxLine+10)+`"}`+"\n")
	// Fichier devenu illisible entre la liste du dossier et l'ouverture.
	locked := filepath.Join(proj, "locked.jsonl")
	writeFile(t, locked, "{}\n")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}

	got, skipped, err := src.Sessions(context.Background(), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "good" {
		t.Fatalf("sessions : %+v ; seule « good » est lisible", got)
	}
	if u := got[0].Main.Requests[0].Usage; u.Input != 0 || u.Output != 0 || u.CacheRead != 7 {
		t.Errorf("compteurs négatifs non bornés : %+v", u)
	}
	want := 2
	if os.Geteuid() == 0 {
		want = 1 // root lit le fichier fermé
	}
	if len(skipped) != want || !strings.Contains(strings.Join(skipped, "\n"), "huge.jsonl") {
		t.Errorf("fichiers sautés : %v, attendu %d dont huge.jsonl", skipped, want)
	}
}
