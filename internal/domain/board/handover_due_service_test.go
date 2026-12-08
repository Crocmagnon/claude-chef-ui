package board_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

type fakeLister struct {
	list []sessions.Session
	err  error
}

func (f fakeLister) List(context.Context) ([]sessions.Session, error) { return f.list, f.err }

type fakeChefTranscripts struct {
	got   sessions.SessionID
	since time.Time
	t     board.ChefTranscript
	err   error
}

func (f *fakeChefTranscripts) ReadChef(_ context.Context, id sessions.SessionID, since time.Time) (board.ChefTranscript, error) {
	f.got, f.since = id, since
	return f.t, f.err
}

const (
	chefUUID = "0ea02119-1111-4111-8111-111111111111"
	oldUUID  = "f4f7204c-2222-4222-8222-222222222222"
)

func chefSession(uuid string, short sessions.ShortID, started time.Time) sessions.Session {
	return sessions.Session{ID: sessions.SessionID(uuid), ShortID: short, Name: "chef", Status: "idle", StartedAt: started}
}

func dueFixture(t *testing.T) (*board.Service, *memStore, *clock) {
	t.Helper()
	s, m, c := newService(t)
	if err := s.SetChef(ctx, board.ChefPatch{SessionID: new(sessions.ShortID("0ea02119"))}); err != nil {
		t.Fatal(err)
	}
	return s, m, c
}

func TestHandoverDueReadsTranscriptSinceStart(t *testing.T) {
	t.Parallel()
	s, _, c := dueFixture(t)
	started := c.now.Add(-3 * time.Hour)
	last := c.now.Add(-7 * time.Minute)
	tr := &fakeChefTranscripts{t: board.ChefTranscript{ContextTokens: new(int64(281_000)), LastHumanAt: last}}
	v, err := s.HandoverDue(ctx, fakeLister{list: []sessions.Session{chefSession(chefUUID, "0ea02119", started)}}, tr, board.DefaultHandoverDue(), "chef")
	if err != nil {
		t.Fatal(err)
	}
	if tr.got != chefUUID || !tr.since.Equal(started) {
		t.Errorf("transcript lu : %q depuis %v", tr.got, tr.since)
	}
	if !v.Due || v.CanGo || v.QuietNeededMinutes != 19 || v.QuietMinutes != 7 || v.AgeMinutes != 180 {
		t.Errorf("%+v", v)
	}
}

func TestHandoverDueRefusesWhenChefIsNotAlive(t *testing.T) {
	t.Parallel()
	started := t0.Add(-time.Hour)
	stopped := chefSession(chefUUID, "0ea02119", started)
	stopped.Status = ""
	renamed := chefSession(chefUUID, "0ea02119", started)
	renamed.Name = "autre"
	cases := map[string][]sessions.Session{
		"aucune session":     nil,
		"chef arrêté":        {stopped},
		"autre id":           {chefSession(oldUUID, "f4f7204c", started)},
		"même id, autre nom": {renamed},
	}
	for name, list := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, _, _ := dueFixture(t)
			tr := &fakeChefTranscripts{}
			_, err := s.HandoverDue(ctx, fakeLister{list: list}, tr, board.DefaultHandoverDue(), "chef")
			if err == nil || !strings.Contains(err.Error(), "n'est pas le chef vivant") {
				t.Fatalf("erreur %v", err)
			}
			if tr.got != "" {
				t.Errorf("le transcript de %q a été lu", tr.got)
			}
		})
	}
}

func TestHandoverDueJudgesTheChefOfTheBaseDuringAHandover(t *testing.T) {
	t.Parallel()
	s, _, c := dueFixture(t)
	older := chefSession(oldUUID, "f4f7204c", c.now.Add(-9*time.Hour))
	cur := chefSession(chefUUID, "0ea02119", c.now.Add(-time.Hour))
	tr := &fakeChefTranscripts{}
	v, err := s.HandoverDue(ctx, fakeLister{list: []sessions.Session{older, cur}}, tr, board.DefaultHandoverDue(), "chef")
	if err != nil {
		t.Fatal(err)
	}
	if tr.got != chefUUID || v.Due {
		t.Errorf("transcript %q, verdict %+v", tr.got, v)
	}
}

func TestHandoverDueFollowsTheChefName(t *testing.T) {
	t.Parallel()
	s, _, c := dueFixture(t)
	list := fakeLister{list: []sessions.Session{chefSession(chefUUID, "0ea02119", c.now.Add(-time.Hour))}}
	if _, err := s.HandoverDue(ctx, list, &fakeChefTranscripts{}, board.DefaultHandoverDue(), "chef-2"); err == nil {
		t.Error("une session nommée chef jugée alors que le serveur nomme son chef chef-2")
	}
	list.list[0].Name = "chef-2"
	if _, err := s.HandoverDue(ctx, list, &fakeChefTranscripts{}, board.DefaultHandoverDue(), "chef-2"); err != nil {
		t.Error(err)
	}
}

func TestHandoverDueWithoutChefInTheBase(t *testing.T) {
	t.Parallel()
	s, _, _ := newService(t)
	_, err := s.HandoverDue(ctx, fakeLister{}, &fakeChefTranscripts{}, board.DefaultHandoverDue(), "chef")
	if err == nil || !strings.Contains(err.Error(), "chef set --session-id") {
		t.Fatalf("erreur %v", err)
	}
}

func TestHandoverDueErrors(t *testing.T) {
	t.Parallel()
	s, _, c := dueFixture(t)
	list := fakeLister{list: []sessions.Session{chefSession(chefUUID, "0ea02119", c.now.Add(-time.Hour))}}
	boom := errors.New("boom")
	if _, err := s.HandoverDue(ctx, fakeLister{err: boom}, &fakeChefTranscripts{}, board.DefaultHandoverDue(), "chef"); !errors.Is(err, boom) {
		t.Errorf("claude agents : %v", err)
	}
	if _, err := s.HandoverDue(ctx, list, &fakeChefTranscripts{err: boom}, board.DefaultHandoverDue(), "chef"); !errors.Is(err, boom) {
		t.Errorf("transcript : %v", err)
	}
	bad := board.DefaultHandoverDue()
	bad.ContextCeiling = bad.ContextThreshold
	if _, err := s.HandoverDue(ctx, list, &fakeChefTranscripts{}, bad, "chef"); err == nil {
		t.Error("réglages incohérents acceptés")
	}
}

func TestHandoverDueBlockers(t *testing.T) {
	t.Parallel()
	s, m, c := dueFixture(t)
	started := c.now.Add(-3 * time.Hour)
	list := fakeLister{list: []sessions.Session{chefSession(chefUUID, "0ea02119", started)}}
	tr := &fakeChefTranscripts{t: board.ChefTranscript{ContextTokens: new(int64(345_000))}}
	due := func() board.HandoverVerdict {
		t.Helper()
		v, err := s.HandoverDue(ctx, list, tr, board.DefaultHandoverDue(), "chef")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := due(); !v.CanGo {
		t.Fatalf("départ : %+v", v)
	}

	// Une relève échouée d'un autre chef, ou d'avant le départ de celui-ci, ne le retient pas.
	m.d.handovers = append(m.d.handovers,
		board.Handover{ID: 1, State: board.HandoverFailed, OldID: "f4f7204c", UpdatedAt: c.now},
		board.Handover{ID: 2, State: board.HandoverFailed, OldID: "0ea02119", UpdatedAt: started.Add(-time.Minute)})
	if v := due(); !v.CanGo {
		t.Fatalf("relèves échouées d'ailleurs : %+v", v)
	}
	m.d.handovers = append(m.d.handovers, board.Handover{ID: 3, State: board.HandoverFailed, OldID: "0ea02119", UpdatedAt: c.now})
	if v := due(); v.CanGo || len(v.BlockedBy) != 1 || v.BlockedBy[0] != board.BlockFailedHandover {
		t.Fatalf("relève échouée de ce chef : %+v", v)
	}

	m.d.handovers = []board.Handover{{ID: 4, State: board.HandoverRequested, CreatedAt: c.now, UpdatedAt: c.now}}
	if v := due(); v.CanGo || len(v.BlockedBy) != 1 || v.BlockedBy[0] != board.BlockOpenHandover {
		t.Fatalf("relève ouverte : %+v", v)
	}

	m.d.handovers = nil
	full := board.PauseFull
	if err := s.SetChef(ctx, board.ChefPatch{Pause: &full}); err != nil {
		t.Fatal(err)
	}
	if v := due(); v.CanGo || len(v.BlockedBy) != 1 || v.BlockedBy[0] != board.BlockPauseFull {
		t.Fatalf("pause complète : %+v", v)
	}
}
