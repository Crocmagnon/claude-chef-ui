package main

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

type fakePurger struct {
	err   error
	calls chan struct{}
}

func (f *fakePurger) Purge(context.Context) (board.PurgeCounts, error) {
	f.calls <- struct{}{}
	if f.err != nil {
		return board.PurgeCounts{}, f.err
	}
	return board.PurgeCounts{Points: 2, Done: 1, Items: 3, Gestures: 4}, nil
}

func capturedLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// runPurge lance purgeEvery et rend sa fin ; elle doit suivre l'annulation de ctx.
func runPurge(t *testing.T, p purger, every time.Duration) (context.CancelFunc, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		purgeEvery(ctx, p, every)
	}()
	return cancel, done
}

func waitStopped(t *testing.T, cancel context.CancelFunc, done <-chan struct{}) {
	t.Helper()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("purgeEvery ne s'arrête pas avec son contexte")
	}
}

func TestPurgeEveryPurgesAtOnceThenPeriodically(t *testing.T) {
	logs := capturedLogs(t)
	p := &fakePurger{calls: make(chan struct{})}
	cancel, done := runPurge(t, p, 10*time.Millisecond)
	for i := range 2 {
		select {
		case <-p.calls:
		case <-time.After(2 * time.Second):
			t.Fatalf("purge %d jamais faite", i)
		}
	}
	go func() {
		for range p.calls {
		}
	}()
	waitStopped(t, cancel, done)
	close(p.calls)
	if !strings.Contains(logs.String(), `msg="purge du tableau" points=2 faits=1 cartes=3 gestes=4`) {
		t.Errorf("journal %q", logs.String())
	}
}

func TestPurgeEverySilentWhenBaseMissing(t *testing.T) {
	logs := capturedLogs(t)
	p := &fakePurger{err: fmt.Errorf("base absente : %w", fs.ErrNotExist), calls: make(chan struct{}, 1)}
	cancel, done := runPurge(t, p, time.Hour)
	select {
	case <-p.calls:
	case <-time.After(2 * time.Second):
		t.Fatal("purge jamais tentée")
	}
	waitStopped(t, cancel, done)
	if logs.Len() != 0 {
		t.Errorf("journal %q, attendu rien", logs.String())
	}
}

func TestWaitTerminals(t *testing.T) {
	t.Parallel()
	var wg sync.WaitGroup
	waitTerminals(&wg, time.Second) // aucun terminal : rend tout de suite

	wg.Add(1)
	go func() { time.Sleep(50 * time.Millisecond); wg.Done() }()
	start := time.Now()
	waitTerminals(&wg, 5*time.Second)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("attendu jusqu'à la fin du terminal, %v", d)
	}

	wg.Add(1)
	defer wg.Done()
	start = time.Now()
	waitTerminals(&wg, 100*time.Millisecond)
	if d := time.Since(start); d > time.Second {
		t.Errorf("délai non tenu : %v", d)
	}
}
