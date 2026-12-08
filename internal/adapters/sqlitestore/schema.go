package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// migrations[i] fait passer la base de la version i à i+1. On n'en modifie jamais une publiée :
// un changement de schéma en ajoute une.
var migrations = []string{
	`
CREATE TABLE points (
	id TEXT PRIMARY KEY,
	author TEXT NOT NULL,
	session TEXT NOT NULL,
	session_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	title TEXT NOT NULL,
	context TEXT NOT NULL,
	"where" TEXT NOT NULL,
	priority INTEGER NOT NULL,
	open INTEGER NOT NULL,
	created_at TEXT NOT NULL,
	closed_at TEXT NOT NULL,
	outcome TEXT NOT NULL,
	updated_at TEXT NOT NULL
) STRICT;
CREATE TABLE sessions (
	name TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	repo TEXT NOT NULL,
	worktree TEXT NOT NULL,
	pr TEXT NOT NULL,
	state TEXT NOT NULL,
	label TEXT NOT NULL,
	now TEXT NOT NULL,
	updated_at TEXT NOT NULL
) STRICT;
CREATE TABLE resources (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	holder TEXT NOT NULL,
	queue TEXT NOT NULL,
	note TEXT NOT NULL,
	updated_at TEXT NOT NULL
) STRICT;
CREATE TABLE later (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	title TEXT NOT NULL,
	text TEXT NOT NULL,
	"when" TEXT NOT NULL,
	due TEXT NOT NULL,
	project TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
) STRICT;
CREATE TABLE notes (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	text TEXT NOT NULL,
	updated_at TEXT NOT NULL
) STRICT;
CREATE TABLE done (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	text TEXT NOT NULL,
	at TEXT NOT NULL,
	updated_at TEXT NOT NULL
) STRICT;
CREATE TABLE rules (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	text TEXT NOT NULL,
	given TEXT NOT NULL,
	updated_at TEXT NOT NULL
) STRICT;
CREATE TABLE chef (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	word TEXT NOT NULL,
	word_at TEXT NOT NULL,
	checked_at TEXT NOT NULL,
	chef_session_id TEXT NOT NULL,
	reminders TEXT NOT NULL,
	updated_at TEXT NOT NULL
) STRICT;
`,
	`
CREATE TABLE projects (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	repo TEXT NOT NULL,
	phase TEXT NOT NULL,
	progress_done INTEGER NOT NULL,
	progress_total INTEGER NOT NULL,
	done_text TEXT NOT NULL,
	left_text TEXT NOT NULL,
	next TEXT NOT NULL,
	updated_at TEXT NOT NULL
) STRICT;
`,
	`
CREATE TABLE frictions (
	id TEXT PRIMARY KEY,
	at TEXT NOT NULL,
	author TEXT NOT NULL,
	text TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
) STRICT;
`,
	// Les textes « fait » et « reste » de chaque projet deviennent des étapes : chaque morceau
	// séparé par « ; », fins de ligne changées en espace, espaces autour et point final retirés,
	// morceaux vides ignorés ; les faites d'abord, puis les restantes, dans l'ordre des textes.
	// L'avancement saisi est jeté : il se calcule sur les étapes.
	`
CREATE TABLE project_steps (
	project_id TEXT NOT NULL,
	id TEXT NOT NULL,
	title TEXT NOT NULL,
	done INTEGER NOT NULL,
	rank INTEGER NOT NULL,
	PRIMARY KEY (project_id, id)
) STRICT;
WITH RECURSIVE
texts(project_id, done, txt) AS (
	SELECT id, 1, done_text FROM projects
	UNION ALL
	SELECT id, 0, left_text FROM projects
),
flat(project_id, done, rest) AS (
	SELECT project_id, done,
		replace(replace(replace(replace(replace(replace(txt,
			char(13, 10), ' '), char(10), ' '), char(13), ' '), char(133), ' '), char(8232), ' '),
			char(8233), ' ') || ';'
	FROM texts
),
pieces(project_id, done, n, piece, rest) AS (
	SELECT project_id, done, 0, '', rest FROM flat
	UNION ALL
	SELECT project_id, done, n + 1, trim(substr(rest, 1, instr(rest, ';') - 1), ' ' || char(9)),
		substr(rest, instr(rest, ';') + 1)
	FROM pieces WHERE rest <> ''
),
titles(project_id, done, n, title) AS (
	SELECT project_id, done, n,
		trim(CASE WHEN piece LIKE '%.' THEN substr(piece, 1, length(piece) - 1) ELSE piece END, ' ' || char(9))
	FROM pieces WHERE n > 0
),
ranked(project_id, title, done, rank) AS (
	SELECT project_id, title, done, row_number() OVER (PARTITION BY project_id ORDER BY done DESC, n)
	FROM titles WHERE title <> ''
)
INSERT INTO project_steps (project_id, id, title, done, rank)
SELECT project_id, 'e' || rank, title, done, rank FROM ranked;
ALTER TABLE projects DROP COLUMN progress_done;
ALTER TABLE projects DROP COLUMN progress_total;
ALTER TABLE projects DROP COLUMN done_text;
ALTER TABLE projects DROP COLUMN left_text;
`,
	// Le rôle de la session (worker, reviewer…), vide tant qu'aucune session ne le donne.
	`ALTER TABLE sessions ADD COLUMN role TEXT NOT NULL DEFAULT '';`,
	// Le backlog : les cartes, leurs PR dans l'ordre d'ajout, et la carte que la session travaille.
	`
CREATE TABLE items (
	id TEXT PRIMARY KEY,
	project TEXT NOT NULL,
	title TEXT NOT NULL,
	text TEXT NOT NULL,
	state TEXT NOT NULL,
	rank INTEGER NOT NULL,
	assignee TEXT NOT NULL,
	assignee_id TEXT NOT NULL,
	note TEXT NOT NULL,
	created_at TEXT NOT NULL,
	state_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
) STRICT;
CREATE INDEX items_project ON items (project);
CREATE TABLE item_prs (
	item_id TEXT NOT NULL,
	url TEXT NOT NULL,
	pos INTEGER NOT NULL,
	PRIMARY KEY (item_id, url)
) STRICT;
ALTER TABLE sessions ADD COLUMN item TEXT NOT NULL DEFAULT '';
`,
	// Les cartes remplacent les étapes de projet et leur champ next ; guards[7] refuse tant qu'une
	// étape ou un next non vide reste.
	`
DROP TABLE project_steps;
ALTER TABLE projects DROP COLUMN next;
`,
	// L'attente (« en attente de … ») et l'échéance des cartes, vides par défaut.
	`
ALTER TABLE items ADD COLUMN waiting TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN due TEXT NOT NULL DEFAULT '';
`,
	// Les cartes remplacent « Plus tard » ; guards[9] refuse tant qu'une entrée reste.
	`
DROP TABLE later;
`,
	// La pause du chef : niveau et date, vides (normal) par défaut.
	`
ALTER TABLE chef ADD COLUMN pause TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN pause_at TEXT NOT NULL DEFAULT '';
`,
	// Le dernier état des cartes (texte, heure, auteur) l'heure de la dernière pose ou levée de l'attente et celle du dernier « lu », vides par défaut.
	`
ALTER TABLE items ADD COLUMN status TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN status_at TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN status_by TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN waiting_at TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN read_at TEXT NOT NULL DEFAULT '';
`,
	// Le rattachement d'un point à une carte, et les réponses de Gabriel à un point (le point en
	// porte la liste, par position ; les transmises d'abord).
	`
ALTER TABLE points ADD COLUMN item TEXT NOT NULL DEFAULT '';
CREATE TABLE point_replies (
	point_id TEXT NOT NULL,
	pos INTEGER NOT NULL,
	at TEXT NOT NULL,
	text TEXT NOT NULL,
	forwarded_at TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (point_id, pos)
) STRICT;
`,
	// « D'autres PR à venir » : 0 par défaut.
	`
ALTER TABLE items ADD COLUMN more_prs INTEGER NOT NULL DEFAULT 0;
`,
	// La mention de la demande de Gabriel sur une carte née prête : vide par défaut.
	`
ALTER TABLE items ADD COLUMN requested TEXT NOT NULL DEFAULT '';
`,
	// Le dernier battement de `wait board` (le chef écoute), vide par défaut.
	`
ALTER TABLE chef ADD COLUMN listening_at TEXT NOT NULL DEFAULT '';
`,
	// Le journal des gestes de la page, et sur la ligne du chef : la dernière écriture de la page,
	// les battements de `wait board` et le traitement en cours. AUTOINCREMENT : un id purgé ne
	// revient jamais, sinon un vieux `gesture done --upto` marquerait un geste neuf.
	`
CREATE TABLE gestures (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at TEXT NOT NULL,
	kind TEXT NOT NULL,
	item TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	pause_from TEXT NOT NULL DEFAULT '',
	pause_to TEXT NOT NULL DEFAULT '',
	handled_at TEXT NOT NULL DEFAULT '',
	held INTEGER NOT NULL DEFAULT 0
) STRICT;
ALTER TABLE chef ADD COLUMN page_write_at TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN gestures_listening_at TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN gestures_listening_since TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN handling_at TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN handling_upto INTEGER NOT NULL DEFAULT 0;
ALTER TABLE chef ADD COLUMN handling_replies_upto TEXT NOT NULL DEFAULT '';
`,
	// L'auteur de la création d'une carte, vide par défaut : les cartes d'avant ne naissent pas nouvelles.
	`
ALTER TABLE items ADD COLUMN created_by TEXT NOT NULL DEFAULT '';
`,
	// La limite de sessions en cours : 0 (jamais posée, lue comme le défaut du domaine).
	`
ALTER TABLE chef ADD COLUMN session_limit INTEGER NOT NULL DEFAULT 0;
`,
	// Qui a posé la note d'une carte, quand, et si c'est un renvoi. Les renvois faits depuis la page
	// sont rattrapés : une note égale à celle du dernier geste sendback de sa carte devient celle de
	// Gabriel, datée du geste (le même instant que le state_at du renvoi). Un geste purgé ne
	// rattrape rien : la note reste sans auteur.
	`
ALTER TABLE items ADD COLUMN note_by TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN note_at TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN note_sendback INTEGER NOT NULL DEFAULT 0;
WITH last AS (
	SELECT item, note, at FROM gestures g
	WHERE kind = 'sendback' AND id = (SELECT MAX(id) FROM gestures WHERE kind = 'sendback' AND item = g.item)
)
UPDATE items SET note_by = 'gabriel', note_sendback = 1, note_at = last.at
FROM last WHERE last.item = items.id AND items.note <> '' AND items.note = last.note;
`,
	// Les relèves du chef : au plus une ouverte à la fois (l'index unique porte sur une constante).
	`
CREATE TABLE handovers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	"trigger" TEXT NOT NULL,
	state TEXT NOT NULL,
	text TEXT NOT NULL,
	stale INTEGER NOT NULL,
	old_id TEXT NOT NULL,
	new_id TEXT NOT NULL,
	text_at TEXT NOT NULL,
	launch_started_at TEXT NOT NULL,
	launch_ended_at TEXT NOT NULL,
	launched_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	reason TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX handovers_one_open ON handovers((1)) WHERE state NOT IN ('done', 'failed');
`,
	// La relève qu'un geste handover demande : 0 pour les autres gestes.
	`
ALTER TABLE gestures ADD COLUMN handover INTEGER NOT NULL DEFAULT 0;
`,
	// Les épisodes de blocage, et l'état du chef que le serveur écrit pour eux.
	`
CREATE TABLE blockers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	rule TEXT NOT NULL, subject TEXT NOT NULL, item TEXT NOT NULL DEFAULT '',
	situation TEXT NOT NULL, started_at TEXT NOT NULL,
	unseen_at TEXT NOT NULL DEFAULT '', unjudged INTEGER NOT NULL DEFAULT 0,
	ended_at TEXT NOT NULL DEFAULT '', notified_at TEXT NOT NULL DEFAULT '',
	handled_at TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX blockers_open ON blockers(ended_at);
ALTER TABLE chef ADD COLUMN chef_busy INTEGER NOT NULL DEFAULT 0;
ALTER TABLE chef ADD COLUMN chef_idle_since TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN blockers_checked_at TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN blockers_delay INTEGER NOT NULL DEFAULT 0; -- nanosecondes
ALTER TABLE chef ADD COLUMN blockers_listening_at TEXT NOT NULL DEFAULT '';
`,
}

// guards[v] vérifie, avant la migration qui mène à la version v, qu'elle ne perd rien.
var guards = map[int]func(ctx context.Context, tx *sql.Tx) error{
	7: refuseWhileStepsRemain,
	9: refuseWhileLaterRemains,
}

func refuseWhileLaterRemains(ctx context.Context, tx *sql.Tx) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM later`).Scan(&n); err != nil {
		return fmt.Errorf("lecture de later : %w", err)
	}
	if n > 0 {
		return fmt.Errorf("entrées restantes dans « Plus tard » : %d ; bascule-les en cartes d'abord : "+
			"installe d'abord le chef-board d'avant le retrait (go install "+
			"github.com/Crocmagnon/claude-chef-ui/cmd/chef-board@e1b03c7), puis lance "+
			"docs/plans/2026-12-05-cartes-attente-migration.sh ; la base n'est pas modifiée", n)
	}
	return nil
}

func refuseWhileStepsRemain(ctx context.Context, tx *sql.Tx) error {
	var steps, nexts int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM project_steps`).Scan(&steps); err != nil {
		return fmt.Errorf("lecture de project_steps : %w", err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE next <> ''`).Scan(&nexts); err != nil {
		return fmt.Errorf("lecture de projects.next : %w", err)
	}
	if steps > 0 || nexts > 0 {
		return fmt.Errorf("%d étapes de projet restent et %d projets ont encore un next : migre-les vers "+
			"les cartes d'abord avec chef-board v0.6.0 (docs/plans/2026-12-05-backlog-migration.sh, "+
			"puis project set <projet> --next \"\"), la base n'est pas modifiée", steps, nexts)
	}
	return nil
}

// schemaVersion est la version que ce binaire connaît.
var schemaVersion = len(migrations)

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// readVersion rend 0 pour une base sans table schema_version (neuve ou vide).
func readVersion(ctx context.Context, q queryer) (int, error) {
	var exists bool
	err := q.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'schema_version')`).Scan(&exists)
	if err != nil || !exists {
		return 0, err
	}
	var v int
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_version`).Scan(&v); err != nil {
		return 0, fmt.Errorf("lecture de schema_version : %w", err)
	}
	return v, nil
}

// migrate relit la version et migre dans une même transaction IMMEDIATE : deux binaires qui
// ouvrent une base neuve en même temps migrent l'un après l'autre, le second ne trouvant rien à
// faire.
func migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	v, err := readVersion(ctx, tx)
	if err != nil {
		return err
	}
	if v > schemaVersion {
		return tooNew(v)
	}
	if v == schemaVersion {
		return nil
	}
	if v == 0 {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE schema_version (version INTEGER NOT NULL) STRICT`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_version (version) VALUES (0)`); err != nil {
			return err
		}
	}
	for i := v; i < schemaVersion; i++ {
		if guard := guards[i+1]; guard != nil {
			if err := guard(ctx, tx); err != nil {
				return fmt.Errorf("migration vers la version %d refusée : %w", i+1, err)
			}
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			return fmt.Errorf("migration vers la version %d : %w", i+1, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE schema_version SET version = ?`, schemaVersion); err != nil {
		return err
	}
	return tx.Commit()
}

func tooNew(v int) error {
	return &messageError{
		msg: fmt.Sprintf("base en version %d, ce binaire connaît %d : mets à jour claude-chef-ui", v, schemaVersion),
		err: board.ErrSchemaTooNew,
	}
}

// messageError donne son propre message à une erreur qu'il enveloppe.
type messageError struct {
	msg string
	err error
}

func (e *messageError) Error() string { return e.msg }
func (e *messageError) Unwrap() error { return e.err }

// table relie une entité du domaine à sa table : cols[0] est la clé primaire, values et scan
// suivent l'ordre de cols.
type table[V any] struct {
	name   string
	cols   []string
	order  string
	values func(V) []any
	scan   func(scan func(...any) error) (V, error)
}

// tableNames : les tables du tableau, schema_version exclue.
var tableNames = []string{"points", "sessions", "resources", "notes", "done", "rules", "projects",
	"frictions", "items", "item_prs", "point_replies", "gestures", "blockers", "handovers", "chef"}

var pointsT = table[board.Point]{
	name: "points",
	cols: []string{"id", "author", "session", "session_id", "kind", "title", "context", `"where"`,
		"priority", "open", "created_at", "closed_at", "outcome", "updated_at", "item"},
	order: "created_at, id",
	values: func(p board.Point) []any {
		return []any{p.ID, p.Author, p.Session, p.SessionID, p.Kind, p.Title, p.Context, p.Where,
			p.Priority, p.Open, ts(p.CreatedAt), ts(p.ClosedAt), p.Outcome, ts(p.UpdatedAt), p.Item}
	},
	scan: func(scan func(...any) error) (p board.Point, err error) {
		err = scan(&p.ID, &p.Author, &p.Session, &p.SessionID, &p.Kind, &p.Title, &p.Context, &p.Where,
			&p.Priority, &p.Open, textTime{&p.CreatedAt}, textTime{&p.ClosedAt}, &p.Outcome,
			textTime{&p.UpdatedAt}, &p.Item)
		return p, err
	},
}

var sessionsT = table[board.SessionLine]{
	name:  "sessions",
	cols:  []string{"name", "session_id", "repo", "worktree", "pr", "state", "label", "now", "role", "item", "updated_at"},
	order: "name",
	values: func(l board.SessionLine) []any {
		return []any{l.Name, l.SessionID, l.Repo, l.Worktree, l.PR, l.State, l.Label, l.Now, l.Role, l.Item,
			ts(l.UpdatedAt)}
	},
	scan: func(scan func(...any) error) (l board.SessionLine, err error) {
		err = scan(&l.Name, &l.SessionID, &l.Repo, &l.Worktree, &l.PR, &l.State, &l.Label, &l.Now, &l.Role,
			&l.Item, textTime{&l.UpdatedAt})
		return l, err
	},
}

var resourcesT = table[board.Resource]{
	name:  "resources",
	cols:  []string{"id", "name", "holder", "queue", "note", "updated_at"},
	order: "id",
	values: func(r board.Resource) []any {
		return []any{r.ID, r.Name, r.Holder, encodeList(r.Queue), r.Note, ts(r.UpdatedAt)}
	},
	scan: func(scan func(...any) error) (r board.Resource, err error) {
		err = scan(&r.ID, &r.Name, &r.Holder, textList{&r.Queue}, &r.Note, textTime{&r.UpdatedAt})
		return r, err
	},
}

var notesT = table[board.Note]{
	name:  "notes",
	cols:  []string{"id", "title", "text", "updated_at"},
	order: "id",
	values: func(n board.Note) []any {
		return []any{n.ID, n.Title, n.Text, ts(n.UpdatedAt)}
	},
	scan: func(scan func(...any) error) (n board.Note, err error) {
		err = scan(&n.ID, &n.Title, &n.Text, textTime{&n.UpdatedAt})
		return n, err
	},
}

var doneT = table[board.DoneItem]{
	name:  "done",
	cols:  []string{"id", "title", "text", "at", "updated_at"},
	order: "at, id",
	values: func(d board.DoneItem) []any {
		return []any{d.ID, d.Title, d.Text, ts(d.At), ts(d.UpdatedAt)}
	},
	scan: func(scan func(...any) error) (d board.DoneItem, err error) {
		err = scan(&d.ID, &d.Title, &d.Text, textTime{&d.At}, textTime{&d.UpdatedAt})
		return d, err
	},
}

var rulesT = table[board.Rule]{
	name:  "rules",
	cols:  []string{"id", "title", "text", "given", "updated_at"},
	order: "id",
	values: func(r board.Rule) []any {
		return []any{r.ID, r.Title, r.Text, r.Given, ts(r.UpdatedAt)}
	},
	scan: func(scan func(...any) error) (r board.Rule, err error) {
		err = scan(&r.ID, &r.Title, &r.Text, &r.Given, textTime{&r.UpdatedAt})
		return r, err
	},
}

var projectsT = table[board.Project]{
	name:  "projects",
	cols:  []string{"id", "title", "repo", "phase", "updated_at"},
	order: "id",
	values: func(p board.Project) []any {
		return []any{p.ID, p.Title, p.Repo, p.Phase, ts(p.UpdatedAt)}
	},
	scan: func(scan func(...any) error) (p board.Project, err error) {
		err = scan(&p.ID, &p.Title, &p.Repo, &p.Phase, textTime{&p.UpdatedAt})
		return p, err
	},
}

// Les frictions sont lues de la plus récente à la plus ancienne, l'ordre de la page.
var frictionsT = table[board.Friction]{
	name:  "frictions",
	cols:  []string{"id", "at", "author", "text", "created_at", "updated_at"},
	order: "at DESC, id DESC",
	values: func(f board.Friction) []any {
		return []any{f.ID, ts(f.At), f.Author, f.Text, ts(f.CreatedAt), ts(f.UpdatedAt)}
	},
	scan: func(scan func(...any) error) (f board.Friction, err error) {
		err = scan(&f.ID, textTime{&f.At}, &f.Author, &f.Text, textTime{&f.CreatedAt}, textTime{&f.UpdatedAt})
		return f, err
	},
}

// itemsT ne porte pas les PR : prsT les garde, et le Store les joint.
var itemsT = table[board.Item]{
	name: "items",
	cols: []string{"id", "project", "title", "text", "state", "rank", "assignee", "assignee_id", "note",
		"waiting", "due", "created_at", "state_at", "updated_at", "status", "status_at", "status_by", "waiting_at", "read_at", "more_prs", "requested", "created_by",
		"note_by", "note_at", "note_sendback"},
	order: "project, rank, created_at, id",
	values: func(it board.Item) []any {
		return []any{it.ID, it.Project, it.Title, it.Text, it.State, it.Rank, it.Assignee, it.AssigneeID,
			it.Note, it.Waiting, it.Due, ts(it.CreatedAt), ts(it.StateAt), ts(it.UpdatedAt),
			it.Status, ts(it.StatusAt), it.StatusBy, ts(it.WaitingAt), ts(it.ReadAt), it.MorePRs, it.Requested, it.CreatedBy,
			it.NoteBy, ts(it.NoteAt), it.NoteSendback}
	},
	scan: func(scan func(...any) error) (it board.Item, err error) {
		err = scan(&it.ID, &it.Project, &it.Title, &it.Text, &it.State, &it.Rank, &it.Assignee, &it.AssigneeID,
			&it.Note, &it.Waiting, &it.Due, textTime{&it.CreatedAt}, textTime{&it.StateAt}, textTime{&it.UpdatedAt},
			&it.Status, textTime{&it.StatusAt}, &it.StatusBy, textTime{&it.WaitingAt}, textTime{&it.ReadAt}, &it.MorePRs, &it.Requested, &it.CreatedBy,
			&it.NoteBy, textTime{&it.NoteAt}, &it.NoteSendback)
		return it, err
	},
}

// prRow est une PR et la carte qui la porte.
type prRow struct {
	item board.ID
	url  string
	pos  int
}

// prsT a une clé à deux colonnes (item_id, url) : get et del n'y valent rien ; on ne la lit et ne
// l'écrit que par carte entière.
var prsT = table[prRow]{
	name:  "item_prs",
	cols:  []string{"item_id", "url", "pos"},
	order: "item_id, pos",
	values: func(p prRow) []any {
		return []any{p.item, p.url, p.pos}
	},
	scan: func(scan func(...any) error) (p prRow, err error) {
		err = scan(&p.item, &p.url, &p.pos)
		return p, err
	},
}

// replyRow est une réponse et le point qui la porte.
type replyRow struct {
	point board.ID
	pos   int
	board.Reply
}

// repliesT a une clé à deux colonnes (point_id, pos) : get et del n'y valent rien ; on ne la lit et
// ne l'écrit que par point entier.
var repliesT = table[replyRow]{
	name:  "point_replies",
	cols:  []string{"point_id", "pos", "at", "text", "forwarded_at"},
	order: "point_id, pos",
	values: func(r replyRow) []any {
		return []any{r.point, r.pos, ts(r.At), r.Text, ts(r.ForwardedAt)}
	},
	scan: func(scan func(...any) error) (r replyRow, err error) {
		err = scan(&r.point, &r.pos, textTime{&r.At}, &r.Text, textTime{&r.ForwardedAt})
		return r, err
	},
}

var gesturesT = table[board.Gesture]{
	name:  "gestures",
	cols:  []string{"id", "at", "kind", "item", "note", "pause_from", "pause_to", "handled_at", "held", "handover"},
	order: "id",
	values: func(g board.Gesture) []any {
		return []any{g.ID, ts(g.At), g.Kind, g.Item, g.Note, g.PauseFrom, g.PauseTo, ts(g.HandledAt), g.Held, g.Handover}
	},
	scan: func(scan func(...any) error) (g board.Gesture, err error) {
		err = scan(&g.ID, textTime{&g.At}, &g.Kind, &g.Item, &g.Note, &g.PauseFrom, &g.PauseTo,
			textTime{&g.HandledAt}, &g.Held, &g.Handover)
		return g, err
	},
}

var blockersT = table[board.Blocker]{
	name: "blockers",
	cols: []string{"id", "rule", "subject", "item", "situation", "started_at", "unseen_at", "unjudged", "ended_at",
		"notified_at", "handled_at", "note"},
	order: "id",
	values: func(b board.Blocker) []any {
		return []any{b.ID, b.Rule, b.Subject, b.Item, b.Situation, ts(b.StartedAt), ts(b.UnseenAt), b.Unjudged,
			ts(b.EndedAt), ts(b.NotifiedAt), ts(b.HandledAt), b.Note}
	},
	scan: func(scan func(...any) error) (b board.Blocker, err error) {
		err = scan(&b.ID, &b.Rule, &b.Subject, &b.Item, &b.Situation, textTime{&b.StartedAt}, textTime{&b.UnseenAt},
			&b.Unjudged, textTime{&b.EndedAt}, textTime{&b.NotifiedAt}, textTime{&b.HandledAt}, &b.Note)
		return b, err
	},
}

var handoversT = table[board.Handover]{
	name: "handovers",
	cols: []string{"id", `"trigger"`, "state", "text", "stale", "old_id", "new_id", "text_at", "launch_started_at",
		"launch_ended_at", "launched_at", "created_at", "updated_at", "reason"},
	order: "id",
	values: func(h board.Handover) []any {
		return []any{h.ID, h.Trigger, h.State, h.Text, h.Stale, h.OldID, h.NewID, ts(h.TextAt), ts(h.LaunchStartedAt),
			ts(h.LaunchEndedAt), ts(h.LaunchedAt), ts(h.CreatedAt), ts(h.UpdatedAt), h.Reason}
	},
	scan: func(scan func(...any) error) (h board.Handover, err error) {
		err = scan(&h.ID, &h.Trigger, &h.State, &h.Text, &h.Stale, &h.OldID, &h.NewID, textTime{&h.TextAt},
			textTime{&h.LaunchStartedAt}, textTime{&h.LaunchEndedAt}, textTime{&h.LaunchedAt}, textTime{&h.CreatedAt},
			textTime{&h.UpdatedAt}, &h.Reason)
		return h, err
	},
}

// La meta du chef tient sur une seule ligne, de clé chefKey.
const chefKey = 1

var chefT = table[board.ChefMeta]{
	name: "chef",
	cols: []string{"id", "word", "word_at", "checked_at", "chef_session_id", "reminders", "pause", "pause_at",
		"listening_at", "page_write_at", "gestures_listening_at", "gestures_listening_since", "handling_at",
		"handling_upto", "handling_replies_upto", "session_limit", "updated_at", "chef_busy", "chef_idle_since",
		"blockers_checked_at", "blockers_delay", "blockers_listening_at"},
	order: "id",
	values: func(c board.ChefMeta) []any {
		return []any{chefKey, c.Word, ts(c.WordAt), ts(c.CheckedAt), c.ChefSessionID, c.Reminders,
			c.Pause, ts(c.PauseAt), ts(c.ListeningAt), ts(c.PageWriteAt), ts(c.GesturesListeningAt),
			ts(c.GesturesListeningSince), ts(c.HandlingAt), c.HandlingUpto, ts(c.HandlingRepliesUpto),
			c.SessionLimit, ts(c.UpdatedAt), c.ChefBusy, ts(c.ChefIdleSince), ts(c.BlockersCheckedAt),
			int64(c.BlockersDelay), ts(c.BlockersListeningAt)}
	},
	scan: func(scan func(...any) error) (c board.ChefMeta, err error) {
		var key int
		var delay int64
		err = scan(&key, &c.Word, textTime{&c.WordAt}, textTime{&c.CheckedAt}, &c.ChefSessionID,
			&c.Reminders, &c.Pause, textTime{&c.PauseAt}, textTime{&c.ListeningAt}, textTime{&c.PageWriteAt},
			textTime{&c.GesturesListeningAt}, textTime{&c.GesturesListeningSince}, textTime{&c.HandlingAt},
			&c.HandlingUpto, textTime{&c.HandlingRepliesUpto}, &c.SessionLimit, textTime{&c.UpdatedAt},
			&c.ChefBusy, textTime{&c.ChefIdleSince}, textTime{&c.BlockersCheckedAt}, &delay,
			textTime{&c.BlockersListeningAt})
		c.BlockersDelay = time.Duration(delay)
		return c, err
	},
}

func get[V any](ctx context.Context, tx *sql.Tx, t table[V], key any) (V, bool, error) {
	q := "SELECT " + strings.Join(t.cols, ", ") + " FROM " + t.name + " WHERE " + t.cols[0] + " = ?"
	v, err := t.scan(tx.QueryRowContext(ctx, q, key).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		var zero V
		return zero, false, nil
	}
	if err != nil {
		return v, false, fmt.Errorf("%s : %w", t.name, err)
	}
	return v, true, nil
}

func all[V any](ctx context.Context, tx *sql.Tx, t table[V]) ([]V, error) {
	return where(ctx, tx, t, "1")
}

// where rend les lignes de t qui vérifient cond, dans l'ordre de t.
func where[V any](ctx context.Context, tx *sql.Tx, t table[V], cond string, args ...any) ([]V, error) {
	rows, err := tx.QueryContext(ctx,
		"SELECT "+strings.Join(t.cols, ", ")+" FROM "+t.name+" WHERE "+cond+" ORDER BY "+t.order, args...)
	if err != nil {
		return nil, fmt.Errorf("%s : %w", t.name, err)
	}
	defer func() { _ = rows.Close() }()
	var out []V
	for rows.Next() {
		v, err := t.scan(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("%s : %w", t.name, err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func put[V any](ctx context.Context, tx *sql.Tx, t table[V], v V) error {
	q := "INSERT OR REPLACE INTO " + t.name + " (" + strings.Join(t.cols, ", ") + ") VALUES (" +
		strings.TrimSuffix(strings.Repeat("?, ", len(t.cols)), ", ") + ")"
	if _, err := tx.ExecContext(ctx, q, t.values(v)...); err != nil {
		return fmt.Errorf("%s : %w", t.name, err)
	}
	return nil
}

func del[V any](ctx context.Context, tx *sql.Tx, t table[V], key board.ID) (bool, error) {
	r, err := tx.ExecContext(ctx, "DELETE FROM "+t.name+" WHERE "+t.cols[0]+" = ?", key)
	if err != nil {
		return false, fmt.Errorf("%s : %w", t.name, err)
	}
	n, err := r.RowsAffected()
	return n > 0, err
}
