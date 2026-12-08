package board_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

func secs(n int) time.Duration { return time.Duration(n) * time.Second }

func hold(subject string) board.Finding {
	return board.Finding{Rule: board.BlockerUnattended, Subject: board.ID(subject), Item: board.ID(subject), Situation: board.SituationHold}
}

func found(f ...board.Finding) board.BlockerSync {
	return board.BlockerSync{Check: board.BlockerCheck{Found: f}}
}

// syncAt avance l'horloge à t0+at puis synchronise.
func syncAt(t *testing.T, s *board.Service, c *clock, at int, in board.BlockerSync) board.BlockerChanges {
	t.Helper()
	c.now = t0.Add(secs(at))
	ch, err := s.SyncBlockers(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

func blockersOf(t *testing.T, m *memStore) []board.Blocker {
	t.Helper()
	snap, err := m.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return snap.Blockers
}

func TestSyncBlockersOpens(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	ch := syncAt(t, s, c, 5, found(hold("c")))
	bs := blockersOf(t, m)
	if len(bs) != 1 || !bs[0].StartedAt.Equal(t0.Add(secs(5))) || bs[0].Situation != board.SituationHold || bs[0].Item != "c" {
		t.Fatalf("épisodes = %+v", bs)
	}
	if len(ch.Opened) != 1 || ch.Opened[0].ID != bs[0].ID || len(ch.Closed) != 0 {
		t.Errorf("changes = %+v", ch)
	}
}

func TestSyncBlockersClosesAfter30s(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	syncAt(t, s, c, 0, found(hold("c")))
	syncAt(t, s, c, 10, board.BlockerSync{})
	if b := blockersOf(t, m)[0]; !b.UnseenAt.Equal(t0.Add(secs(10))) {
		t.Errorf("UnseenAt = %v", b.UnseenAt)
	}
	syncAt(t, s, c, 30, board.BlockerSync{})
	if !blockersOf(t, m)[0].Open() {
		t.Fatal("fermé à 30 s : il n'a que 20 s d'absence")
	}
	ch := syncAt(t, s, c, 40, board.BlockerSync{})
	b := blockersOf(t, m)[0]
	if !b.EndedAt.Equal(t0.Add(secs(40))) || len(ch.Closed) != 1 {
		t.Errorf("EndedAt = %v, changes = %+v", b.EndedAt, ch)
	}
}

func TestSyncBlockersSeenAgainWithin30s(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	syncAt(t, s, c, 0, found(hold("c")))
	syncAt(t, s, c, 10, board.BlockerSync{})
	ch := syncAt(t, s, c, 20, found(hold("c")))
	bs := blockersOf(t, m)
	if len(bs) != 1 || !bs[0].UnseenAt.IsZero() || len(ch.Opened) != 0 {
		t.Errorf("épisodes = %+v, changes = %+v", bs, ch)
	}
}

func TestSyncBlockersSituationChangeKeepsStart(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	syncAt(t, s, c, 0, found(hold("c")))
	stopped := hold("c")
	stopped.Situation = board.SituationStopped
	ch := syncAt(t, s, c, 40, found(stopped))
	bs := blockersOf(t, m)
	if len(bs) != 2 || !bs[0].EndedAt.Equal(t0.Add(secs(40))) || !bs[1].Open() ||
		!bs[1].StartedAt.Equal(t0) || bs[1].Situation != board.SituationStopped {
		t.Fatalf("épisodes = %+v", bs)
	}
	if len(ch.Opened) != 1 || len(ch.Closed) != 1 {
		t.Errorf("changes = %+v", ch)
	}
}

func TestSyncBlockersSituationChangeAfterHandled(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	syncAt(t, s, c, 0, found(hold("c")))
	m.d.blockers[0].NotifiedAt = t0.Add(secs(5))
	m.d.blockers[0].HandledAt = t0.Add(secs(20))
	stopped := hold("c")
	stopped.Situation = board.SituationStopped
	syncAt(t, s, c, 40, found(stopped))
	if bs := blockersOf(t, m); !bs[1].StartedAt.Equal(t0.Add(secs(40))) {
		t.Errorf("StartedAt = %v, veut 40 s", bs[1].StartedAt)
	}
}

func unjudgedRule(r board.BlockerRule) board.BlockerSync {
	return board.BlockerSync{Check: board.BlockerCheck{UnjudgedRules: []board.BlockerRule{r}}}
}

func TestSyncBlockersUnjudged(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	syncAt(t, s, c, 0, found(hold("c")))
	syncAt(t, s, c, 10, unjudgedRule(board.BlockerUnattended))
	if b := blockersOf(t, m)[0]; !b.UnseenAt.Equal(t0.Add(secs(10))) || !b.Unjudged {
		t.Fatalf("à 10 s : %+v", b)
	}
	puts := m.d.blockerPuts
	syncAt(t, s, c, 60, unjudgedRule(board.BlockerUnattended))
	if !blockersOf(t, m)[0].Open() {
		t.Fatal("fermé alors que la règle n'est pas jugée")
	}
	if m.d.blockerPuts != puts {
		t.Errorf("un épisode déjà non jugé a été réécrit (%d écritures de plus)", m.d.blockerPuts-puts)
	}
	syncAt(t, s, c, 70, board.BlockerSync{})
	if b := blockersOf(t, m)[0]; !b.UnseenAt.Equal(t0.Add(secs(70))) || b.Unjudged || !b.Open() {
		t.Fatalf("à 70 s : %+v", b)
	}
	syncAt(t, s, c, 100, board.BlockerSync{})
	if blockersOf(t, m)[0].Open() {
		t.Error("à 100 s, il devait être fermé")
	}
}

func TestSyncBlockersUnjudgedThenSeen(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	syncAt(t, s, c, 0, found(hold("c")))
	syncAt(t, s, c, 10, unjudgedRule(board.BlockerUnattended))
	syncAt(t, s, c, 70, found(hold("c")))
	if b := blockersOf(t, m)[0]; !b.UnseenAt.IsZero() || b.Unjudged {
		t.Errorf("épisode revu : %+v", b)
	}
}

func TestSyncBlockersUnjudgedAfterUnseen(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	syncAt(t, s, c, 0, found(hold("c")))
	syncAt(t, s, c, 10, board.BlockerSync{})
	for at := 20; at <= 200; at += 60 {
		syncAt(t, s, c, at, unjudgedRule(board.BlockerUnattended))
		b := blockersOf(t, m)[0]
		if !b.Unjudged || !b.UnseenAt.Equal(t0.Add(secs(10))) || !b.Open() {
			t.Fatalf("à %d s : %+v", at, b)
		}
	}
	syncAt(t, s, c, 210, board.BlockerSync{})
	if b := blockersOf(t, m)[0]; !b.Open() || !b.UnseenAt.Equal(t0.Add(secs(210))) || b.Unjudged {
		t.Fatalf("à 210 s : %+v", b)
	}
	syncAt(t, s, c, 240, board.BlockerSync{})
	if blockersOf(t, m)[0].Open() {
		t.Error("à 240 s, il devait être fermé")
	}
}

func TestSyncBlockersUnjudgedItem(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	prs := board.Finding{Rule: board.BlockerPRsClosed, Subject: "c", Item: "c", Situation: "PR fermée sans fusion"}
	syncAt(t, s, c, 0, found(prs, hold("c")))
	skip := board.BlockerSync{Check: board.BlockerCheck{UnjudgedItems: []board.ID{"c"}}}
	syncAt(t, s, c, 10, skip)
	syncAt(t, s, c, 100, skip)
	bs := blockersOf(t, m)
	if !bs[0].Open() || !bs[0].Unjudged {
		t.Errorf("règle 2 : %+v", bs[0])
	}
	if bs[1].Open() {
		t.Errorf("règle 1 de la même carte, jugée absente depuis 90 s : %+v", bs[1])
	}
}

func TestSyncBlockersCardLeavesProgress(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	const pr1, pr2 = "https://github.com/o/r/pull/1", "https://github.com/o/r/pull/2"
	snap := board.Snapshot{Items: []board.Item{{ID: "c", Project: "p", State: board.ItemReview, Assignee: "w", AssigneeID: "aaaaaaa1", PRs: []string{pr1, pr2}}}}
	agent := sessions.Session{ID: "11111111-1111-4111-8111-111111111111", ShortID: "aaaaaaa1", State: "working", Status: "busy"}
	view := board.SessionView{Known: true, Sessions: []sessions.Session{agent}}
	check := func(prs map[string]board.PRState) board.BlockerSync {
		return board.BlockerSync{Check: board.Blockers(snap, board.Join(snap, view, "chef"), prs)}
	}
	syncAt(t, s, c, 0, check(map[string]board.PRState{pr1: board.PRMerged, pr2: board.PRMerged}))
	if bs := blockersOf(t, m); len(bs) != 1 || bs[0].Rule != board.BlockerPRsClosed || !bs[0].Open() {
		t.Fatalf("épisodes = %+v", bs)
	}
	snap.Items[0].State = board.ItemTrial
	syncAt(t, s, c, 10, check(nil))
	if b := blockersOf(t, m)[0]; !b.UnseenAt.Equal(t0.Add(secs(10))) || b.Unjudged {
		t.Fatalf("à 10 s : %+v", b)
	}
	syncAt(t, s, c, 29, check(nil))
	if !blockersOf(t, m)[0].Open() {
		t.Fatal("à 29 s, l'épisode doit être encore ouvert")
	}
	syncAt(t, s, c, 40, check(nil))
	if blockersOf(t, m)[0].Open() {
		t.Error("à 40 s, l'épisode devait être fermé")
	}
}

func TestSyncBlockersIdempotent(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	in := found(hold("c"))
	in.Chef = &board.ChefRest{IdleSince: t0}
	in.Checked, in.Delay = true, secs(45)
	syncAt(t, s, c, 5, in)
	first, _ := m.Read(context.Background())
	ch := syncAt(t, s, c, 5, in)
	second, _ := m.Read(context.Background())
	if !reflect.DeepEqual(first, second) || len(ch.Opened)+len(ch.Closed) != 0 {
		t.Errorf("la seconde synchronisation a écrit : %+v puis %+v, changes %+v", first, second, ch)
	}
}

func TestSyncBlockersAfterRestart(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	m.d.blockers = []board.Blocker{{ID: 1, Rule: board.BlockerUnattended, Subject: "c", Item: "c", Situation: board.SituationHold, StartedAt: t0}}
	m.d.lastBlk = 1
	syncAt(t, s, c, 100, found(hold("c")))
	if bs := blockersOf(t, m); len(bs) != 1 || !bs[0].UnseenAt.IsZero() {
		t.Fatalf("après un redémarrage qui le trouve : %+v", bs)
	}
	syncAt(t, s, c, 110, board.BlockerSync{})
	if b := blockersOf(t, m)[0]; !b.UnseenAt.Equal(t0.Add(secs(110))) {
		t.Fatalf("UnseenAt = %v", b.UnseenAt)
	}
	syncAt(t, s, c, 140, board.BlockerSync{})
	if blockersOf(t, m)[0].Open() {
		t.Error("à 140 s il devait être fermé")
	}
}

func TestSyncBlockersChefRest(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	rest := board.BlockerSync{Chef: &board.ChefRest{IdleSince: t0.Add(secs(3))}}
	syncAt(t, s, c, 5, rest)
	snap, _ := m.Read(context.Background())
	if snap.Chef.ChefBusy || !snap.Chef.ChefIdleSince.Equal(t0.Add(secs(3))) {
		t.Fatalf("chef = %+v", snap.Chef)
	}
	before := *m.d.chef
	syncAt(t, s, c, 6, rest)
	if !reflect.DeepEqual(*m.d.chef, before) {
		t.Error("une seconde synchronisation identique a réécrit la ligne")
	}
	syncAt(t, s, c, 7, board.BlockerSync{Chef: nil})
	if !reflect.DeepEqual(*m.d.chef, before) {
		t.Error("Chef nil a touché la ligne")
	}
	if !snap.Chef.PageWriteAt.IsZero() || !snap.Chef.UpdatedAt.IsZero() {
		t.Errorf("PageWriteAt = %v, UpdatedAt = %v", snap.Chef.PageWriteAt, snap.Chef.UpdatedAt)
	}
	syncAt(t, s, c, 8, board.BlockerSync{Chef: &board.ChefRest{Busy: true}})
	if !m.d.chef.ChefBusy || !m.d.chef.ChefIdleSince.IsZero() {
		t.Errorf("chef au travail : %+v", *m.d.chef)
	}
}

func TestSyncBlockersBeat(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	checked := board.BlockerSync{Checked: true, Delay: secs(45)}
	syncAt(t, s, c, 0, checked)
	if got := m.d.chef; !got.BlockersCheckedAt.Equal(t0) || got.BlockersDelay != secs(45) {
		t.Fatalf("à 0 s : %+v", got)
	}
	syncAt(t, s, c, 30, checked)
	if !m.d.chef.BlockersCheckedAt.Equal(t0) {
		t.Errorf("à 30 s : %v", m.d.chef.BlockersCheckedAt)
	}
	syncAt(t, s, c, 61, checked)
	if !m.d.chef.BlockersCheckedAt.Equal(t0.Add(secs(61))) {
		t.Errorf("à 61 s : %v", m.d.chef.BlockersCheckedAt)
	}
	syncAt(t, s, c, 200, board.BlockerSync{Delay: secs(45)})
	if !m.d.chef.BlockersCheckedAt.Equal(t0.Add(secs(61))) {
		t.Errorf("sans Checked : %v", m.d.chef.BlockersCheckedAt)
	}
}

func TestSyncBlockersDelayChange(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	syncAt(t, s, c, 0, board.BlockerSync{Checked: true, Delay: secs(45)})
	syncAt(t, s, c, 10, board.BlockerSync{Checked: true, Delay: secs(10)})
	if m.d.chef.BlockersDelay != secs(10) || !m.d.chef.BlockersCheckedAt.Equal(t0) {
		t.Errorf("chef = %+v", *m.d.chef)
	}
	syncAt(t, s, c, 20, board.BlockerSync{Delay: secs(5)})
	if m.d.chef.BlockersDelay != secs(5) {
		t.Errorf("sans Checked, le délai doit s'écrire : %+v", *m.d.chef)
	}
}

func TestSyncBlockersClearsHandling(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	syncAt(t, s, c, 0, found(hold("c")))
	m.d.blockers[0].NotifiedAt = t0.Add(secs(1))
	m.d.chef = &board.ChefMeta{HandlingAt: t0.Add(secs(1))}
	syncAt(t, s, c, 10, board.BlockerSync{})
	if m.d.chef.HandlingAt.IsZero() {
		t.Fatal("traitement effacé alors que l'épisode est encore ouvert")
	}
	syncAt(t, s, c, 50, board.BlockerSync{})
	if !m.d.chef.HandlingAt.IsZero() {
		t.Error("l'épisode fermé devait vider le traitement")
	}
}

func markFixture(t *testing.T) (*board.Service, *memStore, *clock) {
	t.Helper()
	s, m, c := newService(t)
	syncAt(t, s, c, 0, found(hold("a"), hold("b"), hold("d")))
	m.d.blockers[0].NotifiedAt = t0.Add(secs(1)) // 1 : rendu
	m.d.blockers[2].NotifiedAt = t0.Add(secs(1)) // 3 : rendu puis fermé
	m.d.blockers[2].EndedAt = t0.Add(secs(2))
	return s, m, c
}

func TestMarkBlockersHandled(t *testing.T) {
	t.Parallel()
	s, m, _ := markFixture(t)
	n, err := s.MarkBlockersHandled(context.Background(), "chef", []board.BlockerID{1, 2, 3}, false)
	if err != nil || n != 1 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
	bs := blockersOf(t, m)
	if bs[0].HandledAt.IsZero() || !bs[1].HandledAt.IsZero() || !bs[2].HandledAt.IsZero() {
		t.Errorf("HandledAt : %v %v %v", bs[0].HandledAt, bs[1].HandledAt, bs[2].HandledAt)
	}
	if n, err := s.MarkBlockersHandled(context.Background(), "chef", []board.BlockerID{1}, false); err != nil || n != 0 {
		t.Errorf("second done : n = %d, err = %v", n, err)
	}
}

func TestMarkBlockersHandledDuplicateIDs(t *testing.T) {
	t.Parallel()
	s, _, _ := markFixture(t)
	n, err := s.MarkBlockersHandled(context.Background(), "chef", []board.BlockerID{1, 1}, false)
	if err != nil || n != 1 {
		t.Errorf("n = %d, err = %v", n, err)
	}
}

func TestMarkBlockersHandledListed(t *testing.T) {
	t.Parallel()
	s, m, _ := markFixture(t)
	n, err := s.MarkBlockersHandled(context.Background(), "chef", []board.BlockerID{2}, true)
	if err != nil || n != 1 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
	if b := blockersOf(t, m)[1]; b.NotifiedAt.IsZero() || b.HandledAt.IsZero() {
		t.Errorf("épisode 2 : %+v", b)
	}
}

func TestMarkBlockersHandledUnknown(t *testing.T) {
	t.Parallel()
	s, m, _ := markFixture(t)
	_, err := s.MarkBlockersHandled(context.Background(), "chef", []board.BlockerID{1, 99}, false)
	if !errors.Is(err, board.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if !blockersOf(t, m)[0].HandledAt.IsZero() {
		t.Error("le 1 a été marqué malgré l'id inconnu")
	}
}

func TestMarkBlockersHandledRefusals(t *testing.T) {
	t.Parallel()
	s, _, _ := markFixture(t)
	if _, err := s.MarkBlockersHandled(context.Background(), "w", []board.BlockerID{1}, false); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("--as w : %v", err)
	}
	if _, err := s.MarkBlockersHandled(context.Background(), "chef", nil, false); !errors.Is(err, board.ErrInvalid) {
		t.Errorf("sans id : %v", err)
	}
}

func TestNoteBlocker(t *testing.T) {
	t.Parallel()
	s, m, c := markFixture(t)
	ctx := context.Background()
	if err := s.NoteBlocker(ctx, "chef", 2, "je m'en occupe"); err != nil {
		t.Fatal(err)
	}
	first := blockersOf(t, m)[1]
	if first.Note != "je m'en occupe" || first.HandledAt.IsZero() {
		t.Fatalf("épisode 2 : %+v", first)
	}
	c.tick()
	if err := s.NoteBlocker(ctx, "chef", 2, "finalement non"); err != nil {
		t.Fatal(err)
	}
	second := blockersOf(t, m)[1]
	if second.Note != "finalement non" || !second.HandledAt.Equal(first.HandledAt) {
		t.Errorf("seconde note : %+v", second)
	}
	if err := s.NoteBlocker(ctx, "chef", 3, "tard"); !errors.Is(err, board.ErrTransition) {
		t.Errorf("épisode fermé : %v", err)
	}
	if err := s.NoteBlocker(ctx, "chef", 2, "  "); !errors.Is(err, board.ErrInvalid) {
		t.Errorf("note vide : %v", err)
	}
	if err := s.NoteBlocker(ctx, "chef", 99, "x"); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("inconnu : %v", err)
	}
	if err := s.NoteBlocker(ctx, "w", 2, "x"); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("--as w : %v", err)
	}
}

func TestSyncBlockersItemChangeKeepsEpisode(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	f := hold("c")
	f.Item = "old"
	syncAt(t, s, c, 0, found(f))
	f.Item = "new"
	ch := syncAt(t, s, c, 10, found(f))
	bs := blockersOf(t, m)
	if len(bs) != 1 || bs[0].Item != "new" || len(ch.Opened)+len(ch.Closed) != 0 {
		t.Errorf("épisodes = %+v, changes = %+v", bs, ch)
	}
}

func TestSyncBlockersBeatAfterClockGoesBack(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	checked := board.BlockerSync{Checked: true, Delay: secs(45)}
	syncAt(t, s, c, 100, checked)
	syncAt(t, s, c, 10, checked)
	if !m.d.chef.BlockersCheckedAt.Equal(t0.Add(secs(10))) {
		t.Errorf("le battement est resté dans le futur : %v", m.d.chef.BlockersCheckedAt)
	}
}
