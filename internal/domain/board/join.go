package board

import (
	"slices"
	"strings"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// EntryState : l'état d'une session tel que la page le montre. claude agents l'emporte sur ce que
// la ligne du tableau ne peut pas savoir (arrêtée, finie, bloquée, en train de travailler) ; au
// repos, la ligne dit pourquoi.
type EntryState string

const (
	EntryStopped EntryState = "stopped"
	EntryDone    EntryState = "done"
	EntryBlocked EntryState = "blocked"
	EntryYou     EntryState = "you"
	EntryRun     EntryState = "run"
	EntryHold    EntryState = "hold"
	EntryIdle    EntryState = "idle"
)

// Entry : une session de la vue, une ligne du tableau, ou les deux rattachées.
type Entry struct {
	Session  *sessions.Session // nil : ligne sans session
	Line     *SessionLine      // nil : session sans ligne
	State    EntryState
	LineSays SessionState // l'état de la ligne quand il contredit State ; "" sinon
}

// Ended : la session est arrêtée ou finie.
func (e Entry) Ended() bool { return e.State == EntryStopped || e.State == EntryDone }

// Carries : l'entrée porte l'id court id, par sa ligne, par sa session, ou, pour une session sans
// id court (interactive), par le début de son UUID. Un id vide n'est porté par personne.
func (e Entry) Carries(id sessions.ShortID) bool {
	if id == "" {
		return false
	}
	if e.Line != nil && e.Line.SessionID == id {
		return true
	}
	if e.Session == nil {
		return false
	}
	return e.Session.ShortID == id || (e.Session.ShortID == "" && strings.HasPrefix(string(e.Session.ID), string(id)))
}

// Joined : les sessions de la vue rattachées aux lignes du tableau, groupées. Known est repris de
// la vue : faux, l'absence d'une session ne prouve rien.
type Joined struct {
	Known       bool
	Chef        *Entry
	Live, Ended []Entry
}

// defaultChefName : le nom de la session du chef quand -chef-name ne le dit pas.
const defaultChefName = "chef"

// Join rattache les lignes du tableau aux sessions de la vue (par id, puis par nom), désigne le
// chef (chefName, vide : « chef ») et range les entrées : celle du chef, les vivantes, les
// terminées. La vue est triée par sessions.Sort sur une copie.
func Join(s Snapshot, view SessionView, chefName string) Joined {
	if chefName == "" {
		chefName = defaultChefName
	}
	agents := slices.Clone(view.Sessions)
	sessions.Sort(agents)
	used := make([]bool, len(agents))
	lineOf := make([]*SessionLine, len(agents))
	take := func(match func(a sessions.Session) bool) int {
		for i, a := range agents {
			if !used[i] && match(a) {
				used[i] = true
				return i
			}
		}
		return -1
	}

	// Par id d'abord, exact (id court ou UUID), puis par début d'UUID pour les sessions sans id
	// court (interactives) : un début d'UUID ne prend pas la ligne d'une session qui l'a en id court.
	var noExact, unmatched, orphans []int
	for li, l := range s.Sessions {
		i := -1
		if l.SessionID != "" {
			i = take(func(a sessions.Session) bool {
				return a.ShortID == l.SessionID || string(a.ID) == string(l.SessionID)
			})
		}
		if i < 0 {
			noExact = append(noExact, li)
		} else {
			lineOf[i] = &s.Sessions[li]
		}
	}
	for _, li := range noExact {
		l := s.Sessions[li]
		i := -1
		if len(l.SessionID) == 8 {
			i = take(func(a sessions.Session) bool {
				return a.ShortID == "" && strings.HasPrefix(string(a.ID), string(l.SessionID))
			})
		}
		if i < 0 {
			unmatched = append(unmatched, li)
		} else {
			lineOf[i] = &s.Sessions[li]
		}
	}
	// Par nom : les lignes sans id de session, et celles dont l'id ne correspond à aucune session de
	// la vue quand la session du même nom n'a pas d'id court. Jamais une session qui a un id court
	// pour une ligne qui a un id. Une session vivante d'abord : une arrêtée peut porter le même nom.
	for _, li := range unmatched {
		l := s.Sessions[li]
		byName := func(a sessions.Session) bool {
			return string(a.Name) == string(l.Name) && (l.SessionID == "" || a.ShortID == "")
		}
		i := take(func(a sessions.Session) bool { return a.Live() && byName(a) })
		if i < 0 {
			i = take(byName)
		}
		if i < 0 {
			orphans = append(orphans, li)
		} else {
			lineOf[i] = &s.Sessions[li]
		}
	}

	chefAt := chefIndex(agents, s.Chef.ChefSessionID, chefName)
	j := Joined{Known: view.Known}
	for i := range agents {
		e := newEntry(&agents[i], lineOf[i], view.Known)
		switch {
		case i == chefAt:
			j.Chef = &e
		case agents[i].Live() && !e.Ended():
			j.Live = append(j.Live, e)
		default:
			j.Ended = append(j.Ended, e)
		}
	}
	for _, li := range orphans {
		e := newEntry(nil, &s.Sessions[li], view.Known)
		if e.Ended() {
			j.Ended = append(j.Ended, e)
		} else {
			j.Live = append(j.Live, e)
		}
	}
	return j
}

// chefIndex : la session vivante qui porte chefID, sinon la vivante nommée chefName, sinon celle
// qui porte chefID (périmée) ; -1 sans chef.
func chefIndex(agents []sessions.Session, chefID sessions.ShortID, chefName string) int {
	isChefID := func(a sessions.Session) bool {
		return chefID != "" && (a.ShortID == chefID || string(a.ID) == string(chefID))
	}
	for _, match := range []func(a sessions.Session) bool{
		func(a sessions.Session) bool { return a.Live() && isChefID(a) },
		func(a sessions.Session) bool { return a.Live() && a.Name == chefName },
		isChefID,
	} {
		if i := slices.IndexFunc(agents, match); i >= 0 {
			return i
		}
	}
	return -1
}

// newEntry copie la session et la ligne : l'entrée ne pointe pas dans les tranches de l'appelant.
func newEntry(a *sessions.Session, l *SessionLine, known bool) Entry {
	e := Entry{}
	if a != nil {
		c := *a
		e.Session = &c
	}
	if l != nil {
		c := *l
		e.Line = &c
	}
	e.State = stateOf(e.Session, e.Line, known)
	// Une ligne done sur une session arrêtée est normale : le chef arrête les sessions finies.
	asked := lineStateOf(e.Line)
	if asked != "" && string(asked) != string(e.State) && (asked != "done" || e.State != EntryStopped) {
		e.LineSays = asked
	}
	return e
}

// lineStateOf : l'état que dit la ligne ; vide sans ligne.
func lineStateOf(l *SessionLine) SessionState {
	if l == nil {
		return ""
	}
	switch l.State {
	case "you", "run", "hold", "done":
		return l.State
	}
	return ""
}

// stateOf : l'état de la session s (nil : ligne sans session) et de sa ligne l (nil : sans ligne).
// known faux : la vue n'a pas pu être lue, l'absence de session ne prouve rien.
func stateOf(s *sessions.Session, l *SessionLine, known bool) EntryState {
	asked := lineStateOf(l)
	if s == nil {
		// Un id de session que la vue ne connaît plus : la session n'existe plus, sa ligne est périmée.
		if known && l != nil && l.SessionID != "" && asked != "" && asked != "done" {
			return EntryStopped
		}
		if asked != "" {
			return EntryState(asked)
		}
		return EntryIdle
	}
	switch {
	case s.State == "stopped" || s.State == "failed" || (!s.Live() && s.State != "done"):
		return EntryStopped
	case s.State == "done":
		if s.Live() && (asked == "you" || asked == "hold") {
			return EntryState(asked)
		}
		return EntryDone
	case s.WaitingFor == "permission prompt":
		return EntryBlocked
	case s.Status == "waiting":
		return EntryYou
	case s.Status == "busy":
		return EntryRun
	case asked != "":
		return EntryState(asked)
	case s.State == "blocked":
		return EntryYou
	}
	return EntryIdle
}

// All : le chef s'il existe, puis les vivantes, puis les terminées.
func (j Joined) All() []Entry {
	out := make([]Entry, 0, 1+len(j.Live)+len(j.Ended))
	if j.Chef != nil {
		out = append(out, *j.Chef)
	}
	out = append(out, j.Live...)
	return append(out, j.Ended...)
}

// Assignee : la session assignée à la carte, retrouvée par id et jamais par nom (une passation
// reprend le nom).
func (j Joined) Assignee(it Item) (Entry, bool) {
	for _, e := range j.All() {
		if e.Carries(it.AssigneeID) {
			return e, true
		}
	}
	return Entry{}, false
}

// isAssignee : l'entrée est l'assignée de la carte, par le nom de sa ligne ou par id. Un relecteur
// qui est l'assignée n'est pas « un autre ».
func isAssignee(e Entry, it Item) bool {
	return (e.Line != nil && string(e.Line.Name) == it.Assignee) || e.Carries(it.AssigneeID)
}

// Reviewers : les sessions de revue de la carte, non assignées, ni finies ni arrêtées, dont la
// ligne n'est pas done (un processus qui travaille a l'état « travaille » même si sa ligne est
// done) ; triées par nom de carte.
func (j Joined) Reviewers(it Item) []Entry {
	var out []Entry
	for _, e := range j.Live {
		if e.Line != nil && e.Line.Role == RoleReviewer && e.Line.Item == it.ID && e.Line.State != "done" &&
			!isAssignee(e, it) {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b Entry) int { return strings.Compare(cardName(a), cardName(b)) })
	return out
}

// cardName : le nom que la page donne à la carte d'une session ; « (sans nom) » pour une session
// sans nom, le nom de la ligne pour une ligne sans session.
func cardName(e Entry) string {
	if e.Session != nil {
		if e.Session.Name == "" {
			return "(sans nom)"
		}
		return e.Session.Name
	}
	return string(e.Line.Name)
}
