package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// boardStore garde un Snapshot modifiable, dont la meta du chef que les écritures du domaine lisent
// et réécrivent (seules Tx.Chef et Tx.PutChef existent).
type boardStore struct {
	mu        sync.Mutex
	snap      board.Snapshot
	handovers map[board.HandoverID]board.Handover
	readErr   error
	putErr    error // rendu par PutChef quand failPut est vrai
	failPut   bool
	beats     int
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
		return t.s.putErr
	}
	t.s.snap.Chef = c
	t.s.beats++
	return nil
}

func (s *boardStore) Read(context.Context) (board.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snap, s.readErr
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

func (s *boardStore) nbeats() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.beats
}

type wakeJSON struct {
	Replies  []struct{ Point string }
	Gestures []struct {
		ID                              int
		At, Kind, Item, ItemTitle, Note string
		PauseFrom, PauseTo              string
		Handover                        int
		HandoverState                   string
	}
	GesturesUpto int
	Blockers     []struct {
		ID                                        int
		Rule, Subject, Item, ItemTitle, Situation string
		StartedAt                                 string
	}
}

func startBoard(ctx context.Context, store board.Store, watch func(context.Context, func()) error, beat, quiet time.Duration) <-chan waitResult {
	return startBoardBlockers(ctx, store, watch, beat, quiet, false)
}

func startBoardBlockers(ctx context.Context, store board.Store, watch func(context.Context, func()) error, beat, quiet time.Duration, blockers bool) <-chan waitResult {
	done := make(chan waitResult, 1)
	go func() {
		var out bytes.Buffer
		svc := board.New(store, time.Now)
		err := cli.WaitBoard(ctx, svc, watch, beat, quiet, blockers, &out)
		done <- waitResult{out.String(), err}
	}()
	return done
}

func awaitBoard(t *testing.T, done <-chan waitResult, within time.Duration) waitResult {
	t.Helper()
	select {
	case r := <-done:
		return r
	case <-time.After(within):
		t.Fatal("wait board ne rend pas la main")
		return waitResult{}
	}
}

func decodeWake(t *testing.T, out string) wakeJSON {
	t.Helper()
	var w wakeJSON
	if err := json.Unmarshal([]byte(out), &w); err != nil {
		t.Fatalf("sortie illisible : %v\n%s", err, out)
	}
	return w
}

func gestureAt(id board.GestureID, at time.Time, kind board.GestureKind, item board.ID) board.Gesture {
	return board.Gesture{ID: id, At: at, Kind: kind, Item: item}
}

func TestWaitBoardWaitsForQuiet(t *testing.T) {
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
	w := decodeWake(t, r.out)
	if len(w.Gestures) != 1 || w.Gestures[0].ID != 1 || w.Gestures[0].Kind != "sendback" || w.Gestures[0].Item != "p-a" ||
		w.Gestures[0].ItemTitle != "Ma carte" || w.Gestures[0].Note != "ne répond pas" || w.GesturesUpto != 1 || w.Replies == nil {
		t.Errorf("sortie : %s", r.out)
	}
	if c := store.chef(); c.HandlingAt.IsZero() || c.HandlingUpto != 1 {
		t.Errorf("traitement non posé : %+v", c)
	}
}

func TestWaitBoardRepliesWaitForQuietToo(t *testing.T) {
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

func TestWaitBoardReturnsEverythingTogether(t *testing.T) {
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
	w := decodeWake(t, r.out)
	if len(w.Replies) != 2 || len(w.Gestures) != 3 || w.GesturesUpto != 7 {
		t.Errorf("sortie : %s", r.out)
	}
	if !strings.Contains(r.out, `"blockers":[]`) {
		t.Errorf("sans --blockers, la clé blockers est une liste vide : %s", r.out)
	}
	if w.Gestures[2].PauseFrom != "" || w.Gestures[2].PauseTo != "full" {
		t.Errorf("geste de pause : %+v", w.Gestures[2])
	}
	if c := store.chef(); c.HandlingUpto != 7 || !c.HandlingRepliesUpto.Equal(at) {
		t.Errorf("traitement : %+v", c)
	}
}

func TestWaitBoardNothingPendingStaysQuiet(t *testing.T) {
	store := &boardStore{}
	done := startBoard(t.Context(), store, blockingWatch, time.Hour, time.Millisecond)
	select {
	case r := <-done:
		t.Fatalf("rendu sans rien en attente : %+v", r)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestWaitBoardWakesOnChange(t *testing.T) {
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
	if r := awaitBoard(t, done, time.Second); r.err != nil || decodeWake(t, r.out).GesturesUpto != 1 {
		t.Errorf("%q, %v", r.out, r.err)
	}
}

// Un chef mort en plein traitement : le vieux repère est effacé au départ et le geste rendu à
// nouveau.
func TestWaitBoardClearsStaleHandling(t *testing.T) {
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
	if w := decodeWake(t, r.out); len(w.Gestures) != 1 || w.Gestures[0].ID != 1 {
		t.Errorf("geste 1 non rendu à nouveau : %s", r.out)
	}
	c := store.chef()
	if c.GesturesListeningSince.Before(before) {
		t.Errorf("GesturesListeningSince = %v, posée au départ (après %v)", c.GesturesListeningSince, before)
	}
	if c.HandlingAt.Before(before) || c.HandlingUpto != 1 || !c.HandlingRepliesUpto.IsZero() {
		t.Errorf("le traitement est celui de cette sortie : %+v", c)
	}
}

func TestWaitBoardBeats(t *testing.T) {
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

func TestWaitBoardKeepsBeatsWhenWorkReturned(t *testing.T) {
	store := &boardStore{snap: board.Snapshot{Gestures: []board.Gesture{
		gestureAt(1, time.Now().UTC().Add(-time.Hour), board.GestureValidate, "p-a")}}}
	if r := awaitBoard(t, startBoard(t.Context(), store, blockingWatch, time.Hour, time.Millisecond), time.Second); r.err != nil {
		t.Fatal(r.err)
	}
	if c := store.chef(); c.ListeningAt.IsZero() || c.GesturesListeningAt.IsZero() {
		t.Errorf("battements effacés à la sortie : le chef relance l'attente, la page ne doit pas clignoter : %+v", c)
	}
}

func TestWaitBoardSurvivesBeatFailure(t *testing.T) {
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

func TestWaitBoardRetriesStartWhenBaseWasDown(t *testing.T) {
	at := time.Now().UTC().Add(-time.Hour)
	store := &boardStore{failPut: true, putErr: board.ErrUnavailable,
		snap: board.Snapshot{Chef: board.ChefMeta{HandlingAt: at, HandlingUpto: 1, HandlingRepliesUpto: at}}}
	before := time.Now()
	ctx, cancel := context.WithCancel(t.Context())
	done := startBoard(ctx, store, blockingWatch, 5*time.Millisecond, time.Minute)
	time.Sleep(30 * time.Millisecond)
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

func TestWaitBoardSurvivesUnavailableBase(t *testing.T) {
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

func TestWaitBoardFatalErrors(t *testing.T) {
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

func TestWaitBoardStopsOnCancel(t *testing.T) {
	store := &boardStore{}
	ctx, cancel := context.WithCancel(t.Context())
	done := startBoard(ctx, store, blockingWatch, time.Hour, time.Minute)
	time.Sleep(20 * time.Millisecond)
	cancel()
	r := awaitBoard(t, done, time.Second)
	if !errors.Is(r.err, context.Canceled) || r.out != "" {
		t.Errorf("%q, %v", r.out, r.err)
	}
}

func TestWaitBoardWatchStoppedForNoReason(t *testing.T) {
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

func TestWaitBoardMarkHandlingFailureStillReturns(t *testing.T) {
	store := &boardStore{snap: board.Snapshot{Gestures: []board.Gesture{
		gestureAt(1, time.Now().UTC().Add(-time.Hour), board.GestureValidate, "p-a")}}}
	// L'écriture de départ et les battements réussissent ; seule celle du traitement échoue : on la
	// fait échouer dès que la sortie est prête, en laissant passer les premières.
	failing := &failAfterStore{boardStore: store, okWrites: 1}
	r := awaitBoard(t, startBoard(t.Context(), failing, blockingWatch, time.Hour, time.Millisecond), time.Second)
	if r.err != nil || decodeWake(t, r.out).GesturesUpto != 1 {
		t.Errorf("%q, %v", r.out, r.err)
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

func TestWaitBoardRendersHandover(t *testing.T) {
	at := time.Now().UTC().Add(-time.Hour)
	store := &boardStore{
		snap:      board.Snapshot{Gestures: []board.Gesture{{ID: 3, At: at, Kind: board.GestureHandover, Handover: 9}, {ID: 4, At: at, Kind: board.GestureHandover, Handover: 10}}},
		handovers: map[board.HandoverID]board.Handover{9: {ID: 9, State: board.HandoverRequested}, 10: {ID: 10, State: board.HandoverFailed}},
	}
	r := awaitBoard(t, startBoard(t.Context(), store, blockingWatch, time.Hour, time.Minute), time.Second)
	if r.err != nil {
		t.Fatal(r.err)
	}
	w := decodeWake(t, r.out)
	if len(w.Gestures) != 2 || w.Gestures[0].Kind != "handover" || w.Gestures[0].Handover != 9 || w.Gestures[0].HandoverState != "requested" ||
		w.Gestures[1].Handover != 10 || w.Gestures[1].HandoverState != "failed" {
		t.Errorf("sortie : %s", r.out)
	}
}

func openBlocker(id board.BlockerID, start time.Time) board.Blocker {
	return board.Blocker{ID: id, Rule: board.BlockerUnattended, Subject: "p-a", Item: "p-a",
		Situation: board.SituationHold, StartedAt: start}
}

func TestWaitBoardReturnsBlockers(t *testing.T) {
	start := time.Now().UTC().Add(-time.Minute)
	store := &boardStore{snap: board.Snapshot{
		Items:    []board.Item{{ID: "p-a", Project: "p", Title: "Ma carte", State: board.ItemBuild}},
		Blockers: []board.Blocker{openBlocker(1, start)},
	}}
	r := awaitBoard(t, startBoardBlockers(t.Context(), store, blockingWatch, time.Hour, time.Minute, true), time.Second)
	if r.err != nil {
		t.Fatal(r.err)
	}
	w := decodeWake(t, r.out)
	if len(w.Blockers) != 1 {
		t.Fatalf("sortie : %s", r.out)
	}
	b := w.Blockers[0]
	if b.ID != 1 || b.Rule != "unattended" || b.Subject != "p-a" || b.Item != "p-a" || b.ItemTitle != "Ma carte" ||
		b.Situation != board.SituationHold || b.StartedAt != start.Format(time.RFC3339) {
		t.Errorf("épisode : %+v", b)
	}
	if got := store.snap.Blockers[0].NotifiedAt; got.IsZero() {
		t.Error("NotifiedAt non posé")
	}
	if c := store.chef(); c.HandlingAt.IsZero() {
		t.Errorf("traitement non posé : %+v", c)
	}
}

func TestWaitBoardWakesWhenBlockerBecomesDue(t *testing.T) {
	store := &boardStore{snap: board.Snapshot{
		Blockers: []board.Blocker{openBlocker(1, time.Now().UTC())},
		Chef:     board.ChefMeta{BlockersDelay: 200 * time.Millisecond},
	}}
	start := time.Now()
	r := awaitBoard(t, startBoardBlockers(t.Context(), store, blockingWatch, time.Hour, time.Minute, true), 2*time.Second)
	if r.err != nil {
		t.Fatal(r.err)
	}
	if d := time.Since(start); d < 150*time.Millisecond {
		t.Errorf("sorti après %v, avant que l'épisode soit dû", d)
	}
	if w := decodeWake(t, r.out); len(w.Blockers) != 1 {
		t.Errorf("sortie : %s", r.out)
	}
}

func TestWaitBoardBlockersFlagOff(t *testing.T) {
	store := &boardStore{snap: board.Snapshot{Blockers: []board.Blocker{openBlocker(1, time.Now().UTC().Add(-time.Hour))}}}
	done := startBoard(t.Context(), store, blockingWatch, time.Hour, time.Millisecond)
	select {
	case r := <-done:
		t.Fatalf("rendu sans --blockers : %+v", r)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestWaitBoardBeatsBlockers(t *testing.T) {
	store := &boardStore{}
	ctx, cancel := context.WithCancel(t.Context())
	done := startBoardBlockers(ctx, store, blockingWatch, 10*time.Millisecond, time.Minute, true)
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

func TestWaitBoardBeatsWithoutBlockersLeavesThemUnset(t *testing.T) {
	store := &boardStore{}
	ctx, cancel := context.WithCancel(t.Context())
	done := startBoard(ctx, store, blockingWatch, 10*time.Millisecond, time.Minute)
	eventually(t, "au moins deux battements", func() bool { return store.nbeats() >= 2 })
	if c := store.chef(); !c.BlockersListeningAt.IsZero() {
		t.Errorf("BlockersListeningAt posé sans --blockers : %v", c.BlockersListeningAt)
	}
	cancel()
	awaitBoard(t, done, time.Second)
}
