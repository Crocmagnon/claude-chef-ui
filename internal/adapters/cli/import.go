package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// ImportReport dit ce que l'import a lu de l'export, et ce qu'il n'a pas versé tel quel.
type ImportReport struct {
	Counts map[string]int // entrées par collection de l'export
	// Unknown : champs ou collections non versés ("later/x.foo").
	Unknown []string
	// Derived : titres tirés de la première ligne du texte ("notes/y.title").
	Derived []string
	// Invalid : entrées refusées ("later/z : titre et texte absents") ; non vide, rien n'est importé.
	Invalid []string
}

const derivedTitleRunes = 60

// paris : cmd/chef-board embarque time/tzdata, la recherche ne dépend donc pas de l'hôte.
var paris = sync.OnceValue(func() *time.Location {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		panic(err)
	}
	return loc
})

type exportEntry struct {
	ID   string                     `json:"id"`
	Data map[string]json.RawMessage `json:"data"`
}

// ReadExport convertit l'export de la page artifact, {"<collection>": [{"id", "data"}…]}, en
// tableau. L'erreur ne dit qu'un export illisible ; les entrées invalides vont dans le rapport.
func ReadExport(r io.Reader) (board.Snapshot, ImportReport, error) {
	var export map[string][]exportEntry
	if err := json.NewDecoder(r).Decode(&export); err != nil {
		return board.Snapshot{}, ImportReport{}, fmt.Errorf(`export illisible : %w (forme attendue : {"<collection>": [{"id": …, "data": {…}}…]})`, err)
	}
	var snap board.Snapshot
	rep := ImportReport{Counts: map[string]int{}}
	for coll, entries := range export {
		rep.Counts[coll] = len(entries)
		ids := map[string]bool{}
		for _, raw := range entries {
			e := &entry{path: coll + "/" + raw.ID, data: raw.Data, seen: map[string]bool{}, rep: &rep}
			if ids[raw.ID] {
				e.fail("identifiant en double")
			}
			ids[raw.ID] = true
			switch coll {
			case "points":
				e.add(func() { snap.Points = append(snap.Points, e.point()) })
			case "sessions":
				e.add(func() { snap.Sessions = append(snap.Sessions, e.session()) })
			case "resources":
				e.add(func() { snap.Resources = append(snap.Resources, e.resource()) })
			case "later":
				e.add(func() { snap.Later = append(snap.Later, e.later()) })
			case "notes":
				e.add(func() { snap.Notes = append(snap.Notes, e.note()) })
			case "done":
				e.add(func() { snap.Done = append(snap.Done, e.done()) })
			case "rules":
				e.add(func() { snap.Rules = append(snap.Rules, e.rule()) })
			case "meta":
				if raw.ID != "chef" {
					rep.Unknown = append(rep.Unknown, e.path)
					continue
				}
				e.add(func() { snap.Chef = e.chef() })
			default:
				rep.Unknown = append(rep.Unknown, e.path)
			}
		}
	}
	for _, l := range [][]string{rep.Unknown, rep.Derived, rep.Invalid} {
		slices.Sort(l)
	}
	return snap, rep, nil
}

// entry lit les champs d'une entrée de l'export et note ses erreurs.
type entry struct {
	path string
	data map[string]json.RawMessage
	seen map[string]bool
	errs []string
	rep  *ImportReport
}

func (e *entry) fail(format string, a ...any) { e.errs = append(e.errs, fmt.Sprintf(format, a...)) }

// add lit et verse l'entrée par read, puis note ses champs inconnus et ses erreurs. Une entrée
// invalide est versée aussi : le rapport non vide empêche tout l'import.
func (e *entry) add(read func()) {
	read()
	for name := range e.data {
		if !e.seen[name] {
			e.rep.Unknown = append(e.rep.Unknown, e.path+"."+name)
		}
	}
	if len(e.errs) > 0 {
		e.rep.Invalid = append(e.rep.Invalid, e.path+" : "+strings.Join(e.errs, " ; "))
	}
}

func (e *entry) id() board.ID {
	id, err := board.ParseID(e.path[strings.IndexByte(e.path, '/')+1:])
	e.check(err)
	return id
}

func (e *entry) check(err error) {
	if err != nil {
		e.fail("%v", err)
	}
}

// raw rend la valeur du champ ; null vaut absent.
func (e *entry) raw(name string) (json.RawMessage, bool) {
	e.seen[name] = true
	v, ok := e.data[name]
	if !ok || string(v) == "null" {
		return nil, false
	}
	return v, true
}

func (e *entry) str(name string) string {
	v, ok := e.raw(name)
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		e.fail("%s : texte attendu, lu %s", name, v)
	}
	return s
}

// date lit une date RFC 3339, ou AAAA-MM-JJ à minuit heure de Paris.
func (e *entry) date(name string) time.Time {
	s := e.str(name)
	if s == "" {
		return time.Time{}
	}
	t, err := parseDate(s, 0)
	if err != nil {
		e.fail("%s : %v", name, err)
	}
	return t
}

// parseDate lit une date RFC 3339, ou AAAA-MM-JJ à l'heure hour de Paris ; le résultat est en UTC.
func parseDate(s string, hour int) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), nil
	}
	d, err := time.ParseInLocation("2006-01-02", s, paris())
	if err != nil {
		return time.Time{}, fmt.Errorf("date illisible : %q (RFC 3339, ou AAAA-MM-JJ)", s)
	}
	return d.Add(time.Duration(hour) * time.Hour).UTC(), nil
}

func (e *entry) boolean(name string, def bool) bool {
	v, ok := e.raw(name)
	if !ok {
		return def
	}
	var b bool
	if err := json.Unmarshal(v, &b); err != nil {
		e.fail("%s : booléen attendu, lu %s", name, v)
	}
	return b
}

// priority lit un nombre ou un texte de 1 à 3 ; absent : pas triée.
func (e *entry) priority() board.Priority {
	v, ok := e.raw("priority")
	if !ok {
		return 0
	}
	var n int
	if err := json.Unmarshal(v, &n); err != nil {
		var s string
		if json.Unmarshal(v, &s) != nil || json.Unmarshal([]byte(s), &n) != nil {
			e.fail("priority : nombre de 1 à 3 attendu, lu %s", v)
			return 0
		}
	}
	p, err := board.ParsePriority(n)
	e.check(err)
	return p
}

// list lit une liste de textes, ou un texte coupé aux virgules.
func (e *entry) list(name string) []string {
	v, ok := e.raw(name)
	if !ok {
		return nil
	}
	var l []string
	if json.Unmarshal(v, &l) == nil {
		return l
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return splitList(s)
	}
	e.fail("%s : liste ou texte attendu, lu %s", name, v)
	return nil
}

// lines lit un texte, ou une liste jointe par des fins de ligne.
func (e *entry) lines(name string) string {
	v, ok := e.raw(name)
	if !ok {
		return ""
	}
	var l []string
	if json.Unmarshal(v, &l) == nil {
		return strings.Join(l, "\n")
	}
	return e.str(name)
}

func (e *entry) shortID(name string) sessions.ShortID {
	id, err := sessions.ParseShortID(e.str(name))
	if err != nil {
		e.fail("%s : %v", name, err)
	}
	return id
}

// title lit le titre, ou le tire de la première ligne non vide du champ text.
func (e *entry) title(text string) board.Title {
	s := e.str("title")
	if s == "" {
		for line := range strings.Lines(text) {
			if line = strings.TrimSpace(line); line != "" {
				s = line
				break
			}
		}
		if s == "" {
			e.fail("titre et texte absents")
			return ""
		}
		if r := []rune(s); len(r) > derivedTitleRunes {
			s = strings.TrimSpace(string(r[:derivedTitleRunes]))
		}
		e.rep.Derived = append(e.rep.Derived, e.path+".title")
	}
	t, err := board.ParseTitle(s)
	e.check(err)
	return t
}

func (e *entry) point() board.Point {
	p := board.Point{
		ID: e.id(), Author: e.str("author"), Session: e.str("session"), SessionID: e.shortID("sessionId"),
		Context: e.str("context"), Where: e.str("where"), Priority: e.priority(),
		CreatedAt: e.date("createdAt"), ClosedAt: e.date("closedAt"), Outcome: e.str("outcome"),
		UpdatedAt: e.date("updatedAt"),
	}
	kind, err := board.ParsePointKind(e.str("kind"))
	e.check(err)
	p.Kind, p.Title = kind, e.title(p.Context)
	p.Open = e.boolean("open", p.ClosedAt.IsZero())
	return p
}

func (e *entry) session() board.SessionLine {
	l := board.SessionLine{
		Name: e.id(), SessionID: e.shortID("sessionId"), Repo: e.str("repo"), Worktree: e.str("worktree"),
		PR: e.str("pr"), Label: e.str("label"), Now: e.str("now"), UpdatedAt: e.date("updatedAt"),
	}
	if name := e.str("name"); name != "" && name != string(l.Name) {
		e.fail("name %q différent de l'identifiant", name)
	}
	if s := e.str("state"); s != "" {
		state, err := board.ParseSessionState(s)
		e.check(err)
		l.State = state
	}
	return l
}

func (e *entry) resource() board.Resource {
	return board.Resource{
		ID: e.id(), Name: e.str("name"), Holder: e.str("holder"), Queue: e.list("queue"),
		Note: e.str("note"), UpdatedAt: e.date("updatedAt"),
	}
}

func (e *entry) later() board.LaterItem {
	l := board.LaterItem{
		ID: e.id(), Text: e.str("text"), When: e.str("when"), Project: e.str("project"),
		CreatedAt: e.date("createdAt"), UpdatedAt: e.date("updatedAt"),
	}
	kind, err := board.ParseLaterKind(e.str("kind"))
	e.check(err)
	due, err := board.ParseDue(e.str("due"))
	e.check(err)
	l.Kind, l.Due, l.Title = kind, due, e.title(l.Text)
	return l
}

func (e *entry) note() board.Note {
	n := board.Note{ID: e.id(), Text: e.str("text"), UpdatedAt: e.date("updatedAt")}
	n.Title = e.title(n.Text)
	return n
}

func (e *entry) done() board.DoneItem {
	d := board.DoneItem{ID: e.id(), Text: e.str("text"), At: e.date("at"), UpdatedAt: e.date("updatedAt")}
	d.Title = e.title(d.Text)
	if d.At.IsZero() {
		e.fail("at absent")
	}
	return d
}

func (e *entry) rule() board.Rule {
	r := board.Rule{ID: e.id(), Text: e.str("text"), Given: e.str("given"), UpdatedAt: e.date("updatedAt")}
	r.Title = e.title(r.Text)
	return r
}

func (e *entry) chef() board.ChefMeta {
	return board.ChefMeta{
		Word: e.str("word"), WordAt: e.date("wordAt"), CheckedAt: e.date("checkedAt"),
		ChefSessionID: e.shortID("chefSessionId"), Reminders: e.lines("reminders"),
		UpdatedAt: e.date("updatedAt"),
	}
}
