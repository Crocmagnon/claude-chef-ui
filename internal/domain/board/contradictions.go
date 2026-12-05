package board

import (
	"context"
	"strings"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// PRState : l'état d'une PR vu par la forge ; PRUnknown quand aucune forge ne sait le lire.
type PRState string

const (
	PRUnknown PRState = ""
	PROpen    PRState = "open"
	PRMerged  PRState = "merged"
	PRClosed  PRState = "closed"
)

// Forge lit l'état de PR. Une URL absente du résultat est d'état inconnu : la forge ne la sait pas
// lire, ou sa lecture a échoué. Elle ne déplace jamais une carte (choix 1A du plan backlog).
type Forge interface {
	PRStates(ctx context.Context, urls []string) map[string]PRState
}

// SessionView : les sessions de claude agents. Known faux : la vue n'a pas pu être lue, l'absence
// d'une session n'y prouve rien.
type SessionView struct {
	Known    bool
	Sessions []sessions.Session
}

type ContradictionKind string

const (
	SessionEnded  ContradictionKind = "session-ended"
	PRMergedEarly ContradictionKind = "pr-merged"
	AllMerged     ContradictionKind = "all-merged"
	WorkedBy      ContradictionKind = "worked-by"
)

// Contradiction : ce qui contredit l'état d'une carte. Text est la phrase montrée sur la carte.
type Contradiction struct {
	Kind ContradictionKind
	Text string
}

// Contradictions croise chaque carte avec la vue des sessions, les lignes de session et la forge
// (nil : pas de forge), et rend celles des cartes qui sont contredites. Elle ne demande à la forge
// que les PR des cartes en cours.
func Contradictions(ctx context.Context, s Snapshot, view SessionView, forge Forge) map[ID][]Contradiction {
	prs := map[string]PRState{}
	if forge != nil {
		var urls []string
		for _, it := range s.Items {
			if needsAssignee(it.State) {
				urls = append(urls, it.PRs...)
			}
		}
		if len(urls) > 0 {
			prs = forge.PRStates(ctx, urls)
		}
	}
	out := map[ID][]Contradiction{}
	for _, it := range s.Items {
		if it.State == ItemDropped {
			continue
		}
		var cs []Contradiction
		if needsAssignee(it.State) && view.Known && it.AssigneeID != "" && assigneeEnded(it, s.Sessions, view.Sessions) {
			cs = append(cs, Contradiction{SessionEnded, "session arrêtée"})
		}
		cs = append(cs, prContradictions(it, prs)...)
		for _, l := range s.Sessions {
			if l.Item == it.ID && string(l.Name) != it.Assignee && l.State != "done" {
				cs = append(cs, Contradiction{WorkedBy, "travaillée par " + string(l.Name)})
			}
		}
		if len(cs) > 0 {
			out[it.ID] = cs
		}
	}
	return out
}

func prContradictions(it Item, prs map[string]PRState) []Contradiction {
	merged := 0
	for _, u := range it.PRs {
		if prs[u] == PRMerged {
			merged++
		}
	}
	switch {
	case (it.State == ItemDesign || it.State == ItemBuild) && merged > 0:
		return []Contradiction{{PRMergedEarly, "PR fusionnée"}}
	case it.State == ItemReview && merged > 0 && merged == len(it.PRs):
		return []Contradiction{{AllMerged, "fusionnée, à passer À tester"}}
	}
	return nil
}

// assigneeEnded : la session assignée est arrêtée, finie ou absente de la vue, comme l'état déduit
// de la page (stateOf, docs/plans/2026-12-05-software-factory-design.md, § 3). Une session finie
// mais vivante dont la ligne dit you ou hold attend Gabriel : elle n'est pas finie.
func assigneeEnded(it Item, lines []SessionLine, view []sessions.Session) bool {
	id := it.AssigneeID
	for _, a := range view {
		if a.ShortID != id && (a.ShortID != "" || !strings.HasPrefix(string(a.ID), string(id))) {
			continue
		}
		switch {
		case a.State == "stopped" || a.State == "failed" || !a.Live():
			return true
		case a.State == "done":
			return !waitsForGabriel(id, lines)
		}
		return false
	}
	return true
}

func waitsForGabriel(id sessions.ShortID, lines []SessionLine) bool {
	for _, l := range lines {
		if l.SessionID == id {
			return l.State == "you" || l.State == "hold"
		}
	}
	return false
}
