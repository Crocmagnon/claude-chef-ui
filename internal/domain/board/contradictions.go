package board

import (
	"context"
	"slices"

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
)

// Contradiction : ce qui contredit l'état d'une carte. Text est la phrase montrée sur la carte.
type Contradiction struct {
	Kind ContradictionKind
	Text string
}

// Contradictions croise chaque carte avec les sessions rattachées (Join), les lignes de session et
// la forge (nil : pas de forge), et rend celles des cartes qui sont contredites. Elle ne demande à
// la forge que les PR des cartes en cours.
func Contradictions(ctx context.Context, s Snapshot, j Joined, forge Forge) map[ID][]Contradiction {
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
	entries := j.All()
	out := map[ID][]Contradiction{}
	for _, it := range s.Items {
		if it.State == ItemDropped {
			continue
		}
		var cs []Contradiction
		if needsAssignee(it.State) && j.Known && it.AssigneeID != "" {
			if e, ok := j.Assignee(it); !ok || e.Ended() {
				cs = append(cs, Contradiction{SessionEnded, "session arrêtée"})
			}
		}
		cs = append(cs, prContradictions(it, prs)...)
		cs = append(cs, workedBy(it, entries)...)
		if len(cs) > 0 {
			out[it.ID] = cs
		}
	}
	return out
}

// workedBy : une contradiction par autre session qui travaille sur la carte, par nom de ligne (le
// tableau rend ses lignes par nom : l'ordre ne suit pas celui des sessions, qui change avec leur
// status). Une session de revue posée sur la carte n'en est pas une (une carte à plusieurs PR reste
// en build pendant la relecture de l'une) : la page lui met sa pastille.
func workedBy(it Item, entries []Entry) []Contradiction {
	var lines []string
	for _, e := range entries {
		if e.Line == nil || e.Line.Item != it.ID || e.Line.State == "done" || e.Line.Role == RoleReviewer ||
			isAssignee(e, it) || e.Ended() {
			continue
		}
		lines = append(lines, string(e.Line.Name))
	}
	slices.Sort(lines)
	var cs []Contradiction
	for _, name := range lines {
		cs = append(cs, Contradiction{WorkedBy, "travaillée par " + name})
	}
	return cs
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
