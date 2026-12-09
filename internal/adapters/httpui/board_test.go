package httpui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// fakeBoard est un tableau en mémoire ; Watch rend la main au test par watching.
type fakeBoard struct {
	mu   sync.Mutex
	snap board.Snapshot
	err  error

	watching chan func()
}

func (f *fakeBoard) Read(context.Context) (board.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap, f.err
}

func (f *fakeBoard) Watch(ctx context.Context, changed func()) error {
	if f.watching != nil {
		f.watching <- changed
	}
	<-ctx.Done()
	return nil
}

func (f *fakeBoard) set(snap board.Snapshot, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap, f.err = snap, err
}

func boardHandler(t *testing.T, b BoardSource) http.Handler {
	t.Helper()
	return running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: b, Backlog: 300})
}

func TestBoardJSON(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 4, 9, 0, 0, 0, time.FixedZone("Paris", 3600))
	snap := board.Snapshot{
		Points: []board.Point{
			{ID: "essai-q", Author: "essai", Session: "essai", SessionID: "abcd1234", Kind: "question", Title: "Quel nom ?", Context: "a ou b", Where: "claude attach abcd1234", Priority: 2, Open: true, CreatedAt: t0, UpdatedAt: t0,
				Item: "debut-carte", Replies: []board.Reply{
					{At: t0, Text: "a", ForwardedAt: t0.Add(time.Minute)}, {At: t0.Add(2 * time.Minute), Text: "b\nc"}}},
			{ID: "essai-libre", Author: "chef", Session: "essai", Kind: "decision", Title: "Sans priorité", Open: true, CreatedAt: t0},
			{ID: "essai-ferme", Author: "essai", Session: "essai", Kind: "pr", Title: "Fermé", Open: false, CreatedAt: t0, ClosedAt: t0, Outcome: "fusionnée"},
		},
		Sessions:  []board.SessionLine{{Name: "essai", SessionID: "abcd1234", Repo: "depot", Worktree: "/tmp/arbre", PR: "https://example.test/pr/1", State: "run", Role: "worker", Label: "travaille", Now: "écrit les tests", Item: "debut-carte", UpdatedAt: t0}},
		Resources: []board.Resource{{ID: "banc", Name: "banc d'essai", Holder: "essai", Queue: []board.ID{"autre", "troisième"}, Note: "libre à midi", UpdatedAt: t0}},
		Notes:     []board.Note{{ID: "note", Title: "Montage", Text: "/mnt/x", UpdatedAt: t0}},
		Done:      []board.DoneItem{{ID: "fait", Title: "Livré", Text: "v0.1", At: t0, UpdatedAt: t0}},
		Rules:     []board.Rule{{ID: "regle", Title: "Squash", Text: "toujours", Given: "le 01/12", UpdatedAt: t0}},
		Projects: []board.Project{
			{ID: "vue-web", Title: "Vue web", Repo: "claude-chef-ui", Phase: "Phase 2", UpdatedAt: t0},
			{ID: "debut", Title: "Pas commencé"},
		},
		Items: []board.Item{
			{ID: "debut-carte", Project: "debut", Title: "Une carte", Text: "le détail", State: board.ItemBuild, Rank: 2, Assignee: "essai", AssigneeID: "abcd1234",
				PRs: []string{"https://example.test/pr/1", "https://example.test/pr/2"}, Note: "à essayer sur la page",
				Waiting: "un retour de Gabriel", Due: "2026-12-07", CreatedAt: t0, StateAt: t0, UpdatedAt: t0,
				Status: "Relecture en cours\nreste un test", StatusAt: t0, StatusBy: "essai", WaitingAt: t0.Add(time.Minute), ReadAt: t0.Add(-time.Hour), MorePRs: true, Requested: "demandée dans le chat", CreatedBy: "chef",
				NoteBy: "chef", NoteAt: t0, NoteSendback: true},
			{ID: "debut-vide", Project: "debut", Title: "Sans rien", State: board.ItemValidate},
			{ID: "debut-ecartee", Project: "debut", Title: "Écartée", State: board.ItemDropped},
		},
		Frictions: []board.Friction{{ID: "fr", At: t0, Author: "essai", Text: "Le hook relance tout", CreatedAt: t0, UpdatedAt: t0}},
		Chef:      board.ChefMeta{Word: "Bonjour", WordAt: t0, CheckedAt: t0, ChefSessionID: "ffff0000", Reminders: "18 h : relance", UpdatedAt: t0},
	}
	rec := get(t, boardHandler(t, &fakeBoard{snap: snap}), "/api/board", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d : %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type %q", ct)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	readAt, ok := got["readAt"].(string)
	if _, err := time.Parse(time.RFC3339, readAt); !ok || err != nil || !strings.HasSuffix(readAt, "Z") {
		t.Errorf("readAt %v, attendu une date RFC 3339 UTC", got["readAt"])
	}
	delete(got, "readAt")

	at := "2026-12-04T08:00:00Z"
	want := map[string]any{
		"points": []any{
			map[string]any{"id": "essai-q", "author": "essai", "session": "essai", "sessionId": "abcd1234", "kind": "question", "title": "Quel nom ?", "context": "a ou b", "where": "claude attach abcd1234", "priority": 2.0, "open": true, "createdAt": at, "updatedAt": at,
				"item": "debut-carte", "replies": []any{
					map[string]any{"pos": 0.0, "at": at, "text": "a", "forwardedAt": "2026-12-04T08:01:00Z"},
					map[string]any{"pos": 1.0, "at": "2026-12-04T08:02:00Z", "text": "b\nc"}}},
			map[string]any{"id": "essai-libre", "author": "chef", "session": "essai", "kind": "decision", "title": "Sans priorité", "open": true, "createdAt": at},
		},
		"sessions":  []any{map[string]any{"name": "essai", "sessionId": "abcd1234", "repo": "depot", "worktree": "/tmp/arbre", "pr": "https://example.test/pr/1", "state": "run", "role": "worker", "label": "travaille", "now": "écrit les tests", "item": "debut-carte", "updatedAt": at}},
		"resources": []any{map[string]any{"id": "banc", "name": "banc d'essai", "holder": "essai", "queue": []any{"autre", "troisième"}, "note": "libre à midi", "updatedAt": at}},
		"notes":     []any{map[string]any{"id": "note", "title": "Montage", "text": "/mnt/x", "updatedAt": at}},
		"done":      []any{map[string]any{"id": "fait", "title": "Livré", "text": "v0.1", "at": at, "updatedAt": at}},
		"rules":     []any{map[string]any{"id": "regle", "title": "Squash", "text": "toujours", "given": "le 01/12", "updatedAt": at}},
		"projects": []any{
			map[string]any{"id": "vue-web", "title": "Vue web", "repo": "claude-chef-ui", "phase": "Phase 2", "updatedAt": at,
				"progress": map[string]any{"done": 0.0, "total": 0.0}},
			map[string]any{"id": "debut", "title": "Pas commencé", "progress": map[string]any{"done": 0.0, "total": 2.0}},
		},
		// Une carte écartée est cachée : le serveur ne l'envoie pas.
		"items": []any{
			map[string]any{"id": "debut-carte", "project": "debut", "title": "Une carte", "text": "le détail", "state": "build", "rank": 2.0, "assignee": "essai", "assigneeId": "abcd1234",
				"prs": []any{"https://example.test/pr/1", "https://example.test/pr/2"}, "note": "à essayer sur la page",
				"waiting": "un retour de Gabriel", "due": "2026-12-07", "createdAt": at, "stateAt": at, "updatedAt": at,
				"status": "Relecture en cours\nreste un test", "statusAt": at, "statusBy": "essai", "waitingAt": "2026-12-04T08:01:00Z", "newAt": "2026-12-04T08:01:00Z", "readAt": "2026-12-04T07:00:00Z", "morePrs": true, "requested": "demandée dans le chat", "createdBy": "chef",
				"noteBy": "chef", "noteAt": at, "noteSendback": true},
			map[string]any{"id": "debut-vide", "project": "debut", "title": "Sans rien", "state": "validate", "rank": 0.0, "prs": []any{}},
		},
		"frictions":   []any{map[string]any{"id": "fr", "at": at, "author": "essai", "text": "Le hook relance tout", "createdAt": at, "updatedAt": at}},
		"gestures":    []any{},
		"blockers":    []any{},
		"wakeQuietMs": float64(board.WakeQuiet.Milliseconds()),
		"chef": map[string]any{"word": "Bonjour", "wordAt": at, "checkedAt": at, "chefSessionId": "ffff0000", "reminders": "18 h : relance", "updatedAt": at,
			"sessionLimit": 3.0, "sessionsActive": []any{"essai"}},
	}
	for k, w := range want {
		if !reflect.DeepEqual(got[k], w) {
			t.Errorf("%s =\n%#v\nattendu\n%#v", k, got[k], w)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("champ inattendu %q", k)
		}
	}
}

func TestBoardJSONEmptyCollections(t *testing.T) {
	t.Parallel()
	rec := get(t, boardHandler(t, &fakeBoard{}), "/api/board", nil)
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"points", "sessions", "resources", "notes", "done", "rules", "projects", "items", "frictions", "gestures", "blockers"} {
		if l, ok := got[k].([]any); !ok || len(l) != 0 {
			t.Errorf("%s = %#v, attendu une liste vide", k, got[k])
		}
	}
	// Sans ligne chef : seulement la limite par défaut et aucune session comptée.
	if c, ok := got["chef"].(map[string]any); !ok || !reflect.DeepEqual(c, map[string]any{"sessionLimit": 3.0, "sessionsActive": []any{}}) {
		t.Errorf("chef = %#v, attendu la limite par défaut seule", got["chef"])
	}
}

// La page ne code pas la durée du calme : elle la lit du serveur, qui la tient de `wait board`.
func TestBoardJSONWakeQuiet(t *testing.T) {
	t.Parallel()
	rec := get(t, boardHandler(t, &fakeBoard{}), "/api/board", nil)
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["wakeQuietMs"] != float64(board.WakeQuiet.Milliseconds()) {
		t.Errorf("wakeQuietMs = %#v, attendu %d", got["wakeQuietMs"], board.WakeQuiet.Milliseconds())
	}
}

func TestBoardJSONPause(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.FixedZone("Paris", 3600))
	snap := board.Snapshot{Chef: board.ChefMeta{Pause: board.PauseFull, PauseAt: at}}
	rec := get(t, boardHandler(t, &fakeBoard{snap: snap}), "/api/board", nil)
	var got struct{ Chef map[string]any }
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"pause": "full", "pauseAt": "2026-12-04T08:00:00Z", "sessionLimit": 3.0, "sessionsActive": []any{}}
	if !reflect.DeepEqual(got.Chef, want) {
		t.Errorf("chef = %#v, want %#v", got.Chef, want)
	}
}

func TestBoardJSONListeningAt(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 6, 10, 30, 0, 0, time.FixedZone("Paris", 3600))
	snap := board.Snapshot{Chef: board.ChefMeta{ListeningAt: at}}
	rec := get(t, boardHandler(t, &fakeBoard{snap: snap}), "/api/board", nil)
	var got struct{ Chef map[string]any }
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"listeningAt": "2026-12-06T09:30:00Z", "sessionLimit": 3.0, "sessionsActive": []any{}}
	if !reflect.DeepEqual(got.Chef, want) {
		t.Errorf("chef = %#v, want %#v", got.Chef, want)
	}
}

func TestBoardJSONGestures(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	handled := func(ago time.Duration) time.Time { return now.Add(-ago) }
	snap := board.Snapshot{
		Gestures: []board.Gesture{
			{ID: 1, At: now.Add(-3 * time.Hour), Kind: board.GestureValidate, Item: "a", HandledAt: handled(61 * time.Minute)},
			{ID: 2, At: now.Add(-2 * time.Hour), Kind: board.GestureSendback, Item: "b", Note: "refais", HandledAt: handled(59 * time.Minute), Held: true},
			{ID: 3, At: now.Add(-time.Minute), Kind: board.GesturePause, PauseFrom: board.PauseNone, PauseTo: board.PauseFull},
		},
		Chef: board.ChefMeta{
			PageWriteAt: now.Add(-30 * time.Second), GesturesListeningAt: now.Add(-10 * time.Second),
			GesturesListeningSince: now.Add(-time.Hour), HandlingAt: now.Add(-20 * time.Second),
			HandlingUpto: 3, HandlingRepliesUpto: now.Add(-5 * time.Minute),
		},
	}
	raw, err := json.Marshal(toBoardJSON(snap, nil, now))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Gestures []map[string]any
		Chef     map[string]any
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	wantGestures := []map[string]any{
		{"id": 2.0, "at": "2026-12-06T10:00:00Z", "kind": "sendback", "item": "b", "note": "refais", "handledAt": "2026-12-06T11:01:00Z", "held": true},
		{"id": 3.0, "at": "2026-12-06T11:59:00Z", "kind": "pause", "pauseTo": "full"},
	}
	if !reflect.DeepEqual(got.Gestures, wantGestures) {
		t.Errorf("gestures = %#v, want %#v", got.Gestures, wantGestures)
	}
	wantChef := map[string]any{
		"pageWriteAt": "2026-12-06T11:59:30Z", "gesturesListeningAt": "2026-12-06T11:59:50Z",
		"gesturesListeningSince": "2026-12-06T11:00:00Z", "handlingAt": "2026-12-06T11:59:40Z",
		"handlingUpto": 3.0, "handlingRepliesUpto": "2026-12-06T11:55:00Z",
		"sessionLimit": 3.0, "sessionsActive": []any{},
	}
	if !reflect.DeepEqual(got.Chef, wantChef) {
		t.Errorf("chef = %#v, want %#v", got.Chef, wantChef)
	}
}

// Un renvoi retenu est traité dès sa retenue, mais la page doit le dire « retenu » jusqu'au
// gesture release : il ne sort pas du JSON avec la fenêtre d'une heure.
func TestBoardJSONKeepsHeldGestures(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	snap := board.Snapshot{Gestures: []board.Gesture{
		{ID: 1, At: now.Add(-3 * time.Hour), Kind: board.GestureSendback, Item: "a", Note: "refais", HandledAt: now.Add(-2 * time.Hour), Held: true},
		{ID: 2, At: now.Add(-3 * time.Hour), Kind: board.GestureSendback, Item: "b", Note: "refais", HandledAt: now.Add(-2 * time.Hour)},
	}}
	got := toBoardJSON(snap, nil, now).Gestures
	if len(got) != 1 || got[0].ID != 1 || !got[0].Held {
		t.Errorf("gestures = %#v, attendu le seul renvoi retenu", got)
	}
}

func TestBoardJSONGesturePauseFrom(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	snap := board.Snapshot{Gestures: []board.Gesture{{ID: 1, At: now, Kind: board.GesturePause, PauseFrom: board.PauseStart, PauseTo: board.PauseNone}}}
	raw, _ := json.Marshal(toBoardJSON(snap, nil, now))
	var got struct{ Gestures []map[string]any }
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if g := got.Gestures[0]; g["pauseFrom"] != "start" || g["pauseTo"] != nil {
		t.Errorf("gesture = %#v", g)
	}
}

func TestBoardError(t *testing.T) {
	t.Parallel()
	rec := get(t, boardHandler(t, &fakeBoard{err: errors.New("base absente : lance chef-board")}), "/api/board", nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("code %d, attendu 502", rec.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["error"] != "base absente : lance chef-board" {
		t.Errorf("error = %q", got["error"])
	}
}

func TestBroadcasterKeepsLatest(t *testing.T) {
	t.Parallel()
	b := newBroadcaster()
	ch, unsubscribe := b.subscribe()
	defer unsubscribe()
	for _, data := range []string{"un", "deux", "trois"} {
		b.publish(boardEvent{name: "board", data: []byte(data)})
	}
	select {
	case ev := <-ch:
		if string(ev.data) != "trois" {
			t.Errorf("reçu %q, attendu la dernière publication", ev.data)
		}
	case <-time.After(time.Second):
		t.Fatal("rien reçu")
	}
	select {
	case ev := <-ch:
		t.Errorf("reçu en plus %q", ev.data)
	default:
	}

	late, unsubscribeLate := b.subscribe()
	defer unsubscribeLate()
	if ev := <-late; string(ev.data) != "trois" {
		t.Errorf("un abonné tardif reçoit %q, attendu le dernier état", ev.data)
	}
}

func TestBoardStreamSendsInitialAndChanges(t *testing.T) {
	t.Parallel()
	src := &fakeBoard{
		snap:     board.Snapshot{Notes: []board.Note{{ID: "n1", Title: "Première"}}},
		watching: make(chan func(), 1),
	}
	srv := httptest.NewServer(boardHandler(t, src))
	defer srv.Close()
	var changed func()
	select {
	case changed = <-src.watching:
	case <-time.After(2 * time.Second):
		t.Fatal("Watch jamais appelé")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/board/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type %q", ct)
	}
	r := bufio.NewReader(resp.Body)
	next := func() string {
		t.Helper()
		var block string
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				t.Fatalf("flux coupé : %v (reçu %q)", err, block)
			}
			if line == "\n" {
				// Les contradictions ont leur propre test : ce bloc-ci ne les suit pas.
				if strings.HasPrefix(block, "event: contradictions\n") {
					block = ""
					continue
				}
				return block
			}
			block += line
		}
	}

	if b := next(); b != ": ouvert\n" {
		t.Fatalf("premier bloc %q, attendu le commentaire d'ouverture", b)
	}
	if b := next(); !strings.HasPrefix(b, "event: board\ndata: ") || !strings.Contains(b, `"Première"`) {
		t.Fatalf("bloc %q, attendu le tableau", b)
	}

	src.set(board.Snapshot{}, errors.New("base illisible : essai"))
	changed()
	if b := next(); b != "event: error\n"+`data: {"error":"base illisible : essai"}`+"\n" {
		t.Fatalf("bloc %q, attendu l'erreur", b)
	}

	src.set(board.Snapshot{Notes: []board.Note{{ID: "n2", Title: "Seconde"}}}, nil)
	changed()
	if b := next(); !strings.HasPrefix(b, "event: board\ndata: ") || !strings.Contains(b, `"Seconde"`) {
		t.Fatalf("bloc %q, attendu le nouveau tableau", b)
	}
}

func TestBoardRoutesAbsentWithoutSource(t *testing.T) {
	t.Parallel()
	h := running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Backlog: 300})
	for _, target := range []string{"/api/board", "/api/board/stream"} {
		if rec := get(t, h, target, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s : code %d, attendu 404", target, rec.Code)
		}
	}
}

func TestFontsServed(t *testing.T) {
	t.Parallel()
	h := running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Backlog: 300})
	for target, ct := range map[string]string{
		"/fonts/inter.woff2":                "font/woff2",
		"/fonts/LICENSE.txt":                "text/plain; charset=utf-8",
		"/vendor/xterm-5.5.0.js":            "text/javascript; charset=utf-8",
		"/vendor/xterm-addon-fit-0.10.0.js": "text/javascript; charset=utf-8",
		"/vendor/xterm-5.5.0.css":           "text/css; charset=utf-8",
		"/vendor/xterm-LICENSE.txt":         "text/plain; charset=utf-8",
	} {
		rec := get(t, h, target, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s : code %d", target, rec.Code)
			continue
		}
		if got := rec.Header().Get("Content-Type"); got != ct {
			t.Errorf("%s : Content-Type %q, attendu %q", target, got, ct)
		}
		if got := rec.Header().Get("Cache-Control"); got != "public, max-age=86400" {
			t.Errorf("%s : Cache-Control %q", target, got)
		}
		if rec.Body.Len() == 0 {
			t.Errorf("%s : corps vide", target)
		}
	}
}

func TestBoardJSONBlockers(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	at := func(ago time.Duration) time.Time { return now.Add(-ago) }
	snap := board.Snapshot{
		Blockers: []board.Blocker{
			{ID: 1, Rule: board.BlockerUnattended, Subject: "a", Item: "a", Situation: board.SituationStopped, StartedAt: at(10 * time.Minute),
				NotifiedAt: at(5 * time.Minute), Note: "je m'en occupe"},
			{ID: 2, Rule: board.BlockerPointUntriaged, Subject: "p", Situation: board.SituationUntriaged, StartedAt: at(time.Hour),
				EndedAt: at(time.Minute), NotifiedAt: at(40 * time.Minute), HandledAt: at(35 * time.Minute)},
			{ID: 3, Rule: board.BlockerUnattended, Subject: "c", Item: "c", Situation: board.SituationHold, StartedAt: at(3 * time.Hour),
				EndedAt: at(3 * time.Minute)},
		},
		Chef: board.ChefMeta{
			ChefIdleSince: at(time.Hour), BlockersCheckedAt: at(5 * time.Second), BlockersListeningAt: at(20 * time.Second),
			BlockersDelay: 10 * time.Second,
		},
	}
	raw, err := json.Marshal(toBoardJSON(snap, nil, now))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Blockers []map[string]any
		Chef     map[string]any
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{
		{"id": 1.0, "rule": "unattended", "subject": "a", "item": "a", "situation": board.SituationStopped,
			"startedAt": "2026-12-08T11:50:00Z", "notifiedAt": "2026-12-08T11:55:00Z", "note": "je m'en occupe",
			"dueAt": "2026-12-08T11:50:10Z"},
		{"id": 2.0, "rule": "point-untriaged", "subject": "p", "situation": board.SituationUntriaged,
			"startedAt": "2026-12-08T11:00:00Z", "endedAt": "2026-12-08T11:59:00Z",
			"notifiedAt": "2026-12-08T11:20:00Z", "handledAt": "2026-12-08T11:25:00Z"},
	}
	if !reflect.DeepEqual(got.Blockers, want) {
		t.Errorf("blockers = %#v\nwant %#v", got.Blockers, want)
	}
	for k, v := range map[string]any{
		"chefIdleSince": "2026-12-08T11:00:00Z", "blockersCheckedAt": "2026-12-08T11:59:55Z",
		"blockersListeningAt": "2026-12-08T11:59:40Z", "blockersDelayMs": 10000.0,
	} {
		if got.Chef[k] != v {
			t.Errorf("chef.%s = %v, veut %v", k, got.Chef[k], v)
		}
	}
	if _, ok := got.Chef["chefBusy"]; ok {
		t.Error("chefBusy présent chez un chef au repos")
	}

	snap.Chef.ChefBusy = true
	raw, _ = json.Marshal(toBoardJSON(snap, nil, now))
	got.Blockers, got.Chef = nil, nil
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Blockers[0]["dueAt"]; ok || got.Chef["chefBusy"] != true {
		t.Errorf("chef au travail : dueAt = %v, chefBusy = %v", got.Blockers[0]["dueAt"], got.Chef["chefBusy"])
	}
}
