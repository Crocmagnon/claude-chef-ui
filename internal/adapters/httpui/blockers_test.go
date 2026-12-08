package httpui

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// syncRecorder garde chaque BlockerSync reçu.
type syncRecorder struct {
	mu      sync.Mutex
	got     []board.BlockerSync
	changes board.BlockerChanges
	err     error
	notify  chan struct{}
}

func newSyncRecorder() *syncRecorder { return &syncRecorder{notify: make(chan struct{}, 1000)} }

func (r *syncRecorder) SyncBlockers(_ context.Context, in board.BlockerSync) (board.BlockerChanges, error) {
	r.mu.Lock()
	r.got = append(r.got, in)
	ch, err := r.changes, r.err
	r.mu.Unlock()
	r.notify <- struct{}{}
	return ch, err
}

func (r *syncRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.got)
}

func (r *syncRecorder) last() board.BlockerSync {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.got[len(r.got)-1]
}

// next attend une synchronisation de plus.
func (r *syncRecorder) next(t *testing.T, within time.Duration) {
	t.Helper()
	select {
	case <-r.notify:
	case <-time.After(within):
		t.Fatalf("aucune synchronisation en %v", within)
	}
}

// quiesce attend que les synchronisations du démarrage (la vérification initiale et le coup de pied
// de la première lecture du tableau) soient passées.
func (r *syncRecorder) quiesce(t *testing.T) {
	t.Helper()
	r.next(t, 2*time.Second)
	for {
		select {
		case <-r.notify:
		case <-time.After(150 * time.Millisecond):
			return
		}
	}
}

// switchLister : la vue des sessions, que le test peut mettre en panne.
type switchLister struct {
	mu       sync.Mutex
	sessions []sessions.Session
	down     atomic.Bool
}

func (l *switchLister) List(context.Context) ([]sessions.Session, error) {
	if l.down.Load() {
		return nil, errors.New("claude agents en panne")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sessions, nil
}

// restFake rend le repos que le test lui donne et note les sessions lues.
type restFake struct {
	mu   sync.Mutex
	rest sessions.Rest
	err  error
	ids  []sessions.SessionID
}

func (f *restFake) Rest(_ context.Context, id sessions.SessionID, _ time.Time) (sessions.Rest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids = append(f.ids, id)
	return f.rest, f.err
}

func (f *restFake) set(r sessions.Rest, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rest, f.err = r, err
}

func (f *restFake) lastID() sessions.SessionID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ids[len(f.ids)-1]
}

var (
	chefStart = time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)
	chefLive  = sessions.Session{ID: "cccccccc-1111-4111-8111-111111111111", ShortID: "ccccccc3", Name: "chef",
		State: "working", Status: "idle", StartedAt: chefStart}
)

type blockersEnv struct {
	rec     *syncRecorder
	board   *fakeBoard
	lister  *switchLister
	rest    *restFake
	changed func()
	handler http.Handler
}

// startBlockers lance le serveur avec les faux ; BlockersEvery vaut une heure.
func startBlockers(t *testing.T, snap board.Snapshot, forge board.Forge) *blockersEnv {
	t.Helper()
	env := &blockersEnv{
		rec: newSyncRecorder(), board: &fakeBoard{snap: snap, watching: make(chan func(), 1)},
		lister: &switchLister{sessions: []sessions.Session{chefLive}}, rest: &restFake{rest: sessions.Rest{Idle: true, Since: chefStart.Add(time.Minute)}},
	}
	env.handler = New(t.Context(), Deps{Lister: env.lister, Transcripts: &fakeTranscripts{}, Board: env.board, Backlog: 300,
		Forge: forge, Blockers: env.rec, Rest: env.rest, BlockersEvery: time.Hour, BlockersDelay: 7 * time.Second})
	select {
	case env.changed = <-env.board.watching:
	case <-time.After(2 * time.Second):
		t.Fatal("le suivi du tableau n'a pas démarré")
	}
	return env
}

func TestBlockersRunWithoutSubscriber(t *testing.T) {
	t.Parallel()
	env := startBlockers(t, board.Snapshot{}, nil)
	env.rec.next(t, 2*time.Second)
	if in := env.rec.last(); !in.Checked || in.Delay != 7*time.Second {
		t.Errorf("sync = %+v", in)
	}
}

func TestBlockersKickedByBoardChange(t *testing.T) {
	t.Parallel()
	env := startBlockers(t, board.Snapshot{}, nil)
	env.rec.quiesce(t)
	before := env.rec.count()
	env.changed()
	env.rec.next(t, time.Second)
	if env.rec.count() <= before {
		t.Error("aucune vérification après le changement du tableau")
	}
}

func TestBlockersOwnListerCall(t *testing.T) {
	t.Parallel()
	env := startBlockers(t, board.Snapshot{}, nil)
	env.rec.quiesce(t)
	if in := env.rec.last(); !in.Checked || in.Chef == nil {
		t.Fatalf("lister en marche : %+v", in)
	}
	// Une requête /api/sessions garde la vue réussie.
	if rec := get(t, env.handler, "/api/sessions", nil); rec.Code != 200 {
		t.Fatalf("/api/sessions : %d", rec.Code)
	}
	env.lister.down.Store(true)
	if rec := get(t, env.handler, "/api/sessions", nil); rec.Code != 200 {
		t.Fatalf("/api/sessions en panne : %d", rec.Code)
	}
	env.changed()
	env.rec.next(t, time.Second)
	in := env.rec.last()
	if in.Checked || in.Chef != nil {
		t.Errorf("pendant la panne, la vérification a jugé la vue : %+v", in)
	}
	if got := in.Check.UnjudgedRules; len(got) != 2 || got[0] != board.BlockerUnattended || got[1] != board.BlockerSessionWaiting {
		t.Errorf("UnjudgedRules = %v, veut les règles 1 et 3", got)
	}
}

func TestBlockersChefRest(t *testing.T) {
	t.Parallel()
	since := chefStart.Add(time.Minute)
	env := startBlockers(t, board.Snapshot{}, nil)
	env.rec.quiesce(t)
	check := func(name string, want board.ChefRest) {
		t.Helper()
		env.changed()
		env.rec.next(t, time.Second)
		if in := env.rec.last(); in.Chef == nil || *in.Chef != want {
			t.Errorf("%s : Chef = %+v, veut %+v", name, in.Chef, want)
		}
	}
	check("repos", board.ChefRest{IdleSince: since})
	env.rest.set(sessions.Rest{}, nil)
	check("au travail", board.ChefRest{Busy: true})
	env.rest.set(sessions.Rest{}, sessions.ErrNoTranscript)
	check("sans transcript", board.ChefRest{IdleSince: chefStart})
	env.rest.set(sessions.Rest{}, errors.New("disque en panne"))
	check("lecture en échec", board.ChefRest{IdleSince: chefStart})
	env.lister.mu.Lock()
	env.lister.sessions = nil
	env.lister.mu.Unlock()
	check("aucun chef vivant", board.ChefRest{})
}

func TestBlockersFollowNewChef(t *testing.T) {
	t.Parallel()
	snap := board.Snapshot{Chef: board.ChefMeta{ChefSessionID: "aaaaaaa1"}}
	env := startBlockers(t, snap, nil)
	env.lister.mu.Lock()
	env.lister.sessions = []sessions.Session{
		{ID: "aaaaaaa1-1111-4111-8111-111111111111", ShortID: "aaaaaaa1", Name: "chef", State: "stopped"},
		chefLive,
	}
	env.lister.mu.Unlock()
	env.rec.quiesce(t)
	env.changed()
	env.rec.next(t, time.Second)
	if got := env.rest.lastID(); got != chefLive.ID {
		t.Errorf("Rest lu sur %s, veut %s", got, chefLive.ID)
	}
}

// recordingForge note les URL demandées.
type recordingForge struct {
	mu   sync.Mutex
	urls [][]string
}

func (f *recordingForge) PRStates(_ context.Context, urls []string) map[string]board.PRState {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.urls = append(f.urls, urls)
	return map[string]board.PRState{}
}

func TestBlockersForgeOnlyInProgress(t *testing.T) {
	t.Parallel()
	snap := board.Snapshot{Items: []board.Item{
		{ID: "en-cours", State: board.ItemReview, Assignee: "w", AssigneeID: "bbbbbbb2", PRs: []string{"https://github.com/o/r/pull/1"}},
		{ID: "fini", State: board.ItemDone, PRs: []string{"https://github.com/o/r/pull/2"}},
		{ID: "prete", State: board.ItemReady, PRs: []string{"https://github.com/o/r/pull/3"}},
	}}
	forge := &recordingForge{}
	env := startBlockers(t, snap, forge)
	env.rec.quiesce(t)
	forge.mu.Lock()
	defer forge.mu.Unlock()
	if len(forge.urls) == 0 {
		t.Fatal("la forge n'a pas été lue")
	}
	for _, urls := range forge.urls {
		if len(urls) != 1 || urls[0] != "https://github.com/o/r/pull/1" {
			t.Errorf("la forge a reçu %v, veut la seule PR de la carte en cours", urls)
		}
	}
}

func TestBlockersLogsFallbackOnce(t *testing.T) {
	logs := captureLogs(t)
	env := startBlockers(t, board.Snapshot{}, nil)
	env.rest.set(sessions.Rest{}, sessions.ErrNoTranscript)
	env.rec.quiesce(t)
	for range 2 {
		env.changed()
		env.rec.next(t, time.Second)
	}
	if n := strings.Count(logs.String(), "repos du chef illisible"); n != 1 {
		t.Errorf("%d journaux d'entrée dans le repli, veut 1 :\n%s", n, logs.String())
	}
	env.rest.set(sessions.Rest{Idle: true, Since: chefStart}, nil)
	env.changed()
	env.rec.next(t, time.Second)
	env.changed()
	env.rec.next(t, time.Second)
	if n := strings.Count(logs.String(), "repos du chef lu de nouveau"); n != 1 {
		t.Errorf("%d journaux de sortie du repli, veut 1 :\n%s", n, logs.String())
	}
}

func TestBlockersLogsOpenedAndClosed(t *testing.T) {
	logs := captureLogs(t)
	env := startBlockers(t, board.Snapshot{}, nil)
	env.rec.quiesce(t)
	env.rec.mu.Lock()
	env.rec.changes = board.BlockerChanges{
		Opened: []board.Blocker{{Rule: board.BlockerUnattended, Subject: "c", Situation: board.SituationHold}},
		Closed: []board.Blocker{{Rule: board.BlockerPRsClosed, Subject: "d", Situation: "closes", StartedAt: time.Now().Add(-time.Minute)}},
	}
	env.rec.mu.Unlock()
	env.changed()
	env.rec.next(t, time.Second)
	// Le journal s'écrit après le retour de SyncBlockers.
	for range 100 {
		if strings.Contains(logs.String(), "blocage fermé") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	out := logs.String()
	if !strings.Contains(out, "blocage ouvert") || !strings.Contains(out, "blocage fermé") || !strings.Contains(out, "durée=1m0s") {
		t.Errorf("journal :\n%s", out)
	}
}

func TestBlockersBoardUnreadable(t *testing.T) {
	t.Parallel()
	env := &blockersEnv{rec: newSyncRecorder(), board: &fakeBoard{err: errors.New("base verrouillée"), watching: make(chan func(), 1)}}
	New(t.Context(), Deps{Lister: &switchLister{}, Transcripts: &fakeTranscripts{}, Board: env.board, Backlog: 300,
		Blockers: env.rec, BlockersEvery: 20 * time.Millisecond})
	time.Sleep(200 * time.Millisecond)
	if n := env.rec.count(); n != 0 {
		t.Errorf("%d synchronisations avec un tableau illisible", n)
	}
}

func TestBlockersLogsChefPhases(t *testing.T) {
	logs := captureLogs(t)
	env := startBlockers(t, board.Snapshot{}, nil)
	env.rec.quiesce(t)
	step := func() {
		env.changed()
		env.rec.next(t, time.Second)
	}
	env.rest.set(sessions.Rest{}, nil)
	step()
	env.rest.set(sessions.Rest{}, sessions.ErrNoTranscript)
	step()
	env.rest.set(sessions.Rest{}, nil)
	step()
	env.lister.mu.Lock()
	env.lister.sessions = nil
	env.lister.mu.Unlock()
	step()
	for range 100 {
		if strings.Count(logs.String(), "état du chef") >= 4 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	var got []string
	for _, l := range strings.Split(logs.String(), "\n") {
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
