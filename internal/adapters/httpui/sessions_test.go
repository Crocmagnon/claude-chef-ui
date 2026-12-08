package httpui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// scriptedLister rend ses résultats l'un après l'autre, puis répète le dernier.
type scriptedLister struct {
	mu      sync.Mutex
	results []listResult
	calls   int
}

type listResult struct {
	sessions []sessions.Session
	err      error
}

func (l *scriptedLister) List(context.Context) ([]sessions.Session, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.results[min(l.calls, len(l.results)-1)]
	l.calls++
	return r.sessions, r.err
}

type servedEntry struct {
	Key       string `json:"key"`
	SessionID string `json:"sessionId"`
	Line      string `json:"line"`
	State     string `json:"state"`
	LineSays  string `json:"lineSays"`
}

type servedBody struct {
	Known      bool             `json:"known"`
	Error      string           `json:"error"`
	StaleSince string           `json:"staleSince"`
	Sessions   []map[string]any `json:"sessions"`
	Chef       *servedEntry     `json:"chef"`
	Live       []servedEntry    `json:"live"`
	Ended      []servedEntry    `json:"ended"`
	Items      map[string]struct {
		Assignee  string   `json:"assignee"`
		Reviewers []string `json:"reviewers"`
	} `json:"items"`
}

func serve(t *testing.T, h http.Handler) (servedBody, map[string]json.RawMessage) {
	t.Helper()
	rec := get(t, h, "/api/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d : %s", rec.Code, rec.Body)
	}
	var b servedBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	return b, raw
}

const (
	uuidA = "aaaaaaaa-1111-4111-8111-111111111111"
	uuidB = "bbbbbbbb-2222-4222-8222-222222222222"
)

func TestSessionsJoined(t *testing.T) {
	t.Parallel()
	l := &fakeLister{sessions: []sessions.Session{
		{ID: uuidB, ShortID: "bbbbbbbb", Name: "b", State: "working", Status: "idle"},
		{ID: uuidA, ShortID: "aaaaaaaa", Name: "a", State: "working", Status: "busy"},
	}}
	src := &fakeBoard{snap: board.Snapshot{
		Sessions: []board.SessionLine{
			{Name: "a", SessionID: "aaaaaaaa", State: "you"},
			{Name: "o", State: "run"},
			{Name: "rev", State: "run", Role: board.RoleReviewer, Item: "c1"},
		},
		Items: []board.Item{
			{ID: "c1", State: board.ItemBuild, Assignee: "a", AssigneeID: "aaaaaaaa"},
			{ID: "c2", State: board.ItemReady},
			{ID: "c3", State: board.ItemDropped, Assignee: "a", AssigneeID: "aaaaaaaa"},
		},
	}}
	body, raw := serve(t, New(t.Context(), Deps{Lister: l, Transcripts: &fakeTranscripts{}, Board: src, Backlog: 300}))
	if _, ok := raw["error"]; ok {
		t.Error("error présent sans panne")
	}
	if _, ok := raw["staleSince"]; ok {
		t.Error("staleSince présent sans panne")
	}
	if !body.Known || body.Chef != nil {
		t.Fatalf("known=%v chef=%v", body.Known, body.Chef)
	}
	if len(body.Sessions) != 2 || body.Sessions[0]["sessionId"] != uuidA {
		t.Fatalf("sessions : %v", body.Sessions)
	}
	wantLive := []servedEntry{
		{Key: uuidA, SessionID: uuidA, Line: "a", State: "run", LineSays: "you"},
		{Key: uuidB, SessionID: uuidB, State: "idle"},
		{Key: "line:o", Line: "o", State: "run"},
		{Key: "line:rev", Line: "rev", State: "run"},
	}
	if !reflect.DeepEqual(body.Live, wantLive) {
		t.Fatalf("live = %+v\nattendu %+v", body.Live, wantLive)
	}
	if len(body.Ended) != 0 {
		t.Errorf("ended = %+v", body.Ended)
	}
	if len(body.Items) != 1 || body.Items["c1"].Assignee != uuidA || !reflect.DeepEqual(body.Items["c1"].Reviewers, []string{"line:rev"}) {
		t.Errorf("items = %+v", body.Items)
	}
	var live []map[string]json.RawMessage
	if err := json.Unmarshal(raw["live"], &live); err != nil {
		t.Fatal(err)
	}
	if _, ok := live[1]["line"]; ok {
		t.Error("line présent sur une entrée sans ligne")
	}
	if string(raw["ended"]) != "[]" || string(raw["items"]) == "null" {
		t.Errorf("ended = %s items = %s : ni null ni absent", raw["ended"], raw["items"])
	}
}

func TestSessionsStaleView(t *testing.T) {
	buf := captureLogs(t)
	first := []sessions.Session{{ID: uuidA, ShortID: "aaaaaaaa", Name: "a", State: "working", Status: "busy"}}
	l := &scriptedLister{results: []listResult{{sessions: first}, {err: errors.New("claude agents a échoué")}}}
	h := New(t.Context(), Deps{Lister: l, Transcripts: &fakeTranscripts{}, Backlog: 300})

	before := time.Now().Truncate(time.Second)
	ok, _ := serve(t, h)
	after := time.Now()
	if !ok.Known || ok.Error != "" {
		t.Fatalf("première réponse : %+v", ok)
	}

	rec1 := get(t, h, "/api/sessions", nil)
	rec2 := get(t, h, "/api/sessions", nil)
	if rec1.Code != http.StatusOK || rec1.Body.String() != rec2.Body.String() {
		t.Fatalf("deux réponses périmées : %d\n%s\n%s", rec1.Code, rec1.Body, rec2.Body)
	}
	var stale servedBody
	if err := json.Unmarshal(rec1.Body.Bytes(), &stale); err != nil {
		t.Fatal(err)
	}
	if !stale.Known || !strings.Contains(stale.Error, "claude agents a échoué") || len(stale.Sessions) != 1 || len(stale.Live) != 1 {
		t.Fatalf("vue périmée : %+v", stale)
	}
	at, err := time.Parse(time.RFC3339, stale.StaleSince)
	if err != nil || at.Before(before) || at.After(after) {
		t.Fatalf("staleSince = %q, attendu entre %v et %v (%v)", stale.StaleSince, before, after, err)
	}
	if n := strings.Count(buf.String(), "vue périmée servie"); n != 1 {
		t.Errorf("%d journaux « vue périmée » pour deux réponses, attendu 1 :\n%s", n, buf.String())
	}

	// Le lister revient : plus d'erreur, et un journal de retour.
	l.mu.Lock()
	l.results = append(l.results, listResult{sessions: first})
	l.calls = len(l.results) - 1
	l.mu.Unlock()
	back, raw := serve(t, h)
	if _, has := raw["error"]; has || back.StaleSince != "" {
		t.Errorf("après retour : %+v", back)
	}
	if !strings.Contains(buf.String(), "de nouveau à jour") {
		t.Errorf("journal de retour absent :\n%s", buf.String())
	}
}

func TestSessionsUnknownView(t *testing.T) {
	captureLogs(t)
	l := &fakeLister{err: errors.New("claude agents a échoué")}
	src := &fakeBoard{snap: board.Snapshot{Sessions: []board.SessionLine{{Name: "w", SessionID: "abcd1234", State: "run"}}}}
	body, raw := serve(t, New(t.Context(), Deps{Lister: l, Transcripts: &fakeTranscripts{}, Board: src, Backlog: 300}))
	if body.Known || !strings.Contains(body.Error, "claude agents a échoué") || string(raw["sessions"]) != "[]" {
		t.Fatalf("vue inconnue : %+v sessions=%s", body, raw["sessions"])
	}
	if _, has := raw["staleSince"]; has {
		t.Error("staleSince sans vue réussie")
	}
	want := []servedEntry{{Key: "line:w", Line: "w", State: "run"}}
	if !reflect.DeepEqual(body.Live, want) {
		t.Errorf("live = %+v, attendu %+v", body.Live, want)
	}
}

func TestSessionsChefName(t *testing.T) {
	t.Parallel()
	l := &fakeLister{sessions: []sessions.Session{
		{ID: uuidA, Name: "pilote", State: "working", Status: "idle"},
		{ID: uuidB, Name: "chef", State: "working", Status: "idle"},
	}}
	for _, tc := range []struct{ chefName, wantChef, wantLive string }{
		{"pilote", uuidA, uuidB},
		{"", uuidB, uuidA},
	} {
		body, _ := serve(t, New(t.Context(), Deps{Lister: l, Transcripts: &fakeTranscripts{}, ChefName: tc.chefName, Backlog: 300}))
		if body.Chef == nil || body.Chef.Key != tc.wantChef || len(body.Live) != 1 || body.Live[0].Key != tc.wantLive {
			t.Errorf("ChefName=%q : chef=%+v live=%+v", tc.chefName, body.Chef, body.Live)
		}
	}
}

func TestSessionsBoardUnreadable(t *testing.T) {
	t.Parallel()
	src := &fakeBoard{err: errors.New("base illisible")}
	rec := get(t, New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: src, Backlog: 300}), "/api/sessions", nil)
	var body struct{ Error string }
	if rec.Code != http.StatusBadGateway || json.Unmarshal(rec.Body.Bytes(), &body) != nil || !strings.Contains(body.Error, "base illisible") {
		t.Fatalf("code %d : %s", rec.Code, rec.Body)
	}
}

// Les contradictions gardent leur propre lecture de claude agents : une vue périmée servie à la page
// ne leur dit rien, une assignée absente d'une vue inconnue n'est pas « arrêtée ».
func TestContradictionsIgnoreStaleView(t *testing.T) {
	captureLogs(t)
	l := &scriptedLister{results: []listResult{{sessions: liveSessions().sessions}, {err: errors.New("panne")}}}
	h := New(t.Context(), Deps{Lister: l, Transcripts: &fakeTranscripts{}, Board: contradictionsBoard(), Backlog: 300,
		ContradictionsEvery: 10 * time.Millisecond})
	if rec := get(t, h, "/api/sessions", nil); rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	next := contraStream(t, h)
	got, ok := next(2 * time.Second)
	if !ok || len(got["arretee"]) != 0 {
		t.Fatalf("contradictions = %v (reçu : %v), attendu aucune « session arrêtée » sur une vue inconnue", got, ok)
	}
}
