package handover_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/handover"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// stepLister signale chaque lecture de la liste : avec une relève ouverte, chaque pas de Run en
// fait une. L'envoi bloque jusqu'à ce que le test le reçoive, ce qui ordonne les accès au harnais.
type stepLister struct {
	w     *world
	steps chan struct{}
}

func (l stepLister) List(ctx context.Context) ([]sessions.Session, error) {
	select {
	case l.steps <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return l.w.List(ctx)
}

func TestRunStepsAtStartAndOnEachChange(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("old00001", "chef", "busy"))
	h.request()
	l := stepLister{w: h.w, steps: make(chan struct{})}
	r := handover.NewRunner(h.svc, l, h.w, handover.Config{}, func() time.Time { return h.now })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.Run(ctx, changes)
	}()

	wantStep := func(what string) {
		t.Helper()
		select {
		case <-l.steps:
		case <-time.After(5 * time.Second):
			t.Fatalf("aucun pas %s", what)
		}
	}
	wantNoStep := func(what string) {
		t.Helper()
		select {
		case <-l.steps:
			t.Fatalf("un pas %s", what)
		case <-time.After(50 * time.Millisecond):
		}
	}

	wantStep("au départ")
	wantNoStep("sans changement")
	for i := range 3 {
		select {
		case changes <- struct{}{}:
		case <-time.After(5 * time.Second):
			t.Fatalf("Run ne lit pas le changement %d", i+1)
		}
		wantStep(fmt.Sprint("après le changement ", i+1))
		wantNoStep("de plus que les changements")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run ne rend pas la main à l'annulation")
	}
	h.want(board.HandoverRequested)
	h.wantCalls()
}

func TestRunReturnsWhenCancelledBeforeStart(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.r.Run(ctx, nil)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run ne rend pas la main sur un contexte déjà annulé")
	}
}
