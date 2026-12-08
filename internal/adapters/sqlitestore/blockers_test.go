package sqlitestore

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestBlockerRoundTrip(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	ctx := context.Background()
	at := time.Date(2026, 12, 8, 9, 31, 0, 5, time.UTC)
	full := board.Blocker{
		Rule: board.BlockerSessionWaiting, Subject: "w", Item: "c", Situation: board.SituationYouNoPoint,
		StartedAt: at, UnseenAt: at.Add(time.Second), Unjudged: true, EndedAt: at.Add(2 * time.Second),
		NotifiedAt: at.Add(3 * time.Second), HandledAt: at.Add(4 * time.Second), Note: "je regarde",
	}
	minimal := board.Blocker{Rule: board.BlockerPointUntriaged, Subject: "p", Situation: board.SituationUntriaged, StartedAt: at}
	var id1, id2 board.BlockerID
	update(t, s, func(tx board.Tx) (err error) {
		if id1, err = tx.AddBlocker(full); err != nil {
			return err
		}
		id2, err = tx.AddBlocker(minimal)
		return err
	})
	if id1 != 1 || id2 != 2 {
		t.Fatalf("ids = %d, %d", id1, id2)
	}
	chef := board.ChefMeta{ChefBusy: true, ChefIdleSince: at, BlockersCheckedAt: at.Add(time.Minute),
		BlockersDelay: 45 * time.Second, BlockersListeningAt: at.Add(2 * time.Minute)}
	update(t, s, func(tx board.Tx) error { return tx.PutChef(chef) })
	snap, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	full.ID, minimal.ID = 1, 2
	if want := []board.Blocker{full, minimal}; !reflect.DeepEqual(snap.Blockers, want) {
		t.Errorf("relu %+v, veut %+v", snap.Blockers, want)
	}
	if snap.Chef != chef {
		t.Errorf("chef = %+v, veut %+v", snap.Chef, chef)
	}
	update(t, s, func(tx board.Tx) error {
		got, found, err := tx.Blocker(1)
		if err != nil || !found || !reflect.DeepEqual(got, full) {
			t.Errorf("Blocker(1) = %+v, %v, %v", got, found, err)
		}
		if _, found, err := tx.Blocker(9); err != nil || found {
			t.Errorf("Blocker(9) : %v, %v", found, err)
		}
		open, err := tx.OpenBlockers()
		if err != nil || !reflect.DeepEqual(open, []board.Blocker{minimal}) {
			t.Errorf("OpenBlockers = %+v, %v : un épisode fermé doit être exclu", open, err)
		}
		return nil
	})
}

func TestBlockerPurge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	days := func(n int) time.Time { return now.AddDate(0, 0, -n) }
	s := open(t, migratedPath(t))
	update(t, s, func(tx board.Tx) error {
		for _, b := range []board.Blocker{
			{Rule: board.BlockerUnattended, Subject: "a", Situation: "s", StartedAt: days(40), EndedAt: days(31)},
			{Rule: board.BlockerUnattended, Subject: "b", Situation: "s", StartedAt: days(40), EndedAt: days(29)},
			{Rule: board.BlockerUnattended, Subject: "c", Situation: "s", StartedAt: days(40)},
		} {
			if _, err := tx.AddBlocker(b); err != nil {
				return err
			}
		}
		return nil
	})
	counts, err := s.Purge(context.Background(), days(30))
	if err != nil || counts.Blockers != 1 {
		t.Fatalf("purge = %+v, %v", counts, err)
	}
	snap, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var subjects []board.ID
	for _, b := range snap.Blockers {
		subjects = append(subjects, b.Subject)
	}
	if !reflect.DeepEqual(subjects, []board.ID{"b", "c"}) {
		t.Errorf("restent %v, veut [b c]", subjects)
	}
	update(t, s, func(tx board.Tx) error {
		id, err := tx.AddBlocker(board.Blocker{Rule: board.BlockerUnattended, Subject: "d", Situation: "s", StartedAt: now})
		if err != nil || id != 4 {
			t.Errorf("id après purge = %d, %v : un ID purgé ne revient jamais", id, err)
		}
		return nil
	})
}

// Une base de la version précédente migre : la ligne du chef garde ses champs, les nouveaux sont
// nuls, la table des épisodes est vide.
func TestMigrationAddsBlockersKeepsChef(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	chef := v1Snapshot(t).Chef
	chef.Pause, chef.PauseAt = board.PauseFull, time.Date(2026, 12, 5, 22, 10, 0, 7, time.UTC)
	writeOldBase(t, path, schemaVersion-1, func(tx board.Tx) error {
		if err := putV1Chef(tx, chef); err != nil {
			return err
		}
		_, err := tx.(txn).tx.Exec(`UPDATE chef SET pause = ?, pause_at = ?`, chef.Pause, ts(chef.PauseAt))
		return err
	})
	s := open(t, path)
	got, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := board.Snapshot{Chef: chef}
	toUTC(&want)
	if len(got.Blockers) != 0 || !reflect.DeepEqual(got.Chef, want.Chef) {
		t.Errorf("relu %+v, veut %+v", got, want)
	}
}

type countingStore struct {
	board.Store
	writes int
}

type countingTx struct {
	board.Tx
	n *int
}

func (c countingTx) PutChef(m board.ChefMeta) error { *c.n++; return c.Tx.PutChef(m) }
func (c countingTx) PutBlocker(b board.Blocker) error {
	*c.n++
	return c.Tx.PutBlocker(b)
}
func (c countingTx) AddBlocker(b board.Blocker) (board.BlockerID, error) {
	*c.n++
	return c.Tx.AddBlocker(b)
}

func (s *countingStore) Update(ctx context.Context, fn func(board.Tx) error) error {
	return s.Store.Update(ctx, func(tx board.Tx) error { return fn(countingTx{tx, &s.writes}) })
}

// SQLite rend les heures en UTC, à une autre précision : la seconde synchronisation sur le même
// état ne doit rien écrire (elle réveillerait Watch à chaque vérification). memTx ne fait pas ce
// voyage.
func TestSyncBlockersIdempotentOnSQLite(t *testing.T) {
	t.Parallel()
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 10, 0, 0, 123456789, paris)
	store := &countingStore{Store: open(t, migratedPath(t))}
	svc := board.New(store, func() time.Time { return now })
	in := board.BlockerSync{
		Check:   board.BlockerCheck{Found: []board.Finding{{Rule: board.BlockerUnattended, Subject: "c", Item: "c", Situation: board.SituationHold}}},
		Chef:    &board.ChefRest{IdleSince: time.Date(2026, 12, 8, 9, 59, 0, 987654321, paris)},
		Checked: true, Delay: 45 * time.Second,
	}
	if _, err := svc.SyncBlockers(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if store.writes == 0 {
		t.Fatal("la première synchronisation n'a rien écrit")
	}
	store.writes = 0
	ch, err := svc.SyncBlockers(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if store.writes != 0 || len(ch.Opened)+len(ch.Closed) != 0 {
		t.Errorf("la seconde synchronisation a écrit %d fois, changes %+v", store.writes, ch)
	}
}
