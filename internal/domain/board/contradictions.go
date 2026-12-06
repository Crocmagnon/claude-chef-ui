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
	AllClosed     ContradictionKind = "all-closed"
	WorkedBy      ContradictionKind = "worked-by"
	// ReviewedBy n'est pas une contradiction : la session de revue posée sur une carte, quel que soit
	// son état (une carte à plusieurs PR reste en build pendant la relecture de l'une), que la page
	// montre sans alerte, là où elle montrerait « travaillée par ».
	ReviewedBy ContradictionKind = "reviewed-by"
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
		if needsAssignee(it.State) && view.Known && it.AssigneeID != "" &&
			sessionEnded(it.AssigneeID, lineOf(it.AssigneeID, s.Sessions), view.Sessions) {
			cs = append(cs, Contradiction{SessionEnded, "session arrêtée"})
		}
		cs = append(cs, prContradictions(it, prs)...)
		for _, l := range s.Sessions {
			if l.Item != it.ID || l.State == "done" || string(l.Name) == it.Assignee ||
				(it.AssigneeID != "" && l.SessionID == it.AssigneeID) {
				continue
			}
			if view.Known && l.SessionID != "" && sessionEnded(l.SessionID, l, view.Sessions) {
				continue
			}
			if l.Role == RoleReviewer {
				cs = append(cs, Contradiction{ReviewedBy, "relue par " + string(l.Name)})
				continue
			}
			cs = append(cs, Contradiction{WorkedBy, "travaillée par " + string(l.Name)})
		}
		if len(cs) > 0 {
			out[it.ID] = cs
		}
	}
	return out
}

func prContradictions(it Item, prs map[string]PRState) []Contradiction {
	merged, live, closed := 0, 0, 0
	for _, u := range it.PRs {
		switch prs[u] {
		case PRMerged:
			merged++
			live++
		case PRClosed: // abandonnée : ne compte pas
			closed++
		default:
			live++
		}
	}
	// Une PR d'état inconnu ou ouverte (brouillon compris) est vivante : la carte n'est signalée que
	// quand toutes ses PR non abandonnées sont fusionnées.
	switch {
	case (it.State == ItemDesign || it.State == ItemBuild) && merged > 0 && merged == live && !it.MorePRs:
		return []Contradiction{{PRMergedEarly, "PR fusionnée"}}
	case it.State == ItemReview && merged > 0 && merged == live:
		return []Contradiction{{AllMerged, "fusionnée, à passer À tester"}}
	case it.State == ItemReview && closed > 0 && closed == len(it.PRs):
		return []Contradiction{{AllClosed, "PR fermée sans fusion"}}
	}
	return nil
}

// sessionEnded : la session d'id court id, de ligne l (zéro sans ligne), est arrêtée, finie ou
// absente de la vue, comme l'état déduit de la page (stateOf,
// docs/plans/2026-12-05-software-factory-design.md, § 3). Une session finie mais vivante dont la
// ligne dit you ou hold attend Gabriel : elle n'est pas finie.
func sessionEnded(id sessions.ShortID, l SessionLine, view []sessions.Session) bool {
	a, ok := findSession(id, l.Name, view)
	switch {
	case !ok, a.State == "stopped", a.State == "failed", !a.Live():
		return true
	case a.State == "done":
		return l.State != "you" && l.State != "hold"
	}
	return false
}

// findSession retrouve une session comme joinSessions de la page : par id court, par début d'UUID
// pour une session sans id court (interactive), puis par le nom de la ligne parmi les sessions sans
// id court, la vivante d'abord.
func findSession(id sessions.ShortID, name ID, view []sessions.Session) (sessions.Session, bool) {
	for _, a := range view {
		if a.ShortID == id || (a.ShortID == "" && strings.HasPrefix(string(a.ID), string(id))) {
			return a, true
		}
	}
	var found *sessions.Session
	for i, a := range view {
		if name == "" || a.ShortID != "" || a.Name != string(name) {
			continue
		}
		if a.Live() {
			return a, true
		}
		if found == nil {
			found = &view[i]
		}
	}
	if found == nil {
		return sessions.Session{}, false
	}
	return *found, true
}

func lineOf(id sessions.ShortID, lines []SessionLine) SessionLine {
	for _, l := range lines {
		if l.SessionID == id {
			return l
		}
	}
	return SessionLine{}
}
