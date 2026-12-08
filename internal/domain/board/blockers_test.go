package board

import (
	"reflect"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

func TestBlockers(t *testing.T) {
	const (
		aID  = "aaaaaaa1"
		rvID = "ccccccc3"
	)
	holdSess := sessions.Session{ID: "11111111-1111-4111-8111-111111111111", ShortID: aID, State: "working", Status: "idle"}
	busySess := sessions.Session{ID: holdSess.ID, ShortID: aID, State: "working", Status: "busy"}
	waitingSess := sessions.Session{ID: holdSess.ID, ShortID: aID, State: "blocked", Status: "waiting", WaitingFor: "input needed"}
	permSess := sessions.Session{ID: holdSess.ID, ShortID: aID, State: "blocked", Status: "waiting", WaitingFor: "permission prompt"}
	stoppedSess := sessions.Session{ID: holdSess.ID, ShortID: aID, State: "stopped"}
	doneSess := sessions.Session{ID: holdSess.ID, ShortID: aID, State: "done"}
	reviewerSess := sessions.Session{ID: "22222222-2222-4222-8222-222222222222", ShortID: rvID, State: "working", Status: "busy"}

	card := func(st ItemState, prs ...string) Item {
		return Item{ID: "c", Project: "p", Title: "t", State: st, Assignee: "w", AssigneeID: aID, PRs: prs}
	}
	line := func(st SessionState) SessionLine {
		return SessionLine{Name: "w", SessionID: aID, State: st, Item: "c"}
	}
	reviewer := func(st SessionState, short string) SessionLine {
		return SessionLine{Name: "rv", SessionID: sessions.ShortID(short), State: st, Item: "c", Role: RoleReviewer}
	}
	point := func(mod func(p *Point)) Point {
		p := Point{ID: "pt", Open: true, Priority: 2}
		mod(&p)
		return p
	}
	hold := Finding{Rule: BlockerUnattended, Subject: "c", Item: "c", Situation: SituationHold}
	with := func(f Finding, sit string) Finding { f.Situation = sit; return f }

	tests := []struct {
		name          string
		item          Item
		lines         []SessionLine
		points        []Point
		agents        []sessions.Session
		unknown       bool
		pause         PauseLevel
		prs           map[string]PRState
		want          []Finding
		unjudgedRules []BlockerRule
		unjudgedItems []ID
	}{
		{name: "review, assignée en hold, sans relecteur ni point", item: card(ItemReview),
			lines: []SessionLine{line("hold")}, agents: []sessions.Session{holdSess}, want: []Finding{hold}},
		{name: "même carte, session arrêtée", item: card(ItemReview),
			lines: []SessionLine{line("hold")}, agents: []sessions.Session{stoppedSess},
			want: []Finding{with(hold, SituationStopped)}},
		{name: "un relecteur vivant", item: card(ItemReview),
			lines:  []SessionLine{line("hold"), reviewer("run", rvID)},
			agents: []sessions.Session{holdSess, reviewerSess}},
		{name: "un sous-agent relecteur (ligne sans session)", item: card(ItemReview),
			lines:  []SessionLine{line("hold"), reviewer("run", "")},
			agents: []sessions.Session{holdSess}},
		{name: "la ligne du relecteur done", item: card(ItemReview),
			lines:  []SessionLine{line("hold"), reviewer("done", rvID)},
			agents: []sessions.Session{holdSess, reviewerSess}, want: []Finding{hold}},
		{name: "un point ouvert sur la carte", item: card(ItemReview),
			lines: []SessionLine{line("hold")}, agents: []sessions.Session{holdSess},
			points: []Point{point(func(p *Point) { p.Item = "c" })}},
		{name: "un point ouvert sans carte, par le nom de session", item: card(ItemReview),
			lines: []SessionLine{line("hold")}, agents: []sessions.Session{holdSess},
			points: []Point{point(func(p *Point) { p.Session = "w" })}},
		{name: "un point ouvert sans carte, par l'id de session", item: card(ItemReview),
			lines: []SessionLine{line("hold")}, agents: []sessions.Session{holdSess},
			points: []Point{point(func(p *Point) { p.SessionID = aID })}},
		{name: "un point fermé sur la carte", item: card(ItemReview),
			lines: []SessionLine{line("hold")}, agents: []sessions.Session{holdSess},
			points: []Point{point(func(p *Point) { p.Item = "c"; p.Open = false })}, want: []Finding{hold}},
		{name: "build, assignée busy", item: card(ItemBuild),
			lines: []SessionLine{line("run")}, agents: []sessions.Session{busySess}},
		{name: "build, ligne run, processus idle", item: card(ItemBuild),
			lines: []SessionLine{line("run")}, agents: []sessions.Session{holdSess},
			want: []Finding{with(hold, SituationIdleLineRun)}},
		{name: "build, assignée qui attend Gabriel", item: card(ItemBuild),
			lines: []SessionLine{line("run")}, agents: []sessions.Session{waitingSess},
			want: []Finding{{Rule: BlockerSessionWaiting, Subject: "w", Item: "c", Situation: SituationYouNoPoint}}},
		{name: "build, assignée sur une permission", item: card(ItemBuild),
			lines: []SessionLine{line("run")}, agents: []sessions.Session{permSess},
			want: []Finding{{Rule: BlockerSessionWaiting, Subject: "w", Item: "c", Situation: SituationBlockedNoPoint}}},
		{name: "build, assignée finie, ligne run", item: card(ItemBuild),
			lines: []SessionLine{line("run")}, agents: []sessions.Session{doneSess},
			want: []Finding{with(hold, SituationDone)}},
		{name: "design sans assignée", item: Item{ID: "c", Project: "p", State: ItemDesign},
			want: []Finding{with(hold, SituationNoAssignee)}},
		{name: "design, id qu'aucune session ne porte", item: card(ItemDesign),
			want: []Finding{with(hold, SituationStopped)}},
		{name: "au repos sans ligne", item: card(ItemBuild),
			agents: []sessions.Session{holdSess}, want: []Finding{with(hold, SituationIdle)}},
		{name: "build avec une attente, assignée en hold", item: func() Item {
			it := card(ItemBuild)
			it.Waiting = "autre carte"
			return it
		}(), lines: []SessionLine{line("hold")}, agents: []sessions.Session{holdSess}, want: []Finding{hold}},
		{name: "ready", item: card(ItemReady)},
		{name: "trial", item: card(ItemTrial)},
		{name: "done", item: card(ItemDone)},
		{name: "trial, deux PR fusionnées absentes de prs", item: card(ItemTrial, pr1, pr2)},
		{name: "pause complète", item: card(ItemReview), pause: PauseFull,
			lines: []SessionLine{line("hold")}, agents: []sessions.Session{holdSess}},
		{name: "pause démarrage", item: card(ItemReview), pause: PauseStart,
			lines: []SessionLine{line("hold")}, agents: []sessions.Session{holdSess}, want: []Finding{hold}},
		{name: "vue inconnue", item: card(ItemReview), unknown: true,
			lines: []SessionLine{line("you")}, agents: []sessions.Session{holdSess},
			unjudgedRules: []BlockerRule{BlockerUnattended, BlockerSessionWaiting}},
		{name: "review, deux PR fusionnées", item: card(ItemReview, pr1, pr2),
			lines: []SessionLine{line("run")}, agents: []sessions.Session{busySess},
			prs:  map[string]PRState{pr1: PRMerged, pr2: PRMerged},
			want: []Finding{{Rule: BlockerPRsClosed, Subject: "c", Item: "c", Situation: "fusionnée, à passer À tester"}}},
		{name: "review, PR fermée sans fusion", item: card(ItemReview, pr1),
			lines: []SessionLine{line("run")}, agents: []sessions.Session{busySess},
			prs:  map[string]PRState{pr1: PRClosed},
			want: []Finding{{Rule: BlockerPRsClosed, Subject: "c", Item: "c", Situation: "PR fermée sans fusion"}}},
		{name: "build, PR fusionnée, MorePRs", item: func() Item {
			it := card(ItemBuild, pr1)
			it.MorePRs = true
			return it
		}(), lines: []SessionLine{line("run")}, agents: []sessions.Session{busySess},
			prs: map[string]PRState{pr1: PRMerged}},
		{name: "review, une PR fusionnée, une inconnue", item: card(ItemReview, pr1, pr2),
			lines: []SessionLine{line("run")}, agents: []sessions.Session{busySess},
			prs: map[string]PRState{pr1: PRMerged}, unjudgedItems: []ID{"c"}},
		{name: "point sans priorité", points: []Point{point(func(p *Point) { p.Priority = 0; p.Item = "c" })},
			want: []Finding{{Rule: BlockerPointUntriaged, Subject: "pt", Item: "c", Situation: SituationUntriaged}}},
		{name: "point de priorité 2, point fermé sans priorité",
			points: []Point{point(func(p *Point) {}), point(func(p *Point) { p.ID = "p2"; p.Priority = 0; p.Open = false })}},
		{name: "session bloquée, point fermé qui la nomme", lines: []SessionLine{{Name: "w", SessionID: aID, State: "run"}},
			agents: []sessions.Session{permSess},
			points: []Point{point(func(p *Point) { p.Session = "w"; p.Open = false })},
			want:   []Finding{{Rule: BlockerSessionWaiting, Subject: "w", Situation: SituationBlockedNoPoint}}},
		{name: "session you sans ligne", agents: []sessions.Session{waitingSess}},
		{name: "session you avec ligne, point par l'id court", lines: []SessionLine{{Name: "w", SessionID: aID, State: "run"}},
			agents: []sessions.Session{waitingSess}, points: []Point{point(func(p *Point) { p.SessionID = aID })}},
		{name: "la session du chef waiting", lines: []SessionLine{{Name: "chef", SessionID: aID, State: "run"}},
			agents: []sessions.Session{waitingSess}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			snap := Snapshot{Sessions: tc.lines, Points: tc.points, Chef: ChefMeta{Pause: tc.pause}}
			if tc.item.ID != "" {
				snap.Items = []Item{tc.item}
			}
			if tc.name == "la session du chef waiting" {
				snap.Chef.ChefSessionID = aID
			}
			j := Join(snap, SessionView{Known: !tc.unknown, Sessions: tc.agents}, "chef")
			got := Blockers(snap, j, tc.prs)
			if !reflect.DeepEqual(got.Found, tc.want) {
				t.Errorf("Found = %+v, veut %+v", got.Found, tc.want)
			}
			if !reflect.DeepEqual(got.UnjudgedRules, tc.unjudgedRules) {
				t.Errorf("UnjudgedRules = %v, veut %v", got.UnjudgedRules, tc.unjudgedRules)
			}
			if !reflect.DeepEqual(got.UnjudgedItems, tc.unjudgedItems) {
				t.Errorf("UnjudgedItems = %v, veut %v", got.UnjudgedItems, tc.unjudgedItems)
			}
		})
	}
}

func TestBlockersOrder(t *testing.T) {
	snap := Snapshot{
		Items: []Item{
			{ID: "a", State: ItemReview, Assignee: "x", AssigneeID: "aaaaaaa9", PRs: []string{pr1, pr2}},
			{ID: "b", State: ItemReview, Assignee: "y"},
		},
		Sessions: []SessionLine{{Name: "l", SessionID: "bbbbbbb1", State: "run"}},
		Points:   []Point{{ID: "p1", Open: true}},
	}
	agent := sessions.Session{ID: "22222222-2222-4222-8222-222222222222", ShortID: "bbbbbbb1", State: "blocked", Status: "waiting", WaitingFor: "input needed"}
	prs := map[string]PRState{pr1: PRMerged, pr2: PRMerged}
	got := Blockers(snap, Join(snap, SessionView{Known: true, Sessions: []sessions.Session{agent}}, "chef"), prs)
	var keys []string
	for _, f := range got.Found {
		keys = append(keys, string(f.Rule)+"/"+string(f.Subject))
	}
	want := []string{"unattended/a", "unattended/b", "prs-closed/a", "session-waiting/l", "point-untriaged/p1"}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("ordre = %v, veut %v", keys, want)
	}
}
