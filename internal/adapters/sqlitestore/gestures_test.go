package sqlitestore

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func update(t *testing.T, s *Store, fn func(board.Tx) error) {
	t.Helper()
	if err := s.Update(context.Background(), fn); err != nil {
		t.Fatal(err)
	}
}

// Une base v15 migre en 16 : la ligne chef garde ses champs, les nouveaux sont nuls, le journal est
// vide.
func TestMigrationAddsGesturesKeepsChef(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	chef := v1Snapshot(t).Chef
	chef.Pause, chef.PauseAt = board.PauseFull, time.Date(2026, 12, 5, 22, 10, 0, 7, time.UTC)
	chef.ListeningAt = time.Date(2026, 12, 6, 9, 30, 0, 7, time.UTC)
	writeOldBase(t, path, 15, func(tx board.Tx) error {
		if err := putV1Chef(tx, chef); err != nil {
			return err
		}
		_, err := tx.(txn).tx.Exec(`UPDATE chef SET pause = ?, pause_at = ?, listening_at = ?`,
			chef.Pause, ts(chef.PauseAt), ts(chef.ListeningAt))
		return err
	})
	s := open(t, path)
	got, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := board.Snapshot{Chef: chef}
	toUTC(&want)
	if got.Chef != want.Chef {
		t.Fatalf("chef = %+v, want %+v", got.Chef, want.Chef)
	}
	if len(got.Gestures) != 0 {
		t.Fatalf("journal = %+v, want vide", got.Gestures)
	}
}

func TestGestureRoundTrip(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	ctx := context.Background()
	at := time.Date(2026, 12, 6, 9, 31, 0, 5, time.UTC)
	g1 := board.Gesture{At: at, Kind: board.GestureSendback, Item: "p-a", Note: "le bouton ne répond pas\nplus"}
	g2 := board.Gesture{At: at.Add(time.Minute), Kind: board.GesturePause, PauseFrom: board.PauseNone, PauseTo: board.PauseFull}
	var id1, id2 board.GestureID
	update(t, s, func(tx board.Tx) (err error) {
		if id1, err = tx.AddGesture(g1); err != nil {
			return err
		}
		id2, err = tx.AddGesture(g2)
		return err
	})
	if id1 != 1 || id2 != 2 {
		t.Fatalf("ids = %d, %d, want 1, 2", id1, id2)
	}
	snap, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g1.ID, g2.ID = 1, 2
	if want := []board.Gesture{g1, g2}; !reflect.DeepEqual(snap.Gestures, want) {
		t.Fatalf("relu %+v, want %+v", snap.Gestures, want)
	}

	handled := g1
	handled.HandledAt, handled.Held = at.Add(2*time.Minute), true
	update(t, s, func(tx board.Tx) error {
		if err := tx.PutGesture(handled); err != nil {
			return err
		}
		pending, err := tx.PendingGestures()
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(pending, []board.Gesture{g2}) {
			t.Errorf("PendingGestures = %+v, want %+v", pending, []board.Gesture{g2})
		}
		got, found, err := tx.Gesture(1)
		if err != nil || !found || !reflect.DeepEqual(got, handled) {
			t.Errorf("Gesture(1) = %+v, %v, %v, want %+v", got, found, err, handled)
		}
		if _, found, err := tx.Gesture(9); err != nil || found {
			t.Errorf("Gesture(9) : found=%v, %v", found, err)
		}
		if last, err := tx.LastGestureID(); err != nil || last != 2 {
			t.Errorf("LastGestureID = %d, %v, want 2", last, err)
		}
		return nil
	})

	chef := board.ChefMeta{PageWriteAt: at, GesturesListeningAt: at.Add(time.Second), GesturesListeningSince: at.Add(-time.Hour),
		HandlingAt: at.Add(3 * time.Second), HandlingUpto: 2, HandlingRepliesUpto: at.Add(4)}
	update(t, s, func(tx board.Tx) error { return tx.PutChef(chef) })
	if snap, err = s.Read(ctx); err != nil || snap.Chef != chef {
		t.Fatalf("chef = %+v (err %v), want %+v", snap.Chef, err, chef)
	}
}

func TestLastGestureIDEmptyJournal(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	update(t, s, func(tx board.Tx) error {
		if last, err := tx.LastGestureID(); err != nil || last != 0 {
			t.Errorf("LastGestureID = %d, %v, want 0", last, err)
		}
		return nil
	})
}

func TestAnyUnforwardedReplyUpTo(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	t0 := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	t1, t2 := t0.Add(time.Minute), t0.Add(2*time.Minute)
	update(t, s, func(tx board.Tx) error {
		return tx.PutPoint(board.Point{ID: "p", Kind: "question", Title: "T", Open: true, CreatedAt: t0,
			Replies: []board.Reply{{At: t1}, {At: t2}}})
	})
	check := func(at time.Time, want bool) {
		t.Helper()
		update(t, s, func(tx board.Tx) error {
			if got, err := tx.AnyUnforwardedReplyUpTo(at); err != nil || got != want {
				t.Errorf("AnyUnforwardedReplyUpTo(%v) = %v, %v, want %v", at, got, err, want)
			}
			return nil
		})
	}
	check(t1, true)
	check(t2, true)
	check(t0, false)
	check(time.Time{}, false)
	update(t, s, func(tx board.Tx) error {
		return tx.PutPoint(board.Point{ID: "p", Kind: "question", Title: "T", Open: true, CreatedAt: t0,
			Replies: []board.Reply{{At: t1, ForwardedAt: t2}, {At: t2}}})
	})
	check(t1, false)
	check(t2, true)
}

func TestPurgeGestures(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	days := func(n int) time.Time { return now.AddDate(0, 0, -n) }
	s := open(t, migratedPath(t))
	update(t, s, func(tx board.Tx) error {
		for _, g := range []board.Gesture{
			{At: days(40), Kind: board.GestureValidate, Item: "a", HandledAt: days(31)},
			{At: days(40), Kind: board.GestureValidate, Item: "b", HandledAt: days(29)},
			{At: days(40), Kind: board.GestureValidate, Item: "c"},
		} {
			if _, err := tx.AddGesture(g); err != nil {
				return err
			}
		}
		return nil
	})
	counts, err := s.Purge(context.Background(), days(30))
	if err != nil {
		t.Fatal(err)
	}
	if counts.Gestures != 1 {
		t.Errorf("gestes purgés = %d, want 1", counts.Gestures)
	}
	snap, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var items []board.ID
	for _, g := range snap.Gestures {
		items = append(items, g.Item)
	}
	if !reflect.DeepEqual(items, []board.ID{"b", "c"}) {
		t.Errorf("restent %v, want [b c]", items)
	}
}

// Un ID purgé ne revient jamais : un vieux --upto ne doit pas marquer un geste neuf.
func TestGestureIDsNotReusedAfterPurge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	s := open(t, migratedPath(t))
	update(t, s, func(tx board.Tx) error {
		_, err := tx.AddGesture(board.Gesture{At: now, Kind: board.GestureValidate, Item: "a", HandledAt: now.AddDate(0, 0, -40)})
		return err
	})
	if counts, err := s.Purge(context.Background(), now.AddDate(0, 0, -30)); err != nil || counts.Gestures != 1 {
		t.Fatalf("purge = %+v, %v", counts, err)
	}
	update(t, s, func(tx board.Tx) error {
		if last, err := tx.LastGestureID(); err != nil || last != 1 {
			t.Errorf("LastGestureID après purge = %d, %v, want 1", last, err)
		}
		id, err := tx.AddGesture(board.Gesture{At: now, Kind: board.GestureValidate, Item: "b"})
		if err != nil || id != 2 {
			t.Errorf("id = %d, %v, want 2", id, err)
		}
		return nil
	})
}

func TestEmptyCountsGestures(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	update(t, s, func(tx board.Tx) error {
		if _, err := tx.AddGesture(board.Gesture{At: time.Now(), Kind: board.GesturePause, PauseTo: board.PauseFull}); err != nil {
			return err
		}
		if empty, err := tx.Empty(); err != nil || empty {
			t.Errorf("un seul geste : empty=%v, %v", empty, err)
		}
		return nil
	})
}
