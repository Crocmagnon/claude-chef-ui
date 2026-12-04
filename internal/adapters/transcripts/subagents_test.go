package transcripts

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

const testFresh = 15 * time.Minute

// writeSubagent écrit meta.json et le jsonl d'un sous-agent ; le jsonl est daté de age.
func writeSubagent(t *testing.T, dir, agent, meta, jsonl string, age time.Duration) {
	t.Helper()
	sub := filepath.Join(dir, "proj-a", string(testID), "subagents")
	writeFile(t, filepath.Join(sub, "agent-"+agent+".meta.json"), meta)
	p := filepath.Join(sub, "agent-"+agent+".jsonl")
	writeFile(t, p, jsonl)
	at := time.Now().Add(-age)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

const subFirstLine = `{"type":"user","timestamp":"2026-12-04T09:30:00.123Z","message":{"role":"user","content":"go"}}` + "\n"

func TestRunningSubagents(t *testing.T) {
	dir := t.TempDir()
	writeSubagent(t, dir, "a1", `{"agentType":"Explore","description":"Cherche les tests","toolUseId":"x"}`,
		subFirstLine+`{"type":"assistant","timestamp":"2026-12-04T09:31:00Z"}`+"\n", time.Minute)

	got, err := New(dir, 0, testFresh).Running(t.Context(), testID)
	if err != nil {
		t.Fatal(err)
	}
	want := sessions.Subagent{Description: "Cherche les tests", Type: "Explore", StartedAt: time.Date(2026, 12, 4, 9, 30, 0, 123e6, time.UTC)}
	if len(got) != 1 || !got[0].StartedAt.Equal(want.StartedAt) || got[0].Description != want.Description || got[0].Type != want.Type || got[0].Unknown {
		t.Fatalf("got %+v, attendu %+v", got, want)
	}
}

func TestRunningSubagentsStartedAtFallsBackToMeta(t *testing.T) {
	dir := t.TempDir()
	writeSubagent(t, dir, "a1", `{"agentType":"Explore","description":"d"}`, "", time.Minute)
	meta := filepath.Join(dir, "proj-a", string(testID), "subagents", "agent-a1.meta.json")
	at := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	if err := os.Chtimes(meta, at, at); err != nil {
		t.Fatal(err)
	}

	got, err := New(dir, 0, testFresh).Running(t.Context(), testID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[0].StartedAt.Equal(at) {
		t.Fatalf("got %+v, attendu StartedAt %v", got, at)
	}
}

func TestRunningSubagentsSkipsFinished(t *testing.T) {
	dir := t.TempDir()
	writeSubagent(t, dir, "a1", `{"agentType":"Explore","description":"d","finished":true}`, subFirstLine, time.Minute)
	writeSubagent(t, dir, "a2", `{"agentType":"Explore","description":"d","stoppedByUser":true}`, subFirstLine, time.Minute)

	got, err := New(dir, 0, testFresh).Running(t.Context(), testID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %+v, attendu aucun", got)
	}
}

func TestRunningSubagentsSkipsStale(t *testing.T) {
	dir := t.TempDir()
	writeSubagent(t, dir, "a1", `{"agentType":"Explore","description":"d"}`, subFirstLine, 16*time.Minute)
	writeSubagent(t, dir, "a2", `{"agentType":"Explore","description":"sans jsonl"}`, subFirstLine, time.Minute)
	if err := os.Remove(filepath.Join(dir, "proj-a", string(testID), "subagents", "agent-a2.jsonl")); err != nil {
		t.Fatal(err)
	}

	got, err := New(dir, 0, testFresh).Running(t.Context(), testID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %+v, attendu aucun", got)
	}
}

func TestRunningSubagentsUnknownFormat(t *testing.T) {
	logs := captureLogs(t)
	dir := t.TempDir()
	writeSubagent(t, dir, "a1", `{"agentType":"Expl`, subFirstLine, time.Minute)
	writeSubagent(t, dir, "a2", `{"autre":1}`, subFirstLine, time.Minute)
	s := New(dir, 0, testFresh)

	for range 2 {
		got, err := s.Running(t.Context(), testID)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || !got[0].Unknown || !got[1].Unknown {
			t.Fatalf("got %+v, attendu deux entrées Unknown", got)
		}
		if got[0].Description != "" || got[0].Type != "" {
			t.Errorf("entrée inconnue avec des champs : %+v", got[0])
		}
	}
	if n := strings.Count(logs.String(), "format inconnu"); n != 2 {
		t.Errorf("%d avertissements, attendu un par fichier :\n%s", n, logs)
	}
}

func TestRunningSubagentsNoDir(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "proj-a", string(testID)+".jsonl"), subFirstLine)

	for _, d := range []string{dir, filepath.Join(dir, "absent")} {
		got, err := New(d, 0, testFresh).Running(t.Context(), testID)
		if err != nil || len(got) != 0 {
			t.Errorf("%s : got %+v, %v ; attendu vide, sans erreur", d, got, err)
		}
	}
}

func TestRunningSubagentsFinishedBeforeFormat(t *testing.T) {
	logs := captureLogs(t)
	dir := t.TempDir()
	writeSubagent(t, dir, "a1", `{"description":5,"finished":true}`, subFirstLine, time.Minute)
	writeSubagent(t, dir, "a2", `{"agentType":["x"],"stoppedByUser":true}`, subFirstLine, time.Minute)

	got, err := New(dir, 0, testFresh).Running(t.Context(), testID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %+v, attendu aucun", got)
	}
	if strings.Contains(logs.String(), "format inconnu") {
		t.Errorf("avertissement pour un sous-agent fini :\n%s", logs)
	}
}

func TestRunningSubagentsUnreadableProjectDir(t *testing.T) {
	logs := captureLogs(t)
	dir := t.TempDir()
	writeSubagent(t, dir, "a1", `{"agentType":"Explore","description":"d"}`, subFirstLine, time.Minute)
	writeFile(t, filepath.Join(dir, "proj-b", string(testID), "subagents"), "pas un dossier")
	s := New(dir, 0, testFresh)

	for range 2 {
		got, err := s.Running(t.Context(), testID)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Description != "d" {
			t.Fatalf("got %+v, attendu le sous-agent de proj-a", got)
		}
	}
	if n := strings.Count(logs.String(), "dossier de sous-agents illisible"); n != 1 {
		t.Errorf("%d avertissements sur deux appels, attendu 1 :\n%s", n, logs)
	}
}

// Claude Code ne retire pas stoppedByUser quand il relance un sous-agent : il ajoute revivedAt
// (millisecondes Unix) et réécrit le meta.json.
func TestRunningSubagentsRevived(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name    string
		meta    string
		running bool
	}{
		{"arrêté puis relancé", fmt.Sprintf(`{"agentType":"Explore","description":"d","stoppedByUser":true,"revivedAt":%d}`, now.UnixMilli()), true},
		{"relancé puis arrêté de nouveau", fmt.Sprintf(`{"agentType":"Explore","description":"d","stoppedByUser":true,"revivedAt":%d}`, now.Add(-10*time.Minute).UnixMilli()), false},
		{"relancé puis fini", fmt.Sprintf(`{"agentType":"Explore","description":"d","stoppedByUser":true,"revivedAt":%d,"finished":true}`, now.UnixMilli()), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeSubagent(t, dir, "a1", c.meta, subFirstLine, time.Minute)
			got, err := New(dir, 0, testFresh).Running(t.Context(), testID)
			if err != nil {
				t.Fatal(err)
			}
			if (len(got) == 1) != c.running || len(got) > 1 {
				t.Fatalf("got %+v, en cours attendu : %v", got, c.running)
			}
		})
	}
}
