package transcripts

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

const testID = sessions.SessionID("0b3c5a2e-1d4f-4a6b-8c7d-9e0f1a2b3c4d")

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFindTranscript(t *testing.T) {
	t.Run("trouvé, sous-agents ignorés", func(t *testing.T) {
		dir := t.TempDir()
		want := filepath.Join(dir, "proj-a", string(testID)+".jsonl")
		writeFile(t, want, "")
		writeFile(t, filepath.Join(dir, "proj-a", string(testID), "subagents", "agent-x.jsonl"), "")
		got, err := findTranscript(dir, testID)
		if err != nil || got != want {
			t.Fatalf("reçu %q, %v ; attendu %q", got, err, want)
		}
	})
	t.Run("dossier de projet en lien symbolique", func(t *testing.T) {
		dir := t.TempDir()
		real := filepath.Join(t.TempDir(), "real")
		writeFile(t, filepath.Join(real, string(testID)+".jsonl"), "")
		if err := os.Symlink(real, filepath.Join(dir, "proj-link")); err != nil {
			t.Fatal(err)
		}
		got, err := findTranscript(dir, testID)
		if err != nil || got != filepath.Join(dir, "proj-link", string(testID)+".jsonl") {
			t.Fatalf("reçu %q, %v", got, err)
		}
	})
	t.Run("absent", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "proj-a", string(testID), "subagents", "agent-x.jsonl"), "")
		if _, err := findTranscript(dir, testID); !errors.Is(err, sessions.ErrNoTranscript) {
			t.Fatalf("reçu %v, attendu ErrNoTranscript", err)
		}
	})
	t.Run("deux projets : le plus récent", func(t *testing.T) {
		dir := t.TempDir()
		old := filepath.Join(dir, "proj-a", string(testID)+".jsonl")
		recent := filepath.Join(dir, "proj-b", string(testID)+".jsonl")
		writeFile(t, old, "")
		writeFile(t, recent, "")
		now := time.Now()
		if err := os.Chtimes(old, now.Add(-time.Hour), now.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(recent, now, now); err != nil {
			t.Fatal(err)
		}
		got, err := findTranscript(dir, testID)
		if err != nil || got != recent {
			t.Fatalf("reçu %q, %v ; attendu %q", got, err, recent)
		}
	})
}

func TestFindTranscriptRejectsForgedID(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "secret.jsonl"), "")
	if err := os.MkdirAll(filepath.Join(dir, "proj"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := findTranscript(dir, sessions.SessionID("../secret")); err == nil {
		t.Fatalf("reçu %q, attendu une erreur", got)
	}
}
