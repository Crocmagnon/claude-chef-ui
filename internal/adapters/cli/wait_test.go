package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// readStore rend, lecture après lecture, le résultat suivant de results (le dernier se répète).
type readStore struct {
	mu      sync.Mutex
	results []readResult
	reads   int
}

type readResult struct {
	snap board.Snapshot
	err  error
}

func (s *readStore) Read(context.Context) (board.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := min(s.reads, len(s.results)-1)
	s.reads++
	return s.results[i].snap, s.results[i].err
}

func (s *readStore) Update(context.Context, func(board.Tx) error) error {
	return errors.New("lecture seule")
}

func (s *readStore) set(r readResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results = []readResult{r}
	s.reads = 0
}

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

func svcOf(s board.Store) *board.Service {
	return board.New(s, func() time.Time { return waitAt })
}

// blockingWatch ne signale rien et rend nil à la fin du contexte, comme Lazy.Watch.
func blockingWatch(ctx context.Context, _ func()) error {
	<-ctx.Done()
	return nil
}

type waitResult struct {
	out string
	err error
}

func startWait(ctx context.Context, store board.Store, watch func(context.Context, func()) error) <-chan waitResult {
	done := make(chan waitResult, 1)
	go func() {
		var out bytes.Buffer
		err := cli.WaitReplies(ctx, svcOf(store), watch, time.Hour, &out)
		done <- waitResult{out.String(), err}
	}()
	return done
}

func await(t *testing.T, done <-chan waitResult) waitResult {
	t.Helper()
	select {
	case r := <-done:
		return r
	case <-time.After(2 * time.Second):
		t.Fatal("wait replies ne rend pas la main")
		return waitResult{}
	}
}

func TestWaitRepliesReturnsAtOnce(t *testing.T) {
	store := &readStore{results: []readResult{{snap: withReply(true, false, false)}}}
	r := await(t, startWait(t.Context(), store, blockingWatch))
	if r.err != nil {
		t.Fatal(r.err)
	}
	var got []struct {
		Point, Item, Session, SessionID, Kind, Title string
		Upto                                         int
		Replies                                      []struct {
			Pos         int
			At, Text    string
			ForwardedAt string
		}
	}
	if err := json.Unmarshal([]byte(r.out), &got); err != nil {
		t.Fatalf("sortie illisible : %v\n%s", err, r.out)
	}
	if len(got) != 1 || got[0].Point != "w-q" || got[0].Item != "p-a" || got[0].Session != "w" ||
		got[0].SessionID != "aaaaaaaa" || got[0].Kind != "question" || got[0].Title != "Quel port ?" || got[0].Upto != 3 ||
		len(got[0].Replies) != 2 || got[0].Replies[0].Pos != 1 || got[0].Replies[1].Pos != 2 ||
		got[0].Replies[0].Text != "réponse 1" || got[0].Replies[0].At != "2026-12-06T09:00:00Z" || got[0].Replies[0].ForwardedAt != "" {
		t.Errorf("sortie : %+v", got)
	}
}

func TestWaitRepliesWaitsForChange(t *testing.T) {
	store := &readStore{results: []readResult{{snap: board.Snapshot{}}}}
	changedCh := make(chan func(), 1)
	watch := func(ctx context.Context, changed func()) error {
		changedCh <- changed
		<-ctx.Done()
		return nil
	}
	done := startWait(t.Context(), store, watch)
	changed := <-changedCh
	select {
	case r := <-done:
		t.Fatalf("rendu sans réponse : %+v", r)
	case <-time.After(50 * time.Millisecond):
	}
	store.set(readResult{snap: withReply(false)})
	changed()
	r := await(t, done)
	if r.err != nil || !bytes.Contains([]byte(r.out), []byte("réponse 0")) {
		t.Errorf("après l'écriture : %q, %v", r.out, r.err)
	}
}

func TestWaitRepliesSurvivesUnavailableBase(t *testing.T) {
	unavailable := fmt.Errorf("%w : base absente", board.ErrUnavailable)
	store := &readStore{results: []readResult{{err: unavailable}}}
	changedCh := make(chan func(), 1)
	watch := func(ctx context.Context, changed func()) error {
		changedCh <- changed
		<-ctx.Done()
		return nil
	}
	done := startWait(t.Context(), store, watch)
	changed := <-changedCh
	select {
	case r := <-done:
		t.Fatalf("sortie sur une base indisponible : %+v", r)
	case <-time.After(50 * time.Millisecond):
	}
	changed() // même erreur : toujours en attente
	select {
	case r := <-done:
		t.Fatalf("sortie sur une base indisponible : %+v", r)
	case <-time.After(50 * time.Millisecond):
	}
	store.set(readResult{snap: withReply(false)})
	changed()
	if r := await(t, done); r.err != nil || r.out == "" {
		t.Errorf("une fois la base là : %q, %v", r.out, r.err)
	}
}

func TestWaitRepliesFatalErrors(t *testing.T) {
	tooNew := fmt.Errorf("%w : %w", board.ErrUnavailable, board.ErrSchemaTooNew)
	other := errors.New("disque plein")
	for name, err := range map[string]error{"base plus récente": tooNew, "autre erreur": other} {
		store := &readStore{results: []readResult{{err: err}}}
		r := await(t, startWait(t.Context(), store, blockingWatch))
		if !errors.Is(r.err, err) || r.out != "" {
			t.Errorf("%s : %v (sortie %q)", name, r.err, r.out)
		}
	}
}

func TestWaitRepliesStopsOnCancel(t *testing.T) {
	t.Run("pendant une attente sur ErrUnavailable", func(t *testing.T) {
		store := &readStore{results: []readResult{{err: fmt.Errorf("%w : base absente", board.ErrUnavailable)}}}
		ctx, cancel := context.WithCancel(t.Context())
		done := startWait(ctx, store, blockingWatch)
		time.Sleep(20 * time.Millisecond)
		cancel()
		r := await(t, done)
		if !errors.Is(r.err, context.Canceled) || r.out != "" {
			t.Errorf("%v (sortie %q)", r.err, r.out)
		}
	})
	t.Run("sur une base saine, le watch rend nil comme Lazy.Watch", func(t *testing.T) {
		store := &readStore{results: []readResult{{snap: board.Snapshot{}}}}
		ctx, cancel := context.WithCancel(t.Context())
		done := startWait(ctx, store, blockingWatch)
		time.Sleep(20 * time.Millisecond)
		cancel()
		r := await(t, done)
		if !errors.Is(r.err, context.Canceled) || r.out != "" {
			t.Errorf("%v (sortie %q)", r.err, r.out)
		}
	})
}

func TestWaitRepliesWatchStoppedForNoReason(t *testing.T) {
	store := &readStore{results: []readResult{{snap: board.Snapshot{}}}}
	r := await(t, startWait(t.Context(), store, func(context.Context, func()) error { return nil }))
	if r.err == nil || errors.Is(r.err, context.Canceled) || r.out != "" {
		t.Errorf("%v (sortie %q), want l'erreur d'invariant", r.err, r.out)
	}
	boom := errors.New("sonde cassée")
	r = await(t, startWait(t.Context(), store, func(context.Context, func()) error { return boom }))
	if !errors.Is(r.err, boom) {
		t.Errorf("%v, want %v", r.err, boom)
	}
}
