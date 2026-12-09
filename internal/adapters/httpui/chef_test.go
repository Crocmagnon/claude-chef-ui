package httpui

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

type fakeControl struct {
	mu       sync.Mutex
	requests []string
	reqErr   error
	starts   []board.HandoverTrigger
	startAs  []string
	startEr  error
	open     *board.Handover
	last     *board.Handover
	done     *board.Handover
	failed   []board.Handover
}

func (f *fakeControl) RequestHandover(_ context.Context, as string) (board.HandoverID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, as)
	return 1, f.reqErr
}

func (f *fakeControl) StartLaunch(_ context.Context, as string, tr board.HandoverTrigger) (board.HandoverID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts, f.startAs = append(f.starts, tr), append(f.startAs, as)
	return 1, f.startEr
}

func (f *fakeControl) CurrentHandover(_ context.Context, recentDone time.Duration) (*board.Handover, error) {
	return board.CurrentHandover(f.open, f.last, time.Now(), recentDone), nil
}

func (f *fakeControl) LastDoneHandover(context.Context) (*board.Handover, error) { return f.done, nil }

func (f *fakeControl) FailedHandoversSince(context.Context, time.Time) ([]board.Handover, error) {
	return f.failed, nil
}

// chefHandler : un serveur dont la porte pose l'authentification a.
func chefHandler(t *testing.T, ctl *fakeControl, list []sessions.Session, a termAuth) http.Handler {
	t.Helper()
	protect := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(withTermAuth(r.Context(), a)))
		})
	}
	return running(t, Deps{
		Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: &fakeBoard{}, Items: &fakeItems{}, Backlog: 300,
		Chef: &ChefConfig{Name: "chef", Lister: &fakeLister{sessions: list}, Control: ctl}, Protect: protect,
	})
}

func localBasic() termAuth { return termAuth{method: "basic", user: "gabriel", now: time.Now} }

func chefSession(id string, kind sessions.SessionKind, status sessions.Status) sessions.Session {
	return sessions.Session{ShortID: sessions.ShortID(id), Name: "chef", Kind: kind, Status: status}
}

func TestLaunchRequiresFreshAuth(t *testing.T) {
	t.Parallel()
	ctl := &fakeControl{}
	now := time.Now().Truncate(time.Second)
	w := post(t, chefHandler(t, ctl, nil, oidcAuth(now, 13*time.Hour)), "/api/chef/launch", `{}`, nil)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"reauth":true`) || len(ctl.starts) != 0 {
		t.Fatalf("%d %s, lancements %v", w.Code, w.Body.String(), ctl.starts)
	}
}

func TestLaunchAuthAtZeroReauth(t *testing.T) {
	t.Parallel()
	ctl := &fakeControl{}
	a := termAuth{method: "oidc", user: "gabriel", now: time.Now}
	w := post(t, chefHandler(t, ctl, nil, a), "/api/chef/launch", `{}`, nil)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"reauth":true`) || len(ctl.starts) != 0 {
		t.Fatalf("%d %s, lancements %v", w.Code, w.Body.String(), ctl.starts)
	}
}

func TestLaunchCreatesHandover(t *testing.T) {
	t.Parallel()
	ctl := &fakeControl{}
	// Un autre nom, un chef arrêté : ne bloquent pas.
	list := []sessions.Session{{ShortID: "aa", Name: "autre", Kind: "background", Status: "busy"}, chefSession("bb", "background", "")}
	w := post(t, chefHandler(t, ctl, list, localBasic()), "/api/chef/launch", `{}`, nil)
	if w.Code != http.StatusNoContent || len(ctl.starts) != 1 || ctl.starts[0] != board.TriggerLaunch || ctl.startAs[0] != board.Gabriel {
		t.Fatalf("%d %s, lancements %v par %v", w.Code, w.Body.String(), ctl.starts, ctl.startAs)
	}
}

func TestLaunchRefusedWhenChefLive(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		kind sessions.SessionKind
		want string
	}{
		{"en arrière-plan", "background", "un chef vit déjà (bb)"},
		{"interactif", "interactive", "un chef tourne dans un terminal"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctl := &fakeControl{}
			w := post(t, chefHandler(t, ctl, []sessions.Session{chefSession("bb", c.kind, "idle")}, localBasic()), "/api/chef/launch", `{}`, nil)
			if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), c.want) || len(ctl.starts) != 0 {
				t.Fatalf("%d %s, lancements %v", w.Code, w.Body.String(), ctl.starts)
			}
		})
	}
}

func TestLaunchAllowedWhenLiveChefIsLateStartOfFailedHandover(t *testing.T) {
	t.Parallel()
	ctl := &fakeControl{failed: []board.Handover{{ID: 3, State: board.HandoverFailed, NewID: "bb"}}}
	w := post(t, chefHandler(t, ctl, []sessions.Session{chefSession("bb", "background", "idle")}, localBasic()), "/api/chef/launch", `{}`, nil)
	if w.Code != http.StatusNoContent || len(ctl.starts) != 1 {
		t.Fatalf("%d %s, lancements %v", w.Code, w.Body.String(), ctl.starts)
	}
}

func TestLaunchRefusedWhileLaunching(t *testing.T) {
	t.Parallel()
	// Le domaine refuse une relève en stopping/launching (ErrConflict) : 409, pas 500.
	ctl := &fakeControl{startEr: board.ErrConflict}
	w := post(t, chefHandler(t, ctl, nil, localBasic()), "/api/chef/launch", `{}`, nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestLaunchNotRoutedWithoutChefConfig(t *testing.T) {
	t.Parallel()
	w := post(t, itemsHandler(t, &fakeItems{}), "/api/chef/launch", `{}`, nil)
	if w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("%d", w.Code)
	}
}

func snapshotOf(t *testing.T, ctl *fakeControl) boardJSON {
	t.Helper()
	b := &fakeBoard{}
	h := running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: b, Backlog: 300,
		Chef: &ChefConfig{Name: "chef", Lister: &fakeLister{}, Control: ctl}})
	w := get(t, h, "/api/board", nil)
	var out boardJSON
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v : %s", err, w.Body.String())
	}
	return out
}

func TestSnapshotHasHandover(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	ctl := &fakeControl{
		open: &board.Handover{ID: 7, Trigger: board.TriggerLaunch, State: board.HandoverLaunching, OldID: "aa", UpdatedAt: at, CreatedAt: at},
		done: &board.Handover{ID: 6, State: board.HandoverDone, Text: "## Passation\nfaire X", TextAt: at, Stale: true},
	}
	out := snapshotOf(t, ctl)
	h := out.Handover
	if h == nil || h.Name != "chef" || h.Current == nil || h.Current.ID != 7 || h.Current.State != "launching" || h.Current.OldID != "aa" ||
		h.LastPassation == nil || h.LastPassation.Text != "## Passation\nfaire X" || !h.LastPassation.Stale || h.RequestTimeoutMs != 600000 {
		t.Fatalf("%+v", out.Handover)
	}
}

// Le flux porte la relève comme /api/board : la page la lit de l'un ou de l'autre.
func TestBoardStreamHasHandover(t *testing.T) {
	t.Parallel()
	ctl := &fakeControl{open: &board.Handover{ID: 7, Trigger: board.TriggerLaunch, State: board.HandoverLaunching, UpdatedAt: time.Now()}}
	h := running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: &fakeBoard{}, Backlog: 300,
		Chef: &ChefConfig{Name: "chef", Lister: &fakeLister{}, Control: ctl}})
	srv := httptest.NewServer(h)
	defer srv.Close()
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
	r := bufio.NewReader(resp.Body)
	for inBoard := false; ; {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("flux coupé avant le tableau : %v", err)
		}
		if inBoard {
			if !strings.Contains(line, `"handover":{"name":"chef","current":{"id":7,`) {
				t.Fatalf("tableau sans la relève : %s", line)
			}
			return
		}
		inBoard = line == "event: board\n"
	}
}

func TestSnapshotHandoverClosedRules(t *testing.T) {
	t.Parallel()
	recent := time.Now().Add(-10 * time.Minute)
	old := time.Now().Add(-3 * time.Hour)
	for _, c := range []struct {
		name string
		last *board.Handover
		want bool
	}{
		{"done récente", &board.Handover{ID: 1, Trigger: board.TriggerLaunch, State: board.HandoverDone, UpdatedAt: recent}, true},
		{"done d'il y a 3 h", &board.Handover{ID: 1, Trigger: board.TriggerLaunch, State: board.HandoverDone, UpdatedAt: old}, false},
		{"failed ancienne : reste jusqu'à la suivante", &board.Handover{ID: 1, Trigger: board.TriggerLaunch, State: board.HandoverFailed, Reason: "x", UpdatedAt: old}, true},
		{"reprise unique", &board.Handover{ID: 1, Trigger: board.TriggerSeed, State: board.HandoverDone, UpdatedAt: recent}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out := snapshotOf(t, &fakeControl{last: c.last})
			if out.Handover == nil || (out.Handover.Current != nil) != c.want {
				t.Fatalf("%+v", out.Handover)
			}
		})
	}
}

func TestSnapshotWithoutChefConfigHasNoHandover(t *testing.T) {
	t.Parallel()
	h := running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: &fakeBoard{}, Backlog: 300})
	if w := get(t, h, "/api/board", nil); strings.Contains(w.Body.String(), `"handover"`) {
		t.Fatal(w.Body.String())
	}
}

func TestLaunchWithoutDatableAuthRefusedWithoutReauth(t *testing.T) {
	t.Parallel()
	ctl := &fakeControl{}
	// Sans Protect, comme sans OIDC pour une requête distante : aucune authentification datée.
	h := running(t, Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: &fakeBoard{}, Items: &fakeItems{}, Backlog: 300,
		Chef: &ChefConfig{Name: "chef", Lister: &fakeLister{}, Control: ctl}})
	w := post(t, h, "/api/chef/launch", `{}`, nil)
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "reauth") || !strings.Contains(w.Body.String(), "machine locale") || len(ctl.starts) != 0 {
		t.Fatalf("%d %s, lancements %v", w.Code, w.Body.String(), ctl.starts)
	}
}

func TestHandoverRouteFreshAuth(t *testing.T) {
	t.Parallel()
	ctl := &fakeControl{}
	now := time.Now().Truncate(time.Second)
	if w := post(t, chefHandler(t, ctl, nil, oidcAuth(now, 13*time.Hour)), "/api/chef/handover", `{}`, nil); w.Code != http.StatusForbidden || len(ctl.requests) != 0 {
		t.Fatalf("%d %s, demandes %v", w.Code, w.Body.String(), ctl.requests)
	}
	w := post(t, chefHandler(t, ctl, nil, localBasic()), "/api/chef/handover", `{}`, nil)
	if w.Code != http.StatusNoContent || len(ctl.requests) != 1 || ctl.requests[0] != board.Gabriel {
		t.Fatalf("%d %s, demandes %v", w.Code, w.Body.String(), ctl.requests)
	}
}

func TestHandoverRouteConflict(t *testing.T) {
	t.Parallel()
	ctl := &fakeControl{reqErr: board.ErrConflict}
	if w := post(t, chefHandler(t, ctl, nil, localBasic()), "/api/chef/handover", `{}`, nil); w.Code != http.StatusConflict {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestRestartRouteFreshAuth(t *testing.T) {
	t.Parallel()
	ctl := &fakeControl{}
	now := time.Now().Truncate(time.Second)
	w := post(t, chefHandler(t, ctl, nil, oidcAuth(now, 13*time.Hour)), "/api/chef/restart", `{}`, nil)
	if w.Code != http.StatusForbidden || len(ctl.starts) != 0 {
		t.Fatalf("%d %s, lancements %v", w.Code, w.Body.String(), ctl.starts)
	}
}

func TestRestartRouteCooldown(t *testing.T) {
	t.Parallel()
	ctl := &fakeControl{}
	w := post(t, chefHandler(t, ctl, nil, localBasic()), "/api/chef/restart", `{}`, nil)
	if w.Code != http.StatusNoContent || len(ctl.starts) != 1 || ctl.starts[0] != board.TriggerRestart {
		t.Fatalf("%d %s, lancements %v", w.Code, w.Body.String(), ctl.starts)
	}
	ctl.startEr = board.ErrConflict
	if w := post(t, chefHandler(t, ctl, nil, localBasic()), "/api/chef/restart", `{}`, nil); w.Code != http.StatusConflict {
		t.Fatalf("garde anti-boucle : %d %s", w.Code, w.Body.String())
	}
}
