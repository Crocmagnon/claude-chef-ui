package cli_test

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// listenStore garde la meta du chef, que SetListening lit et réécrit ; seules Tx.Chef et
// Tx.PutChef existent.
type listenStore struct {
	readStore
	mu    sync.Mutex
	chef  board.ChefMeta
	beats int
}

type listenTx struct {
	board.Tx
	s *listenStore
}

func (t listenTx) Chef() (board.ChefMeta, error) { return t.s.chef, nil }

func (t listenTx) PutChef(c board.ChefMeta) error {
	t.s.chef = c
	t.s.beats++
	return nil
}

func (s *listenStore) Update(_ context.Context, fn func(board.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(listenTx{s: s})
}

func (s *listenStore) listening() (board.ChefMeta, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chef, s.beats
}

func startWaitBeat(ctx context.Context, store board.Store, beat time.Duration) <-chan waitResult {
	done := make(chan waitResult, 1)
	go func() {
		var out bytes.Buffer
		err := cli.WaitReplies(ctx, svcOf(store), blockingWatch, beat, &out)
		done <- waitResult{out.String(), err}
	}()
	return done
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

func emptyListenStore() *listenStore {
	return &listenStore{readStore: readStore{results: []readResult{{snap: board.Snapshot{}}}}}
}

func TestWaitRepliesBeatsAtStartThenEveryInterval(t *testing.T) {
	store := emptyListenStore()
	ctx, cancel := context.WithCancel(t.Context())
	done := startWaitBeat(ctx, store, 10*time.Millisecond)
	eventually(t, "au moins trois battements", func() bool { _, n := store.listening(); return n >= 3 })
	if c, _ := store.listening(); c.ListeningAt.IsZero() {
		t.Errorf("pendant l'attente, ListeningAt est vide")
	}
	cancel()
	await(t, done)
}

func TestWaitRepliesClearsBeatWhenInterrupted(t *testing.T) {
	store := emptyListenStore()
	ctx, cancel := context.WithCancel(t.Context())
	done := startWaitBeat(ctx, store, time.Hour)
	eventually(t, "le battement de départ", func() bool { c, _ := store.listening(); return !c.ListeningAt.IsZero() })
	cancel()
	if r := await(t, done); !errors.Is(r.err, context.Canceled) {
		t.Fatalf("err = %v", r.err)
	}
	if c, _ := store.listening(); !c.ListeningAt.IsZero() {
		t.Errorf("après l'arrêt, ListeningAt = %v, want vide", c.ListeningAt)
	}
}

func TestWaitRepliesKeepsBeatWhenRepliesReturned(t *testing.T) {
	store := &listenStore{readStore: readStore{results: []readResult{{snap: withReply(false)}}}}
	if r := await(t, startWaitBeat(t.Context(), store, time.Hour)); r.err != nil {
		t.Fatal(r.err)
	}
	if c, _ := store.listening(); c.ListeningAt.IsZero() {
		t.Errorf("ListeningAt effacé : le chef relance l'attente, la page ne doit pas clignoter")
	}
}

func TestWaitRepliesSurvivesBeatFailure(t *testing.T) {
	// readStore.Update refuse toute écriture : l'attente rend quand même les réponses.
	store := &readStore{results: []readResult{{snap: withReply(false)}}}
	if r := await(t, startWaitBeat(t.Context(), store, 10*time.Millisecond)); r.err != nil || r.out == "" {
		t.Errorf("%q, %v", r.out, r.err)
	}
}
