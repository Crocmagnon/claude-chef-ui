package handover_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/handover"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

var t0 = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// store ne garde que les relèves : le reste de board.Tx n'est jamais appelé.
type store struct {
	hs        []board.Handover
	failedErr error // rendue par HandoversFailedSince
}
type tx struct {
	board.Tx
	s *store
}

func (s *store) Read(context.Context) (board.Snapshot, error) { return board.Snapshot{}, nil }

// Purge : hors de ces tests.
func (*store) Purge(context.Context, time.Time) (board.PurgeCounts, error) {
	return board.PurgeCounts{}, nil
}

func (s *store) Update(_ context.Context, fn func(board.Tx) error) error {
	return fn(tx{s: s})
}
func (t tx) AddHandover(h board.Handover) (board.HandoverID, error) {
	h.ID = board.HandoverID(len(t.s.hs) + 1)
	t.s.hs = append(t.s.hs, h)
	return h.ID, nil
}
func (t tx) Handover(id board.HandoverID) (board.Handover, bool, error) {
	for _, h := range t.s.hs {
		if h.ID == id {
			return h, true, nil
		}
	}
	return board.Handover{}, false, nil
}
func (t tx) AddGesture(board.Gesture) (board.GestureID, error) { return 1, nil }
func (t tx) Chef() (board.ChefMeta, error)                     { return board.ChefMeta{}, nil }
func (t tx) PutChef(board.ChefMeta) error                      { return nil }
func (t tx) PutHandover(h board.Handover) error                { t.s.hs[h.ID-1] = h; return nil }
func (t tx) OpenHandover() (board.Handover, bool, error) {
	for _, h := range t.s.hs {
		if h.State.Open() {
			return h, true, nil
		}
	}
	return board.Handover{}, false, nil
}
func (t tx) LastHandover(st board.HandoverState) (board.Handover, bool, error) {
	for i := len(t.s.hs) - 1; i >= 0; i-- {
		if t.s.hs[i].State == st {
			return t.s.hs[i], true, nil
		}
	}
	return board.Handover{}, false, nil
}
func (t tx) LatestHandoverText() (string, time.Time, bool, error) {
	for i := len(t.s.hs) - 1; i >= 0; i-- {
		if t.s.hs[i].Text != "" {
			return t.s.hs[i].Text, t.s.hs[i].TextAt, true, nil
		}
	}
	return "", time.Time{}, false, nil
}
func (t tx) HandoversFailedSince(since time.Time) (out []board.Handover, _ error) {
	if t.s.failedErr != nil {
		return nil, t.s.failedErr
	}
	for _, h := range t.s.hs {
		if h.State == board.HandoverFailed && !h.UpdatedAt.Before(since) {
			out = append(out, h)
		}
	}
	return out, nil
}
func (t tx) LastLaunchStartedAt() (last time.Time, _ error) {
	for _, h := range t.s.hs {
		if h.LaunchStartedAt.After(last) {
			last = h.LaunchStartedAt
		}
	}
	return last, nil
}

// world : les sessions et ce que Claude a reçu. Stop arrête (Status vide), Remove retire, Launch crée.
type world struct {
	list      []sessions.Session
	calls     []string
	stopErr   error
	removeErr error
	launchErr error
	stopSlow  bool             // Stop réussit, mais la session reste listée vivante
	launchID  sessions.ShortID // "" : rend un id neuf
	noID      bool             // Launch n'a créé aucune session
	next      int
}

func (w *world) List(context.Context) ([]sessions.Session, error) { return slices.Clone(w.list), nil }
func (w *world) Stop(_ context.Context, id sessions.ShortID) error {
	w.calls = append(w.calls, "stop "+string(id))
	if w.stopErr != nil {
		return w.stopErr
	}
	if w.stopSlow {
		return nil
	}
	for i := range w.list {
		if w.list[i].ShortID == id {
			w.list[i].Status = ""
		}
	}
	return nil
}
func (w *world) Remove(_ context.Context, id sessions.ShortID) error {
	w.calls = append(w.calls, "rm "+string(id))
	if w.removeErr != nil {
		return w.removeErr
	}
	w.list = slices.DeleteFunc(w.list, func(s sessions.Session) bool { return s.ShortID == id })
	return nil
}
func (w *world) Launch(context.Context) (sessions.ShortID, error) {
	w.calls = append(w.calls, "launch")
	if w.noID {
		return "", w.launchErr
	}
	id := w.launchID
	if id == "" {
		w.next++
		id = sessions.ShortID(fmt.Sprintf("new%05d", w.next))
		w.list = append(w.list, sessions.Session{ShortID: id, Name: "chef", Kind: "background", Status: "busy"})
	}
	return id, w.launchErr
}

type harness struct {
	t   *testing.T
	st  *store
	svc *board.Service
	w   *world
	now time.Time
	r   *handover.Runner
}

func newHarness(t *testing.T, list ...sessions.Session) *harness {
	h := &harness{t: t, st: &store{}, w: &world{list: list}, now: t0}
	h.svc = board.New(h.st, func() time.Time { return h.now })
	h.r = handover.NewRunner(h.svc, h.w, h.w, handover.Config{}, func() time.Time { return h.now })
	return h
}

func (h *harness) step() {
	h.t.Helper()
	if err := h.r.Step(context.Background()); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) advance(d time.Duration) { h.now = h.now.Add(d) }

func (h *harness) last() board.Handover { return h.st.hs[len(h.st.hs)-1] }

func (h *harness) want(state board.HandoverState) {
	h.t.Helper()
	if got := h.last(); got.State != state {
		h.t.Fatalf("état %s (%s), attendu %s", got.State, got.Reason, state)
	}
}

func (h *harness) wantCalls(calls ...string) {
	h.t.Helper()
	if !slices.Equal(h.w.calls, calls) {
		h.t.Fatalf("appels %v, attendu %v", h.w.calls, calls)
	}
}

func bg(id, name string, status sessions.Status) sessions.Session {
	return sessions.Session{ShortID: sessions.ShortID(id), Name: name, Kind: "background", Status: status}
}

func (h *harness) ready(text string) {
	h.t.Helper()
	if _, err := h.svc.ReadyHandover(context.Background(), board.Chef, text); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) request() {
	h.t.Helper()
	if _, err := h.svc.RequestHandover(context.Background(), board.Gabriel); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) launchDirect(trigger board.HandoverTrigger) {
	h.t.Helper()
	if _, err := h.svc.StartLaunch(context.Background(), board.Gabriel, trigger); err != nil {
		h.t.Fatal(err)
	}
}

func TestRequestedOldLiveWaits(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("old00001", "chef", "busy"))
	h.request()
	h.step()
	h.want(board.HandoverRequested)
	if h.last().OldID != "old00001" {
		t.Fatalf("OldID %q", h.last().OldID)
	}
	h.wantCalls()
}

func TestRequestedNoOldFails(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.request()
	h.step()
	h.want(board.HandoverFailed)
	if h.last().Reason != "chef absent" {
		t.Fatal(h.last().Reason)
	}
}

func TestReadyNoOldLaunches(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.ready("A")
	h.step()
	h.want(board.HandoverLaunching)
	h.wantCalls()
}

func TestReadyIdleStops(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("old00001", "chef", "idle"))
	h.ready("A")
	h.step()
	h.want(board.HandoverStopping)
	h.wantCalls("stop old00001")
}

func TestReadyWaitingStops(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("old00001", "chef", "waiting"))
	h.ready("A")
	h.step()
	h.want(board.HandoverStopping)
	h.wantCalls("stop old00001")
}

func TestReadyBusyTimesOut(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("old00001", "chef", "busy"))
	h.ready("A")
	h.step() // pose OldID
	h.advance(time.Minute)
	h.step()
	h.want(board.HandoverReady)
	h.advance(3 * time.Minute)
	h.step()
	h.want(board.HandoverFailed)
	h.wantCalls()
}

func TestStoppingRepeatsStop(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("old00001", "chef", "busy"))
	h.launchDirect(board.TriggerRestart)
	h.step()
	h.wantCalls("stop old00001")
	h.w.list[0].Status = "busy" // il ne s'est pas arrêté
	h.advance(10 * time.Second)
	h.step()
	h.wantCalls("stop old00001", "stop old00001")
	h.want(board.HandoverStopping)
}

func TestStoppingTimesOut(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("old00001", "chef", "busy"))
	h.launchDirect(board.TriggerRestart)
	h.step()
	h.w.list[0].Status = "busy"
	h.advance(3 * time.Minute)
	h.step()
	h.want(board.HandoverFailed)
}

func TestStoppingOldGoneLaunches(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.launchDirect(board.TriggerRestart)
	h.step()
	h.want(board.HandoverLaunching)
}

func TestLaunchOrder(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("dead0001", "chef", ""))
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.wantCalls("rm dead0001", "launch")
	got := h.last()
	if got.LaunchStartedAt.IsZero() || got.LaunchEndedAt.IsZero() || got.NewID == "" || got.State != board.HandoverLaunching {
		t.Fatalf("%+v", got)
	}
}

func TestLaunchingDone(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.step()
	h.want(board.HandoverDone)
}

func TestLaunchingNotLiveFails(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.w.list[0].Status = ""
	h.advance(time.Minute)
	h.step()
	h.want(board.HandoverLaunching)
	h.advance(2 * time.Minute)
	h.step()
	h.want(board.HandoverFailed)
}

func TestLaunchInterruptedAdoptsLiveChef(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("live0001", "chef", "busy"))
	h.st.hs = []board.Handover{{ID: 1, Trigger: board.TriggerLaunch, State: board.HandoverLaunching, LaunchStartedAt: t0, CreatedAt: t0, UpdatedAt: t0}}
	h.step()
	h.want(board.HandoverDone)
	if h.last().NewID != "live0001" {
		t.Fatalf("NewID %q", h.last().NewID)
	}
	h.wantCalls()
}

func TestLaunchInterruptedWaits(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.st.hs = []board.Handover{{ID: 1, Trigger: board.TriggerLaunch, State: board.HandoverLaunching, LaunchStartedAt: t0, CreatedAt: t0, UpdatedAt: t0}}
	h.advance(4 * time.Minute)
	h.step()
	h.want(board.HandoverLaunching)
	h.advance(2 * time.Minute)
	h.step()
	h.want(board.HandoverFailed)
	h.wantCalls()
}

func TestLaunchGuardIdBecomesNewID(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("born0001", "chef", "busy"))
	h.w.launchID = "born0001" // le garde-fou de Launch rend la session née entre-temps
	h.st.hs = []board.Handover{{ID: 1, Trigger: board.TriggerLaunch, State: board.HandoverLaunching, CreatedAt: t0, UpdatedAt: t0}}
	h.w.list = nil // absente de la liste du pas, présente quand Launch la rend
	h.step()
	h.w.list = []sessions.Session{bg("born0001", "chef", "busy")}
	h.step()
	h.want(board.HandoverDone)
	if h.last().NewID != "born0001" {
		t.Fatalf("NewID %q", h.last().NewID)
	}
}

func TestNoLaunchWhileChefLive(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("live0001", "chef", "busy"))
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.want(board.HandoverFailed)
	if h.last().Reason != "un chef vit encore" {
		t.Fatal(h.last().Reason)
	}
	h.wantCalls()
}

func TestFailedIDStoppedBeforeLaunch(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("fail0001", "chef", "busy"))
	h.st.hs = []board.Handover{{ID: 1, Trigger: board.TriggerLaunch, State: board.HandoverFailed, Reason: "x", NewID: "fail0001",
		LaunchStartedAt: t0.Add(-time.Minute), CreatedAt: t0, UpdatedAt: t0}}
	h.launchDirect(board.TriggerLaunch)
	h.step() // Stop + Remove de l'essai ; la liste relue ne le montre plus
	h.wantCalls("stop fail0001", "rm fail0001", "launch")
}

// TestCleanupThenRemovesDeadChef : l'essai arrêté et retiré est « en cours » pour la suite ; l'ancien
// chef mort, lui, est retiré avant le lancement. Les sessions touchées par le ménage sont toutes en
// cours : la liste lue avant le ménage suffit pour retirer les chefs morts.
func TestCleanupThenRemovesDeadChef(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("fail0001", "chef", "busy"), bg("dead0001", "chef", ""), bg("fail0002", "chef", ""))
	h.st.hs = []board.Handover{
		{ID: 1, Trigger: board.TriggerLaunch, State: board.HandoverFailed, Reason: "x", NewID: "fail0001",
			LaunchStartedAt: t0.Add(-time.Minute), CreatedAt: t0, UpdatedAt: t0},
		{ID: 2, Trigger: board.TriggerLaunch, State: board.HandoverFailed, Reason: "x", NewID: "fail0002",
			LaunchStartedAt: t0.Add(-time.Minute), CreatedAt: t0, UpdatedAt: t0},
	}
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.wantCalls("stop fail0001", "rm fail0001", "rm fail0002", "rm dead0001", "launch")
	h.want(board.HandoverLaunching)
}

// TestStoppedTrialStillListedLiveWaits : un essai arrêté à l'instant mais encore listé vivant fait
// attendre le pas suivant, sans échec ni lancement.
func TestStoppedTrialStillListedLiveWaits(t *testing.T) {
	t.Parallel()
	h := newHarness(t, sessions.Session{ShortID: "fail0001", Name: "chef", Status: "busy"})
	h.w.stopSlow = true
	h.st.hs = []board.Handover{{ID: 1, Trigger: board.TriggerLaunch, State: board.HandoverFailed, Reason: "x", NewID: "fail0001",
		LaunchStartedAt: t0.Add(-time.Minute), CreatedAt: t0, UpdatedAt: t0}}
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.wantCalls("stop fail0001")
	h.want(board.HandoverLaunching)
}

func TestTrialStopRefusedFails(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("fail0001", "chef", "busy"))
	h.w.stopErr = errors.New("stop refusé")
	h.st.hs = []board.Handover{{ID: 1, Trigger: board.TriggerLaunch, State: board.HandoverFailed, Reason: "x", NewID: "fail0001",
		LaunchStartedAt: t0.Add(-time.Minute), CreatedAt: t0, UpdatedAt: t0}}
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.want(board.HandoverFailed)
	if got := h.last().Reason; got != "arrêt de l'essai précédent fail0001 : stop refusé" {
		t.Fatal(got)
	}
}

// TestInterruptedTrialBlocksFiveMinutes : un essai échoué dont le lancement n'a pas de fin notée a
// peut-être créé un chef qu'on ne voit pas encore : il bloque UnknownStartWait.
func TestInterruptedTrialBlocksFiveMinutes(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.st.hs = []board.Handover{{ID: 1, State: board.HandoverFailed, Reason: "x", LaunchStartedAt: t0, CreatedAt: t0, UpdatedAt: t0}}
	h.launchDirect(board.TriggerLaunch)
	h.advance(4 * time.Minute)
	h.step()
	h.wantCalls()
	h.advance(2 * time.Minute)
	h.step()
	h.wantCalls("launch")
}

func TestTrialRemoveRefusedAfterStopFails(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("fail0001", "chef", "busy"))
	h.w.removeErr = errors.New("rm refusé")
	h.st.hs = []board.Handover{{ID: 1, Trigger: board.TriggerLaunch, State: board.HandoverFailed, Reason: "x", NewID: "fail0001",
		LaunchStartedAt: t0.Add(-time.Minute), CreatedAt: t0, UpdatedAt: t0}}
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.wantCalls("stop fail0001", "rm fail0001")
	h.want(board.HandoverFailed)
	if got := h.last().Reason; got != "suppression de l'essai précédent fail0001 : rm refusé" {
		t.Fatal(got)
	}
}

// TestLaunchRefusedWhileTerminalChefLive : un lancement direct ne passe pas par l'ancien chef ;
// c'est ensureNoLiveChef qui refuse un chef vivant dans un terminal.
func TestLaunchRefusedWhileTerminalChefLive(t *testing.T) {
	t.Parallel()
	h := newHarness(t, sessions.Session{ShortID: "term0001", Name: "chef", Status: "busy"})
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.wantCalls()
	h.want(board.HandoverFailed)
	if got := h.last().Reason; got != "un chef tourne dans un terminal : relève impossible depuis la page" {
		t.Fatal(got)
	}
}

func TestFailedHandoversErrorStopsStep(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.launchDirect(board.TriggerLaunch)
	h.st.failedErr = errors.New("base illisible")
	if err := h.r.Step(context.Background()); err == nil || err.Error() != "base illisible" {
		t.Fatalf("Step : %v", err)
	}
	h.wantCalls()
	h.want(board.HandoverLaunching)
}

func TestUnknownFailedIDBlocksFiveMinutes(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.st.hs = []board.Handover{{ID: 1, State: board.HandoverFailed, Reason: "x", NewID: "gone0001", LaunchStartedAt: t0, CreatedAt: t0, UpdatedAt: t0}}
	h.launchDirect(board.TriggerLaunch)
	h.advance(4 * time.Minute)
	h.step()
	h.wantCalls()
	h.advance(2 * time.Minute)
	h.step()
	h.wantCalls("launch")
}

func TestFailedIDOtherNameUntouched(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("oth00001", "autre", "busy"))
	h.st.hs = []board.Handover{{ID: 1, State: board.HandoverFailed, Reason: "x", NewID: "oth00001", LaunchStartedAt: t0, CreatedAt: t0, UpdatedAt: t0}}
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.wantCalls("launch")
}

func TestCleanRefusalFailsWithoutBlocking(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.w.noID, h.w.launchErr = true, errors.New("claude --bg : refusé")
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.want(board.HandoverFailed)
	if h.last().Reason != "claude --bg : refusé" {
		t.Fatal(h.last().Reason)
	}
	h.w.noID, h.w.launchErr = false, nil
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.wantCalls("launch", "launch") // la refusée nette ne bloque pas
}

func TestLaunchNotesIDOnError(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.w.launchErr = errors.New("sortie 1 après création")
	h.launchDirect(board.TriggerLaunch)
	h.step()
	if got := h.last(); got.NewID == "" || got.State != board.HandoverLaunching {
		t.Fatalf("%+v", got)
	}
}

func TestDoneClearsLaunchErrorReason(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.w.launchErr = errors.New("WaitDelay expiré")
	h.launchDirect(board.TriggerLaunch)
	h.step()
	if h.last().Reason == "" {
		t.Fatal("l'erreur de lancement devait être notée")
	}
	h.step()
	h.want(board.HandoverDone)
	if got := h.last().Reason; got != "" {
		t.Fatalf("raison %q sur une relève done", got)
	}
}

func TestRemoveRefusedFails(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("dead0001", "chef", ""))
	h.w.removeErr = errors.New("rm refusé")
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.want(board.HandoverFailed)
	if got := h.last().Reason; got == "" {
		t.Fatal("raison vide")
	}
}

func TestInteractiveChefBlocks(t *testing.T) {
	t.Parallel()
	h := newHarness(t, sessions.Session{ShortID: "term0001", Name: "chef", Kind: "interactive", Status: "busy"})
	h.ready("A")
	h.step()
	h.want(board.HandoverFailed)
	h.wantCalls()
}

func TestTwoLiveChefsFail(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("a0000001", "chef", "idle"), bg("b0000001", "chef", "idle"))
	h.ready("A")
	h.step()
	h.want(board.HandoverFailed)
	h.wantCalls()
}

func TestOnlyNamedSessionsTouched(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("old00001", "chef", "idle"), bg("oth00001", "autre", "idle"), bg("oth00002", "autre", ""))
	h.ready("A")
	h.step()
	h.step() // stopping → launching
	h.step() // lancement
	h.step() // done
	h.want(board.HandoverDone)
	for _, c := range h.w.calls {
		if c == "stop oth00001" || c == "rm oth00002" || c == "rm oth00001" {
			t.Fatalf("session d'un autre nom touchée : %v", h.w.calls)
		}
	}
}

func TestOldIDFromListNotChefMeta(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("other001", "autre", "idle"))
	h.ready("A")
	h.step()
	h.want(board.HandoverLaunching) // aucun chef nommé « chef » : pas d'ancien
	if h.last().OldID != "" {
		t.Fatalf("OldID %q", h.last().OldID)
	}
}

func TestStepIdempotent(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.launchDirect(board.TriggerLaunch)
	h.step()
	h.step()
	h.step()
	n := 0
	for _, c := range h.w.calls {
		if c == "launch" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d lancements : %v", n, h.w.calls)
	}
}

func TestTriggerAutoEndToEnd(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("old00001", "chef", "idle"))
	h.ready("A")
	for range 6 {
		h.step()
	}
	h.want(board.HandoverDone)
	h.wantCalls("stop old00001", "rm old00001", "launch")
}

func TestTriggerPageEndToEnd(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("old00001", "chef", "busy"))
	h.request()
	h.step()
	h.want(board.HandoverRequested)
	h.w.list[0].Status = "idle"
	if _, err := h.svc.ReadyHandover(context.Background(), board.Chef, "A"); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		h.step()
	}
	h.want(board.HandoverDone)
}

func TestTriggerRestartEndToEnd(t *testing.T) {
	t.Parallel()
	h := newHarness(t, bg("old00001", "chef", "idle"))
	h.launchDirect(board.TriggerRestart)
	for range 6 {
		h.step()
	}
	h.want(board.HandoverDone)
	h.wantCalls("stop old00001", "rm old00001", "launch")
}

func TestTriggerLaunchEndToEnd(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.launchDirect(board.TriggerLaunch)
	for range 4 {
		h.step()
	}
	h.want(board.HandoverDone)
	h.wantCalls("launch")
}
