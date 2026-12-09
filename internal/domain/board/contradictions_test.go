package board

import (
	"context"
	"slices"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

type fakeForge struct {
	states map[string]PRState
	asked  []string
}

func (f *fakeForge) PRStates(_ context.Context, urls []string) map[string]PRState {
	f.asked = append(f.asked, urls...)
	out := map[string]PRState{}
	for _, u := range urls {
		if st, ok := f.states[u]; ok {
			out[u] = st
		}
	}
	return out
}

const (
	pr1 = "https://github.com/o/r/pull/1"
	pr2 = "https://github.com/o/r/pull/2"
	pr3 = "https://github.com/o/r/pull/3"
)

func agent(short string, state string, status sessions.Status) sessions.Session {
	return sessions.Session{ID: sessions.SessionID("11111111-1111-4111-8111-11111111111" + short[7:]), ShortID: sessions.ShortID(short), State: state, Status: status}
}

func TestContradictions(t *testing.T) {
	t.Parallel()
	working := agent("aaaaaaa1", "working", "busy")
	reviewer := agent("ccccccc3", "working", "busy")
	card := func(st ItemState, prs ...string) Item {
		return Item{ID: "c", Project: "p", State: st, Assignee: "w", AssigneeID: "aaaaaaa1", PRs: prs}
	}
	line := func(name, short string, st SessionState, item ID) SessionLine {
		return SessionLine{Name: ID(name), SessionID: sessions.ShortID(short), State: st, Item: item}
	}
	review := func(name, short string, item ID) SessionLine {
		return SessionLine{Name: ID(name), SessionID: sessions.ShortID(short), State: "run", Item: item, Role: RoleReviewer}
	}
	tests := []struct {
		name     string
		item     Item
		lines    []SessionLine
		agents   []sessions.Session
		unknown  bool // vue des sessions illisible
		prs      map[string]PRState
		want     []ContradictionKind
		wantText string
	}{
		{name: "session au travail", item: card(ItemBuild), agents: []sessions.Session{working}},
		{name: "session arrêtée", item: card(ItemBuild), agents: []sessions.Session{agent("aaaaaaa1", "stopped", "")},
			want: []ContradictionKind{SessionEnded}, wantText: "session arrêtée"},
		{name: "session en échec", item: card(ItemDesign), agents: []sessions.Session{agent("aaaaaaa1", "failed", "")},
			want: []ContradictionKind{SessionEnded}},
		{name: "processus mort", item: card(ItemReview), agents: []sessions.Session{agent("aaaaaaa1", "working", "")},
			want: []ContradictionKind{SessionEnded}},
		{name: "session finie", item: card(ItemBuild), agents: []sessions.Session{agent("aaaaaaa1", "done", "")},
			want: []ContradictionKind{SessionEnded}},
		{name: "session finie mais qui attend Gabriel", item: card(ItemBuild),
			agents: []sessions.Session{agent("aaaaaaa1", "done", "idle")},
			lines:  []SessionLine{line("w", "aaaaaaa1", "you", "")}},
		{name: "session absente", item: card(ItemBuild), agents: []sessions.Session{agent("bbbbbbb2", "working", "busy")},
			want: []ContradictionKind{SessionEnded}},
		{name: "session absente, vue illisible", item: card(ItemBuild), unknown: true},
		{name: "session interactive, par début d'UUID", item: card(ItemBuild),
			agents: []sessions.Session{{ID: "aaaaaaa1-1111-4111-8111-111111111111", Status: "busy", State: "working"}}},
		{name: "carte prête sans session", item: Item{ID: "c", Project: "p", State: ItemReady}},
		{name: "carte à tester, session arrêtée", item: card(ItemTrial), agents: []sessions.Session{agent("aaaaaaa1", "stopped", "")}},
		{name: "toutes fusionnées en implémentation", item: card(ItemBuild, pr1, pr2), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRMerged, pr2: PRMerged}, want: []ContradictionKind{PRMergedEarly}, wantText: "PR fusionnée"},
		{name: "fusionnée et fermée sans fusion en implémentation", item: card(ItemBuild, pr1, pr2), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRMerged, pr2: PRClosed}, want: []ContradictionKind{PRMergedEarly}},
		{name: "une fusionnée et une ouverte en implémentation", item: card(ItemBuild, pr1, pr2), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRMerged, pr2: PROpen}},
		{name: "deux fusionnées et une ouverte en implémentation", item: card(ItemBuild, pr1, pr2, pr3), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRMerged, pr2: PRMerged, pr3: PROpen}},
		{name: "une fusionnée et une d'état inconnu en implémentation", item: card(ItemBuild, pr1, pr2), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRMerged}},
		{name: "PR fusionnée en conception", item: card(ItemDesign, pr1), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRMerged}, want: []ContradictionKind{PRMergedEarly}},
		{name: "toutes fusionnées mais d'autres PR à venir", item: func() Item { it := card(ItemBuild, pr1, pr2); it.MorePRs = true; return it }(),
			agents: []sessions.Session{working}, prs: map[string]PRState{pr1: PRMerged, pr2: PRMerged}},
		{name: "PR ouverte en implémentation", item: card(ItemBuild, pr1), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PROpen}},
		{name: "toutes fusionnées en relecture", item: card(ItemReview, pr1, pr2), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRMerged, pr2: PRMerged}, want: []ContradictionKind{AllMerged},
			wantText: "fusionnée, à passer À tester"},
		{name: "fusionnée et fermée sans fusion en relecture", item: card(ItemReview, pr1, pr2), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRMerged, pr2: PRClosed}, want: []ContradictionKind{AllMerged},
			wantText: "fusionnée, à passer À tester"},
		{name: "fusionnée, fermée et ouverte en relecture", item: card(ItemReview, pr1, pr2, pr3), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRMerged, pr2: PRClosed, pr3: PROpen}},
		{name: "toutes fermées sans fusion en relecture", item: card(ItemReview, pr1, pr2), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRClosed, pr2: PRClosed}, want: []ContradictionKind{AllClosed},
			wantText: "PR fermée sans fusion"},
		{name: "la seule PR fermée sans fusion en relecture", item: card(ItemReview, pr1), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRClosed}, want: []ContradictionKind{AllClosed}},
		{name: "fermée et d'état inconnu en relecture", item: card(ItemReview, pr1, pr2), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRClosed}},
		{name: "fermée sans fusion en implémentation", item: card(ItemBuild, pr1), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRClosed}},
		{name: "une seule fusionnée en relecture", item: card(ItemReview, pr1, pr2), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRMerged, pr2: PROpen}},
		{name: "état inconnu en relecture", item: card(ItemReview, pr1, pr2), agents: []sessions.Session{working},
			prs: map[string]PRState{pr1: PRMerged}},
		{name: "relecture sans PR", item: card(ItemReview), agents: []sessions.Session{working}},
		{name: "travaillée par une autre session", item: card(ItemBuild), agents: []sessions.Session{working, reviewer},
			lines: []SessionLine{line("w", "aaaaaaa1", "run", "c"), line("relecteur", "ccccccc3", "run", "c")},
			want:  []ContradictionKind{WorkedBy}, wantText: "travaillée par relecteur"},
		{name: "carte à tester travaillée par une autre session", item: card(ItemTrial), agents: []sessions.Session{reviewer},
			lines: []SessionLine{line("relecteur", "ccccccc3", "run", "c")}, want: []ContradictionKind{WorkedBy}},
		{name: "travaillée par une session arrêtée", item: card(ItemBuild), agents: []sessions.Session{working},
			lines: []SessionLine{line("relecteur", "ccccccc3", "run", "c")}},
		{name: "travaillée par une session, vue illisible", item: card(ItemTrial), unknown: true,
			lines: []SessionLine{line("relecteur", "ccccccc3", "run", "c")}, want: []ContradictionKind{WorkedBy}},
		{name: "travaillée par l'assignée", item: card(ItemBuild), agents: []sessions.Session{working},
			lines: []SessionLine{line("w", "aaaaaaa1", "run", "c")}},
		{name: "travaillée par l'assignée, ligne renommée", item: card(ItemBuild), agents: []sessions.Session{working},
			lines: []SessionLine{line("w-2", "aaaaaaa1", "run", "c")}},
		{name: "carte écartée", item: Item{ID: "c", State: ItemDropped, AssigneeID: "aaaaaaa1", PRs: []string{pr1}},
			lines: []SessionLine{line("relecteur", "ccccccc3", "run", "c")}, agents: []sessions.Session{reviewer},
			prs: map[string]PRState{pr1: PRMerged}},
		{name: "session finie mais vivante, ligne run", item: card(ItemBuild),
			agents: []sessions.Session{agent("aaaaaaa1", "done", "idle")},
			lines:  []SessionLine{line("w", "aaaaaaa1", "run", "")}, want: []ContradictionKind{SessionEnded}},
		{name: "session finie mais vivante, ligne hold", item: card(ItemBuild),
			agents: []sessions.Session{agent("aaaaaaa1", "done", "idle")},
			lines:  []SessionLine{line("w", "aaaaaaa1", "hold", "")}},
		{name: "autre id court dont l'UUID commence par l'id", item: card(ItemBuild),
			agents: []sessions.Session{{ID: "aaaaaaa1-1111-4111-8111-111111111111", ShortID: "ddddddd4", Status: "busy", State: "working"}},
			want:   []ContradictionKind{SessionEnded}},
		{name: "relancée en interactif sous le même nom, comme la page", item: card(ItemBuild),
			agents: []sessions.Session{
				{ID: "eeeeeeee-1111-4111-8111-111111111111", Name: "w", State: "stopped"},
				{ID: "ffffffff-1111-4111-8111-111111111111", Name: "w", Status: "busy", State: "working"},
			},
			lines: []SessionLine{line("w", "aaaaaaa1", "run", "")}},
		{name: "même nom mais avec un id court : pas de repli", item: card(ItemBuild),
			agents: []sessions.Session{{ID: "ffffffff-1111-4111-8111-111111111111", ShortID: "ddddddd4", Name: "w", Status: "busy", State: "working"}},
			lines:  []SessionLine{line("w", "aaaaaaa1", "run", "")}, want: []ContradictionKind{SessionEnded}},
		{name: "ligne finie qui cite la carte", item: card(ItemBuild), agents: []sessions.Session{working},
			lines: []SessionLine{line("ancienne", "ccccccc3", "done", "c")}},
		{name: "ligne finie qui cite la carte, session encore vivante", item: card(ItemBuild),
			agents: []sessions.Session{working, reviewer},
			lines:  []SessionLine{line("relecteur", "ccccccc3", "done", "c")}},
		{name: "ligne qui cite une autre carte", item: card(ItemBuild), agents: []sessions.Session{working},
			lines: []SessionLine{line("autre", "ccccccc3", "run", "absente")}},
		{name: "session de revue, aucune contradiction", item: card(ItemReview), agents: []sessions.Session{working, reviewer},
			lines: []SessionLine{review("review-125", "ccccccc3", "c")}},
		{name: "session de revue, aucune contradiction, carte en implémentation", item: card(ItemBuild, pr1, pr2),
			agents: []sessions.Session{working, reviewer}, lines: []SessionLine{review("review-141", "ccccccc3", "c")}},
		{name: "session de revue, aucune contradiction, carte en conception", item: card(ItemDesign),
			agents: []sessions.Session{working, reviewer}, lines: []SessionLine{review("review-9", "ccccccc3", "c")}},
		{name: "relecteur arrêté", item: card(ItemReview), agents: []sessions.Session{working},
			lines: []SessionLine{review("review-125", "ccccccc3", "c")}},
		{name: "autre worker sur une carte en relecture", item: card(ItemReview), agents: []sessions.Session{working, reviewer},
			lines: []SessionLine{{Name: "autre", SessionID: "ccccccc3", State: "run", Item: "c", Role: "worker"}},
			want:  []ContradictionKind{WorkedBy}, wantText: "travaillée par autre"},
		{name: "session arrêtée et PR fusionnée", item: card(ItemBuild, pr1),
			agents: []sessions.Session{agent("aaaaaaa1", "stopped", "")}, prs: map[string]PRState{pr1: PRMerged},
			want: []ContradictionKind{SessionEnded, PRMergedEarly}},
		{name: "ligne sans id rattachée par nom à une session arrêtée : plus de travaillée par",
			item: card(ItemBuild), agents: []sessions.Session{working, {ID: "cccccccc-1111-4111-8111-111111111111", ShortID: "ccccccc3", Name: "autre", State: "stopped"}},
			lines: []SessionLine{{Name: "autre", State: "run", Item: "c"}}},
		// Non-régression : l'ancien code ignorait déjà toute ligne reviewer ; ce cas passerait aussi sur lui.
		{name: "ligne reviewer rattachée à la session du chef : ignorée",
			item: card(ItemBuild), agents: []sessions.Session{working, {ID: "dddddddd-1111-4111-8111-111111111111", ShortID: "ddddddd4", Name: "chef", Status: "busy", State: "working"}},
			lines: []SessionLine{review("chef", "ddddddd4", "c")}},
		{name: "assignée interactive sans ligne, par début d'UUID", item: card(ItemBuild),
			agents: []sessions.Session{{ID: "aaaaaaa1-2222-4222-8222-222222222222", Status: "idle", State: "working"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			snap := Snapshot{Items: []Item{tt.item}, Sessions: tt.lines}
			j := Join(snap, SessionView{Known: !tt.unknown, Sessions: tt.agents}, "chef")
			got := Contradictions(context.Background(), snap, j, &fakeForge{states: tt.prs})
			var kinds []ContradictionKind
			for _, c := range got["c"] {
				kinds = append(kinds, c.Kind)
			}
			if !slices.Equal(kinds, tt.want) {
				t.Fatalf("contradictions = %+v, want %v", got["c"], tt.want)
			}
			if tt.wantText != "" && got["c"][0].Text != tt.wantText {
				t.Errorf("texte = %q, want %q", got["c"][0].Text, tt.wantText)
			}
			if len(got) > 1 || (len(tt.want) == 0 && len(got) != 0) {
				t.Errorf("cartes signalées = %v", got)
			}
		})
	}
}

func TestContradictionsAsksForgeOnlyForCardsInProgress(t *testing.T) {
	t.Parallel()
	snap := Snapshot{Items: []Item{
		{ID: "a", State: ItemBuild, PRs: []string{pr1}},
		{ID: "b", State: ItemTrial, PRs: []string{pr2}},
		{ID: "d", State: ItemDone, PRs: []string{"https://github.com/o/r/pull/3"}},
		{ID: "e", State: ItemReview, PRs: []string{"https://github.com/o/r/pull/4"}},
	}}
	f := &fakeForge{}
	Contradictions(context.Background(), snap, Joined{}, f)
	slices.Sort(f.asked)
	if want := []string{pr1, "https://github.com/o/r/pull/4"}; !slices.Equal(f.asked, want) {
		t.Errorf("URL demandées = %v, want %v", f.asked, want)
	}
}

func TestContradictionsWithoutForge(t *testing.T) {
	t.Parallel()
	snap := Snapshot{Items: []Item{{ID: "a", State: ItemBuild, PRs: []string{pr1}}}}
	if got := Contradictions(context.Background(), snap, Joined{}, nil); len(got) != 0 {
		t.Errorf("contradictions = %v, want aucune", got)
	}
}

func TestContradictionsWorkedByOrder(t *testing.T) {
	t.Parallel()
	item := Item{ID: "c", State: ItemBuild, Assignee: "w", AssigneeID: "aaaaaaa1"}
	// Le tableau réel rend ses lignes par nom ; ici dans l'ordre inverse : le domaine trie lui-même.
	lines := []SessionLine{
		{Name: "b-autre", SessionID: "bbbbbbb2", State: "run", Item: "c"},
		{Name: "a-autre", SessionID: "ccccccc3", State: "run", Item: "c"},
	}
	work := agent("aaaaaaa1", "working", "busy")
	for _, tc := range []struct{ b, a sessions.Status }{{"busy", "idle"}, {"idle", "busy"}} {
		snap := Snapshot{Items: []Item{item}, Sessions: lines}
		view := SessionView{Known: true, Sessions: []sessions.Session{work, agent("bbbbbbb2", "working", tc.b), agent("ccccccc3", "working", tc.a)}}
		got := Contradictions(context.Background(), snap, Join(snap, view, "chef"), nil)["c"]
		var texts []string
		for _, c := range got {
			texts = append(texts, c.Text)
		}
		if want := []string{"travaillée par a-autre", "travaillée par b-autre"}; !slices.Equal(texts, want) {
			t.Fatalf("b=%s a=%s : %v, attendu %v", tc.b, tc.a, texts, want)
		}
	}
}
