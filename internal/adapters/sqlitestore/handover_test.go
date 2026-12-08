package sqlitestore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

var hAt = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func newHandoverService(t *testing.T) (*board.Service, *Store) {
	t.Helper()
	s := open(t, migratedPath(t))
	return board.New(s, func() time.Time { return hAt }), s
}

func readHandover(t *testing.T, s *Store, id board.HandoverID) board.Handover {
	t.Helper()
	var h board.Handover
	err := s.Update(context.Background(), func(tx board.Tx) error {
		var ok bool
		var err error
		h, ok, err = tx.Handover(id)
		if err == nil && !ok {
			t.Fatalf("relève %d absente", id)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHandoverRoundTrip(t *testing.T) {
	t.Parallel()
	_, s := newHandoverService(t)
	ctx := context.Background()
	in := board.Handover{Trigger: board.TriggerLaunch, State: board.HandoverLaunching, Text: "T", TextAt: hAt, Stale: true,
		OldID: "aaaaaaaa", NewID: "bbbbbbbb", LaunchStartedAt: hAt.Add(time.Second), LaunchEndedAt: hAt.Add(2 * time.Second),
		LaunchedAt: hAt.Add(3 * time.Second), CreatedAt: hAt, UpdatedAt: hAt.Add(time.Minute), Reason: "r"}
	var id board.HandoverID
	if err := s.Update(ctx, func(tx board.Tx) (err error) { id, err = tx.AddHandover(in); return }); err != nil {
		t.Fatal(err)
	}
	in.ID = id
	if got := readHandover(t, s, id); got != in {
		t.Fatalf("got %+v\nwant %+v", got, in)
	}
}

func TestOneOpenHandoverEnforced(t *testing.T) {
	t.Parallel()
	_, s := newHandoverService(t)
	ctx := context.Background()
	add := func() error {
		return s.Update(ctx, func(tx board.Tx) error {
			_, err := tx.AddHandover(board.Handover{Trigger: board.TriggerAuto, State: board.HandoverReady, CreatedAt: hAt, UpdatedAt: hAt})
			return err
		})
	}
	if err := add(); err != nil {
		t.Fatal(err)
	}
	if err := add(); err == nil {
		t.Fatal("deux relèves ouvertes acceptées")
	}
}

func TestStartLaunchTwiceOneHandover(t *testing.T) {
	t.Parallel()
	svc, s := newHandoverService(t)
	ctx := context.Background()
	if _, err := svc.StartLaunch(ctx, board.Gabriel, board.TriggerLaunch); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartLaunch(ctx, board.Gabriel, board.TriggerLaunch); !errors.Is(err, board.ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM handovers`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d relèves, %v", n, err)
	}
}

func TestReadyKeepsTextVerbatim(t *testing.T) {
	t.Parallel()
	svc, s := newHandoverService(t)
	text := strings.Repeat("ligne é 🎉\n\tretrait\n", 400)
	if len(text) < 8000 {
		t.Fatalf("texte de %d octets", len(text))
	}
	id, err := svc.ReadyHandover(context.Background(), board.Chef, text)
	if err != nil {
		t.Fatal(err)
	}
	if got := readHandover(t, s, id).Text; got != text {
		t.Fatalf("texte altéré : %d octets rendus pour %d", len(got), len(text))
	}
}

func TestMigrationKeepsExistingRows(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeOldBase(t, path, schemaVersion-1, func(tx board.Tx) error {
		return tx.PutNote(board.Note{ID: "n", Title: "Note", UpdatedAt: hAt})
	})
	s := open(t, path)
	snap, err := s.Read(context.Background())
	if err != nil || len(snap.Notes) != 1 {
		t.Fatalf("%+v %v", snap.Notes, err)
	}
	if _, err := board.New(s, func() time.Time { return hAt }).StartLaunch(context.Background(), board.Gabriel, board.TriggerLaunch); err != nil {
		t.Fatalf("écriture après migration : %v", err)
	}
}

func TestEmptyCountsHandovers(t *testing.T) {
	t.Parallel()
	svc, s := newHandoverService(t)
	ctx := context.Background()
	empty := func() bool {
		var e bool
		if err := s.Update(ctx, func(tx board.Tx) (err error) { e, err = tx.Empty(); return }); err != nil {
			t.Fatal(err)
		}
		return e
	}
	if !empty() {
		t.Fatal("base neuve non vide")
	}
	if _, err := svc.StartLaunch(ctx, board.Gabriel, board.TriggerLaunch); err != nil {
		t.Fatal(err)
	}
	if empty() {
		t.Fatal("une relève ne compte pas dans Empty")
	}
}

func addHandover(t *testing.T, s *Store, h board.Handover) board.HandoverID {
	t.Helper()
	var id board.HandoverID
	if err := s.Update(context.Background(), func(tx board.Tx) (err error) { id, err = tx.AddHandover(h); return }); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPutHandoverSecondOpenFailsKeepsOther(t *testing.T) {
	t.Parallel()
	_, s := newHandoverService(t)
	ctx := context.Background()
	done := addHandover(t, s, board.Handover{Trigger: board.TriggerAuto, State: board.HandoverDone, CreatedAt: hAt, UpdatedAt: hAt})
	open := addHandover(t, s, board.Handover{Trigger: board.TriggerAuto, State: board.HandoverReady, Text: "A", CreatedAt: hAt, UpdatedAt: hAt})
	err := s.Update(ctx, func(tx board.Tx) error {
		h, _, _ := tx.Handover(done)
		h.State = board.HandoverStopping
		return tx.PutHandover(h)
	})
	if err == nil {
		t.Fatal("une seconde relève ouverte acceptée")
	}
	if got := readHandover(t, s, open); got.State != board.HandoverReady || got.Text != "A" {
		t.Fatalf("l'autre relève a changé : %+v", got)
	}
	if err := s.Update(ctx, func(tx board.Tx) error { return tx.PutHandover(board.Handover{ID: 99, State: board.HandoverDone}) }); !errors.Is(err, board.ErrNotFound) {
		t.Fatalf("put d'une relève absente : %v", err)
	}
}

func TestLatestHandoverTextTieBreaksByID(t *testing.T) {
	t.Parallel()
	_, s := newHandoverService(t)
	for _, text := range []string{"vieux", "A", "B"} {
		at := hAt
		if text == "vieux" {
			at = hAt.Add(-time.Hour)
		}
		addHandover(t, s, board.Handover{Trigger: board.TriggerAuto, State: board.HandoverDone, Text: text, TextAt: at, CreatedAt: hAt, UpdatedAt: hAt})
	}
	addHandover(t, s, board.Handover{Trigger: board.TriggerLaunch, State: board.HandoverDone, CreatedAt: hAt, UpdatedAt: hAt}) // texte vide, ignoré
	var got string
	if err := s.Update(context.Background(), func(tx board.Tx) (err error) { got, _, _, err = tx.LatestHandoverText(); return }); err != nil {
		t.Fatal(err)
	}
	if got != "B" {
		t.Fatalf("texte %q, attendu B (TextAt égal : id max ; vieux et vide écartés)", got)
	}
}

func TestLastHandoverByIDNotUpdatedAt(t *testing.T) {
	t.Parallel()
	_, s := newHandoverService(t)
	first := addHandover(t, s, board.Handover{Trigger: board.TriggerAuto, State: board.HandoverDone, CreatedAt: hAt, UpdatedAt: hAt.Add(time.Hour)})
	second := addHandover(t, s, board.Handover{Trigger: board.TriggerAuto, State: board.HandoverDone, CreatedAt: hAt, UpdatedAt: hAt})
	var got board.Handover
	if err := s.Update(context.Background(), func(tx board.Tx) (err error) { got, _, err = tx.LastHandover(board.HandoverDone); return }); err != nil {
		t.Fatal(err)
	}
	if got.ID != second || got.ID == first {
		t.Fatalf("got %d, attendu %d (id décroissant, pas UpdatedAt)", got.ID, second)
	}
}

func TestHandoverCooldownThroughRealStore(t *testing.T) {
	t.Parallel()
	svc, s := newHandoverService(t)
	ctx := context.Background()
	addHandover(t, s, board.Handover{Trigger: board.TriggerAuto, State: board.HandoverDone, CreatedAt: hAt, UpdatedAt: hAt,
		LaunchStartedAt: hAt.Add(-4 * time.Minute)}) // hAt est « maintenant » du service
	if _, err := svc.RequestHandover(ctx, board.Gabriel); !errors.Is(err, board.ErrConflict) {
		t.Fatalf("lancement il y a 4 min : got %v, want ErrConflict", err)
	}
	later := board.New(s, func() time.Time { return hAt.Add(2 * time.Minute) })
	if _, err := later.RequestHandover(ctx, board.Gabriel); err != nil {
		t.Fatalf("lancement il y a 6 min : %v", err)
	}
}

func TestHandoversFailedSinceFiltersByDateAndState(t *testing.T) {
	t.Parallel()
	_, s := newHandoverService(t)
	old := addHandover(t, s, board.Handover{Trigger: board.TriggerAuto, State: board.HandoverFailed, Reason: "vieux", CreatedAt: hAt, UpdatedAt: hAt.Add(-2 * time.Hour)})
	recent := addHandover(t, s, board.Handover{Trigger: board.TriggerAuto, State: board.HandoverFailed, Reason: "récent", CreatedAt: hAt, UpdatedAt: hAt.Add(-10 * time.Minute)})
	addHandover(t, s, board.Handover{Trigger: board.TriggerAuto, State: board.HandoverDone, CreatedAt: hAt, UpdatedAt: hAt})
	var got []board.Handover
	if err := s.Update(context.Background(), func(tx board.Tx) (err error) {
		got, err = tx.HandoversFailedSince(hAt.Add(-time.Hour))
		return
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != recent || got[0].ID == old {
		t.Fatalf("%+v", got)
	}
}

func TestGestureHandoverRoundTrip(t *testing.T) {
	t.Parallel()
	svc, s := newHandoverService(t)
	ctx := context.Background()
	id, err := svc.RequestHandover(ctx, board.Gabriel)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Gestures) != 1 || snap.Gestures[0].Kind != board.GestureHandover || snap.Gestures[0].Handover != id {
		t.Fatalf("gestes : %+v, relève %d", snap.Gestures, id)
	}
}
