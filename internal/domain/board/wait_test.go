package board_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

var waitAt = time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)

func withReply(forwarded ...bool) board.Snapshot {
	p := board.Point{ID: "w-q", Session: "w", SessionID: "aaaaaaaa", Kind: "question", Title: "Quel port ?",
		Item: "p-a", Open: true, CreatedAt: waitAt}
	for i, f := range forwarded {
		r := board.Reply{At: waitAt, Text: fmt.Sprintf("réponse %d", i)}
		if f {
			r.ForwardedAt = waitAt
		}
		p.Replies = append(p.Replies, r)
	}
	return board.Snapshot{Points: []board.Point{p}}
}

// blockingWatch ne signale rien et rend nil à la fin du contexte, comme Lazy.Watch.
func blockingWatch(ctx context.Context, _ func()) error {
	<-ctx.Done()
	return nil
}

type waitResult struct {
	wake board.Wake
	snap board.Snapshot
	err  error
}

// boardStore garde un Snapshot modifiable, dont la meta du chef que les écritures du domaine lisent
// et réécrivent (seules Tx.Chef et Tx.PutChef existent).
type boardStore struct {
	mu        sync.Mutex
	snap      board.Snapshot
	handovers map[board.HandoverID]board.Handover
	readErr   error
	putErr    error // rendu par PutChef quand failPut est vrai
	failPut   bool
	putFailed chan struct{} // reçoit, sans bloquer, à chaque PutChef refusé ; nil : rien
	beats     int
	reads     int
}

type boardTx struct {
	board.Tx
	s *boardStore
}

func (t boardTx) Chef() (board.ChefMeta, error) { return t.s.snap.Chef, nil }

func (t boardTx) Handover(id board.HandoverID) (board.Handover, bool, error) {
	h, ok := t.s.handovers[id]
	return h, ok, nil
}

func (t boardTx) OpenBlockers() ([]board.Blocker, error) {
	var out []board.Blocker
	for _, b := range t.s.snap.Blockers {
		if b.Open() {
			out = append(out, b)
		}
	}
	return out, nil
}

func (t boardTx) PutBlocker(b board.Blocker) error {
	for i := range t.s.snap.Blockers {
		if t.s.snap.Blockers[i].ID == b.ID {
			t.s.snap.Blockers[i] = b
		}
	}
	return nil
}

func (t boardTx) PutChef(c board.ChefMeta) error {
	if t.s.failPut {
		select {
		case t.s.putFailed <- struct{}{}:
		default:
		}
		return t.s.putErr
	}
	t.s.snap.Chef = c
	t.s.beats++
	return nil
}

func (s *boardStore) Read(context.Context) (board.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	return s.snap, s.readErr
}

// Purge : hors de ces tests.
func (*boardStore) Purge(context.Context, time.Time) (board.PurgeCounts, error) {
	return board.PurgeCounts{}, nil
}

func (s *boardStore) Update(_ context.Context, fn func(board.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(boardTx{s: s})
}

func (s *boardStore) with(fn func(*board.Snapshot)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.snap)
}

func (s *boardStore) chef() board.ChefMeta {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snap.Chef
}

func (s *boardStore) nreads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

func (s *boardStore) nbeats() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.beats
}

func startBoard(ctx context.Context, store board.Store, watch func(context.Context, func()) error, beat, quiet time.Duration) <-chan waitResult {
	done := make(chan waitResult, 1)
	go func() {
		wake, snap, err := board.New(store, time.Now).WaitWake(ctx, watch, beat, quiet)
		done <- waitResult{wake, snap, err}
	}()
	return done
}

func awaitBoard(t *testing.T, done <-chan waitResult, within time.Duration) waitResult {
	t.Helper()
	select {
	case r := <-done:
		return r
	case <-time.After(within):
		t.Fatal("WaitWake ne rend pas la main")
		return waitResult{}
	}
}

func gestureAt(id board.GestureID, at time.Time, kind board.GestureKind, item board.ID) board.Gesture {
	return board.Gesture{ID: id, At: at, Kind: kind, Item: item}
}

func TestWaitWakeWaitsForQuiet(t *testing.T) {
	now := time.Now().UTC()
	store := &boardStore{snap: board.Snapshot{
		Items:    []board.Item{{ID: "p-a", Project: "p", Title: "Ma carte", State: board.ItemReady}},
		Gestures: []board.Gesture{{ID: 1, At: now, Kind: board.GestureSendback, Item: "p-a", Note: "ne répond pas"}},
		Chef:     board.ChefMeta{PageWriteAt: now},
	}}
	start := time.Now()
	done := startBoard(t.Context(), store, blockingWatch, time.Hour, 100*time.Millisecond)
	r := awaitBoard(t, done, time.Second)
	if r.err != nil {
		t.Fatal(r.err)
	}
	if d := time.Since(start); d < 90*time.Millisecond {
		t.Errorf("sorti après %v, avant la fin du calme", d)
	}
	w := r.wake
	if len(w.Gestures) != 1 || w.Gestures[0].ID != 1 || w.Gestures[0].Kind != board.GestureSendback || w.Gestures[0].Item != "p-a" ||
		w.Gestures[0].Note != "ne répond pas" || w.GesturesUpto != 1 {
		t.Errorf("rendu : %+v", w)
	}
	if c := store.chef(); c.HandlingAt.IsZero() || c.HandlingUpto != 1 {
		t.Errorf("traitement non posé : %+v", c)
	}
}

func TestWaitWakeRepliesWaitForQuietToo(t *testing.T) {
	now := time.Now().UTC()
	snap := withReply(false)
	snap.Chef.PageWriteAt = now
	store := &boardStore{snap: snap}
	done := startBoard(t.Context(), store, blockingWatch, time.Hour, time.Hour)
	select {
	case r := <-done:
		t.Fatalf("rendu avant la fin du calme : %+v", r)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestWaitWakeReturnsEverythingTogether(t *testing.T) {
	at := time.Now().UTC().Add(-time.Hour)
	snap := board.Snapshot{Gestures: []board.Gesture{
		gestureAt(2, at, board.GestureValidate, "p-a"), gestureAt(5, at, board.GestureValidate, "p-b"),
		{ID: 7, At: at, Kind: board.GesturePause, PauseFrom: board.PauseNone, PauseTo: board.PauseFull},
	}}
	snap.Points = []board.Point{
		{ID: "a-q", Kind: "question", Title: "A", Open: true, CreatedAt: at, Replies: []board.Reply{{At: at, Text: "1"}}},
		{ID: "b-q", Kind: "question", Title: "B", Open: true, CreatedAt: at, Replies: []board.Reply{{At: at, Text: "2"}}},
	}
	store := &boardStore{snap: snap}
	r := awaitBoard(t, startBoard(t.Context(), store, blockingWatch, time.Hour, time.Minute), time.Second)
	if r.err != nil {
		t.Fatal(r.err)
	}
	w := r.wake
	if len(w.Replies) != 2 || len(w.Gestures) != 3 || w.GesturesUpto != 7 || len(w.Blockers) != 0 {
		t.Errorf("rendu : %+v", w)
	}
	if w.Gestures[2].PauseFrom != board.PauseNone || w.Gestures[2].PauseTo != board.PauseFull {
		t.Errorf("geste de pause : %+v", w.Gestures[2])
	}
	if c := store.chef(); c.HandlingUpto != 7 || !c.HandlingRepliesUpto.Equal(at) {
		t.Errorf("traitement : %+v", c)
	}
}

func TestWaitWakeNothingPendingStaysQuiet(t *testing.T) {
	store := &boardStore{}
	done := startBoard(t.Context(), store, blockingWatch, time.Hour, time.Millisecond)
	select {
	case r := <-done:
		t.Fatalf("rendu sans rien en attente : %+v", r)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestWaitWakeWakesOnChange(t *testing.T) {
	store := &boardStore{}
	changedCh := make(chan func(), 1)
	watch := func(ctx context.Context, changed func()) error {
		changedCh <- changed
		<-ctx.Done()
		return nil
	}
	done := startBoard(t.Context(), store, watch, time.Hour, time.Millisecond)
	changed := <-changedCh
	store.with(func(s *board.Snapshot) {
		s.Gestures = []board.Gesture{gestureAt(1, time.Now().UTC().Add(-time.Hour), board.GestureValidate, "p-a")}
	})
	changed()
	if r := awaitBoard(t, done, time.Second); r.err != nil || r.wake.GesturesUpto != 1 {
		t.Errorf("%+v, %v", r.wake, r.err)
	}
}

// Un chef mort en plein traitement : le vieux repère est effacé au départ et le geste rendu à
// nouveau.
func TestWaitWakeClearsStaleHandling(t *testing.T) {
	at := time.Now().UTC().Add(-time.Hour)
	store := &boardStore{snap: board.Snapshot{
		Gestures: []board.Gesture{gestureAt(1, at, board.GestureValidate, "p-a")},
		Chef:     board.ChefMeta{HandlingAt: at, HandlingUpto: 1, HandlingRepliesUpto: at},
	}}
	before := time.Now()
	r := awaitBoard(t, startBoard(t.Context(), store, blockingWatch, time.Hour, time.Millisecond), time.Second)
	if r.err != nil {
		t.Fatal(r.err)
	}
	if w := r.wake; len(w.Gestures) != 1 || w.Gestures[0].ID != 1 {
		t.Errorf("geste 1 non rendu à nouveau : %+v", w)
	}
	c := store.chef()
	if c.GesturesListeningSince.Before(before) {
		t.Errorf("GesturesListeningSince = %v, posée au départ (après %v)", c.GesturesListeningSince, before)
	}
	if c.HandlingAt.Before(before) || c.HandlingUpto != 1 || !c.HandlingRepliesUpto.IsZero() {
		t.Errorf("le traitement est celui de cette sortie : %+v", c)
	}
}

func TestWaitWakeBeats(t *testing.T) {
	store := &boardStore{}
	ctx, cancel := context.WithCancel(t.Context())
	done := startBoard(ctx, store, blockingWatch, 10*time.Millisecond, time.Minute)
	eventually(t, "au moins trois battements", func() bool { return store.nbeats() >= 3 })
	if c := store.chef(); c.ListeningAt.IsZero() || c.GesturesListeningAt.IsZero() || c.GesturesListeningSince.IsZero() {
		t.Errorf("pendant l'attente : %+v", c)
	}
	cancel()
	if r := awaitBoard(t, done, time.Second); !errors.Is(r.err, context.Canceled) {
		t.Fatalf("err = %v", r.err)
	}
	c := store.chef()
	if !c.ListeningAt.IsZero() || !c.GesturesListeningAt.IsZero() {
		t.Errorf("après l'arrêt, les battements restent : %+v", c)
	}
	if c.GesturesListeningSince.IsZero() {
		t.Errorf("GesturesListeningSince effacée à l'arrêt")
	}
}

func TestWaitWakeKeepsBeatsWhenWorkReturned(t *testing.T) {
	store := &boardStore{snap: board.Snapshot{Gestures: []board.Gesture{
		gestureAt(1, time.Now().UTC().Add(-time.Hour), board.GestureValidate, "p-a")}}}
	if r := awaitBoard(t, startBoard(t.Context(), store, blockingWatch, time.Hour, time.Millisecond), time.Second); r.err != nil {
		t.Fatal(r.err)
	}
	if c := store.chef(); c.ListeningAt.IsZero() || c.GesturesListeningAt.IsZero() {
		t.Errorf("battements effacés à la sortie : le chef relance l'attente, la page ne doit pas clignoter : %+v", c)
	}
}

func TestWaitWakeSurvivesBeatFailure(t *testing.T) {
	store := &boardStore{failPut: true, putErr: errors.New("disque plein")}
	ctx, cancel := context.WithCancel(t.Context())
	done := startBoard(ctx, store, blockingWatch, 5*time.Millisecond, time.Minute)
	select {
	case r := <-done:
		t.Fatalf("rendu alors que seuls les battements échouent : %+v", r)
	case <-time.After(100 * time.Millisecond):
	}
	cancel()
	if r := awaitBoard(t, done, time.Second); !errors.Is(r.err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", r.err)
	}
}

func TestWaitWakeRetriesStartWhenBaseWasDown(t *testing.T) {
	at := time.Now().UTC().Add(-time.Hour)
	store := &boardStore{failPut: true, putErr: board.ErrUnavailable, putFailed: make(chan struct{}, 1),
		snap: board.Snapshot{Chef: board.ChefMeta{HandlingAt: at, HandlingUpto: 1, HandlingRepliesUpto: at}}}
	before := time.Now()
	ctx, cancel := context.WithCancel(t.Context())
	done := startBoard(ctx, store, blockingWatch, 5*time.Millisecond, time.Minute)
	select {
	case <-store.putFailed: // le départ a échoué : c'est un battement qui doit le rattraper
	case <-time.After(5 * time.Second):
		t.Fatal("le départ n'a jamais été essayé")
	}
	store.mu.Lock()
	store.failPut = false
	store.mu.Unlock()
	eventually(t, "départ rattrapé par un battement", func() bool {
		c := store.chef()
		return c.HandlingAt.IsZero() && !c.GesturesListeningSince.Before(before) && !c.ListeningAt.IsZero()
	})
	cancel()
	awaitBoard(t, done, time.Second)
}

func TestWaitWakeSurvivesUnavailableBase(t *testing.T) {
	store := &boardStore{readErr: board.ErrUnavailable}
	changedCh := make(chan func(), 1)
	watch := func(ctx context.Context, changed func()) error {
		changedCh <- changed
		<-ctx.Done()
		return nil
	}
	done := startBoard(t.Context(), store, watch, time.Hour, time.Millisecond)
	changed := <-changedCh
	select {
	case r := <-done:
		t.Fatalf("arrêtée par une base indisponible : %+v", r)
	case <-time.After(50 * time.Millisecond):
	}
	store.mu.Lock()
	store.readErr = nil
	store.snap.Gestures = []board.Gesture{gestureAt(1, time.Now().UTC().Add(-time.Hour), board.GestureValidate, "p-a")}
	store.mu.Unlock()
	changed()
	if r := awaitBoard(t, done, time.Second); r.err != nil {
		t.Errorf("err = %v", r.err)
	}
}

func TestWaitWakeFatalErrors(t *testing.T) {
	for name, err := range map[string]error{"schéma trop récent": errSchemaTooNew(), "autre erreur": errors.New("boum")} {
		store := &boardStore{readErr: err}
		r := awaitBoard(t, startBoard(t.Context(), store, blockingWatch, time.Hour, time.Millisecond), time.Second)
		if !errors.Is(r.err, err) {
			t.Errorf("%s : err = %v", name, r.err)
		}
	}
}

func errSchemaTooNew() error {
	return errors.Join(board.ErrUnavailable, board.ErrSchemaTooNew)
}

func TestWaitWakeStopsOnCancel(t *testing.T) {
	store := &boardStore{}
	ctx, cancel := context.WithCancel(t.Context())
	done := startBoard(ctx, store, blockingWatch, time.Hour, time.Minute)
	eventually(t, "boucle d'attente entrée", func() bool { return store.nreads() > 0 })
	cancel()
	r := awaitBoard(t, done, time.Second)
	if !errors.Is(r.err, context.Canceled) {
		t.Errorf("%+v, %v", r.wake, r.err)
	}
}

func TestWaitWakeWatchStoppedForNoReason(t *testing.T) {
	store := &boardStore{}
	watch := func(context.Context, func()) error { return nil }
	if r := awaitBoard(t, startBoard(t.Context(), store, watch, time.Hour, time.Minute), time.Second); r.err == nil {
		t.Error("une surveillance arrêtée sans raison doit être une erreur")
	}
	watch = func(context.Context, func()) error { return errors.New("inotify") }
	if r := awaitBoard(t, startBoard(t.Context(), store, watch, time.Hour, time.Minute), time.Second); r.err == nil {
		t.Error("une surveillance en erreur doit être une erreur")
	}
}

func TestWaitWakeMarkHandlingFailureStillReturns(t *testing.T) {
	store := &boardStore{snap: board.Snapshot{Gestures: []board.Gesture{
		gestureAt(1, time.Now().UTC().Add(-time.Hour), board.GestureValidate, "p-a")}}}
	// L'écriture de départ et les battements réussissent ; seule celle du traitement échoue : on la
	// fait échouer dès que la sortie est prête, en laissant passer les premières.
	failing := &failAfterStore{boardStore: store, okWrites: 1}
	r := awaitBoard(t, startBoard(t.Context(), failing, blockingWatch, time.Hour, time.Millisecond), time.Second)
	if r.err != nil || r.wake.GesturesUpto != 1 {
		t.Errorf("%+v, %v", r.wake, r.err)
	}
	if c := store.chef(); !c.HandlingAt.IsZero() {
		t.Errorf("traitement posé malgré l'échec : %+v", c)
	}
}

// failAfterStore laisse passer okWrites écritures, puis les refuse toutes.
type failAfterStore struct {
	*boardStore
	okWrites int
}

func (s *failAfterStore) Update(ctx context.Context, fn func(board.Tx) error) error {
	s.mu.Lock()
	n := s.okWrites
	s.okWrites--
	s.mu.Unlock()
	if n <= 0 {
		return errors.New("écriture refusée")
	}
	return s.boardStore.Update(ctx, fn)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("pas atteint : %s", what)
}

func TestWaitWakeReadsHandoverStates(t *testing.T) {
	at := time.Now().UTC().Add(-time.Hour)
	store := &boardStore{
		snap:      board.Snapshot{Gestures: []board.Gesture{{ID: 3, At: at, Kind: board.GestureHandover, Handover: 9}, {ID: 4, At: at, Kind: board.GestureHandover, Handover: 10}}},
		handovers: map[board.HandoverID]board.Handover{9: {ID: 9, State: board.HandoverRequested}, 10: {ID: 10, State: board.HandoverFailed}},
	}
	r := awaitBoard(t, startBoard(t.Context(), store, blockingWatch, time.Hour, time.Minute), time.Second)
	if r.err != nil {
		t.Fatal(r.err)
	}
	if w := r.wake; len(w.Gestures) != 2 || w.Gestures[0].Handover != 9 || w.Gestures[1].Handover != 10 {
		t.Errorf("rendu : %+v", w)
	}
	if st := r.snap.HandoverStates; st[9] != board.HandoverRequested || st[10] != board.HandoverFailed {
		t.Errorf("état des relèves : %v", st)
	}
}

func openBlocker(id board.BlockerID, start time.Time) board.Blocker {
	return board.Blocker{ID: id, Rule: board.BlockerUnattended, Subject: "p-a", Item: "p-a",
		Situation: board.SituationHold, StartedAt: start}
}

func TestWaitWakeReturnsBlockers(t *testing.T) {
	start := time.Now().UTC().Add(-time.Minute)
	store := &boardStore{snap: board.Snapshot{
		Items:    []board.Item{{ID: "p-a", Project: "p", Title: "Ma carte", State: board.ItemBuild}},
		Blockers: []board.Blocker{openBlocker(1, start)},
	}}
	r := awaitBoard(t, startBoard(t.Context(), store, blockingWatch, time.Hour, time.Minute), time.Second)
	if r.err != nil {
		t.Fatal(r.err)
	}
	if w := r.wake; len(w.Blockers) != 1 || w.Blockers[0].ID != 1 || w.Blockers[0].Rule != board.BlockerUnattended {
		t.Fatalf("rendu : %+v", w)
	}
	if got := store.snap.Blockers[0].NotifiedAt; got.IsZero() {
		t.Error("NotifiedAt non posé")
	}
	if c := store.chef(); c.HandlingAt.IsZero() {
		t.Errorf("traitement non posé : %+v", c)
	}
}

func TestWaitWakeWakesWhenBlockerBecomesDue(t *testing.T) {
	store := &boardStore{snap: board.Snapshot{
		Blockers: []board.Blocker{openBlocker(1, time.Now().UTC())},
		Chef:     board.ChefMeta{BlockersDelay: 200 * time.Millisecond},
	}}
	start := time.Now()
	r := awaitBoard(t, startBoard(t.Context(), store, blockingWatch, time.Hour, time.Minute), 2*time.Second)
	if r.err != nil {
		t.Fatal(r.err)
	}
	if d := time.Since(start); d < 150*time.Millisecond {
		t.Errorf("sorti après %v, avant que l'épisode soit dû", d)
	}
	if w := r.wake; len(w.Blockers) != 1 {
		t.Errorf("rendu : %+v", w)
	}
}

func TestWaitWakeBeatsBlockers(t *testing.T) {
	store := &boardStore{}
	ctx, cancel := context.WithCancel(t.Context())
	done := startBoard(ctx, store, blockingWatch, 10*time.Millisecond, time.Minute)
	eventually(t, "BlockersListeningAt posé", func() bool { return !store.chef().BlockersListeningAt.IsZero() })
	first := store.chef().BlockersListeningAt
	eventually(t, "BlockersListeningAt battu", func() bool { return store.chef().BlockersListeningAt.After(first) })
	cancel()
	if r := awaitBoard(t, done, time.Second); !errors.Is(r.err, context.Canceled) {
		t.Fatalf("err = %v", r.err)
	}
	if c := store.chef(); !c.BlockersListeningAt.IsZero() {
		t.Errorf("après l'arrêt : %v", c.BlockersListeningAt)
	}
}
