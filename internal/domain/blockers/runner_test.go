package blockers_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/blockers"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// fakeBoard rend le tableau que le test lui donne et garde chaque BlockerSync reçu.
type fakeBoard struct {
	mu      sync.Mutex
	snap    board.Snapshot
	readErr error
	got     []board.BlockerSync
	changes board.BlockerChanges
	notify  chan struct{}
}

func newFakeBoard(snap board.Snapshot) *fakeBoard {
	return &fakeBoard{snap: snap, notify: make(chan struct{}, 100)}
}

func (b *fakeBoard) Snapshot(context.Context) (board.Snapshot, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.snap, b.readErr
}

func (b *fakeBoard) SyncBlockers(_ context.Context, in board.BlockerSync) (board.BlockerChanges, error) {
	b.mu.Lock()
	b.got = append(b.got, in)
	ch := b.changes
	b.mu.Unlock()
	b.notify <- struct{}{}
	return ch, nil
}

func (b *fakeBoard) last() board.BlockerSync {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.got[len(b.got)-1]
}

func (b *fakeBoard) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.got)
}

// next attend une synchronisation de plus.
func (b *fakeBoard) next(t *testing.T) {
	t.Helper()
	select {
	case <-b.notify:
	case <-time.After(2 * time.Second):
		t.Fatal("aucune synchronisation en 2 s")
	}
}

// fakeLister : la vue des sessions, que le test peut mettre en panne.
type fakeLister struct {
	sessions []sessions.Session
	down     bool
}

func (l *fakeLister) List(context.Context) ([]sessions.Session, error) {
	if l.down {
		return nil, errors.New("claude agents en panne")
	}
	return l.sessions, nil
}

// fakeRest rend le repos que le test lui donne et note les sessions lues.
type fakeRest struct {
	rest sessions.Rest
	err  error
	ids  []sessions.SessionID
}

func (f *fakeRest) Rest(_ context.Context, id sessions.SessionID, _ time.Time) (sessions.Rest, error) {
	f.ids = append(f.ids, id)
	return f.rest, f.err
}

// recordingForge note les URL demandées.
type recordingForge struct{ urls [][]string }

func (f *recordingForge) PRStates(_ context.Context, urls []string) map[string]board.PRState {
	f.urls = append(f.urls, urls)
	return map[string]board.PRState{}
}

var (
	chefStart = time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)
	chefLive  = sessions.Session{ID: "cccccccc-1111-4111-8111-111111111111", ShortID: "ccccccc3", Name: "chef",
		State: "working", Status: "idle", StartedAt: chefStart}
	now = chefStart.Add(time.Hour)
)

type env struct {
	board  *fakeBoard
	lister *fakeLister
	rest   *fakeRest
	runner *blockers.Runner
}

func newEnv(snap board.Snapshot, forge board.Forge) *env {
	e := &env{
		board: newFakeBoard(snap), lister: &fakeLister{sessions: []sessions.Session{chefLive}},
		rest: &fakeRest{rest: sessions.Rest{Idle: true, Since: chefStart.Add(time.Minute)}},
	}
	e.runner = blockers.NewRunner(e.board, e.lister, forge, e.rest, blockers.Config{Delay: 7 * time.Second},
		func() time.Time { return now })
	return e
}

func (e *env) check(t *testing.T) board.BlockerSync {
	t.Helper()
	if err := e.runner.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	return e.board.last()
}

// captureLogs remplace le journal global le temps du test : les tests qui l'appellent ne sont pas
// parallèles.
func captureLogs(t *testing.T) *lockedBuffer {
	t.Helper()
	buf := &lockedBuffer{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return buf
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestCheckWritesVerdictAndDelay(t *testing.T) {
	t.Parallel()
	e := newEnv(board.Snapshot{}, nil)
	if in := e.check(t); !in.Checked || in.Delay != 7*time.Second || in.Chef == nil {
		t.Errorf("sync = %+v", in)
	}
}

func TestDefaultDelay(t *testing.T) {
	t.Parallel()
	b := newFakeBoard(board.Snapshot{})
	r := blockers.NewRunner(b, &fakeLister{}, nil, nil, blockers.Config{}, time.Now)
	if err := r.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := b.last().Delay; d != board.BlockerDelay {
		t.Errorf("Delay = %v, want %v", d, board.BlockerDelay)
	}
}

// startRun lance Run et rend de quoi l'arrêter et attendre sa fin.
func startRun(r *blockers.Runner, changes <-chan struct{}) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx, changes); close(done) }()
	return func() { cancel(); <-done }
}

func TestRunChecksAtStartAndOnChange(t *testing.T) {
	t.Parallel()
	b := newFakeBoard(board.Snapshot{})
	changes := make(chan struct{}, 1)
	stop := startRun(blockers.NewRunner(b, &fakeLister{}, nil, nil, blockers.Config{Every: time.Hour}, time.Now), changes)
	b.next(t)
	changes <- struct{}{}
	b.next(t)
	stop()
	if n := b.count(); n != 2 {
		t.Errorf("%d vérifications, want 2 (départ et changement)", n)
	}
}

func TestRunChecksEvery(t *testing.T) {
	t.Parallel()
	b := newFakeBoard(board.Snapshot{})
	stop := startRun(blockers.NewRunner(b, &fakeLister{}, nil, nil, blockers.Config{Every: 10 * time.Millisecond}, time.Now), nil)
	defer stop()
	for range 3 {
		b.next(t)
	}
}

func TestCheckUnknownViewLeavesRulesUnjudged(t *testing.T) {
	t.Parallel()
	e := newEnv(board.Snapshot{}, nil)
	e.lister.down = true
	in := e.check(t)
	if in.Checked || in.Chef != nil {
		t.Errorf("pendant la panne, la vérification a jugé la vue : %+v", in)
	}
	if got := in.Check.UnjudgedRules; len(got) != 2 || got[0] != board.BlockerUnattended || got[1] != board.BlockerSessionWaiting {
		t.Errorf("UnjudgedRules = %v, veut les règles 1 et 3", got)
	}
}

func TestCheckChefRest(t *testing.T) {
	t.Parallel()
	e := newEnv(board.Snapshot{}, nil)
	check := func(name string, want board.ChefRest) {
		t.Helper()
		if in := e.check(t); in.Chef == nil || *in.Chef != want {
			t.Errorf("%s : Chef = %+v, veut %+v", name, in.Chef, want)
		}
	}
	check("repos", board.ChefRest{IdleSince: chefStart.Add(time.Minute)})
	e.rest.rest, e.rest.err = sessions.Rest{}, nil
	check("au travail", board.ChefRest{Busy: true})
	e.rest.err = sessions.ErrNoTranscript
	check("sans transcript", board.ChefRest{IdleSince: chefStart})
	e.rest.err = errors.New("disque en panne")
	check("lecture en échec", board.ChefRest{IdleSince: chefStart})
	e.lister.sessions = nil
	check("aucun chef vivant", board.ChefRest{})
}

func TestCheckWithoutRestReader(t *testing.T) {
	t.Parallel()
	b := newFakeBoard(board.Snapshot{})
	r := blockers.NewRunner(b, &fakeLister{sessions: []sessions.Session{chefLive}}, nil, nil, blockers.Config{}, time.Now)
	if err := r.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c := b.last().Chef; c == nil || *c != (board.ChefRest{IdleSince: chefStart}) {
		t.Errorf("Chef = %+v, veut au repos depuis le démarrage", c)
	}
}

func TestCheckFollowsNewChef(t *testing.T) {
	t.Parallel()
	e := newEnv(board.Snapshot{Chef: board.ChefMeta{ChefSessionID: "aaaaaaa1"}}, nil)
	e.lister.sessions = []sessions.Session{
		{ID: "aaaaaaa1-1111-4111-8111-111111111111", ShortID: "aaaaaaa1", Name: "chef", State: "stopped"},
		chefLive,
	}
	e.check(t)
	if got := e.rest.ids[len(e.rest.ids)-1]; got != chefLive.ID {
		t.Errorf("Rest lu sur %s, veut %s", got, chefLive.ID)
	}
}

func TestCheckReadsForgeOnlyForItemsInProgress(t *testing.T) {
	t.Parallel()
	snap := board.Snapshot{Items: []board.Item{
		{ID: "en-cours", State: board.ItemReview, Assignee: "w", AssigneeID: "bbbbbbb2", PRs: []string{"https://github.com/o/r/pull/1"}},
		{ID: "fini", State: board.ItemDone, PRs: []string{"https://github.com/o/r/pull/2"}},
		{ID: "prete", State: board.ItemReady, PRs: []string{"https://github.com/o/r/pull/3"}},
	}}
	forge := &recordingForge{}
	e := newEnv(snap, forge)
	e.check(t)
	if len(forge.urls) != 1 || len(forge.urls[0]) != 1 || forge.urls[0][0] != "https://github.com/o/r/pull/1" {
		t.Errorf("la forge a reçu %v, veut la seule PR de la carte en cours", forge.urls)
	}
}

func TestCheckBoardUnreadableWritesNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(board.Snapshot{}, nil)
	e.board.readErr = errors.New("base verrouillée")
	if err := e.runner.Check(context.Background()); err == nil {
		t.Fatal("pas d'erreur avec un tableau illisible")
	}
	if n := e.board.count(); n != 0 {
		t.Errorf("%d synchronisations avec un tableau illisible", n)
	}
}

func TestRunLogsTheSameFailureOnce(t *testing.T) {
	logs := captureLogs(t)
	b := newFakeBoard(board.Snapshot{})
	b.readErr = errors.New("base verrouillée")
	stop := startRun(blockers.NewRunner(b, &fakeLister{}, nil, nil, blockers.Config{Every: time.Millisecond}, time.Now), nil)
	time.Sleep(50 * time.Millisecond)
	stop()
	if n := strings.Count(logs.String(), "vérification impossible"); n != 1 {
		t.Errorf("%d journaux de l'échec, veut 1 :\n%s", n, logs.String())
	}
}

func TestCheckLogsFallbackOnce(t *testing.T) {
	logs := captureLogs(t)
	e := newEnv(board.Snapshot{}, nil)
	e.rest.err = sessions.ErrNoTranscript
	for range 3 {
		e.check(t)
	}
	if n := strings.Count(logs.String(), "repos du chef illisible"); n != 1 {
		t.Errorf("%d journaux d'entrée dans le repli, veut 1 :\n%s", n, logs.String())
	}
	e.rest.rest, e.rest.err = sessions.Rest{Idle: true, Since: chefStart}, nil
	e.check(t)
	e.check(t)
	if n := strings.Count(logs.String(), "repos du chef lu de nouveau"); n != 1 {
		t.Errorf("%d journaux de sortie du repli, veut 1 :\n%s", n, logs.String())
	}
}

func TestCheckLogsOpenedAndClosed(t *testing.T) {
	logs := captureLogs(t)
	e := newEnv(board.Snapshot{}, nil)
	e.board.changes = board.BlockerChanges{
		Opened: []board.Blocker{{Rule: board.BlockerUnattended, Subject: "c", Situation: board.SituationHold}},
		Closed: []board.Blocker{{Rule: board.BlockerPRsClosed, Subject: "d", Situation: "closes", StartedAt: now.Add(-time.Minute)}},
	}
	e.check(t)
	out := logs.String()
	if !strings.Contains(out, "blocage ouvert") || !strings.Contains(out, "blocage fermé") || !strings.Contains(out, "durée=1m0s") {
		t.Errorf("journal :\n%s", out)
	}
}

func TestCheckLogsChefPhases(t *testing.T) {
	logs := captureLogs(t)
	e := newEnv(board.Snapshot{}, nil)
	e.check(t)
	e.rest.rest = sessions.Rest{}
	e.check(t)
	e.rest.err = sessions.ErrNoTranscript
	e.check(t)
	e.rest.err = nil
	e.check(t)
	e.lister.sessions = nil
	e.check(t)
	var got []string
	for l := range strings.SplitSeq(logs.String(), "\n") {
		if strings.Contains(l, "état du chef") {
			got = append(got, l[strings.Index(l, "avant="):])
		}
	}
	want := []string{
		`avant="au repos" maintenant="au travail"`, `avant="au travail" maintenant="au repos"`,
		`avant="au repos" maintenant="au travail"`, `avant="au travail" maintenant=absent`,
	}
	if len(got) != len(want) {
		t.Fatalf("transitions = %q, veut %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("transition %d = %q, veut %q", i, got[i], want[i])
		}
	}
}
