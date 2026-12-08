package transcripts

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

const chefTestID = "0ea02119-1111-4111-8111-111111111111"

func chefStore(t *testing.T, transcript string) *Store {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "-home-x", chefTestID+".jsonl"), transcript)
	return New(dir, time.Second, time.Second)
}

func lines(ls ...string) string { return strings.Join(ls, "\n") + "\n" }

func TestReadChef(t *testing.T) {
	t.Parallel()
	since := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	s := chefStore(t, lines(
		// Lignes recopiées de l'ancien chef, d'avant le départ.
		`{"type":"system","subtype":"compact_boundary","timestamp":"2026-12-08T09:00:00Z","compactMetadata":{"trigger":"auto"}}`,
		`{"type":"user","timestamp":"2026-12-08T09:30:00Z","origin":{"kind":"human"},"message":{"content":"ancien"}}`,
		`{"type":"assistant","timestamp":"2026-12-08T09:31:00Z","message":{"usage":{"input_tokens":5,"cache_read_input_tokens":340000}}}`,
		// Le chef.
		`{"type":"user","timestamp":"2026-12-08T10:05:00Z","origin":{"kind":"human"},"message":{"content":"salut"}}`,
		`{"type":"user","timestamp":"2026-12-08T10:06:00Z","origin":{"kind":"task-notification","producer":"session-task"}}`,
		`{"type":"user","timestamp":"2026-12-08T10:06:30Z","origin":{"host":"github.com","remote":"x/y"},"message":{"content":"outil"}}`,
		`{"type":"assistant","timestamp":"2026-12-08T10:07:00Z","message":{"usage":{"input_tokens":3,"cache_creation_input_tokens":1000,"cache_read_input_tokens":60000}}}`,
		`{"type":"system","subtype":"compact_boundary","timestamp":"2026-12-08T10:10:00Z","compactMetadata":{"trigger":"manual","preTokens":0}}`,
		`{"type":"system","subtype":"compact_boundary","timestamp":"2026-12-08T10:20:00Z","compactMetadata":{"trigger":"auto","preTokens":369049}}`,
		`{"type":"user","timestamp":"2026-12-08T10:30:00Z","origin":{"kind":"human"},"message":{"content":"encore"}}`,
		// Un message synthétique, puis un sous-agent après la dernière requête principale, ne sont
		// pas la taille du contexte.
		`{"type":"assistant","timestamp":"2026-12-08T10:41:00Z","message":{"model":"<synthetic>","usage":{"input_tokens":0,"output_tokens":0}}}`,
		`{"type":"assistant","timestamp":"2026-12-08T10:42:00Z","message":{"usage":{"input_tokens":2,"cache_creation_input_tokens":500,"cache_read_input_tokens":67000}}}`,
		`{"type":"assistant","timestamp":"2026-12-08T10:42:30Z","isSidechain":true,"message":{"usage":{"input_tokens":1,"cache_read_input_tokens":999000}}}`,
		// Dernière ligne tronquée, en cours d'écriture.
		`{"type":"assistant","timestamp":"2026-12-08T10:43:00Z","message":{"usage":{"input_tok`,
	))
	got, err := s.ReadChef(context.Background(), chefTestID, since)
	if err != nil {
		t.Fatal(err)
	}
	if got.ContextTokens == nil || *got.ContextTokens != 67_502 {
		t.Errorf("contexte %v, attendu 67502", got.ContextTokens)
	}
	if got.Compactions != 1 {
		t.Errorf("compactions %d, attendu 1 (l'automatique d'après le départ seule)", got.Compactions)
	}
	if want := time.Date(2026, 12, 8, 10, 30, 0, 0, time.UTC); !got.LastHumanAt.Equal(want) {
		t.Errorf("dernier message humain %v, attendu %v", got.LastHumanAt, want)
	}
}

func TestReadChefFreshChefHasNoContext(t *testing.T) {
	t.Parallel()
	since := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	s := chefStore(t, lines(
		`{"type":"assistant","timestamp":"2026-12-08T09:31:00Z","message":{"usage":{"input_tokens":5,"cache_read_input_tokens":340000}}}`,
		`{"type":"user","timestamp":"2026-12-08T10:00:01Z","origin":{"kind":"human"},"message":{"content":"x"}}`,
		`{"type":"assistant","timestamp":"2026-12-08T10:00:05Z","message":{"model":"<synthetic>","usage":{"input_tokens":0,"output_tokens":0}}}`,
	))
	got, err := s.ReadChef(context.Background(), chefTestID, since)
	if err != nil {
		t.Fatal(err)
	}
	if got.ContextTokens != nil || got.Compactions != 0 {
		t.Errorf("%+v", got)
	}
	if got.LastHumanAt.IsZero() {
		t.Error("le message humain d'après le départ est perdu")
	}
}

func TestReadChefNoHumanMessage(t *testing.T) {
	t.Parallel()
	s := chefStore(t, lines(`{"type":"user","timestamp":"2026-12-08T10:00:01Z","message":{"content":"x"}}`))
	got, err := s.ReadChef(context.Background(), chefTestID, time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC))
	if err != nil || !got.LastHumanAt.IsZero() {
		t.Errorf("%+v %v", got, err)
	}
}

func TestReadChefErrors(t *testing.T) {
	t.Parallel()
	if _, err := New(t.TempDir(), time.Second, time.Second).ReadChef(context.Background(), chefTestID, time.Time{}); !errors.Is(err, sessions.ErrNoTranscript) {
		t.Errorf("transcript absent : %v", err)
	}
	// Une ligne au-delà de la limite du lecteur : erreur, pas un verdict sur une lecture partielle.
	s := chefStore(t, lines(
		`{"type":"user","timestamp":"2026-12-08T10:00:01Z","origin":{"kind":"human"}}`,
		`{"type":"assistant","timestamp":"2026-12-08T10:00:02Z","pad":"`+strings.Repeat("x", 5000)+`"}`,
		`{"type":"system","subtype":"compact_boundary","timestamp":"2026-12-08T10:00:03Z","compactMetadata":{"trigger":"auto"}}`,
	))
	s.chefMaxLine = 2048
	if _, err := s.ReadChef(context.Background(), chefTestID, time.Time{}); err == nil {
		t.Error("ligne trop longue acceptée")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := chefStore(t, lines(`{"type":"user"}`)).ReadChef(ctx, chefTestID, time.Time{}); !errors.Is(err, context.Canceled) {
		t.Errorf("contexte annulé : %v", err)
	}
}
