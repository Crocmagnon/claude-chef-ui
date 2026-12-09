package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	shortID, err := parseShortID(c.value("session-id"))
	if err != nil {
		return err
	}
	switch c.Object {
	case "point":
		return writePoint(ctx, c, svc, shortID)
	case "session":
		return writeSession(ctx, c, svc, shortID)
	case "item":
		return writeItem(ctx, c, svc)
	case "chef":
		return writeChef(ctx, c, svc, shortID)
	}
	return writeEntry(ctx, c, svc)
}

// value rend l'option name, nil si elle est absente.
func (c Command) value(name string) *string {
	if s, ok := c.Values[name]; ok {
		return &s
	}
	return nil
}

// optional rend l'option name dans son type du domaine, nil si elle est absente.
func (c Command) optional[T ~string](name string) *T {
	if s, ok := c.Values[name]; ok {
		return new(T(s))
	}
	return nil
}

func noExecution(c Command) error {
	return fmt.Errorf("commande sans exécution : %s %s", c.Object, c.Verb)
}

func writePoint(ctx context.Context, c Command, svc *board.Service, shortID *sessions.ShortID) error {
	id := board.ID(c.ID)
	switch c.Verb {
	case "open":
		p := board.Point{ID: id, Session: board.ID(c.Values["session"]), Kind: board.PointKind(c.Values["kind"]),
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
	case "close":
		return svc.ClosePoint(ctx, id, c.As, c.Values["outcome"])
	case "priority":
		return svc.SetPriority(ctx, id, board.Priority(c.Priority))
	case "edit":
		return svc.EditPoint(ctx, id, c.As, board.PointEdit{Title: c.optional[board.Title]("title"),
			Context: c.value("context"), Where: c.value("where"), Item: c.optional[board.ID]("item")})
	case "forwarded":
		_, err := svc.MarkForwarded(ctx, id, c.As, c.Upto)
		return err
	}
	return noExecution(c)
}

func writeSession(ctx context.Context, c Command, svc *board.Service, shortID *sessions.ShortID) error {
	id := board.ID(c.ID)
	switch c.Verb {
	case "set":
		return svc.SetSession(ctx, id, board.SessionPatch{SessionID: shortID, Repo: c.value("repo"),
			Worktree: c.value("worktree"), PR: c.value("pr"), State: c.optional[board.SessionState]("state"),
			Role: c.optional[board.Role]("role"), Label: c.value("label"), Now: c.value("now"),
			Item: c.optional[board.ID]("item")})
	case "rm":
		return svc.RemoveSession(ctx, id)
	}
	return noExecution(c)
}

func writeItem(ctx context.Context, c Command, svc *board.Service) error {
	if c.As == board.Gabriel {
		return fmt.Errorf("--as %s : cet acteur n'existe que sur la page (valider, reprendre, marquer vu, renvoyer, écarter) ; "+
			"la CLI écrit sous le nom de la session ou du chef", board.Gabriel)
	}
	id := board.ID(c.ID)
	switch c.Verb {
	case "add":
		err := svc.AddItem(ctx, c.As, board.Item{ID: id, Project: board.ID(c.Values["project"]),
			Title: board.Title(c.Values["title"]), Text: c.Values["text"], State: board.ItemState(c.Values["state"]),
			Waiting: board.Line(c.Values["waiting"]), Due: board.Due(c.Values["due"]),
			Requested: board.Line(c.Values["requested"])})
		if errors.Is(err, board.ErrExists) {
			return fmt.Errorf("la carte %s existe déjà : choisis un autre sujet (<projet>-<sujet>)", id)
		}
		return err
	case "set":
		p := board.ItemPatch{Title: c.optional[board.Title]("title"), Text: c.value("text"),
			Assignee: c.value("assignee"), Waiting: c.optional[board.Line]("waiting"),
			Due: c.optional[board.Due]("due")}
		if m := c.value("more-prs"); m != nil {
			b, err := strconv.ParseBool(*m)
			if err != nil {
				return fmt.Errorf("--more-prs %q : true ou false", *m)
			}
			p.MorePRs = &b
		}
		return svc.SetItem(ctx, id, c.As, p)
	case "status":
		return svc.SetItemStatus(ctx, id, c.As, c.Values["text"])
	case "move":
		return svc.MoveItem(ctx, id, board.ItemState(c.State), c.As,
			board.MoveOpts{Assignee: c.Values["assignee"], Note: c.value("note")})
	case "pr add":
		return svc.AddItemPR(ctx, id, c.URL, c.As)
	case "rank":
		return svc.RankItem(ctx, id, c.As, c.Rank)
	case "rm":
		return svc.RemoveItem(ctx, id, c.As)
	}
	return noExecution(c)
}

func writeChef(ctx context.Context, c Command, svc *board.Service, shortID *sessions.ShortID) error {
	if c.Verb != "set" {
		return noExecution(c)
	}
	patch := board.ChefPatch{Word: c.value("word"), Checked: c.Checked, SessionID: shortID,
		Reminders: c.value("reminders"), SessionLimit: c.SessionLimit}
	if p := c.optional[board.PauseLevel]("pause"); p != nil {
		patch.Pause = p
	} else if c.Resume {
		patch.Pause = new(board.PauseNone)
	}
	return svc.SetChef(ctx, patch)
}

// writeEntry écrit les entrées simples : ressources, notes, faits, règles, projets, frictions.
func writeEntry(ctx context.Context, c Command, svc *board.Service) error {
	id := board.ID(c.ID)
	switch c.Object + " " + c.Verb {
	case "resource set":
		return svc.SetResource(ctx, id, board.ResourcePatch{Name: c.value("name"), Holder: c.optional[board.ID]("holder"),
			Queue: c.Queue, Note: c.value("note")})
	case "resource rm":
		return svc.RemoveResource(ctx, id)
	case "note set":
		return svc.SetNote(ctx, id, board.NotePatch{Title: c.optional[board.Title]("title"), Text: c.value("text")})
	case "note rm":
		return svc.RemoveNote(ctx, id)
	case "done add":
		at, err := atOption(c, svc)
		if err != nil {
			return err
		}
		return svc.AddDone(ctx, board.DoneItem{ID: id, Title: board.Title(c.Values["title"]), Text: c.Values["text"], At: at})
	case "rule set":
		return svc.SetRule(ctx, id, board.RulePatch{Title: c.optional[board.Title]("title"), Text: c.value("text"),
			Given: c.value("given")})
	case "rule rm":
		return svc.RemoveRule(ctx, id)
	case "project set":
		return svc.SetProject(ctx, id, board.ProjectPatch{Title: c.optional[board.Title]("title"),
			Repo: c.value("repo"), Phase: c.optional[board.Line]("phase")})
	case "project rm":
		return svc.RemoveProject(ctx, id)
	case "friction add":
		at, err := atOption(c, svc)
		if err != nil {
			return err
		}
		return svc.AddFriction(ctx, board.Friction{ID: id, Author: c.As, Text: c.Values["text"], At: at})
	case "friction rm":
		return svc.RemoveFriction(ctx, id)
	}
	return noExecution(c)
}

// atOption lit --at, zéro si elle est absente. Une date sans heure vaut midi à Paris (maintenant,
// si c'est aujourd'hui avant midi) : le fait reste dans ce jour-là.
func atOption(c Command, svc *board.Service) (time.Time, error) {
	s, ok := c.Values["at"]
	if !ok {
		return time.Time{}, nil
	}
	at, err := parseAt(s, svc.Now())
	if err != nil {
		return time.Time{}, fmt.Errorf("--at : %w", err)
	}
	return at, nil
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

// str rend la valeur du champ name, "" s'il manque ou n'est pas une chaîne.
func (fs fields) str(name string) string {
	s, _ := fs.lookup(name).(string)
	return s
}

// entries rend les entrées de la collection, chacune avec son identifiant. Les cartes sont rangées
// par projet puis colonne ; byColumn les range toutes comme la colonne de la page, tous projets mêlés.
func entries(snap board.Snapshot, coll string, byColumn bool) []fields {
	var out []fields
	switch coll {
	case "points":
		for _, p := range snap.Points {
			out = append(out, fields{{"id", string(p.ID)}, {"author", string(p.Author)}, {"session", string(p.Session)},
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
			out = append(out, fields{{"id", string(r.ID)}, {"name", r.Name}, {"holder", string(r.Holder)},
				{"queue", idStrings(r.Queue)}, {"note", r.Note}, {"updatedAt", r.UpdatedAt}})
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
		titles := itemTitles(snap)
		for _, g := range snap.Gestures {
			out = append(out, gestureFields(snap, titles, g))
		}
	case "blockers":
		titles := itemTitles(snap)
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

// gestureFields : un geste tel que `list gestures` et `wait board` le servent. handoverState est
// l'état actuel de la relève d'un geste handover, pas celui d'à la demande : le chef n'agit que sur
// requested.
func gestureFields(snap board.Snapshot, titles map[board.ID]board.Title, g board.Gesture) fields {
	return fields{{"id", int(g.ID)}, {"at", g.At}, {"kind", string(g.Kind)}, {"item", string(g.Item)},
		{"itemTitle", string(titles[g.Item])}, {"note", string(g.Note)}, {"pauseFrom", string(g.PauseFrom)},
		{"pauseTo", string(g.PauseTo)}, {"handledAt", g.HandledAt}, {"held", g.Held},
		{"handover", int(g.Handover)}, {"handoverState", string(snap.HandoverStates[g.Handover])}}
}

func itemTitles(snap board.Snapshot) map[board.ID]board.Title {
	titles := make(map[board.ID]board.Title, len(snap.Items))
	for _, it := range snap.Items {
		titles[it.ID] = it.Title
	}
	return titles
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
		{"pause", string(c.Pause)}, {"pauseAt", c.PauseAt}, {"listeningAt", c.ListeningAt}, {"pageWriteAt", c.PageWriteAt},
		{"gesturesListeningAt", c.GesturesListeningAt}, {"gesturesListeningSince", c.GesturesListeningSince},
		{"handlingAt", c.HandlingAt}, {"handlingUpto", int(c.HandlingUpto)}, {"handlingRepliesUpto", c.HandlingRepliesUpto},
		{"sessionLimit", c.Limit()}, {"sessionsActive", active}, {"updatedAt", c.UpdatedAt},
		{"chefBusy", c.ChefBusy}, {"chefIdleSince", c.ChefIdleSince}, {"blockersCheckedAt", c.BlockersCheckedAt},
		{"blockersDelay", int(c.EffectiveBlockersDelay() / time.Second)}, {"blockersListeningAt", c.BlockersListeningAt}}
}

// dueReached : une carte ni faite ni écartée dont l'échéance est aujourd'hui ou passée.
func dueReached(it board.Item, today string) bool {
	return it.Due != "" && string(it.Due) <= today && it.State != board.ItemDone && it.State != board.ItemDropped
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

// summaryText : les champs que la ligne de list écrit autrement que get.
var summaryText = map[string]func(string) string{
	"waiting": func(t string) string { return "en attente : " + t },
	// La liste montre l'essentiel ; get items rend tout l'état.
	"status": func(t string) string {
		first, _, _ := strings.Cut(t, "\n")
		return "état : " + first
	},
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
	shown := kept(snap, c, svc.Now().In(paris()).Format(time.DateOnly))
	all := entries(shown, c.Collection, c.Values["state"] != "" && c.Values["project"] == "")
	if c.JSON {
		objs := make([]json.RawMessage, len(all))
		for i, fs := range all {
			objs[i] = fs.json()
		}
		return writeJSON(w, objs)
	}
	progressOf := map[string]string{}
	for _, p := range snap.Projects {
		if done, total := snap.Progress(p); total > 0 {
			progressOf[string(p.ID)] = fmt.Sprintf("%d/%d", done, total)
		}
	}
	for _, fs := range all {
		if _, err := fmt.Fprintln(w, summaryLine(c.Collection, fs, progressOf)); err != nil {
			return err
		}
	}
	return nil
}

// kept rend la photo réduite à ce que retiennent les options de list (--open, --today, --project,
// --state, --due, --pending), aujourd'hui étant today à Paris.
func kept(snap board.Snapshot, c Command, today string) board.Snapshot {
	if c.Open {
		snap.Points = without(snap.Points, func(p board.Point) bool { return !p.Open })
		snap.Blockers = without(snap.Blockers, func(b board.Blocker) bool { return !b.Open() })
	}
	if c.Today {
		snap.Done = without(snap.Done, func(d board.DoneItem) bool {
			return d.At.In(paris()).Format(time.DateOnly) != today
		})
	}
	if project := c.Values["project"]; project != "" {
		snap.Items = without(snap.Items, func(it board.Item) bool { return string(it.Project) != project })
	}
	if state := c.Values["state"]; state != "" {
		snap.Items = without(snap.Items, func(it board.Item) bool { return string(it.State) != state })
	}
	if c.Due {
		snap.Items = without(snap.Items, func(it board.Item) bool { return !dueReached(it, today) })
	}
	if c.Pending {
		snap.Gestures = without(snap.Gestures, func(g board.Gesture) bool { return !g.HandledAt.IsZero() })
	}
	return snap
}

// without rend une copie de s sans les éléments que drop retient.
func without[T any](s []T, drop func(T) bool) []T {
	return slices.DeleteFunc(slices.Clone(s), drop)
}

// summaryLine : la ligne de list d'une entrée, ses champs non vides séparés par « · ».
func summaryLine(coll string, fs fields, progressOf map[string]string) string {
	var parts []string
	for _, name := range summary[coll] {
		v := summaryValue(coll, name, fs, progressOf)
		if empty(name, v) {
			continue
		}
		t := text(name, v)
		if format, ok := summaryText[name]; ok {
			t = format(t)
		}
		parts = append(parts, strings.ReplaceAll(t, "\n", " / "))
	}
	return strings.Join(parts, " · ")
}

// summaryValue : la valeur d'un champ de la ligne de list, calculée pour l'avancement d'un projet
// et la pause d'un geste.
func summaryValue(coll, name string, fs fields, progressOf map[string]string) any {
	switch {
	case name == "progress":
		return progressOf[fs.str("id")]
	case name == "pause" && coll == "gestures":
		if from, to := fs.str("pauseFrom"), fs.str("pauseTo"); from != "" || to != "" {
			return from + "→" + to
		}
		return ""
	}
	return fs.lookup(name)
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

// idStrings rend les identifiants en chaînes, nil pour nil.
func idStrings(ids []board.ID) []string {
	if ids == nil {
		return nil
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}
