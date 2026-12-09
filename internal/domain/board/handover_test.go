package board_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

var ctx = context.Background()

func lastOf(m *memStore, id board.HandoverID) board.Handover {
	for _, h := range m.d.handovers {
		if h.ID == id {
			return h
		}
	}
	return board.Handover{}
}

// finish mène une relève ouverte à done, avec un lancement démarré à at.
func finish(t *testing.T, s *board.Service, id board.HandoverID, at time.Time) {
	t.Helper()
	if err := s.AdvanceHandover(ctx, id, board.HandoverLaunching, board.HandoverPatch{LaunchStartedAt: &at}); err != nil {
		t.Fatal(err)
	}
	if err := s.AdvanceHandover(ctx, id, board.HandoverDone, board.HandoverPatch{}); err != nil {
		t.Fatal(err)
	}
}

func TestRequestHandoverCreatesRequested(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	id2, err := s.RequestHandover(ctx, board.Gabriel)
	if err != nil {
		t.Fatal(err)
	}
	h := lastOf(m, id2)
	if h.State != board.HandoverRequested || h.Trigger != board.TriggerPage || h.CreatedAt.IsZero() {
		t.Fatalf("%+v", h)
	}
	if _, err := s.RequestHandover(ctx, "chef"); !errors.Is(err, board.ErrForbidden) {
		t.Fatalf("got %v, want ErrForbidden", err)
	}
}

func TestRequestHandoverRefusesWhenOpen(t *testing.T) {
	t.Parallel()
	s, _, _ := newService(t)
	if _, err := s.RequestHandover(ctx, board.Gabriel); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RequestHandover(ctx, board.Gabriel); !errors.Is(err, board.ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}
}

func TestRequestHandoverCooldown(t *testing.T) {
	t.Parallel()
	s, _, c := newService(t)
	id, err := s.ReadyHandover(ctx, board.Chef, "A")
	if err != nil {
		t.Fatal(err)
	}
	finish(t, s, id, c.now) // lancement démarré maintenant
	c.now = c.now.Add(4 * time.Minute)
	if _, err := s.RequestHandover(ctx, board.Gabriel); !errors.Is(err, board.ErrConflict) {
		t.Fatalf("à 4 min : got %v, want ErrConflict", err)
	}
	c.now = c.now.Add(2 * time.Minute)
	if _, err := s.RequestHandover(ctx, board.Gabriel); err != nil {
		t.Fatalf("à 6 min : %v", err)
	}
}

func TestReadyEmptyTextRefused(t *testing.T) {
	t.Parallel()
	s, _, _ := newService(t)
	for _, text := range []string{"", "  \n\t"} {
		if _, err := s.ReadyHandover(ctx, board.Chef, text); !errors.Is(err, board.ErrInvalid) {
			t.Fatalf("%q : got %v, want ErrInvalid", text, err)
		}
	}
	if _, err := s.ReadyHandover(ctx, "worker", "x"); !errors.Is(err, board.ErrForbidden) {
		t.Fatalf("got %v, want ErrForbidden", err)
	}
}

func TestReadyFromRequested(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	req, _ := s.RequestHandover(ctx, board.Gabriel)
	got, err := s.ReadyHandover(ctx, board.Chef, "  passation\n")
	if err != nil || got != req {
		t.Fatalf("id %v err %v, want %v", got, err, req)
	}
	h := lastOf(m, got)
	if h.State != board.HandoverReady || h.Text != "  passation\n" || h.TextAt.IsZero() || h.Trigger != board.TriggerPage {
		t.Fatalf("%+v", h)
	}
}

func TestReadyAutoCreates(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	id, err := s.ReadyHandover(ctx, board.Chef, "A")
	if err != nil {
		t.Fatal(err)
	}
	if h := lastOf(m, id); h.State != board.HandoverReady || h.Trigger != board.TriggerAuto || h.Stale {
		t.Fatalf("%+v", h)
	}
}

func TestReadyAfterStoppingRefused(t *testing.T) {
	t.Parallel()
	s, _, _ := newService(t)
	id, _ := s.ReadyHandover(ctx, board.Chef, "A")
	if err := s.AdvanceHandover(ctx, id, board.HandoverStopping, board.HandoverPatch{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadyHandover(ctx, board.Chef, "B"); !errors.Is(err, board.ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}
}

func TestStartLaunchReplacesRequested(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	req, _ := s.RequestHandover(ctx, board.Gabriel)
	id, err := s.StartLaunch(ctx, board.Gabriel, board.TriggerLaunch)
	if err != nil {
		t.Fatal(err)
	}
	if old := lastOf(m, req); old.State != board.HandoverFailed || old.Reason != "remplacée par un lancement direct" {
		t.Fatalf("%+v", old)
	}
	if h := lastOf(m, id); h.State != board.HandoverLaunching || !h.Stale || !h.LaunchStartedAt.IsZero() {
		t.Fatalf("%+v", h)
	}
}

func TestStartLaunchConflictsWhenLaunching(t *testing.T) {
	t.Parallel()
	s, _, _ := newService(t)
	if _, err := s.StartLaunch(ctx, board.Gabriel, board.TriggerLaunch); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartLaunch(ctx, board.Gabriel, board.TriggerLaunch); !errors.Is(err, board.ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}
}

func TestStartLaunchNoCooldown(t *testing.T) {
	t.Parallel()
	s, _, c := newService(t)
	id, _ := s.ReadyHandover(ctx, board.Chef, "A")
	finish(t, s, id, c.now)
	if _, err := s.StartLaunch(ctx, board.Gabriel, board.TriggerLaunch); err != nil {
		t.Fatalf("launch refusé dans la garde : %v", err)
	}
}

func TestRestartCooldown(t *testing.T) {
	t.Parallel()
	s, _, c := newService(t)
	id, _ := s.ReadyHandover(ctx, board.Chef, "A")
	finish(t, s, id, c.now)
	if _, err := s.StartLaunch(ctx, board.Gabriel, board.TriggerRestart); !errors.Is(err, board.ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}
	c.now = c.now.Add(6 * time.Minute)
	if _, err := s.StartLaunch(ctx, board.Gabriel, board.TriggerRestart); err != nil {
		t.Fatal(err)
	}
}

func TestStartLaunchEmptyTextWithoutDone(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	id, _ := s.StartLaunch(ctx, board.Gabriel, board.TriggerLaunch)
	if h := lastOf(m, id); h.Text != "" || !h.Stale {
		t.Fatalf("%+v", h)
	}
}

func TestStartLaunchTakesFreshestText(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	a, _ := s.ReadyHandover(ctx, board.Chef, "A")
	finish(t, s, a, c.now)
	c.now = c.now.Add(6 * time.Minute)
	b, _ := s.ReadyHandover(ctx, board.Chef, "B")
	reason := "raté"
	if err := s.AdvanceHandover(ctx, b, board.HandoverFailed, board.HandoverPatch{Reason: &reason}); err != nil {
		t.Fatal(err)
	}
	id, err := s.StartLaunch(ctx, board.Gabriel, board.TriggerLaunch)
	if err != nil {
		t.Fatal(err)
	}
	h := lastOf(m, id)
	if h.Text != "B" || !h.Stale || !h.TextAt.Equal(lastOf(m, b).TextAt) {
		t.Fatalf("%+v", h)
	}
}

// Une base d'avant le retrait de chef handover seed peut porter sa ligne seed (done) : elle reste
// la dernière passation, n'ouvre aucune relève et n'empêche pas d'en demander une.
func TestSeedRowFromOlderBase(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	at := c.now.Add(-time.Hour)
	m.d.handovers = append(m.d.handovers, board.Handover{ID: 1, Trigger: board.TriggerSeed, State: board.HandoverDone,
		Text: "ancienne passation", TextAt: at, CreatedAt: at, UpdatedAt: at})
	open, last, err := s.HandoverView(ctx)
	if err != nil || open != nil || last == nil || last.Trigger != board.TriggerSeed {
		t.Fatalf("vue : ouverte %v, dernière %v, %v", open, last, err)
	}
	if h, err := s.CurrentHandover(ctx, 24*time.Hour); err != nil || h != nil {
		t.Fatalf("relève courante : %+v, %v", h, err)
	}
	if done, err := s.ResumeHandover(ctx); err != nil || done == nil || done.Text != "ancienne passation" {
		t.Fatalf("dernière passation : %v, %v", done, err)
	}
	id, err := s.RequestHandover(ctx, board.Gabriel)
	if err != nil {
		t.Fatal(err)
	}
	if h := lastOf(m, id); h.State != board.HandoverRequested || h.Trigger != board.TriggerPage {
		t.Fatalf("relève demandée : %+v", h)
	}
}

// Le nouveau chef lit sa passation dès son démarrage, avant que le runner le voie vivant et
// termine la relève : la passation à reprendre est celle de la relève en lancement, pas la
// dernière terminée (relèves 5 et 7 des 8 et 9/12, où le chef a repris la passation d'avant).
func TestResumeHandoverDuringLaunch(t *testing.T) {
	t.Parallel()
	s, _, c := newService(t)
	a, _ := s.ReadyHandover(ctx, board.Chef, "ancienne")
	finish(t, s, a, c.now)
	c.now = c.now.Add(time.Hour)
	b, err := s.ReadyHandover(ctx, board.Chef, "nouvelle")
	if err != nil {
		t.Fatal(err)
	}
	resume := func(step, want string) {
		t.Helper()
		h, err := s.ResumeHandover(ctx)
		if err != nil || h == nil || h.Text != want {
			t.Fatalf("%s : %+v, %v ; attendu %q", step, h, err, want)
		}
	}
	resume("prête, aucun chef lancé", "ancienne")
	start := c.now
	if err := s.AdvanceHandover(ctx, b, board.HandoverLaunching, board.HandoverPatch{LaunchStartedAt: &start}); err != nil {
		t.Fatal(err)
	}
	resume("claude --bg pas encore rendu", "nouvelle")
	id, end := sessions.ShortID("f4f7204c"), c.now.Add(time.Second)
	if err := s.AdvanceHandover(ctx, b, board.HandoverLaunching, board.HandoverPatch{NewID: &id, LaunchEndedAt: &end, LaunchedAt: &end}); err != nil {
		t.Fatal(err)
	}
	resume("lancé, pas encore vu vivant", "nouvelle")
	reason := "le nouveau chef n'est pas apparu vivant"
	if err := s.AdvanceHandover(ctx, b, board.HandoverFailed, board.HandoverPatch{Reason: &reason}); err != nil {
		t.Fatal(err)
	}
	resume("lancement échoué", "ancienne")
}

func TestHandoverView(t *testing.T) {
	t.Parallel()
	s, _, c := newService(t)
	open, last, err := s.HandoverView(ctx)
	if err != nil || open != nil || last != nil {
		t.Fatalf("vide : %v %v %v", open, last, err)
	}
	a, _ := s.ReadyHandover(ctx, board.Chef, "A")
	finish(t, s, a, c.now)
	c.now = c.now.Add(10 * time.Minute)
	if _, err := s.RequestHandover(ctx, board.Gabriel); err != nil {
		t.Fatal(err)
	}
	open, last, err = s.HandoverView(ctx)
	if err != nil || open == nil || open.State != board.HandoverRequested || last == nil || last.ID != a {
		t.Fatalf("%+v %+v %v", open, last, err)
	}
}

// La relève à montrer : l'ouverte d'abord ; une fermée seulement si elle a échoué, ou s'est
// terminée depuis moins de la fenêtre demandée ; jamais la reprise de l'ancien `## Passation`.
func TestCurrentHandover(t *testing.T) {
	t.Parallel()
	now := t0
	recent, old := now.Add(-10*time.Minute), now.Add(-3*time.Hour)
	open := &board.Handover{ID: 2, Trigger: board.TriggerPage, State: board.HandoverRequested, UpdatedAt: old}
	done := func(tr board.HandoverTrigger, at time.Time) *board.Handover {
		return &board.Handover{ID: 1, Trigger: tr, State: board.HandoverDone, UpdatedAt: at}
	}
	failed := &board.Handover{ID: 1, Trigger: board.TriggerLaunch, State: board.HandoverFailed, UpdatedAt: old}
	for _, c := range []struct {
		name       string
		open, last *board.Handover
		recentDone time.Duration
		want       *board.Handover
	}{
		{"aucune", nil, nil, time.Hour, nil},
		{"l'ouverte avant la dernière", open, failed, time.Hour, open},
		{"échouée ancienne : reste jusqu'à la suivante", nil, failed, 0, failed},
		{"terminée récente, dans la fenêtre", nil, done(board.TriggerLaunch, recent), time.Hour, done(board.TriggerLaunch, recent)},
		{"terminée récente, sans fenêtre", nil, done(board.TriggerLaunch, recent), 0, nil},
		{"terminée hors de la fenêtre", nil, done(board.TriggerLaunch, old), time.Hour, nil},
		{"reprise unique", nil, done(board.TriggerSeed, recent), time.Hour, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := board.CurrentHandover(c.open, c.last, now, c.recentDone)
			if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
				t.Fatalf("%+v, attendu %+v", got, c.want)
			}
		})
	}
}

// Le Service lit la vue et applique la règle à son horloge.
func TestServiceCurrentHandover(t *testing.T) {
	t.Parallel()
	s, _, c := newService(t)
	a, _ := s.ReadyHandover(ctx, board.Chef, "A")
	finish(t, s, a, c.now)
	if h, err := s.CurrentHandover(ctx, time.Hour); err != nil || h == nil || h.ID != a {
		t.Fatalf("terminée à l'instant : %+v, %v", h, err)
	}
	if h, err := s.CurrentHandover(ctx, 0); err != nil || h != nil {
		t.Fatalf("sans fenêtre : %+v, %v", h, err)
	}
	c.now = c.now.Add(2 * time.Hour)
	if h, err := s.CurrentHandover(ctx, time.Hour); err != nil || h != nil {
		t.Fatalf("hors de la fenêtre : %+v, %v", h, err)
	}
}

func TestAdvanceOnlyAllowedTransitions(t *testing.T) {
	t.Parallel()
	states := []board.HandoverState{board.HandoverRequested, board.HandoverReady, board.HandoverStopping,
		board.HandoverLaunching, board.HandoverDone, board.HandoverFailed}
	allowed := map[[2]board.HandoverState]bool{
		{board.HandoverReady, board.HandoverStopping}:     true,
		{board.HandoverReady, board.HandoverLaunching}:    true,
		{board.HandoverStopping, board.HandoverLaunching}: true,
		{board.HandoverLaunching, board.HandoverDone}:     true,
	}
	for _, from := range states {
		for _, to := range states {
			ok := allowed[[2]board.HandoverState{from, to}] || (from.Open() && to == board.HandoverFailed) ||
				(from.Open() && from == to)
			s, m, _ := newService(t)
			m.d.handovers = []board.Handover{{ID: 1, State: from, Text: "x"}}
			reason := "r"
			err := s.AdvanceHandover(ctx, 1, to, board.HandoverPatch{Reason: &reason})
			if ok && err != nil {
				t.Errorf("%s→%s refusé : %v", from, to, err)
			}
			if !ok && !errors.Is(err, board.ErrTransition) {
				t.Errorf("%s→%s : got %v, want ErrTransition", from, to, err)
			}
		}
	}
	s, _, _ := newService(t)
	if err := s.AdvanceHandover(ctx, 9, board.HandoverFailed, board.HandoverPatch{}); !errors.Is(err, board.ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestFailedNeedsReason(t *testing.T) {
	t.Parallel()
	s, _, _ := newService(t)
	id, _ := s.ReadyHandover(ctx, board.Chef, "A")
	if err := s.AdvanceHandover(ctx, id, board.HandoverFailed, board.HandoverPatch{}); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("got %v, want ErrInvalid", err)
	}
}

func TestRequestHandoverAddsGesture(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	id, err := s.RequestHandover(ctx, board.Gabriel)
	if err != nil {
		t.Fatal(err)
	}
	gs := m.d.gestures
	if len(gs) != 1 || gs[0].Kind != board.GestureHandover || gs[0].Handover != id || !gs[0].Pending() {
		t.Fatalf("gestes : %+v", gs)
	}
	if m.d.chef == nil || m.d.chef.PageWriteAt.IsZero() {
		t.Error("la demande est une écriture de la page : PageWriteAt devrait être posé")
	}
}

func TestRequestHandoverRefusedAddsNoGesture(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	if _, err := s.RequestHandover(ctx, board.Gabriel); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RequestHandover(ctx, board.Gabriel); !errors.Is(err, board.ErrConflict) {
		t.Fatal(err)
	}
	if n := len(m.d.gestures); n != 1 {
		t.Fatalf("%d gestes, un seul attendu", n)
	}
}

func TestHandoverStatesOf(t *testing.T) {
	t.Parallel()
	s, _, _ := newService(t)
	id, _ := s.RequestHandover(ctx, board.Gabriel)
	gs := []board.Gesture{{Kind: board.GestureHandover, Handover: id}, {Kind: board.GestureHandover, Handover: id + 10}, {Kind: board.GestureLimit}}
	got, err := s.HandoverStatesOf(ctx, gs)
	if err != nil || len(got) != 1 || got[id] != board.HandoverRequested {
		t.Fatalf("%v %v", got, err)
	}
}
