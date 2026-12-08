package sqlitestore

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func somePoint(id string, with ...func(*board.Point)) board.Point {
	p := board.Point{ID: board.ID(id), Author: "w", Session: "w", Kind: "question", Title: "Quel port ?",
		Open: true, CreatedAt: itemAt, UpdatedAt: itemAt}
	for _, w := range with {
		w(&p)
	}
	return p
}

func TestRoundTripPointItemAndReplies(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	ctx := context.Background()
	p := somePoint("q", func(p *board.Point) {
		p.Item = "vue-web-b"
		p.Replies = []board.Reply{
			{At: itemAt, Text: "oui\nsur deux lignes", ForwardedAt: itemAt.Add(time.Minute)},
			{At: itemAt.Add(2 * time.Minute), Text: "et non"},
		}
	})
	plain := somePoint("r")
	err := s.Update(ctx, func(tx board.Tx) error {
		if err := tx.PutPoint(p); err != nil {
			return err
		}
		return tx.PutPoint(plain)
	})
	if err != nil {
		t.Fatal(err)
	}
	var got board.Point
	err = s.Update(ctx, func(tx board.Tx) error {
		var found bool
		var err error
		got, found, err = tx.Point("q")
		if err == nil && !found {
			t.Error("point absent")
		}
		return err
	})
	if err != nil || !reflect.DeepEqual(got, p) {
		t.Errorf("Point : %+v, %v\nwant %+v", got, err, p)
	}
	snap, err := s.Read(ctx)
	if err != nil || !reflect.DeepEqual(snap.Points, []board.Point{p, plain}) {
		t.Errorf("Read : %+v, %v", snap.Points, err)
	}
	if snap.Points[1].Replies != nil {
		t.Errorf("un point sans réponse en a nil, pas %#v", snap.Points[1].Replies)
	}
}

func TestPutPointReplacesReplies(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	ctx := context.Background()
	p := somePoint("q", func(p *board.Point) {
		p.Replies = []board.Reply{{At: itemAt, Text: "un"}, {At: itemAt, Text: "deux"}}
	})
	err := s.Update(ctx, func(tx board.Tx) error { return tx.PutPoint(p) })
	if err != nil {
		t.Fatal(err)
	}
	p.Replies = []board.Reply{{At: itemAt, Text: "un", ForwardedAt: itemAt}}
	if err := s.Update(ctx, func(tx board.Tx) error { return tx.PutPoint(p) }); err != nil {
		t.Fatal(err)
	}
	snap, err := s.Read(ctx)
	if err != nil || !reflect.DeepEqual(snap.Points, []board.Point{p}) {
		t.Errorf("Read : %+v, %v", snap.Points, err)
	}
}

func TestPointsOfItem(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	ctx := context.Background()
	err := s.Update(ctx, func(tx board.Tx) error {
		for _, p := range []board.Point{
			somePoint("a", func(p *board.Point) {
				p.Item = "c1"
				p.Replies = []board.Reply{{At: itemAt, Text: "x"}}
			}),
			somePoint("b", func(p *board.Point) { p.Item = "c1"; p.Open = false }),
			somePoint("c", func(p *board.Point) { p.Item = "c2" }),
			somePoint("d"),
		} {
			if err := tx.PutPoint(p); err != nil {
				return err
			}
		}
		got, err := tx.PointsOf("c1")
		if err != nil {
			return err
		}
		if len(got) != 2 || got[0].ID != "a" || len(got[0].Replies) != 1 || got[1].ID != "b" || got[1].Open {
			t.Errorf("PointsOf(c1) : %+v", got)
		}
		if got, err = tx.PointsOf("aucune"); err != nil || len(got) != 0 {
			t.Errorf("PointsOf(aucune) : %+v, %v", got, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func countRows(t *testing.T, s *Store, query string) int {
	t.Helper()
	var n int
	err := s.inTx(context.Background(), func(tx *sql.Tx) error { return tx.QueryRow(query).Scan(&n) })
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPurgeRemovesRepliesOfPurgedPoints(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	ctx := context.Background()
	old := itemAt.Add(-40 * 24 * time.Hour)
	replies := []board.Reply{{At: old, Text: "x", ForwardedAt: old}}
	err := s.Update(ctx, func(tx board.Tx) error {
		if err := tx.PutPoint(somePoint("vieux", func(p *board.Point) {
			p.Open, p.CreatedAt, p.ClosedAt, p.Replies = false, old, old, replies
		})); err != nil {
			return err
		}
		return tx.PutPoint(somePoint("ouvert", func(p *board.Point) { p.Replies = replies }))
	})
	if err != nil {
		t.Fatal(err)
	}
	counts, err := s.Purge(ctx, itemAt.Add(-30*24*time.Hour))
	points := counts.Points
	if err != nil || points != 1 {
		t.Fatalf("Purge : %d points, %v", points, err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM point_replies WHERE point_id = 'vieux'`); n != 0 {
		t.Errorf("%d réponses orphelines", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM point_replies WHERE point_id = 'ouvert'`); n != 1 {
		t.Errorf("le point ouvert a gardé %d réponses, want 1", n)
	}
}

func TestPurgeDetachesPointsOfPurgedItems(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	ctx := context.Background()
	old := itemAt.Add(-40 * 24 * time.Hour)
	err := s.Update(ctx, func(tx board.Tx) error {
		if err := tx.PutItem(board.Item{ID: "morte", Project: "p", Title: "T", State: board.ItemDropped, StateAt: old}); err != nil {
			return err
		}
		if err := tx.PutItem(board.Item{ID: "vivante", Project: "p", Title: "T", State: board.ItemBuild, StateAt: old}); err != nil {
			return err
		}
		if err := tx.PutPoint(somePoint("a", func(p *board.Point) {
			p.Item = "morte"
			p.Replies = []board.Reply{{At: old, Text: "x"}}
		})); err != nil {
			return err
		}
		return tx.PutPoint(somePoint("b", func(p *board.Point) { p.Item = "vivante" }))
	})
	if err != nil {
		t.Fatal(err)
	}
	if counts, err := s.Purge(ctx, itemAt.Add(-30*24*time.Hour)); err != nil || counts.Items != 1 {
		t.Fatalf("Purge : %d cartes, %v", counts.Items, err)
	}
	snap, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[board.ID]board.Point{}
	for _, p := range snap.Points {
		byID[p.ID] = p
	}
	if a := byID["a"]; a.Item != "" || len(a.Replies) != 1 || !a.Open {
		t.Errorf("point de la carte purgée : %+v (détaché, données gardées)", a)
	}
	if byID["b"].Item != "vivante" {
		t.Errorf("point d'une carte vivante : %+v", byID["b"])
	}
}

// Une base v11 passe la migration : ses points gardent leurs données, sans carte ni réponse, et
// l'écriture d'une réponse marche ensuite.
func TestMigrateKeepsPointsWithoutItemOrReplies(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	want := somePoint("q")
	writeOldBase(t, path, 11, func(tx board.Tx) error { return putV1Point(tx, want) })
	s := open(t, path)
	ctx := context.Background()
	snap, err := s.Read(ctx)
	if err != nil || !reflect.DeepEqual(snap.Points, []board.Point{want}) {
		t.Fatalf("relu : %+v, %v", snap.Points, err)
	}
	want.Item, want.Replies = "c", []board.Reply{{At: itemAt, Text: "oui"}}
	if err := s.Update(ctx, func(tx board.Tx) error { return tx.PutPoint(want) }); err != nil {
		t.Fatal(err)
	}
	if snap, err = s.Read(ctx); err != nil || !reflect.DeepEqual(snap.Points, []board.Point{want}) {
		t.Errorf("après écriture : %+v, %v", snap.Points, err)
	}
}
