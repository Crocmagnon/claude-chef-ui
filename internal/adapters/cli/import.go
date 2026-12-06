package cli

import (
	"bytes"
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
	// Unknown : champs ou collections non versés ("notes/x.foo").
	Unknown []string
	// Derived : champs tirés d'un autre champ (titre depuis le texte "notes/y.title", déployé
	// dans la note "resources/r.deployed").
	Derived []string
	// Invalid : entrées refusées ("notes/z : titre et texte absents") ; non vide, rien n'est importé.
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

const exportShape = `forme attendue : {"<collection>": [{"id": …, "data": {…}}…]}`

// ReadExport convertit l'export de la page artifact, {"<collection>": [{"id", "data"}…]}, en
// tableau. L'erreur dit un export illisible ou ambigu (clé en double, données après l'objet) ;
// les entrées invalides vont dans le rapport.
func ReadExport(r io.Reader) (board.Snapshot, ImportReport, error) {
	refuse := func(format string, a ...any) (board.Snapshot, ImportReport, error) {
		return board.Snapshot{}, ImportReport{}, fmt.Errorf(format, a...)
	}
	dec := json.NewDecoder(r)
	export, dup, err := readObject(dec)
	if err != nil {
		return refuse("export illisible : %v (%s)", err, exportShape)
	}
	if dup != nil {
		return refuse("clé en double : %s", *dup)
	}
	if _, err := dec.Token(); err != io.EOF {
		return refuse("export illisible : données après l'objet")
	}
	var snap board.Snapshot
	rep := ImportReport{Counts: map[string]int{}}
	for coll, list := range export {
		var entries []json.RawMessage
		if err := json.Unmarshal(list, &entries); err != nil {
			return refuse("export illisible : %s : liste d'entrées attendue (%s)", coll, exportShape)
		}
		if coll == "later" {
			if len(entries) > 0 {
				return refuse("import refusé, rien n'est écrit : %s", laterRemoved)
			}
			continue
		}
		rep.Counts[coll] = len(entries)
		ids := map[string]bool{}
		for i, rawEntry := range entries {
			env, dup, err := readObject(json.NewDecoder(bytes.NewReader(rawEntry)))
			if err != nil {
				return refuse("export illisible : %s, entrée %d : %v (%s)", coll, i+1, err, exportShape)
			}
			var id string
			if v, ok := env["id"]; ok && json.Unmarshal(v, &id) != nil {
				return refuse("export illisible : %s, entrée %d : id texte attendu, lu %s", coll, i+1, v)
			}
			path := coll + "/" + id
			if dup != nil {
				return refuse("clé en double : %s.%s", path, *dup)
			}
			var data map[string]json.RawMessage
			if v, ok := env["data"]; ok && string(v) != "null" {
				if data, dup, err = readObject(json.NewDecoder(bytes.NewReader(v))); err != nil {
					return refuse("export illisible : %s.data : %v", path, err)
				}
				if dup != nil {
					return refuse("clé en double : %s.%s", path, *dup)
				}
			}
			for k := range env {
				if k != "id" && k != "data" {
					rep.Unknown = append(rep.Unknown, path+"."+k)
				}
			}
			e := &entry{path: path, data: data, seen: map[string]bool{}, rep: &rep}
			if ids[id] {
				e.fail("identifiant en double")
			}
			ids[id] = true
			switch coll {
			case "points":
				e.add(func() { snap.Points = append(snap.Points, e.point()) })
			case "sessions":
				e.add(func() { snap.Sessions = append(snap.Sessions, e.session()) })
			case "resources":
				e.add(func() { snap.Resources = append(snap.Resources, e.resource()) })
			case "notes":
				e.add(func() { snap.Notes = append(snap.Notes, e.note()) })
			case "done":
				e.add(func() { snap.Done = append(snap.Done, e.done()) })
			case "rules":
				e.add(func() { snap.Rules = append(snap.Rules, e.rule()) })
			case "items":
				e.add(func() { snap.Items = append(snap.Items, e.item()) })
			case "meta":
				if id != "chef" {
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

// readObject lit un objet JSON clé par clé, parce qu'un décodage en map garderait sans le dire la
// dernière valeur d'une clé en double ; dup nomme la première, nil sans doublon (la clé vide en
// est une).
func readObject(dec *json.Decoder) (m map[string]json.RawMessage, dup *string, err error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, nil, err
	}
	if tok != json.Delim('{') {
		return nil, nil, fmt.Errorf("objet attendu, lu %v", tok)
	}
	m = map[string]json.RawMessage{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		key, _ := tok.(string) // dans un objet, le décodeur ne rend que des clés texte
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		if _, seen := m[key]; seen && dup == nil {
			dup = &key
		}
		m[key] = v
	}
	if _, err := dec.Token(); err != nil {
		return nil, nil, err
	}
	return m, dup, nil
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

// parseAt lit un --at. Une date sans heure vaut midi à Paris, mais celle d'aujourd'hui, avant
// midi, vaut maintenant : le service refuse une date après maintenant.
func parseAt(s string, now time.Time) (time.Time, error) {
	t, err := parseDate(s, 12)
	if err != nil {
		return time.Time{}, err
	}
	_, dateOnly := time.ParseInLocation(time.DateOnly, s, paris())
	if dateOnly == nil && t.After(now) && t.In(paris()).Format(time.DateOnly) == now.In(paris()).Format(time.DateOnly) {
		return now, nil
	}
	return t, nil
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

func (e *entry) role() board.Role {
	r, err := board.ParseRole(e.str("role"))
	if err != nil {
		e.fail("role : %v", err)
	}
	return r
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
		UpdatedAt: e.date("updatedAt"), Item: board.ID(e.str("item")), Replies: e.replies(),
	}
	kind, err := board.ParsePointKind(e.str("kind"))
	e.check(err)
	p.Kind, p.Title = kind, e.title(p.Context)
	p.Open = e.boolean("open", p.ClosedAt.IsZero())
	switch {
	case p.Open && !p.ClosedAt.IsZero():
		e.fail("open vrai avec un closedAt : point ouvert ou fermé ?")
	case !p.Open && p.ClosedAt.IsZero():
		e.fail("open faux sans closedAt : donne la date de fermeture, ou open vrai")
	}
	return p
}

func (e *entry) session() board.SessionLine {
	l := board.SessionLine{
		Name: e.id(), SessionID: e.shortID("sessionId"), Repo: e.str("repo"), Worktree: e.str("worktree"),
		PR: e.str("pr"), Role: e.role(), Label: e.str("label"), Now: e.str("now"), UpdatedAt: e.date("updatedAt"),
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
	r := board.Resource{
		ID: e.id(), Name: e.str("name"), Holder: e.str("holder"), Queue: e.list("queue"),
		Note: e.str("note"), UpdatedAt: e.date("updatedAt"),
	}
	// Le domaine n'a pas de champ « déployé » : sa valeur rejoint la note.
	if deployed := e.str("deployed"); strings.TrimSpace(deployed) != "" {
		line := "déployé : " + deployed
		if strings.TrimSpace(r.Note) != "" {
			line = r.Note + "\n" + line
		}
		r.Note = line
		e.rep.Derived = append(e.rep.Derived, e.path+".deployed")
	}
	return r
}

func (e *entry) note() board.Note {
	n := board.Note{ID: e.id(), Text: e.str("text"), UpdatedAt: e.date("updatedAt")}
	n.Title = e.title(n.Text)
	return n
}

func (e *entry) done() board.DoneItem {
	d := board.DoneItem{ID: e.id(), Text: e.str("text"), At: e.date("at"), UpdatedAt: e.date("updatedAt")}
	d.Title = e.title(d.Text)
	if v, present := e.raw("at"); !present || string(v) == `""` {
		e.fail("at absent")
	}
	return d
}

func (e *entry) rule() board.Rule {
	r := board.Rule{ID: e.id(), Text: e.str("text"), Given: e.str("given"), UpdatedAt: e.date("updatedAt")}
	r.Title = e.title(r.Text)
	return r
}

// integer lit un entier ; absent : 0.
func (e *entry) integer(name string) int {
	v, ok := e.raw(name)
	if !ok {
		return 0
	}
	var n int
	if err := json.Unmarshal(v, &n); err != nil {
		e.fail("%s : entier attendu, lu %s", name, v)
	}
	return n
}

// replies lit les réponses d'un point, comme list points --json les sert ; pos est ignorée (la
// position vient de l'ordre).
func (e *entry) replies() []board.Reply {
	v, ok := e.raw("replies")
	if !ok {
		return nil
	}
	var in []struct {
		At          string `json:"at"`
		Text        string `json:"text"`
		ForwardedAt string `json:"forwardedAt"`
	}
	if err := json.Unmarshal(v, &in); err != nil {
		e.fail("replies : liste de {at, text, forwardedAt} attendue : %v", err)
		return nil
	}
	var out []board.Reply
	for i, r := range in {
		rep := board.Reply{Text: r.Text}
		var err error
		if rep.At, err = parseDate(r.At, 0); err != nil {
			e.fail("replies[%d].at : %v", i, err)
		}
		if r.ForwardedAt != "" {
			if rep.ForwardedAt, err = parseDate(r.ForwardedAt, 0); err != nil {
				e.fail("replies[%d].forwardedAt : %v", i, err)
			}
		}
		out = append(out, rep)
	}
	return out
}

// item lit une carte. L'import est le seul chemin qui crée une carte dans n'importe quel état ;
// assigneeId n'est pas lu : le service le recopie de la ligne de session de l'assigné.
func (e *entry) item() board.Item {
	it := board.Item{
		ID: e.id(), Project: board.ID(e.str("project")), Text: e.str("text"), Rank: e.integer("rank"),
		Assignee: e.str("assignee"), PRs: e.list("prs"), Note: board.Line(e.str("note")),
		Waiting: board.Line(e.str("waiting")), Due: board.Due(e.str("due")),
		CreatedAt: e.date("createdAt"), StateAt: e.date("stateAt"), UpdatedAt: e.date("updatedAt"),
		Status: e.str("status"), StatusAt: e.date("statusAt"), StatusBy: e.str("statusBy"), WaitingAt: e.date("waitingAt"), ReadAt: e.date("readAt"),
		MorePRs: e.boolean("morePrs", false), Requested: board.Line(e.str("requested")), CreatedBy: e.str("createdBy"),
		NoteBy: e.str("noteBy"), NoteAt: e.date("noteAt"), NoteSendback: e.boolean("noteSendback", false),
	}
	e.raw("newAt") // calculé par le serveur : relu pour ne pas être « inconnu », jamais importé
	it.Title = e.title(it.Text)
	state, err := board.ParseItemState(e.str("state"))
	e.check(err)
	it.State = state
	return it
}

func (e *entry) chef() board.ChefMeta {
	return board.ChefMeta{
		Word: e.str("word"), WordAt: e.date("wordAt"), CheckedAt: e.date("checkedAt"),
		ChefSessionID: e.shortID("chefSessionId"), Reminders: e.lines("reminders"),
		Pause: board.PauseLevel(e.str("pause")), PauseAt: e.date("pauseAt"),
		UpdatedAt: e.date("updatedAt"),
	}
}
