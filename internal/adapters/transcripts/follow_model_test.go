package transcripts

import (
	"fmt"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

func assistantLine(model, effort string) string {
	e := ""
	if effort != "" {
		e = `,"effort":"` + effort + `"`
	}
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-01-02T10:00:00Z"%s,"message":{"model":%q,"content":[{"type":"text","text":"ok"}]}}`+"\n", e, model)
}

func modelEvent(t *testing.T, e sessions.Event, model, effort string) {
	t.Helper()
	if e.Kind != sessions.KindModel || e.Model != model || e.Effort != effort || e.Offset != 0 {
		t.Fatalf("attendu model %q/%q, reçu %+v", model, effort, e)
	}
}

func TestFollowEmitsCurrentModelAfterBacklog(t *testing.T) {
	t.Parallel()
	// Le modèle actuel est celui de la dernière réponse, même hors de la fenêtre du backlog.
	content := assistantLine("claude-opus-5-5", "high") + assistantLine("claude-sonnet-5-5", "medium") +
		assistantLine("<synthetic>", "") + userLines(5)
	dir, _ := setup(t, content)
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 2}, nil)

	if tr := f.next(t, 2*time.Second); tr.Kind != "truncated" {
		t.Fatalf("attendu truncated, reçu %+v", tr)
	}
	f.drain(t, 2)
	modelEvent(t, f.next(t, 2*time.Second), "claude-sonnet-5-5", "medium")
	f.expectSilence(t, 3*testPoll)
}

func TestFollowEmitsModelChange(t *testing.T) {
	t.Parallel()
	dir, path := setup(t, assistantLine("claude-opus-5-5", "high"))
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 300}, nil)
	f.drain(t, 1)
	modelEvent(t, f.next(t, 2*time.Second), "claude-opus-5-5", "high")

	appendTo(t, path, assistantLine("claude-opus-5-5", "high"))
	if e := f.next(t, 20*testPoll); e.Kind != sessions.KindAssistant {
		t.Fatalf("reçu %+v", e)
	}
	f.expectSilence(t, 3*testPoll)

	appendTo(t, path, assistantLine("claude-sonnet-5-5", "low"))
	f.next(t, 20*testPoll)
	modelEvent(t, f.next(t, 20*testPoll), "claude-sonnet-5-5", "low")
}

func TestFollowEmitsEffortChangeOnly(t *testing.T) {
	t.Parallel()
	dir, path := setup(t, assistantLine("claude-opus-5-5", "high"))
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 300}, nil)
	f.drain(t, 2)

	appendTo(t, path, assistantLine("claude-opus-5-5", "low"))
	f.next(t, 20*testPoll)
	modelEvent(t, f.next(t, 20*testPoll), "claude-opus-5-5", "low")
}

func TestFollowResendsModelAfterReset(t *testing.T) {
	t.Parallel()
	dir, path := setup(t, assistantLine("claude-opus-5-5", "high")+userLines(3))
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 300}, nil)
	f.drain(t, 5)

	writeFile(t, path, assistantLine("claude-opus-5-5", "high"))
	if e := f.next(t, 20*testPoll); e.Kind != sessions.KindReset {
		t.Fatalf("attendu reset, reçu %+v", e)
	}
	f.next(t, 20*testPoll)
	modelEvent(t, f.next(t, 20*testPoll), "claude-opus-5-5", "high")
}

func TestFollowModelWithoutEffort(t *testing.T) {
	t.Parallel()
	dir, _ := setup(t, assistantLine("claude-opus-5-5", ""))
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 300}, nil)
	f.drain(t, 1)
	modelEvent(t, f.next(t, 2*time.Second), "claude-opus-5-5", "")
}

func TestFollowNoModelEventWithoutAssistant(t *testing.T) {
	t.Parallel()
	dir, _ := setup(t, userLines(2))
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 300}, nil)
	f.drain(t, 2)
	f.expectSilence(t, 3*testPoll)
}
