package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// Execute exécute c : écrit par svc et confirme d'une ligne, ou lit et sort en texte ou en JSON.
func Execute(ctx context.Context, c Command, svc *board.Service, stdin io.Reader, stdout io.Writer) error {
	if c.Stdin != "" {
		b, err := io.ReadAll(stdin)
		if err != nil {
			return fmt.Errorf("lecture de l'entrée standard : %w", err)
		}
		c.Values[c.Stdin] = strings.TrimRight(string(b), "\r\n")
	}
	switch c.Object {
	case "list":
		return list(ctx, c, svc, stdout)
	case "get":
		if c.Collection == "handover" {
			return getHandover(ctx, c, svc, stdout)
		}
		return get(ctx, c, svc, stdout)
	case "import":
		return importExport(ctx, c.File, svc, stdin, stdout)
	case "wait":
		return errors.New("wait board se lance par cmd/chef-board : elle suit la base sans la créer ni la migrer et n'y écrit que ses battements")
	case "gesture":
		return gestureCommand(ctx, c, svc, stdout)
	case "blocker":
		return blockerCommand(ctx, c, svc, stdout)
	case "chef":
		if strings.HasPrefix(c.Verb, "handover ") {
			return handoverCommand(ctx, c, svc, stdout)
		}
	case "friction":
		if c.Verb == "import" {
			return importFrictions(ctx, c, svc, stdin, stdout)
		}
	}
	if err := write(ctx, c, svc); err != nil {
		return err
	}
	what := c.Object + " " + c.ID
	if c.ID == "" {
		what = c.Object
	}
	result := done[c.Object+" "+c.Verb]
	if c.Object == "item" && c.Verb == "add" && c.Values["requested"] != "" {
		result = "ajoutée prête"
	}
	_, err := fmt.Fprintf(stdout, "%s : %s\n", what, result)
	return err
}

var done = map[string]string{
	"point open": "ouvert", "point close": "fermé", "point priority": "priorité posée", "point edit": "corrigé", "point forwarded": "réponses marquées transmises",
	"session set": "à jour", "session rm": "supprimée", "resource set": "à jour", "resource rm": "supprimée",
	"note set": "à jour",
	"note rm":  "supprimée", "done add": "ajouté", "rule set": "à jour", "rule rm": "supprimée",
	"project set": "à jour", "project rm": "supprimé", "friction add": "ajoutée", "friction rm": "supprimée",
	"item add": "ajoutée à valider", "item set": "à jour", "item move": "déplacée", "item pr add": "PR ajoutée",
	"item status": "état écrit", "item rank": "rangée", "item rm": "retirée", "chef set": "à jour",
}

// gestureCommand : le chef marque les gestes du journal. done dit combien il en a marqué ; hold et
// release n'écrivent rien en cas de succès.
func gestureCommand(ctx context.Context, c Command, svc *board.Service, w io.Writer) error {
	if c.Verb == "done" {
		n, err := svc.MarkGesturesHandled(ctx, c.As, board.GestureID(c.Upto))
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%d %s\n", n, plural(n, "geste marqué traité", "gestes marqués traités"))
		return err
	}
	id, err := strconv.ParseInt(c.ID, 10, 64)
	if err != nil || id < 1 {
		return fmt.Errorf("geste %q : un identifiant entier à partir de 1 (chef-board list gestures)", c.ID)
	}
	if c.Verb == "hold" {
		return svc.HoldGesture(ctx, c.As, board.GestureID(id))
	}
	return svc.ReleaseGesture(ctx, c.As, board.GestureID(id))
}

// blockerCommand : le chef marque les épisodes de blocage. done dit combien il en a marqué.
func blockerCommand(ctx context.Context, c Command, svc *board.Service, w io.Writer) error {
	if c.Verb == "note" {
		return svc.NoteBlocker(ctx, c.As, board.BlockerID(c.BlockerIDs[0]), board.Line(c.Values["text"]))
	}
	ids := make([]board.BlockerID, len(c.BlockerIDs))
	for i, id := range c.BlockerIDs {
		ids[i] = board.BlockerID(id)
	}
	n, err := svc.MarkBlockersHandled(ctx, c.As, ids, c.Listed)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%d %s\n", n, plural(n, "épisode marqué traité", "épisodes marqués traités"))
	return err
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func write(ctx context.Context, c Command, svc *board.Service) error {
	v := func(name string) *string {
		if s, ok := c.Values[name]; ok {
			return &s
		}
		return nil
	}
	title := func() *board.Title {
		if s := v("title"); s != nil {
			t := board.Title(*s)
			return &t
		}
		return nil
	}
	shortID, err := parseShortID(v("session-id"))
	if err != nil {
		return err
	}
	id := board.ID(c.ID)
	if c.Object == "item" && c.As == board.Gabriel {
		return fmt.Errorf("--as %s : cet acteur n'existe que sur la page (valider, reprendre, marquer vu, renvoyer, écarter) ; "+
			"la CLI écrit sous le nom de la session ou du chef", board.Gabriel)
	}
	switch c.Object + " " + c.Verb {
	case "point open":
		p := board.Point{ID: id, Session: c.Values["session"], Kind: board.PointKind(c.Values["kind"]),
			Title: board.Title(c.Values["title"]), Context: c.Values["context"], Where: c.Values["where"],
			Item: board.ID(c.Values["item"])}
		if shortID != nil {
			p.SessionID = *shortID
		}
		err := svc.OpenPoint(ctx, c.As, p)
		if errors.Is(err, board.ErrExists) {
			return fmt.Errorf("le point %s existe déjà : choisis un autre sujet (<session>-<sujet>)", id)
		}
		return err
	case "point close":
		return svc.ClosePoint(ctx, id, c.As, c.Values["outcome"])
	case "point priority":
		return svc.SetPriority(ctx, id, board.Priority(c.Priority))
	case "point edit":
		var item *board.ID
		if s := v("item"); s != nil {
			item = new(board.ID(*s))
		}
		return svc.EditPoint(ctx, id, c.As, board.PointEdit{Title: title(), Context: v("context"), Where: v("where"), Item: item})
	case "point forwarded":
		_, err := svc.MarkForwarded(ctx, id, c.As, c.Upto)
		return err
	case "session set":
		var state *board.SessionState
		if s := v("state"); s != nil {
			st := board.SessionState(*s)
			state = &st
		}
		var role *board.Role
		if s := v("role"); s != nil {
			r := board.Role(*s)
			role = &r
		}
		var item *board.ID
		if s := v("item"); s != nil {
			i := board.ID(*s)
			item = &i
		}
		return svc.SetSession(ctx, id, board.SessionPatch{SessionID: shortID, Repo: v("repo"),
			Worktree: v("worktree"), PR: v("pr"), State: state, Role: role, Label: v("label"), Now: v("now"),
			Item: item})
	case "session rm":
		return svc.RemoveSession(ctx, id)
	case "resource set":
		return svc.SetResource(ctx, id, board.ResourcePatch{Name: v("name"), Holder: v("holder"),
			Queue: c.Queue, Note: v("note")})
	case "resource rm":
		return svc.RemoveResource(ctx, id)
	case "note set":
		return svc.SetNote(ctx, id, board.NotePatch{Title: title(), Text: v("text")})
	case "note rm":
		return svc.RemoveNote(ctx, id)
	case "done add":
		d := board.DoneItem{ID: id, Title: board.Title(c.Values["title"]), Text: c.Values["text"]}
		if s := v("at"); s != nil {
			// Une date sans heure vaut midi à Paris (maintenant, si c'est aujourd'hui avant midi) : le fait
			// reste dans ce jour-là.
			if d.At, err = parseAt(*s, svc.Now()); err != nil {
				return fmt.Errorf("--at : %w", err)
			}
		}
		return svc.AddDone(ctx, d)
	case "rule set":
		return svc.SetRule(ctx, id, board.RulePatch{Title: title(), Text: v("text"), Given: v("given")})
	case "rule rm":
		return svc.RemoveRule(ctx, id)
	case "project set":
		return svc.SetProject(ctx, id, board.ProjectPatch{Title: title(), Repo: v("repo"),
			Phase: line(v("phase"))})
	case "project rm":
		return svc.RemoveProject(ctx, id)
	case "friction add":
		f := board.Friction{ID: id, Author: c.As, Text: c.Values["text"]}
		if s := v("at"); s != nil {
			if f.At, err = parseAt(*s, svc.Now()); err != nil {
				return fmt.Errorf("--at : %w", err)
			}
		}
		return svc.AddFriction(ctx, f)
	case "friction rm":
		return svc.RemoveFriction(ctx, id)
	case "item add":
		err := svc.AddItem(ctx, c.As, board.Item{ID: id, Project: board.ID(c.Values["project"]),
			Title: board.Title(c.Values["title"]), Text: c.Values["text"], State: board.ItemState(c.Values["state"]),
			Waiting: board.Line(c.Values["waiting"]), Due: board.Due(c.Values["due"]),
			Requested: board.Line(c.Values["requested"])})
		if errors.Is(err, board.ErrExists) {
			return fmt.Errorf("la carte %s existe déjà : choisis un autre sujet (<projet>-<sujet>)", id)
		}
		return err
	case "item set":
		p := board.ItemPatch{Title: title(), Text: v("text"), Assignee: v("assignee")}
		if w := v("waiting"); w != nil {
			p.Waiting = new(board.Line(*w))
		}
		if d := v("due"); d != nil {
			p.Due = new(board.Due(*d))
		}
		if m := v("more-prs"); m != nil {
			b, err := strconv.ParseBool(*m)
			if err != nil {
				return fmt.Errorf("--more-prs %q : true ou false", *m)
			}
			p.MorePRs = &b
		}
		return svc.SetItem(ctx, id, c.As, p)
	case "item status":
		return svc.SetItemStatus(ctx, id, c.As, c.Values["text"])
	case "item move":
		return svc.MoveItem(ctx, id, board.ItemState(c.State), c.As,
			board.MoveOpts{Assignee: c.Values["assignee"], Note: v("note")})
	case "item pr add":
		return svc.AddItemPR(ctx, id, c.URL, c.As)
	case "item rank":
		return svc.RankItem(ctx, id, c.As, c.Rank)
	case "item rm":
		return svc.RemoveItem(ctx, id, c.As)
	case "chef set":
		patch := board.ChefPatch{Word: v("word"), Checked: c.Checked, SessionID: shortID, Reminders: v("reminders"),
			SessionLimit: c.SessionLimit}
		if p := v("pause"); p != nil {
			patch.Pause = new(board.PauseLevel(*p))
		} else if c.Resume {
			patch.Pause = new(board.PauseNone)
		}
		return svc.SetChef(ctx, patch)
	}
	return fmt.Errorf("commande sans exécution : %s %s", c.Object, c.Verb)
}

func line(s *string) *board.Line {
	if s == nil {
		return nil
	}
	l := board.Line(*s)
	return &l
}

func parseShortID(s *string) (*sessions.ShortID, error) {
	if s == nil {
		return nil, nil
	}
	id, err := sessions.ParseShortID(*s)
	if err != nil {
		return nil, fmt.Errorf("--session-id : %w (l'id court de claude agents --json)", err)
	}
	return &id, nil
}

// field est un champ de la sortie : son nom JSON et sa valeur (string, bool, int, []string,
// ou time.Time).
type field struct {
	name string
	v    any
}

type fields []field

func (fs fields) lookup(name string) any {
	for _, f := range fs {
		if f.name == name {
			return f.v
		}
	}
	return nil
}

// entries rend les entrées de la collection, chacune avec son identifiant. Les cartes sont rangées
// par projet puis colonne ; byColumn les range toutes comme la colonne de la page, tous projets mêlés.
func entries(snap board.Snapshot, coll string, byColumn bool) []fields {
	var out []fields
	switch coll {
	case "points":
		for _, p := range snap.Points {
			out = append(out, fields{{"id", string(p.ID)}, {"author", p.Author}, {"session", p.Session},
				{"sessionId", string(p.SessionID)}, {"kind", string(p.Kind)}, {"title", string(p.Title)},
				{"context", p.Context}, {"where", p.Where}, {"priority", int(p.Priority)}, {"open", p.Open},
				{"createdAt", p.CreatedAt}, {"closedAt", p.ClosedAt}, {"outcome", p.Outcome},
				{"updatedAt", p.UpdatedAt}, {"item", string(p.Item)}, {"replies", repliesOut(p.Replies, 0)}})
		}
	case "sessions":
		for _, s := range snap.Sessions {
			out = append(out, fields{{"name", string(s.Name)}, {"sessionId", string(s.SessionID)},
				{"repo", s.Repo}, {"worktree", s.Worktree}, {"pr", s.PR}, {"state", string(s.State)},
				{"role", string(s.Role)}, {"item", string(s.Item)}, {"label", s.Label}, {"now", s.Now},
				{"updatedAt", s.UpdatedAt}})
		}
	case "resources":
		for _, r := range snap.Resources {
			out = append(out, fields{{"id", string(r.ID)}, {"name", r.Name}, {"holder", r.Holder},
				{"queue", r.Queue}, {"note", r.Note}, {"updatedAt", r.UpdatedAt}})
		}
	case "notes":
		for _, n := range snap.Notes {
			out = append(out, fields{{"id", string(n.ID)}, {"title", string(n.Title)}, {"text", n.Text},
				{"updatedAt", n.UpdatedAt}})
		}
	case "done":
		for _, d := range snap.Done {
			out = append(out, fields{{"id", string(d.ID)}, {"title", string(d.Title)}, {"text", d.Text},
				{"at", d.At}, {"updatedAt", d.UpdatedAt}})
		}
	case "rules":
		for _, r := range snap.Rules {
			out = append(out, fields{{"id", string(r.ID)}, {"title", string(r.Title)}, {"text", r.Text},
				{"given", r.Given}, {"updatedAt", r.UpdatedAt}})
		}
	case "projects":
		for _, p := range snap.Projects {
			out = append(out, fields{{"id", string(p.ID)}, {"title", string(p.Title)}, {"repo", p.Repo},
				{"phase", string(p.Phase)}, {"updatedAt", p.UpdatedAt}})
		}
	case "frictions":
		for _, f := range snap.Frictions {
			out = append(out, fields{{"id", string(f.ID)}, {"at", f.At}, {"author", f.Author}, {"text", f.Text},
				{"createdAt", f.CreatedAt}, {"updatedAt", f.UpdatedAt}})
		}
	case "items":
		items := slices.Clone(snap.Items)
		if byColumn {
			slices.SortStableFunc(items, board.CompareItemsInColumn)
		} else {
			slices.SortStableFunc(items, board.CompareItems)
		}
		for _, it := range items {
			out = append(out, fields{{"id", string(it.ID)}, {"project", string(it.Project)},
				{"title", string(it.Title)}, {"text", it.Text}, {"state", string(it.State)}, {"rank", it.Rank},
				{"assignee", it.Assignee}, {"assigneeId", string(it.AssigneeID)}, {"prs", it.PRs},
				{"note", string(it.Note)}, {"waiting", string(it.Waiting)}, {"due", string(it.Due)},
				{"createdAt", it.CreatedAt}, {"stateAt", it.StateAt},
				{"updatedAt", it.UpdatedAt}, {"status", it.Status}, {"statusAt", it.StatusAt},
				{"statusBy", it.StatusBy}, {"waitingAt", it.WaitingAt}, {"newAt", it.NewAt()}, {"readAt", it.ReadAt}, {"morePrs", it.MorePRs}, {"requested", string(it.Requested)}, {"createdBy", it.CreatedBy},
				{"noteBy", it.NoteBy}, {"noteAt", it.NoteAt}, {"noteSendback", it.NoteSendback}})
		}
	case "gestures":
		titles := map[board.ID]board.Title{}
		for _, it := range snap.Items {
			titles[it.ID] = it.Title
		}
		for _, g := range snap.Gestures {
			out = append(out, fields{{"id", int(g.ID)}, {"at", g.At}, {"kind", string(g.Kind)}, {"item", string(g.Item)},
				{"itemTitle", string(titles[g.Item])}, {"note", string(g.Note)}, {"pauseFrom", string(g.PauseFrom)},
				{"pauseTo", string(g.PauseTo)}, {"handledAt", g.HandledAt}, {"held", g.Held},
				{"handover", int(g.Handover)}, {"handoverState", string(snap.HandoverStates[g.Handover])}})
		}
	case "blockers":
		titles := map[board.ID]board.Title{}
		for _, it := range snap.Items {
			titles[it.ID] = it.Title
		}
		for _, b := range snap.Blockers {
			out = append(out, fields{{"id", int(b.ID)}, {"rule", string(b.Rule)}, {"subject", string(b.Subject)},
				{"item", string(b.Item)}, {"itemTitle", string(titles[b.Item])}, {"situation", b.Situation},
				{"startedAt", b.StartedAt}, {"unseenAt", b.UnseenAt}, {"unjudged", b.Unjudged},
				{"endedAt", b.EndedAt}, {"notifiedAt", b.NotifiedAt}, {"handledAt", b.HandledAt},
				{"note", string(b.Note)}, {"open", b.Open()}})
		}
	case "chef":
		if snap.Chef != (board.ChefMeta{}) {
			out = append(out, chefFields(snap))
		}
	}
	return out
}

// chefFields : la ligne du chef, plus la limite de sessions effective et les sessions qu'elle
// compte, calculées sur tout le tableau.
func chefFields(snap board.Snapshot) fields {
	c := snap.Chef
	var active []string
	for _, a := range board.ActiveSessions(snap.Sessions, snap.Items) {
		active = append(active, string(a))
	}
	return fields{{"word", c.Word}, {"wordAt", c.WordAt}, {"checkedAt", c.CheckedAt},
		{"chefSessionId", string(c.ChefSessionID)}, {"reminders", c.Reminders},
		{"pause", string(c.Pause)}, {"pauseAt", c.PauseAt}, {"pageWriteAt", c.PageWriteAt},
		{"gesturesListeningAt", c.GesturesListeningAt}, {"gesturesListeningSince", c.GesturesListeningSince},
		{"handlingAt", c.HandlingAt}, {"handlingUpto", int(c.HandlingUpto)}, {"handlingRepliesUpto", c.HandlingRepliesUpto},
		{"sessionLimit", c.Limit()}, {"sessionsActive", active}, {"updatedAt", c.UpdatedAt},
		{"chefBusy", c.ChefBusy}, {"chefIdleSince", c.ChefIdleSince}, {"blockersCheckedAt", c.BlockersCheckedAt},
		{"blockersDelay", int(c.EffectiveBlockersDelay() / time.Second)}, {"blockersListeningAt", c.BlockersListeningAt}}
}

// dueReached : une carte ni faite ni écartée dont l'échéance est aujourd'hui ou passée.
func dueReached(fs fields, today string) bool {
	due, _ := fs.lookup("due").(string)
	st := fs.lookup("state")
	return due != "" && due <= today && st != string(board.ItemDone) && st != string(board.ItemDropped)
}

// summary : les champs de la ligne de list en texte, par collection.
var summary = map[string][]string{
	"points":    {"id", "open", "kind", "priority", "title", "session", "item", "createdAt"},
	"sessions":  {"name", "state", "role", "item", "label", "now", "pr", "updatedAt"},
	"resources": {"id", "name", "holder", "queue", "note"},
	"notes":     {"id", "title"},
	"done":      {"id", "at", "title"},
	"rules":     {"id", "title", "given"},
	"projects":  {"id", "title", "phase", "progress"},
	"frictions": {"id", "at", "author", "text"},
	"items":     {"id", "project", "state", "due", "assignee", "title", "waiting", "note", "status"},
	"gestures":  {"id", "at", "kind", "item", "note", "pause", "handledAt", "held"},
	"blockers":  {"id", "open", "rule", "subject", "situation", "startedAt", "handledAt", "note"},
	"chef":      {"word", "wordAt", "checkedAt", "chefSessionId", "pause", "sessionLimit"},
}

func list(ctx context.Context, c Command, svc *board.Service, w io.Writer) error {
	snap, err := svc.Snapshot(ctx)
	if err != nil {
		return err
	}
	if c.Collection == "gestures" {
		if snap.HandoverStates, err = svc.HandoverStatesOf(ctx, snap.Gestures); err != nil {
			return err
		}
	}
	all := entries(snap, c.Collection, c.Values["state"] != "" && c.Values["project"] == "")
	today := svc.Now().In(paris()).Format(time.DateOnly)
	all = slices.DeleteFunc(all, func(fs fields) bool {
		return (c.Open && fs.lookup("open") != true) ||
			(c.Today && fs.lookup("at").(time.Time).In(paris()).Format(time.DateOnly) != today) ||
			(c.Values["project"] != "" && fs.lookup("project") != c.Values["project"]) ||
			(c.Values["state"] != "" && fs.lookup("state") != c.Values["state"]) ||
			(c.Due && !dueReached(fs, today)) ||
			(c.Pending && !fs.lookup("handledAt").(time.Time).IsZero())
	})
	progressOf := map[string]string{}
	for _, p := range snap.Projects {
		if done, total := snap.Progress(p); total > 0 {
			progressOf[string(p.ID)] = fmt.Sprintf("%d/%d", done, total)
		}
	}
	if c.JSON {
		objs := make([]json.RawMessage, len(all))
		for i, fs := range all {
			objs[i] = fs.json()
		}
		return writeJSON(w, objs)
	}
	for _, fs := range all {
		var parts []string
		for _, name := range summary[c.Collection] {
			v := fs.lookup(name)
			if name == "progress" {
				v = progressOf[fs.lookup("id").(string)]
			}
			if name == "pause" && c.Collection == "gestures" {
				v = ""
				if from, to := fs.lookup("pauseFrom").(string), fs.lookup("pauseTo").(string); from != "" || to != "" {
					v = from + "→" + to
				}
			}
			if !empty(name, v) {
				t := text(name, v)
				if name == "waiting" {
					t = "en attente : " + t
				}
				if name == "status" { // la liste montre l'essentiel ; get items rend tout l'état
					first, _, _ := strings.Cut(t, "\n")
					t = "état : " + first
				}
				parts = append(parts, strings.ReplaceAll(t, "\n", " / "))
			}
		}
		if _, err := fmt.Fprintln(w, strings.Join(parts, " · ")); err != nil {
			return err
		}
	}
	return nil
}

func get(ctx context.Context, c Command, svc *board.Service, w io.Writer) error {
	snap, err := svc.Snapshot(ctx)
	if err != nil {
		return err
	}
	var found fields
	if c.Collection == "chef" {
		found = chefFields(snap)
	} else {
		for _, fs := range entries(snap, c.Collection, false) {
			if fmt.Sprint(fs[0].v) == c.ID {
				found = fs
			}
		}
		if found == nil {
			return fmt.Errorf("%s/%s introuvable (chef-board list %s donne les identifiants)", c.Collection, c.ID, c.Collection)
		}
	}
	if c.JSON {
		return writeJSON(w, found.json())
	}
	for _, f := range found {
		if empty(f.name, f.v) {
			continue
		}
		if _, err := fmt.Fprintf(w, "%s : %s\n", f.name, strings.ReplaceAll(text(f.name, f.v), "\n", "\n  ")); err != nil {
			return err
		}
	}
	return nil
}

// empty : un champ vide est omis ; open d'un point ne l'est jamais, faux veut dire fermé.
func empty(name string, v any) bool {
	switch v := v.(type) {
	case string:
		return v == ""
	case int:
		return v == 0
	case []string:
		return len(v) == 0
	case []replyOut:
		return len(v) == 0
	case time.Time:
		return v.IsZero()
	case bool:
		return name != "open" && !v
	}
	return v == nil
}

// text met une valeur en forme pour la sortie texte, les dates en heure de Paris.
func text(name string, v any) string {
	switch v := v.(type) {
	case time.Time:
		return v.In(paris()).Format("2006-01-02 15:04")
	case []string:
		return strings.Join(v, ", ")
	case int:
		if name == "priority" {
			return fmt.Sprintf("P%d", v)
		}
		return fmt.Sprint(v)
	case bool:
		if name == "open" {
			return map[bool]string{true: "ouvert", false: "fermé"}[v]
		}
		return fmt.Sprint(v)
	}
	return fmt.Sprint(v)
}

// replyOut est une réponse telle que le JSON la sert : pos est sa position dans le point, celle que
// point forwarded --upto compte.
type replyOut struct {
	Pos         int    `json:"pos"`
	At          string `json:"at"`
	Text        string `json:"text"`
	ForwardedAt string `json:"forwardedAt,omitempty"`
}

// repliesOut sert les réponses, la première à la position first.
func repliesOut(rs []board.Reply, first int) []replyOut {
	var out []replyOut
	for i, r := range rs {
		o := replyOut{Pos: first + i, At: r.At.UTC().Format(time.RFC3339), Text: r.Text}
		if !r.ForwardedAt.IsZero() {
			o.ForwardedAt = r.ForwardedAt.UTC().Format(time.RFC3339)
		}
		out = append(out, o)
	}
	return out
}

// json rend l'objet JSON des champs non vides, dates en RFC 3339 UTC.
func (fs fields) json() json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for _, f := range fs {
		if empty(f.name, f.v) {
			continue
		}
		if b.Len() > 1 {
			b.WriteByte(',')
		}
		v := f.v
		if t, ok := v.(time.Time); ok {
			v = t.UTC().Format(time.RFC3339)
		}
		b.Write(marshal(f.name))
		b.WriteByte(':')
		b.Write(marshal(v))
	}
	b.WriteByte('}')
	return b.Bytes()
}

// marshal n'échappe pas <, > et & : la sortie est lue par des humains et des scripts, pas par un
// navigateur.
func marshal(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v) // chaînes, booléens, entiers et []string s'encodent toujours
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

func writeJSON(w io.Writer, v any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(b.Bytes())
	return err
}

func importExport(ctx context.Context, file string, svc *board.Service, stdin io.Reader, w io.Writer) error {
	r := stdin
	if file != "-" {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }() // lu seulement
		r = f
	}
	snap, rep, err := ReadExport(r)
	if err != nil {
		return err
	}
	if len(rep.Invalid) > 0 {
		if err := printReport(w, rep, nil); err != nil {
			return err
		}
		return fmt.Errorf("import annulé, rien n'est écrit : corrige dans l'export ces %d entrées, puis relance\n  %s",
			len(rep.Invalid), strings.Join(rep.Invalid, "\n  "))
	}
	if err := svc.Import(ctx, snap); err != nil {
		return err
	}
	// Les comptes relus de la base, à comparer à ceux de l'export.
	written, err := svc.Snapshot(ctx)
	if err != nil {
		return fmt.Errorf("import écrit, mais relecture impossible : %w", err)
	}
	chef := 0
	if written.Chef != (board.ChefMeta{}) {
		chef = 1
	}
	return printReport(w, rep, map[string]int{
		"points": len(written.Points), "sessions": len(written.Sessions), "resources": len(written.Resources),
		"notes": len(written.Notes), "done": len(written.Done),
		"rules": len(written.Rules), "projects": len(written.Projects), "items": len(written.Items), "meta": chef,
	})
}

// printReport imprime le rapport ; inBase, s'il est donné, ajoute à chaque collection le compte
// relu de la base.
func printReport(w io.Writer, rep ImportReport, inBase map[string]int) error {
	var b strings.Builder
	b.WriteString("Entrées par collection :\n")
	colls := make([]string, 0, len(rep.Counts))
	for k := range rep.Counts {
		colls = append(colls, k)
	}
	slices.Sort(colls)
	for _, k := range colls {
		fmt.Fprintf(&b, "  %s : %d dans l'export", k, rep.Counts[k])
		if inBase != nil {
			fmt.Fprintf(&b, ", %d dans la base", inBase[k])
		}
		b.WriteString("\n")
	}
	for _, l := range []struct {
		title string
		items []string
	}{
		{"Non versés (champs ou collections inconnus)", rep.Unknown},
		{"Champs tirés d'un autre champ (titre depuis le texte, déployé dans la note)", rep.Derived},
		{"Entrées invalides", rep.Invalid},
	} {
		fmt.Fprintf(&b, "%s : %d\n", l.title, len(l.items))
		for _, it := range l.items {
			b.WriteString("  " + it + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
