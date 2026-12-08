package httpui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

type fakePoints struct {
	mu    sync.Mutex
	calls []string
	err   error
}

func (f *fakePoints) ReplyPoint(_ context.Context, id board.ID, as, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("reply %s %s %q", id, as, text))
	return f.err
}

func pointsHandler(t *testing.T, p PointWriter) http.Handler {
	t.Helper()
	return New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: &fakeBoard{}, Points: p, Backlog: 300})
}

func TestPointReplyWritesText(t *testing.T) {
	t.Parallel()
	p := &fakePoints{}
	rec := post(t, pointsHandler(t, p), "/api/board/points/w-q/reply", `{"text":"oui\nsur 8080"}`, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("statut %d (%s), want 204", rec.Code, rec.Body)
	}
	if want := `reply w-q gabriel "oui\nsur 8080"`; len(p.calls) != 1 || p.calls[0] != want {
		t.Errorf("appels %q, want %q", p.calls, want)
	}
}

func TestPointReplyDomainErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err  error
		code int
	}{
		{fmt.Errorf("point w-q : %w", board.ErrClosed), http.StatusConflict},
		{fmt.Errorf("point w-q : un accord se donne dans la session : %w", board.ErrInvalid), http.StatusBadRequest},
		{fmt.Errorf("réponse vide : %w", board.ErrInvalid), http.StatusBadRequest},
		{fmt.Errorf("point w-q : %w", board.ErrNotFound), http.StatusNotFound},
		{fmt.Errorf("%w : base absente", board.ErrUnavailable), http.StatusServiceUnavailable},
		{errors.New("database is locked"), http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.err.Error(), func(t *testing.T) {
			t.Parallel()
			rec := post(t, pointsHandler(t, &fakePoints{err: tt.err}), "/api/board/points/w-q/reply", `{"text":"x"}`, nil)
			if rec.Code != tt.code || !strings.Contains(rec.Body.String(), tt.err.Error()) {
				t.Errorf("statut %d (%s), want %d et le message du domaine", rec.Code, rec.Body, tt.code)
			}
		})
	}
}

func TestPointReplyBodyRules(t *testing.T) {
	t.Parallel()
	h := pointsHandler(t, &fakePoints{})
	for name, tt := range map[string]struct {
		body   string
		header map[string]string
		code   int
	}{
		"champ inconnu":   {`{"text":"x","autre":1}`, nil, http.StatusBadRequest},
		"pas du JSON":     {`{"text":"x"}`, map[string]string{"Content-Type": "text/plain"}, http.StatusForbidden},
		"sans Origin":     {`{"text":"x"}`, map[string]string{"Origin": ""}, http.StatusForbidden},
		"trop long (413)": {`{"text":"` + strings.Repeat("a", maxWriteBody) + `"}`, nil, http.StatusRequestEntityTooLarge},
	} {
		if rec := post(t, h, "/api/board/points/w-q/reply", tt.body, tt.header); rec.Code != tt.code {
			t.Errorf("%s : statut %d (%s), want %d", name, rec.Code, rec.Body, tt.code)
		}
	}
}

func TestPointReplyRouteAbsentWithoutWriter(t *testing.T) {
	t.Parallel()
	h := New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: &fakeBoard{}, Backlog: 300})
	if rec := post(t, h, "/api/board/points/w-q/reply", `{"text":"x"}`, nil); rec.Code != http.StatusNotFound {
		t.Errorf("statut %d, want 404", rec.Code)
	}
}
