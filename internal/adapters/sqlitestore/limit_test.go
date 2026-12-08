package sqlitestore

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// La base d'avant la limite de sessions migre : la limite vaut 0 (le défaut), puis se relit posée.
func TestMigrationAddsSessionLimit(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	chef := v1Snapshot(t).Chef
	writeOldBase(t, path, 17, func(tx board.Tx) error { return putV1Chef(tx, chef) }) // 17 : avant session_limit
	s := open(t, path)
	ctx := context.Background()
	got, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Chef.SessionLimit != 0 || got.Chef.Limit() != board.DefaultSessionLimit {
		t.Fatalf("limite = %d (Limit %d), want 0 (défaut)", got.Chef.SessionLimit, got.Chef.Limit())
	}
	update(t, s, func(tx board.Tx) error {
		c, err := tx.Chef()
		if err != nil {
			return err
		}
		c.SessionLimit = 7
		return tx.PutChef(c)
	})
	if got, err = s.Read(ctx); err != nil || got.Chef.SessionLimit != 7 {
		t.Fatalf("limite = %d (err %v), want 7", got.Chef.SessionLimit, err)
	}
}

// Sessions et Items rendent dans la transaction ce que Read rend : toutes les lignes, PR comprises.
func TestTxSessionsAndItems(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	at := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	update(t, s, func(tx board.Tx) error {
		for _, p := range []board.ID{"p", "q"} {
			if err := tx.PutProject(board.Project{ID: p, Title: "Projet", UpdatedAt: at}); err != nil {
				return err
			}
		}
		for _, n := range []board.ID{"a", "b"} {
			if err := tx.PutSession(board.SessionLine{Name: n, State: "run", UpdatedAt: at}); err != nil {
				return err
			}
		}
		for _, it := range []board.Item{
			{ID: "x", Project: "p", Title: "X", State: board.ItemBuild, Rank: 1, Assignee: "a",
				PRs: []string{"https://github.com/o/r/pull/1"}, CreatedAt: at, StateAt: at, UpdatedAt: at},
			{ID: "y", Project: "q", Title: "Y", State: board.ItemReady, Rank: 1, CreatedAt: at, StateAt: at, UpdatedAt: at},
		} {
			if err := tx.PutItem(it); err != nil {
				return err
			}
		}
		return nil
	})
	snap, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	update(t, s, func(tx board.Tx) error {
		lines, err := tx.Sessions()
		if err != nil {
			return err
		}
		items, err := tx.Items()
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(lines, snap.Sessions) {
			t.Errorf("Sessions = %+v, want %+v", lines, snap.Sessions)
		}
		if !reflect.DeepEqual(items, snap.Items) || len(items) != 2 || len(items[0].PRs) != 1 {
			t.Errorf("Items = %+v, want %+v", items, snap.Items)
		}
		return nil
	})
}
