package httpui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/usage"
)

const validID = "0b6a3a52-1f2e-4c3d-9a8b-7c6d5e4f3a2b"

type fakeLister struct {
	sessions []sessions.Session
	err      error
}

func (f *fakeLister) List(context.Context) ([]sessions.Session, error) {
	return f.sessions, f.err
}

type fakeTranscripts struct {
	events []sessions.Event
	err    error
	block  bool
	// release, s'il est non nul, retient Follow jusqu'à sa fermeture.
	release chan struct{}

	mu   sync.Mutex
	opts []sessions.FollowOptions
}

func (f *fakeTranscripts) Follow(ctx context.Context, _ sessions.SessionID, opt sessions.FollowOptions, emit func(sessions.Event) error) error {
	f.mu.Lock()
	f.opts = append(f.opts, opt)
	f.mu.Unlock()
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			return nil
		}
	}
	if f.err != nil {
		return f.err
	}
	for _, ev := range f.events {
		if err := emit(ev); err != nil {
			return err
		}
	}
	if f.block {
		<-ctx.Done()
	}
	return nil
}

func (f *fakeTranscripts) lastOpts(t *testing.T) sessions.FollowOptions {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.opts) == 0 {
		t.Fatal("Follow jamais appelé")
	}
	return f.opts[len(f.opts)-1]
}

// running rend le gestionnaire de d, ses tâches de fond lancées ; la fin du test les arrête et
// attend qu'elles aient rendu la main.
func running(t *testing.T, d Deps) *Handler {
	t.Helper()
	h := New(d)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Run(t.Context())
	}()
	t.Cleanup(func() {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("Run ne rend pas la main après la fin du test")
		}
	})
	return h
}

func get(t *testing.T, h http.Handler, target string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = "localhost:8743"
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSessionsJSON(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	l := &fakeLister{sessions: []sessions.Session{
		{ID: "11111111-1111-1111-1111-111111111111", ShortID: "aaaaaaaa", Name: "finie", Cwd: "/home/u/a", Kind: "background", State: "done", StartedAt: t0.Add(time.Hour)},
		{ID: "22222222-2222-2222-2222-222222222222", ShortID: "bbbbbbbb", Name: "vivante", Cwd: "/home/u/b", Kind: "background", State: "working", Status: "waiting", WaitingFor: "permission", StartedAt: t0},
	}}
	rec := get(t, running(t, Deps{Lister: l, Transcripts: &fakeTranscripts{}, Backlog: 300}), "/api/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type %q", ct)
	}
	var body struct {
		Sessions []map[string]any `json:"sessions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	got := body.Sessions
	want := []map[string]any{
		{"sessionId": "22222222-2222-2222-2222-222222222222", "shortId": "bbbbbbbb", "name": "vivante", "cwd": "/home/u/b", "kind": "background", "state": "working", "status": "waiting", "waitingFor": "permission", "startedAt": "2026-12-04T10:00:00Z", "live": true, "terminal": false, "subagents": []any{}},
		{"sessionId": "11111111-1111-1111-1111-111111111111", "shortId": "aaaaaaaa", "name": "finie", "cwd": "/home/u/a", "kind": "background", "state": "done", "status": "", "waitingFor": "", "startedAt": "2026-12-04T11:00:00Z", "live": false, "terminal": false, "subagents": []any{}},
	}
	if len(got) != len(want) {
		t.Fatalf("%d sessions, attendu %d", len(got), len(want))
	}
	for i := range want {
		for k, v := range want[i] {
			if !reflect.DeepEqual(got[i][k], v) {
				t.Errorf("session %d, %s = %v, attendu %v", i, k, got[i][k], v)
			}
		}
		if len(got[i]) != len(want[i]) {
			t.Errorf("session %d : champs %v", i, got[i])
		}
	}
}

type fakeSubagents struct {
	running map[sessions.SessionID][]sessions.Subagent
	err     error

	mu    sync.Mutex
	calls []sessions.SessionID
}

func (f *fakeSubagents) Running(ctx context.Context, id sessions.SessionID) ([]sessions.Subagent, error) {
	f.mu.Lock()
	f.calls = append(f.calls, id)
	f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return f.running[id], f.err
}

func sessionsByID(t *testing.T, h http.Handler) map[string]map[string]any {
	t.Helper()
	rec := get(t, h, "/api/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	var body struct {
		Sessions []map[string]any `json:"sessions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, s := range body.Sessions {
		out[s["sessionId"].(string)] = s
	}
	return out
}

// Le champ terminal dit à la page quelles sessions ont un terminal : serveur avec -terminal, session
// d'arrière-plan vivante et dotée d'un id court.
func TestSessionsTerminalField(t *testing.T) {
	ok := sessions.Session{ID: "11111111-1111-1111-1111-111111111111", ShortID: "aaaaaaaa", Kind: "background", Status: "idle"}
	stopped, interactive, noShort, noKind := ok, ok, ok, ok
	stopped.ID, stopped.Status = "22222222-2222-2222-2222-222222222222", ""
	interactive.ID, interactive.Kind = "33333333-3333-3333-3333-333333333333", "interactive"
	noShort.ID, noShort.ShortID = "44444444-4444-4444-4444-444444444444", ""
	noKind.ID, noKind.Kind = "55555555-5555-5555-5555-555555555555", ""
	list := []sessions.Session{ok, stopped, interactive, noShort, noKind}
	want := map[string]bool{string(ok.ID): true}
	for _, c := range []struct {
		name string
		cfg  *TerminalConfig
		want func(id string) bool
	}{
		{"activé", &TerminalConfig{}, func(id string) bool { return want[id] }},
		{"désactivé", nil, func(string) bool { return false }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := running(t, Deps{Lister: &fakeLister{sessions: list}, Transcripts: &fakeTranscripts{}, Terminal: c.cfg})
			var body struct {
				Sessions []struct {
					SessionID string `json:"sessionId"`
					Terminal  bool   `json:"terminal"`
				} `json:"sessions"`
			}
			if err := json.Unmarshal(get(t, h, "/api/sessions", nil).Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if len(body.Sessions) != len(list) {
				t.Fatalf("%d sessions", len(body.Sessions))
			}
			for _, g := range body.Sessions {
				if g.Terminal != c.want(g.SessionID) {
					t.Errorf("%s : terminal = %v", g.SessionID, g.Terminal)
				}
			}
		})
	}
}

func TestSessionsIncludeSubagents(t *testing.T) {
	const live, stopped = sessions.SessionID("22222222-2222-2222-2222-222222222222"), sessions.SessionID("11111111-1111-1111-1111-111111111111")
	t0 := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	l := &fakeLister{sessions: []sessions.Session{
		{ID: live, Status: "busy", StartedAt: t0},
		{ID: stopped, State: "done", StartedAt: t0},
	}}
	sub := &fakeSubagents{running: map[sessions.SessionID][]sessions.Subagent{
		live: {
			{Description: "Deuxième", Type: "general-purpose", StartedAt: t0.Add(2 * time.Minute)},
			{StartedAt: t0.Add(time.Minute), Unknown: true},
		},
		stopped: {{Description: "jamais lu", Type: "Explore", StartedAt: t0}},
	}}

	got := sessionsByID(t, running(t, Deps{Lister: l, Transcripts: &fakeTranscripts{}, Subagents: sub, Backlog: 300}))
	want := []any{
		map[string]any{"description": "", "type": "", "startedAt": "2026-12-04T10:01:00Z", "unknown": true},
		map[string]any{"description": "Deuxième", "type": "general-purpose", "startedAt": "2026-12-04T10:02:00Z", "unknown": false},
	}
	if !reflect.DeepEqual(got[string(live)]["subagents"], want) {
		t.Errorf("vivante : %v, attendu %v", got[string(live)]["subagents"], want)
	}
	if !reflect.DeepEqual(got[string(stopped)]["subagents"], []any{}) {
		t.Errorf("arrêtée : %v, attendu []", got[string(stopped)]["subagents"])
	}
	if !reflect.DeepEqual(sub.calls, []sessions.SessionID{live}) {
		t.Errorf("Running appelé pour %v, attendu seulement la vivante", sub.calls)
	}

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	failing := &fakeSubagents{err: errors.New("disque illisible")}
	h := running(t, Deps{Lister: l, Transcripts: &fakeTranscripts{}, Subagents: failing, Backlog: 300})
	for range 2 {
		got = sessionsByID(t, h)
		if !reflect.DeepEqual(got[string(live)]["subagents"], []any{}) {
			t.Errorf("erreur : %v, attendu []", got[string(live)]["subagents"])
		}
	}
	if n := strings.Count(buf.String(), "disque illisible"); n != 1 {
		t.Errorf("%d avertissements sur deux appels en échec, attendu 1 :\n%s", n, buf.String())
	}
}

func TestSessionsSubagentsClientGoneDoesNotHideNextError(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	l := &fakeLister{sessions: []sessions.Session{{ID: validID, Status: "busy"}}}
	h := running(t, Deps{Lister: l, Transcripts: &fakeTranscripts{}, Subagents: &fakeSubagents{err: errors.New("disque illisible")}, Backlog: 300})

	gone, cancel := context.WithCancel(t.Context())
	cancel()
	req := httptest.NewRequestWithContext(gone, http.MethodGet, "/api/sessions", nil)
	req.Host = "localhost:8743"
	h.ServeHTTP(httptest.NewRecorder(), req)
	sessionsByID(t, h)

	if n := strings.Count(buf.String(), "disque illisible"); n != 1 {
		t.Errorf("%d avertissements, attendu 1 (l'erreur qui suit un client parti) :\n%s", n, buf.String())
	}
}

func TestForeignOriginRefused(t *testing.T) {
	t.Parallel()
	h := running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Backlog: 300})
	for origin, want := range map[string]int{
		"https://evil.example":                http.StatusForbidden,
		"https://evil.example.localhost:8743": http.StatusForbidden,
		"null":                                http.StatusForbidden,
		"https://localhost:8743":              http.StatusOK,
		"https://LOCALHOST:8743":              http.StatusOK,
		"https://localhoſt:8743":              http.StatusForbidden,
		"":                                    http.StatusOK,
	} {
		var header map[string]string
		if origin != "" {
			header = map[string]string{"Origin": origin}
		}
		if rec := get(t, h, "/api/sessions", header); rec.Code != want {
			t.Errorf("Origin %q : code %d, attendu %d", origin, rec.Code, want)
		}
	}
}

func TestOriginComparisonIsASCIIOnly(t *testing.T) {
	t.Parallel()
	h := running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Backlog: 300})
	for origin, want := range map[string]int{
		"https://Kobo.lan:8743": http.StatusOK,
		"https://Kobo.lan:8743": http.StatusForbidden, // signe Kelvin, qui se replie en « k »
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/sessions", nil)
		req.Host = "kobo.lan:8743"
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Origin %q : code %d, attendu %d", origin, rec.Code, want)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()
	want := map[string]string{
		"Content-Security-Policy": "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'",
		"X-Frame-Options":         "DENY",
		"Cache-Control":           "no-store",
		"Referrer-Policy":         "no-referrer",
		"X-Content-Type-Options":  "nosniff",
	}
	h := running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Usage: &fakeUsage{err: usage.ErrNoUsage}, Backlog: 300})
	for _, c := range []struct {
		target string
		header map[string]string
		code   int
	}{
		{"/", nil, http.StatusOK},
		{"/app.js", nil, http.StatusOK},
		{"/return.js", nil, http.StatusOK},
		{"/api/sessions", nil, http.StatusOK},
		{"/api/usage", nil, http.StatusNoContent},
		{"/api/sessions/" + validID + "/transcript", nil, http.StatusOK},
		{"/api/sessions", map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
		{"/api/sessions/nope/transcript", nil, http.StatusBadRequest},
	} {
		target := c.target
		rec := get(t, h, target, c.header)
		if rec.Code != c.code {
			t.Errorf("%s : code %d, attendu %d", target, rec.Code, c.code)
		}
		for k, v := range want {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s : %s = %q, attendu %q", target, k, got, v)
			}
		}
	}
}

// sseBlocks découpe un flux SSE en blocs, sans les commentaires.
func sseBlocks(body string) []string {
	var blocks []string
	for b := range strings.SplitSeq(body, "\n\n") {
		if b != "" && !strings.HasPrefix(b, ":") {
			blocks = append(blocks, b)
		}
	}
	return blocks
}

func TestTranscriptSSE(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	tr := &fakeTranscripts{events: []sessions.Event{
		{Kind: "truncated", Skipped: 12},
		{Kind: "user", At: at, Text: "bonjour\n<b>", Offset: 100},
		{Kind: "assistant", At: at, Text: "salut", Offset: 250},
	}}
	rec := get(t, running(t, Deps{Lister: &fakeLister{}, Transcripts: tr, Backlog: 300}), "/api/sessions/"+validID+"/transcript", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type %q", ct)
	}
	got := sseBlocks(rec.Body.String())
	want := []string{
		`data: {"kind":"truncated","skipped":12}`,
		"id: 100\n" + `data: {"kind":"user","at":"2026-12-04T10:00:00Z","text":"bonjour\n\u003cb\u003e"}`,
		"id: 250\n" + `data: {"kind":"assistant","at":"2026-12-04T10:00:00Z","text":"salut"}`,
	}
	if len(got) != len(want) {
		t.Fatalf("blocs %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("bloc %d = %q, attendu %q", i, got[i], want[i])
		}
	}
}

func TestTranscriptEventJSON(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	tr := &fakeTranscripts{events: []sessions.Event{
		{Kind: "tool", At: at, Tools: []sessions.ToolCall{
			{Name: "Bash", Summary: "Liste", Detail: "ls"},
			{Name: "Read", Summary: "/x", Detail: ""},
		}},
		{Kind: "peer-out", At: at, Peer: "chef", Text: "fait\nsuite", Summary: "PR prête"},
		{Kind: "peer-in", At: at, Peer: "relecture", Handback: true, Text: "rapport", Summary: "rapport", Notes: []string{"cadre", "note"}, Offset: 300},
		{Kind: "peer-in", At: at, Peer: "chef", Text: "bonjour", Summary: "bonjour", Offset: 400},
		{Kind: "model", Model: "claude-opus-5-5", Effort: "high"},
		{Kind: "model", Model: "claude-sonnet-5-5"},
	}}
	got := sseBlocks(get(t, running(t, Deps{Lister: &fakeLister{}, Transcripts: tr, Backlog: 300}), "/api/sessions/"+validID+"/transcript", nil).Body.String())
	want := []string{
		`data: {"kind":"tool","at":"2026-12-04T10:00:00Z","tools":[{"name":"Bash","summary":"Liste","detail":"ls"},{"name":"Read","summary":"/x","detail":""}]}`,
		`data: {"kind":"peer-out","at":"2026-12-04T10:00:00Z","text":"fait\nsuite","peer":"chef","summary":"PR prête"}`,
		"id: 300\n" + `data: {"kind":"peer-in","at":"2026-12-04T10:00:00Z","text":"rapport","peer":"relecture","handback":true,"summary":"rapport","notes":["cadre","note"]}`,
		"id: 400\n" + `data: {"kind":"peer-in","at":"2026-12-04T10:00:00Z","text":"bonjour","peer":"chef","summary":"bonjour"}`,
		`data: {"kind":"model","model":"claude-opus-5-5","effort":"high"}`,
		`data: {"kind":"model","model":"claude-sonnet-5-5"}`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("blocs\n%q\nattendus\n%q", got, want)
	}
}

func TestTranscriptHeadersBeforeEvents(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{block: true}, Backlog: 300}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/sessions/"+validID+"/transcript", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("en-têtes non reçus : %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("code %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type %q", ct)
	}
}

func TestTranscriptOpensWithComment(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	srv := httptest.NewServer(running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{release: release}, Backlog: 300}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/sessions/"+validID+"/transcript", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("en-têtes non reçus : %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	r := bufio.NewReader(resp.Body)
	var got string
	for range 2 {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("commentaire non reçu avant la libération de Follow : %v (reçu %q)", err, got)
		}
		got += line
	}
	close(release)
	if got != ": ouvert\n\n" {
		t.Errorf("début du flux %q", got)
	}
}

func TestTranscriptResumeParams(t *testing.T) {
	t.Parallel()
	cases := []struct {
		query, lastEventID string
		want               int64
	}{
		{"?from=42", "", 42},
		{"", "42", 42},
		{"?from=7", "42", 7},
		{"", "", 0},
	}
	for _, c := range cases {
		tr := &fakeTranscripts{}
		var header map[string]string
		if c.lastEventID != "" {
			header = map[string]string{"Last-Event-ID": c.lastEventID}
		}
		rec := get(t, running(t, Deps{Lister: &fakeLister{}, Transcripts: tr, Backlog: 300}), "/api/sessions/"+validID+"/transcript"+c.query, header)
		if rec.Code != http.StatusOK {
			t.Fatalf("%q/%q : code %d", c.query, c.lastEventID, rec.Code)
		}
		if got := tr.lastOpts(t); got != (sessions.FollowOptions{From: c.want, Backlog: 300}) {
			t.Errorf("%q/%q : %+v", c.query, c.lastEventID, got)
		}
	}
	for _, bad := range []struct{ query, lastEventID string }{
		{"?from=-1", ""}, {"?from=x", ""}, {"", "-1"}, {"", "x"},
	} {
		header := map[string]string{}
		if bad.lastEventID != "" {
			header["Last-Event-ID"] = bad.lastEventID
		}
		rec := get(t, running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Backlog: 300}), "/api/sessions/"+validID+"/transcript"+bad.query, header)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%q/%q : code %d, attendu 400", bad.query, bad.lastEventID, rec.Code)
		}
	}
}

func TestTranscriptBadID(t *testing.T) {
	t.Parallel()
	tr := &fakeTranscripts{}
	for _, target := range []string{"/api/sessions/..%2F..%2Fx/transcript", "/api/sessions/nope/transcript"} {
		if rec := get(t, running(t, Deps{Lister: &fakeLister{}, Transcripts: tr, Backlog: 300}), target, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s : code %d, attendu 400", target, rec.Code)
		}
	}
	if len(tr.opts) != 0 {
		t.Error("Follow appelé avec un identifiant invalide")
	}
}

func TestTranscriptMissing(t *testing.T) {
	t.Parallel()
	rec := get(t, running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{err: sessions.ErrNoTranscript}, Backlog: 300}), "/api/sessions/"+validID+"/transcript", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	got := sseBlocks(rec.Body.String())
	if len(got) != 1 || got[0] != `data: {"kind":"missing"}` {
		t.Errorf("blocs %q", got)
	}
}

func TestPageHasNoUnsafeSinks(t *testing.T) {
	t.Parallel()
	rec := get(t, running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Backlog: 300}), "/", nil)
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	page, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) == 0 {
		t.Fatal("page vide")
	}
	for _, sink := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function"} {
		if strings.Contains(string(page), sink) {
			t.Errorf("la page contient %q", sink)
		}
	}
	if m := regexp.MustCompile(`(?i)(src|href)\s*=\s*["']?\s*https?://`).Find(page); m != nil {
		t.Errorf("ressource externe : %q", m)
	}
}

type fakeUsage struct {
	snap usage.Snapshot
	err  error
}

func (f *fakeUsage) Read(context.Context) (usage.Snapshot, error) { return f.snap, f.err }

func TestUsageNoContent(t *testing.T) {
	t.Parallel()
	rec := get(t, running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Usage: &fakeUsage{err: usage.ErrNoUsage}, Backlog: 300}), "/api/usage", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("code %d", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("corps %q", rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("en-têtes de sécurité absents")
	}
}

func TestUsageJSON(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	u := &fakeUsage{snap: usage.Snapshot{
		FiveHour:  &usage.Window{UsedPercent: 42.5, ResetsAt: t0.Add(2 * time.Hour)},
		WrittenAt: t0,
	}}
	rec := get(t, running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Usage: u, Backlog: 300}), "/api/usage", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"fiveHour":  map[string]any{"usedPercent": 42.5, "resetsAt": "2026-12-04T12:00:00Z"},
		"sevenDay":  nil,
		"writtenAt": "2026-12-04T10:00:00Z",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestUsageReadError(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	rec := get(t, running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Usage: &fakeUsage{err: errors.New("json cassé")}, Backlog: 300}), "/api/usage", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("code %d", rec.Code)
	}
	if !strings.Contains(buf.String(), "json cassé") {
		t.Errorf("erreur non journalisée : %q", buf.String())
	}
}

func TestFavicon(t *testing.T) {
	t.Parallel()
	h := running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Backlog: 300})
	rec := get(t, h, "/favicon.svg", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/svg+xml" {
		t.Errorf("Content-Type %q", ct)
	}
	if !strings.HasPrefix(rec.Body.String(), "<svg ") {
		t.Errorf("pas un SVG : %.40q", rec.Body.String())
	}
	if page := get(t, h, "/", nil).Body.String(); !strings.Contains(page, `<link id="favicon" rel="icon" href="/favicon.svg" type="image/svg+xml">`) {
		t.Error("la page ne déclare pas le favicon")
	}
}

func TestFaviconPointsBadge(t *testing.T) {
	t.Parallel()
	h := running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Backlog: 300})
	plain := get(t, h, "/favicon.svg", nil).Body.String()
	for _, tc := range []struct{ query, label string }{
		{"?n=3", ">3</text>"},
		{"?n=9", ">9</text>"},
		{"?n=12", ">9+</text>"},
	} {
		rec := get(t, h, "/favicon.svg"+tc.query, nil)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/svg+xml" {
			t.Errorf("%s : code %d, Content-Type %q", tc.query, rec.Code, rec.Header().Get("Content-Type"))
		}
		if !strings.Contains(body, tc.label) || !strings.HasSuffix(body, "</svg>") {
			t.Errorf("%s : pastille %q absente ou SVG mal fermé : %s", tc.query, tc.label, body)
		}
	}
	for _, query := range []string{"?n=0", "?n=-2", "?n=abc", "?n="} {
		if body := get(t, h, "/favicon.svg"+query, nil).Body.String(); body != plain {
			t.Errorf("%s : l'icône sans pastille attendue, eu %s", query, body)
		}
	}
}
