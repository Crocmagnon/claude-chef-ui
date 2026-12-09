package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/sqlitestore"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/blockers"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

type noSessions struct{}

func (noSessions) List(context.Context) ([]sessions.Session, error) { return nil, nil }

// Câblés comme dans run : les blocages suivent la vraie base, que la relève suit aussi. Une
// écriture de chef-board (une autre connexion) doit les réveiller bien avant leur sondage.
func TestBlockersWakeOnBaseWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "board.db")
	cli, err := sqlitestore.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cli.Close() })
	cliSvc := board.New(cli, time.Now)

	lazy := sqlitestore.NewLazy(path, 20*time.Millisecond)
	t.Cleanup(func() { _ = lazy.Close() })
	svc := board.New(lazy, time.Now)
	runner := blockers.NewRunner(svc, noSessions{}, nil, nil, blockers.Config{Every: time.Hour}, time.Now)

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})
	followBase(ctx, &wg, lazy.Watch, "relève", func(ctx context.Context, changes <-chan struct{}) {
		for {
			select {
			case <-ctx.Done():
				return
			case <-changes:
			}
		}
	})
	followBase(ctx, &wg, lazy.Watch, "blocages", runner.Run)

	for i := range 5 {
		id := board.ID(fmt.Sprintf("p%d", i))
		if err := cliSvc.OpenPoint(ctx, "w", board.Point{ID: id, Kind: "question", Title: "Sans priorité"}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(2 * time.Second)
		for !hasEpisode(t, svc, id) {
			if time.Now().After(deadline) {
				t.Fatalf("point %s : aucun épisode en 2 s, les blocages n'ont pas été réveillés", id)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func hasEpisode(t *testing.T, svc *board.Service, subject board.ID) bool {
	t.Helper()
	snap, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(snap.Blockers, func(b board.Blocker) bool {
		return b.Rule == board.BlockerPointUntriaged && b.Subject == subject
	})
}
