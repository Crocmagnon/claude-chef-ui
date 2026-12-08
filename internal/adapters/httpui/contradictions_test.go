package httpui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// liveForge rend l'état que le test lui donne, et compte ses lectures.
type liveForge struct {
	mu    sync.Mutex
	state board.PRState
	calls int
}

func (f *liveForge) PRStates(_ context.Context, urls []string) map[string]board.PRState {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	out := map[string]board.PRState{}
	for _, u := range urls {
		out[u] = f.state
	}
	return out
}

func (f *liveForge) set(s board.PRState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = s
}

func (f *liveForge) reads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

const prURL = "https://github.com/o/r/pull/1"

func contradictionsBoard() *fakeBoard {
	return &fakeBoard{snap: board.Snapshot{
		Items: []board.Item{
			{ID: "arretee", State: board.ItemBuild, Assignee: "w", AssigneeID: "aaaaaaa1"},
			{ID: "fusionnee", State: board.ItemReview, Assignee: "v", AssigneeID: "bbbbbbb2", PRs: []string{prURL}},
			{ID: "calme", State: board.ItemReady},
		},
	}}
}

// liveSessions : seule la session bbbbbbb2 (la carte « fusionnee ») est vivante.
func liveSessions() *fakeLister {
	return &fakeLister{sessions: []sessions.Session{
		{ID: "bbbbbbb2-1111-4111-8111-111111111111", ShortID: "bbbbbbb2", State: "working", Status: "busy"},
	}}
}

type contraEvents func(wait time.Duration) (map[string][]contradictionJSON, bool)

func contraStream(t *testing.T, h http.Handler) contraEvents {
	t.Helper()
	next, _ := contraStreamStoppable(t, h)
	return next
}

// contraStreamStoppable ouvre le flux du tableau ; next rend le prochain événement « contradictions »
// reçu, ou false au bout de wait (les autres événements sont lus et ignorés), et stop ferme le flux.
func contraStreamStoppable(t *testing.T, h http.Handler) (next contraEvents, stop func()) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/board/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	blocks := make(chan string, 64)
	go func() {
		r := bufio.NewReader(resp.Body)
		var block string
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if line != "\n" {
				block += line
				continue
			}
			blocks <- block
			block = ""
		}
	}()
	return func(wait time.Duration) (map[string][]contradictionJSON, bool) {
		t.Helper()
		deadline := time.After(wait)
		for {
			select {
			case b := <-blocks:
				data, ok := strings.CutPrefix(b, "event: contradictions\ndata: ")
				if !ok {
					continue
				}
				var got struct {
					Items map[string][]contradictionJSON `json:"items"`
				}
				if err := json.Unmarshal([]byte(data), &got); err != nil {
					t.Fatalf("événement illisible %q : %v", data, err)
				}
				return got.Items, true
			case <-deadline:
				return nil, false
			}
		}
	}, cancel
}

// Une PR fusionnée puis rouverte fait apparaître puis disparaître « fusionnée, à passer À tester »
// sans qu'aucun changement du tableau ne l'annonce : le flux le pousse, et seulement alors.
func TestContradictionsPushedWhenForgeChanges(t *testing.T) {
	t.Parallel()
	forge := &liveForge{state: board.PROpen}
	h := New(t.Context(), Deps{Lister: liveSessions(), Transcripts: &fakeTranscripts{},
		Board: contradictionsBoard(), Forge: forge, Backlog: 300, ContradictionsEvery: 10 * time.Millisecond})
	next := contraStream(t, h)

	got, ok := next(2 * time.Second)
	if !ok || len(got["arretee"]) != 1 || len(got["fusionnee"]) != 0 {
		t.Fatalf("premier envoi = %v (reçu : %v), attendu la seule session arrêtée", got, ok)
	}
	forge.set(board.PRMerged)
	got, ok = next(2 * time.Second)
	if !ok || len(got["fusionnee"]) != 1 || got["fusionnee"][0].Kind != "all-merged" {
		t.Fatalf("après fusion = %v (reçu : %v), attendu all-merged", got, ok)
	}
	if _, ok := next(150 * time.Millisecond); ok {
		t.Error("envoi sans changement : le flux ne doit parler qu'aux changements")
	}
	forge.set(board.PROpen)
	got, ok = next(2 * time.Second)
	if !ok || len(got["fusionnee"]) != 0 || len(got["arretee"]) != 1 {
		t.Fatalf("après réouverture = %v (reçu : %v), attendu la seule session arrêtée", got, ok)
	}
}

// Quand la dernière contradiction disparaît, l'abonné reçoit un envoi vide : sans lui, la page
// garderait la mention.
func TestContradictionsPushedWhenLastOneClears(t *testing.T) {
	t.Parallel()
	forge := &liveForge{state: board.PRMerged}
	src := &fakeBoard{snap: board.Snapshot{Items: []board.Item{
		{ID: "fusionnee", State: board.ItemReview, Assignee: "v", AssigneeID: "bbbbbbb2", PRs: []string{prURL}},
	}}}
	h := New(t.Context(), Deps{Lister: liveSessions(), Transcripts: &fakeTranscripts{},
		Board: src, Forge: forge, Backlog: 300, ContradictionsEvery: 10 * time.Millisecond})
	next := contraStream(t, h)
	if got, ok := next(2 * time.Second); !ok || len(got["fusionnee"]) != 1 {
		t.Fatalf("premier envoi = %v (reçu : %v)", got, ok)
	}
	forge.set(board.PROpen)
	if got, ok := next(2 * time.Second); !ok || len(got) != 0 {
		t.Fatalf("après réouverture = %v (reçu : %v), attendu un envoi vide", got, ok)
	}
}

// Un changement du tableau (une session assignée à la carte) recalcule sans attendre le rythme.
func TestContradictionsRecomputedOnBoardChange(t *testing.T) {
	t.Parallel()
	src := &fakeBoard{snap: board.Snapshot{Items: []board.Item{{ID: "carte", State: board.ItemReady}}}, watching: make(chan func(), 1)}
	h := New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: src, Backlog: 300, ContradictionsEvery: time.Hour})
	next := contraStream(t, h)
	changed := <-src.watching
	if got, ok := next(2 * time.Second); !ok || len(got) != 0 {
		t.Fatalf("à l'ouverture = %v (reçu : %v), attendu l'état vide", got, ok)
	}

	src.set(board.Snapshot{
		Items:    []board.Item{{ID: "carte", State: board.ItemBuild, Assignee: "a"}},
		Sessions: []board.SessionLine{{Name: "autre", Item: "carte", State: "run"}},
	}, nil)
	changed()
	got, ok := next(2 * time.Second)
	if !ok || len(got["carte"]) != 1 || got["carte"][0].Kind != "worked-by" {
		t.Fatalf("envoi = %v (reçu : %v), attendu worked-by", got, ok)
	}
}

// Rien en cours : la forge n'est jamais lue, quel que soit le nombre de passages.
func TestContradictionsWatcherSkipsForgeWhenNothingInProgress(t *testing.T) {
	t.Parallel()
	forge := &liveForge{state: board.PRMerged}
	src := &fakeBoard{snap: board.Snapshot{Items: []board.Item{{ID: "prete", State: board.ItemReady, PRs: []string{prURL}}}}}
	h := New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: src, Forge: forge, Backlog: 300, ContradictionsEvery: 5 * time.Millisecond})
	next := contraStream(t, h)
	if got, ok := next(2 * time.Second); !ok || len(got) != 0 {
		t.Errorf("à l'ouverture = %v (reçu : %v), attendu l'état vide", got, ok)
	}
	if _, ok := next(100 * time.Millisecond); ok {
		t.Error("événement reçu alors que rien ne change")
	}
	if n := forge.reads(); n != 0 {
		t.Errorf("forge lue %d fois, attendu 0", n)
	}
}

type syncWriter struct {
	mu *sync.Mutex
	w  *bytes.Buffer
}

func (s syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// Un tableau illisible est journalisé et ne coupe pas le suivi : la lecture suivante réussit.
func TestContradictionsWatcherLogsBoardFailureAndRecovers(t *testing.T) {
	var logs bytes.Buffer
	var mu sync.Mutex
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(syncWriter{&mu, &logs}, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	src := contradictionsBoard()
	good := src.snap
	src.set(board.Snapshot{}, errors.New("base absente"))
	h := New(t.Context(), Deps{Lister: liveSessions(), Transcripts: &fakeTranscripts{},
		Board: src, Forge: &liveForge{state: board.PRMerged}, Backlog: 300, ContradictionsEvery: 10 * time.Millisecond})
	next := contraStream(t, h)
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		seen := strings.Contains(logs.String(), "base absente")
		mu.Unlock()
		if seen {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("l'échec de lecture du tableau n'est pas journalisé")
		}
		time.Sleep(5 * time.Millisecond)
	}
	src.set(good, nil)
	if got, ok := next(2 * time.Second); !ok || len(got["fusionnee"]) != 1 {
		t.Fatalf("après retour du tableau = %v (reçu : %v)", got, ok)
	}
}

// Le même échec de lecture, à chaque passage, n'est journalisé qu'une fois.
func TestContradictionsWatcherLogsSameFailureOnce(t *testing.T) {
	var logs bytes.Buffer
	var mu sync.Mutex
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(syncWriter{&mu, &logs}, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	src := &fakeBoard{err: errors.New("base absente")}
	h := New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: src, Backlog: 300, ContradictionsEvery: 5 * time.Millisecond})
	contraStream(t, h)
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if n := strings.Count(logs.String(), "rafraîchissement impossible"); n != 1 {
		t.Errorf("échec journalisé %d fois, attendu 1 :\n%s", n, logs.String())
	}
}

// Sans abonné, le serveur ne lit ni les sessions ni la forge ; le premier abonné les fait lire.
func TestContradictionsWatcherIdleWithoutSubscriber(t *testing.T) {
	t.Parallel()
	forge := &liveForge{state: board.PRMerged}
	h := New(t.Context(), Deps{Lister: liveSessions(), Transcripts: &fakeTranscripts{},
		Board: contradictionsBoard(), Forge: forge, Backlog: 300, ContradictionsEvery: 5 * time.Millisecond})
	time.Sleep(150 * time.Millisecond)
	if n := forge.reads(); n != 0 {
		t.Fatalf("forge lue %d fois sans abonné", n)
	}
	next := contraStream(t, h)
	if got, ok := next(2 * time.Second); !ok || len(got["fusionnee"]) != 1 {
		t.Fatalf("premier abonné = %v (reçu : %v)", got, ok)
	}
}

// Un abonné qui arrive quand l'état est devenu vide, après un état non vide publié à un autre,
// reçoit l'état vide : sans lui, sa page garderait une mention périmée.
func TestContradictionsNewSubscriberGetsEmptyAfterNonEmpty(t *testing.T) {
	t.Parallel()
	forge := &liveForge{state: board.PRMerged}
	h := New(t.Context(), Deps{Lister: liveSessions(), Transcripts: &fakeTranscripts{},
		Board: contradictionsBoard(), Forge: forge, Backlog: 300, ContradictionsEvery: 10 * time.Millisecond})
	first, stop := contraStreamStoppable(t, h)
	if got, ok := first(2 * time.Second); !ok || len(got["fusionnee"]) != 1 {
		t.Fatalf("premier abonné = %v (reçu : %v)", got, ok)
	}
	stop()
	time.Sleep(100 * time.Millisecond)
	forge.set(board.PROpen)
	time.Sleep(100 * time.Millisecond)
	second := contraStream(t, h)
	got, ok := second(2 * time.Second)
	if !ok || len(got["fusionnee"]) != 0 {
		t.Fatalf("second abonné = %v (reçu : %v), attendu l'état sans « fusionnée »", got, ok)
	}
}
