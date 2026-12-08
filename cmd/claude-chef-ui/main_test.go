package main

import (
	"bytes"
	"context"
	"fmt"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/sqlitestore"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestListenRefusesOpenDir(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if ln, err := listen(filepath.Join(dir, "ui.sock")); err == nil {
		_ = ln.Close()
		t.Fatal("dossier 0755 accepté")
	}
}

func TestListenReplacesStaleSocket(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ui.sock")
	stale, err := listen(path)
	if err != nil {
		t.Fatal(err)
	}
	// Un processus tué laisse son socket derrière lui.
	stale.(interface{ SetUnlinkOnClose(bool) }).SetUnlinkOnClose(false)
	_ = stale.Close()

	ln, err := listen(path)
	if err != nil {
		t.Fatalf("socket périmé non remplacé : %v", err)
	}
	defer func() { _ = ln.Close() }()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Type() != os.ModeSocket || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
}

func TestListenKeepsNonSocket(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ui.sock")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ln, err := listen(path); err == nil {
		_ = ln.Close()
		t.Fatal("fichier ordinaire remplacé")
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("fichier ordinaire supprimé : %v", err)
	}
}

type fakePurger struct {
	err    error
	before chan time.Time
}

func (f *fakePurger) Purge(_ context.Context, before time.Time) (sqlitestore.PurgeCounts, error) {
	f.before <- before
	if f.err != nil {
		return sqlitestore.PurgeCounts{}, f.err
	}
	return sqlitestore.PurgeCounts{Points: 2, Done: 1, Items: 3, Gestures: 4}, nil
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
	p := &fakePurger{before: make(chan time.Time)}
	start := time.Now()
	cancel, done := runPurge(t, p, 10*time.Millisecond)
	for i := range 2 {
		select {
		case before := <-p.before:
			if d := start.Add(-30 * 24 * time.Hour).Sub(before); d > time.Second || d < -time.Second {
				t.Errorf("purge %d avant %v, attendu il y a 30 jours", i, before)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("purge %d jamais faite", i)
		}
	}
	go func() {
		for range p.before {
		}
	}()
	waitStopped(t, cancel, done)
	close(p.before)
	if !strings.Contains(logs.String(), `msg="purge du tableau" points=2 faits=1 cartes=3 gestes=4`) {
		t.Errorf("journal %q", logs.String())
	}
}

func TestPurgeEverySilentWhenBaseMissing(t *testing.T) {
	logs := capturedLogs(t)
	p := &fakePurger{err: fmt.Errorf("base absente : %w", fs.ErrNotExist), before: make(chan time.Time, 1)}
	cancel, done := runPurge(t, p, time.Hour)
	select {
	case <-p.before:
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
