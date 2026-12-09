// Package sqlitestore garde le tableau du chef dans une base SQLite locale (mode WAL), écrite par
// la CLI chef-board et lue par le serveur.
package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// Store est une base ouverte. Plusieurs Store, dans un ou plusieurs processus, peuvent ouvrir le
// même fichier : les écritures s'attendent (busy_timeout) au lieu d'échouer.
type Store struct {
	db *sql.DB
	// tx sérialise les transactions de ce Store : elles font la queue ici, dans l'ordre, au lieu de
	// se disputer le verrou de SQLite, dont l'attente (busy_timeout) sonde sans ordre d'arrivée et
	// peut laisser un écrivain dépasser 5 s quand d'autres reprennent le verrou avant lui. Le serveur
	// passe par Lazy, qui les sérialise déjà ; chef-board ouvre un Store mais n'a pas de
	// transactions concurrentes.
	tx chan struct{}
}

var _ board.Store = (*Store)(nil)

// connect ouvre le pool. Les pragmas valent pour chaque connexion du pool ; _txlock=immediate
// ouvre chaque transaction en BEGIN IMMEDIATE : une transaction qui lit puis écrit prend le
// verrou d'écriture d'emblée, au lieu d'échouer en SQLITE_BUSY au moment d'écrire si une autre
// connexion a écrit entre-temps. mode=rw : SQLite ne crée jamais le fichier.
func connect(path string, mustExist bool) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	q := "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate"
	if mustExist {
		q += "&mode=rw"
	}
	// url.URL échappe dans le chemin ce que SQLite lirait comme un paramètre d'URI (?, #, %).
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: abs, RawQuery: q}).String())
	if err != nil {
		return nil, err
	}
	return &Store{db: db, tx: make(chan struct{}, 1)}, nil
}

// Open ouvre la base pour la CLI : crée le dossier (0700) et le fichier (0600) au besoin, puis
// migre. Les fichiers -wal et -shm prennent les droits du fichier principal. Un dossier ou un
// fichier existant plus ouvert est refusé.
func Open(path string) (*Store, error) { return openWithClock(path, time.Now) }

// openWithClock : now date la copie faite avant une migration.
func openWithClock(path string, now func() time.Time) (*Store, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := checkPrivate("dossier", dir, 0o700); err != nil {
		return nil, err
	}
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		if err := checkPrivate("fichier", name, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	// Le pragma journal_mode(WAL) d'une base neuve demande un verrou exclusif, et SQLite rend
	// SQLITE_BUSY sans attendre busy_timeout si un autre Open tient la base : on retente pendant
	// la même durée. Une base déjà en WAL n'y passe pas.
	deadline := time.Now().Add(busyTimeout)
	for {
		s, err := connectAndMigrate(path, now)
		if err == nil || !isBusy(err) || time.Now().After(deadline) {
			return s, err
		}
		slog.Debug("base occupée à l'ouverture, nouvel essai", "path", path)
		time.Sleep(openRetryDelay)
	}
}

const (
	busyTimeout    = 5 * time.Second
	openRetryDelay = 20 * time.Millisecond
)

func connectAndMigrate(path string, now func() time.Time) (*Store, error) {
	s, err := connect(path, false)
	if err != nil {
		return nil, err
	}
	if err := backupBeforeMigration(context.Background(), s.db, path, now); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := migrate(context.Background(), s.db); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

// backupBeforeMigration copie la base à côté d'elle (path.avant-mig<N>-<date>, 0600) quand une
// migration va l'écrire : une migration ne se défait pas. Une base neuve ou à jour n'est pas
// copiée ; une base trop récente est laissée à migrate, qui la refuse. Sans copie, pas de
// migration. VACUUM INTO donne une copie cohérente même si le serveur lit la base.
func backupBeforeMigration(ctx context.Context, db *sql.DB, path string, now func() time.Time) error {
	v, err := readVersion(ctx, db)
	if err != nil {
		return err
	}
	if v == 0 || v >= schemaVersion {
		return nil
	}
	// Une migration refusée ou en échec laisse la base en l'état : la copie qui la suit suffit, les
	// appels suivants n'en refont pas. Une copie plus ancienne que la base (restaurée, puis
	// réécrite par un ancien binaire) ne la couvre plus.
	if backupCoversBase(fmt.Sprintf("%s.avant-mig%d-*", path, v+1), path) {
		return nil
	}
	dst := fmt.Sprintf("%s.avant-mig%d-%s", path, v+1, now().Format("20060102-150405"))
	// VACUUM INTO exige un fichier absent ou vide : on le crée en 0600 d'abord. Une copie déjà
	// là à la seconde près vient d'un autre appel simultané.
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("sauvegarde avant migration : %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("sauvegarde avant migration : %w", err)
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, dst); err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("sauvegarde avant migration vers %s : %w", dst, err)
	}
	slog.Info("base copiée avant migration", "copie", dst, "de", v, "vers", schemaVersion)
	return nil
}

func isBusy(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && e.Code()&0xff == sqlite3.SQLITE_BUSY
}

// checkPrivate refuse name s'il donne des droits que limit ne donne pas.
func checkPrivate(what, name string, limit fs.FileMode) error {
	fi, err := os.Stat(name)
	if err != nil {
		return err
	}
	if perm := fi.Mode().Perm(); perm&^limit != 0 {
		return fmt.Errorf("%s %s en %o, plus ouvert que %o : chmod %o %s", what, name, perm, limit, limit, name)
	}
	return nil
}

// OpenExisting ouvre la base pour le serveur, sans la créer ni la migrer.
func OpenExisting(path string) (*Store, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, &messageError{
			msg: fmt.Sprintf("base absente (%s) : elle naît au premier appel de chef-board", path),
			err: err,
		}
	} else if err != nil {
		return nil, err
	}
	s, err := connect(path, true)
	if err != nil {
		return nil, err
	}
	v, err := readVersion(context.Background(), s.db)
	switch {
	case err != nil:
		err = fmt.Errorf("%s : %w", path, err)
	case v < schemaVersion:
		err = fmt.Errorf("base en version %d, ce serveur attend %d : elle migre au prochain appel de chef-board", v, schemaVersion)
	case v > schemaVersion:
		err = tooNew(v)
	}
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	select {
	case s.tx <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.tx }()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Read lit les douze tables dans une seule transaction. Avec _txlock=immediate, elle prend aussi
// le verrou d'écriture : elle est courte, et busy_timeout absorbe l'attente des autres.
func (s *Store) Read(ctx context.Context) (board.Snapshot, error) {
	var snap board.Snapshot
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		if snap.Points, err = all(ctx, tx, pointsT); err != nil {
			return err
		}
		replies, err := all(ctx, tx, repliesT)
		if err != nil {
			return err
		}
		attachReplies(snap.Points, replies)
		if snap.Sessions, err = all(ctx, tx, sessionsT); err != nil {
			return err
		}
		if snap.Resources, err = all(ctx, tx, resourcesT); err != nil {
			return err
		}
		if snap.Notes, err = all(ctx, tx, notesT); err != nil {
			return err
		}
		if snap.Done, err = all(ctx, tx, doneT); err != nil {
			return err
		}
		if snap.Rules, err = all(ctx, tx, rulesT); err != nil {
			return err
		}
		if snap.Projects, err = all(ctx, tx, projectsT); err != nil {
			return err
		}
		if snap.Frictions, err = all(ctx, tx, frictionsT); err != nil {
			return err
		}
		if snap.Items, err = (txn{ctx, tx}).Items(); err != nil {
			return err
		}
		if snap.Gestures, err = all(ctx, tx, gesturesT); err != nil {
			return err
		}
		if snap.Blockers, err = all(ctx, tx, blockersT); err != nil {
			return err
		}
		snap.Chef, _, err = get(ctx, tx, chefT, chefKey)
		return err
	})
	return snap, err
}

func (s *Store) Update(ctx context.Context, fn func(board.Tx) error) error {
	return s.inTx(ctx, func(t *sql.Tx) error { return fn(txn{ctx, t}) })
}

// PurgeCounts : ce qu'une purge a supprimé.
type PurgeCounts struct{ Points, Done, Items, Gestures, Blockers int }

// Purge supprime les points fermés avant before (avec leurs réponses), les lignes faites avant
// before, les gestes traités avant before et les cartes écartées (avec leurs PR ; les points
// qu'elles portaient sont détachés) dont l'état tient depuis avant before.
func (s *Store) Purge(ctx context.Context, before time.Time) (PurgeCounts, error) {
	b := ts(before)
	var c PurgeCounts
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		c = PurgeCounts{}
		exec := func(query string) (int, error) {
			r, err := tx.ExecContext(ctx, query, b)
			if err != nil {
				return 0, err
			}
			n, err := r.RowsAffected()
			return int(n), err
		}
		var err error
		const closedPoints = `open = 0 AND closed_at <> '' AND closed_at < ?`
		if _, err = exec(`DELETE FROM point_replies WHERE point_id IN (SELECT id FROM points WHERE ` + closedPoints + `)`); err != nil {
			return err
		}
		if c.Points, err = exec(`DELETE FROM points WHERE ` + closedPoints); err != nil {
			return err
		}
		if c.Done, err = exec(`DELETE FROM done WHERE at <> '' AND at < ?`); err != nil {
			return err
		}
		if c.Gestures, err = exec(`DELETE FROM gestures WHERE handled_at <> '' AND handled_at < ?`); err != nil {
			return err
		}
		if c.Blockers, err = exec(`DELETE FROM blockers WHERE ended_at <> '' AND ended_at < ?`); err != nil {
			return err
		}
		const dropped = `state = 'dropped' AND state_at <> '' AND state_at < ?`
		if _, err = exec(`UPDATE points SET item = '' WHERE item IN (SELECT id FROM items WHERE ` + dropped + `)`); err != nil {
			return err
		}
		if _, err = exec(`DELETE FROM item_prs WHERE item_id IN (SELECT id FROM items WHERE ` + dropped + `)`); err != nil {
			return err
		}
		c.Items, err = exec(`DELETE FROM items WHERE ` + dropped)
		return err
	})
	if err != nil {
		return PurgeCounts{}, err
	}
	return c, nil
}

// txn implémente board.Tx sur une transaction SQL.
type txn struct {
	ctx context.Context
	tx  *sql.Tx
}

func (x txn) Point(id board.ID) (board.Point, bool, error) {
	p, found, err := get(x.ctx, x.tx, pointsT, id)
	if err != nil || !found {
		return p, found, err
	}
	rows, err := where(x.ctx, x.tx, repliesT, "point_id = ?", id)
	if err != nil {
		return p, false, err
	}
	p.Replies = repliesOf(rows)
	return p, true, nil
}

func (x txn) PointsOf(item board.ID) ([]board.Point, error) {
	points, err := where(x.ctx, x.tx, pointsT, "item = ?", item)
	if err != nil {
		return nil, err
	}
	rows, err := where(x.ctx, x.tx, repliesT, "point_id IN (SELECT id FROM points WHERE item = ?)", item)
	if err != nil {
		return nil, err
	}
	attachReplies(points, rows)
	return points, nil
}

// PutPoint écrit le point et remplace ses réponses.
func (x txn) PutPoint(v board.Point) error {
	if err := put(x.ctx, x.tx, pointsT, v); err != nil {
		return err
	}
	if err := x.deleteReplies(v.ID); err != nil {
		return err
	}
	for i, r := range v.Replies {
		if err := put(x.ctx, x.tx, repliesT, replyRow{v.ID, i, r}); err != nil {
			return err
		}
	}
	return nil
}

func (x txn) deleteReplies(point board.ID) error {
	if _, err := x.tx.ExecContext(x.ctx, `DELETE FROM point_replies WHERE point_id = ?`, point); err != nil {
		return fmt.Errorf("point_replies : %w", err)
	}
	return nil
}

// attachReplies range chaque réponse, lue par point puis par position, dans son point ; une
// réponse sans point est ignorée.
func attachReplies(points []board.Point, rows []replyRow) {
	byPoint := map[board.ID][]replyRow{}
	for _, r := range rows {
		byPoint[r.point] = append(byPoint[r.point], r)
	}
	for i := range points {
		points[i].Replies = repliesOf(byPoint[points[i].ID])
	}
}

// repliesOf rend nil sans réponse, comme un point qui n'en a jamais eu.
func repliesOf(rows []replyRow) []board.Reply {
	var out []board.Reply
	for _, r := range rows {
		out = append(out, r.Reply)
	}
	return out
}
func (x txn) Session(id board.ID) (board.SessionLine, bool, error) {
	return get(x.ctx, x.tx, sessionsT, id)
}
func (x txn) PutSession(v board.SessionLine) error    { return put(x.ctx, x.tx, sessionsT, v) }
func (x txn) Sessions() ([]board.SessionLine, error)  { return all(x.ctx, x.tx, sessionsT) }
func (x txn) DeleteSession(id board.ID) (bool, error) { return del(x.ctx, x.tx, sessionsT, id) }
func (x txn) Resource(id board.ID) (board.Resource, bool, error) {
	return get(x.ctx, x.tx, resourcesT, id)
}
func (x txn) PutResource(v board.Resource) error             { return put(x.ctx, x.tx, resourcesT, v) }
func (x txn) DeleteResource(id board.ID) (bool, error)       { return del(x.ctx, x.tx, resourcesT, id) }
func (x txn) Note(id board.ID) (board.Note, bool, error)     { return get(x.ctx, x.tx, notesT, id) }
func (x txn) PutNote(v board.Note) error                     { return put(x.ctx, x.tx, notesT, v) }
func (x txn) DeleteNote(id board.ID) (bool, error)           { return del(x.ctx, x.tx, notesT, id) }
func (x txn) Done(id board.ID) (board.DoneItem, bool, error) { return get(x.ctx, x.tx, doneT, id) }
func (x txn) PutDone(v board.DoneItem) error                 { return put(x.ctx, x.tx, doneT, v) }
func (x txn) Rule(id board.ID) (board.Rule, bool, error)     { return get(x.ctx, x.tx, rulesT, id) }
func (x txn) PutRule(v board.Rule) error                     { return put(x.ctx, x.tx, rulesT, v) }
func (x txn) DeleteRule(id board.ID) (bool, error)           { return del(x.ctx, x.tx, rulesT, id) }
func (x txn) Friction(id board.ID) (board.Friction, bool, error) {
	return get(x.ctx, x.tx, frictionsT, id)
}
func (x txn) PutFriction(v board.Friction) error       { return put(x.ctx, x.tx, frictionsT, v) }
func (x txn) DeleteFriction(id board.ID) (bool, error) { return del(x.ctx, x.tx, frictionsT, id) }
func (x txn) PutChef(v board.ChefMeta) error           { return put(x.ctx, x.tx, chefT, v) }

func (x txn) Project(id board.ID) (board.Project, bool, error) {
	return get(x.ctx, x.tx, projectsT, id)
}
func (x txn) PutProject(v board.Project) error        { return put(x.ctx, x.tx, projectsT, v) }
func (x txn) DeleteProject(id board.ID) (bool, error) { return del(x.ctx, x.tx, projectsT, id) }

func (x txn) Item(id board.ID) (board.Item, bool, error) {
	it, found, err := get(x.ctx, x.tx, itemsT, id)
	if err != nil || !found {
		return it, found, err
	}
	prs, err := where(x.ctx, x.tx, prsT, "item_id = ?", id)
	if err != nil {
		return it, false, err
	}
	it.PRs = prsOf(prs)
	return it, true, nil
}

func (x txn) ItemsOf(project board.ID) ([]board.Item, error) {
	items, err := where(x.ctx, x.tx, itemsT, "project = ?", project)
	if err != nil {
		return nil, err
	}
	prs, err := where(x.ctx, x.tx, prsT, "item_id IN (SELECT id FROM items WHERE project = ?)", project)
	if err != nil {
		return nil, err
	}
	attachPRs(items, prs)
	return items, nil
}

func (x txn) Items() ([]board.Item, error) {
	items, err := all(x.ctx, x.tx, itemsT)
	if err != nil {
		return nil, err
	}
	prs, err := all(x.ctx, x.tx, prsT)
	if err != nil {
		return nil, err
	}
	attachPRs(items, prs)
	return items, nil
}

// PutItem écrit la carte et remplace ses PR.
func (x txn) PutItem(v board.Item) error {
	if err := put(x.ctx, x.tx, itemsT, v); err != nil {
		return err
	}
	if err := x.deletePRs(v.ID); err != nil {
		return err
	}
	for i, u := range v.PRs {
		if err := put(x.ctx, x.tx, prsT, prRow{v.ID, u, i}); err != nil {
			return err
		}
	}
	return nil
}

// DeleteItem retire aussi les PR, pour la même raison que DeleteProject retire les étapes.
func (x txn) DeleteItem(id board.ID) (bool, error) {
	if err := x.deletePRs(id); err != nil {
		return false, err
	}
	return del(x.ctx, x.tx, itemsT, id)
}

func (x txn) deletePRs(item board.ID) error {
	if _, err := x.tx.ExecContext(x.ctx, `DELETE FROM item_prs WHERE item_id = ?`, item); err != nil {
		return fmt.Errorf("item_prs : %w", err)
	}
	return nil
}

// attachPRs range chaque PR, lue par carte puis par position, dans sa carte ; une PR sans carte
// est ignorée.
func attachPRs(items []board.Item, prs []prRow) {
	byItem := map[board.ID][]prRow{}
	for _, p := range prs {
		byItem[p.item] = append(byItem[p.item], p)
	}
	for i := range items {
		items[i].PRs = prsOf(byItem[items[i].ID])
	}
}

// prsOf rend nil sans PR, comme une carte qui n'en a jamais eu.
func prsOf(rows []prRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.url)
	}
	return out
}

// AddGesture laisse la base poser l'ID (AUTOINCREMENT).
func (x txn) AddGesture(g board.Gesture) (board.GestureID, error) {
	r, err := x.tx.ExecContext(x.ctx,
		`INSERT INTO gestures (at, kind, item, note, pause_from, pause_to, handled_at, held, handover) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ts(g.At), g.Kind, g.Item, g.Note, g.PauseFrom, g.PauseTo, ts(g.HandledAt), g.Held, g.Handover)
	if err != nil {
		return 0, fmt.Errorf("gestures : %w", err)
	}
	id, err := r.LastInsertId()
	return board.GestureID(id), err
}

func (x txn) Gesture(id board.GestureID) (board.Gesture, bool, error) {
	return get(x.ctx, x.tx, gesturesT, id)
}
func (x txn) PutGesture(g board.Gesture) error { return put(x.ctx, x.tx, gesturesT, g) }
func (x txn) PendingGestures() ([]board.Gesture, error) {
	return where(x.ctx, x.tx, gesturesT, "handled_at = ''")
}

// LastGestureID lit la séquence de AUTOINCREMENT, pas MAX(id) : elle garde le dernier ID donné
// quand la purge a vidé le journal.
func (x txn) LastGestureID() (board.GestureID, error) {
	var seq sql.NullInt64
	err := x.tx.QueryRowContext(x.ctx, `SELECT seq FROM sqlite_sequence WHERE name = 'gestures'`).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return board.GestureID(seq.Int64), err
}

// AddBlocker laisse la base poser l'ID (AUTOINCREMENT) : un ID purgé ne revient jamais.
func (x txn) AddBlocker(b board.Blocker) (board.BlockerID, error) {
	r, err := x.tx.ExecContext(x.ctx,
		`INSERT INTO blockers (rule, subject, item, situation, started_at, unseen_at, unjudged, ended_at, notified_at, handled_at, note)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.Rule, b.Subject, b.Item, b.Situation, ts(b.StartedAt), ts(b.UnseenAt), b.Unjudged, ts(b.EndedAt),
		ts(b.NotifiedAt), ts(b.HandledAt), b.Note)
	if err != nil {
		return 0, fmt.Errorf("blockers : %w", err)
	}
	id, err := r.LastInsertId()
	return board.BlockerID(id), err
}

func (x txn) Blocker(id board.BlockerID) (board.Blocker, bool, error) {
	return get(x.ctx, x.tx, blockersT, id)
}
func (x txn) PutBlocker(b board.Blocker) error { return put(x.ctx, x.tx, blockersT, b) }
func (x txn) OpenBlockers() ([]board.Blocker, error) {
	return where(x.ctx, x.tx, blockersT, "ended_at = ''")
}

// AddHandover laisse la base poser l'ID (AUTOINCREMENT) ; l'index unique refuse une seconde relève
// ouverte.
func (x txn) AddHandover(h board.Handover) (board.HandoverID, error) {
	r, err := x.tx.ExecContext(x.ctx,
		`INSERT INTO handovers ("trigger", state, text, stale, old_id, new_id, text_at, launch_started_at, launch_ended_at,
			launched_at, created_at, updated_at, reason) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		h.Trigger, h.State, h.Text, h.Stale, h.OldID, h.NewID, ts(h.TextAt), ts(h.LaunchStartedAt), ts(h.LaunchEndedAt),
		ts(h.LaunchedAt), ts(h.CreatedAt), ts(h.UpdatedAt), h.Reason)
	if err != nil {
		return 0, fmt.Errorf("handovers : %w", err)
	}
	id, err := r.LastInsertId()
	return board.HandoverID(id), err
}

func (x txn) Handover(id board.HandoverID) (board.Handover, bool, error) {
	return get(x.ctx, x.tx, handoversT, id)
}

// PutHandover met à jour une relève existante. Pas de put (INSERT OR REPLACE) : avec l'index
// unique partiel, le REPLACE supprimerait en silence l'autre relève ouverte.
func (x txn) PutHandover(h board.Handover) error {
	r, err := x.tx.ExecContext(x.ctx,
		`UPDATE handovers SET "trigger" = ?, state = ?, text = ?, stale = ?, old_id = ?, new_id = ?, text_at = ?,
			launch_started_at = ?, launch_ended_at = ?, launched_at = ?, created_at = ?, updated_at = ?, reason = ? WHERE id = ?`,
		h.Trigger, h.State, h.Text, h.Stale, h.OldID, h.NewID, ts(h.TextAt), ts(h.LaunchStartedAt), ts(h.LaunchEndedAt),
		ts(h.LaunchedAt), ts(h.CreatedAt), ts(h.UpdatedAt), h.Reason, h.ID)
	if err != nil {
		return fmt.Errorf("handovers : %w", err)
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return fmt.Errorf("handovers : relève %d : %w", h.ID, board.ErrNotFound)
	}
	return nil
}

func (x txn) OpenHandover() (board.Handover, bool, error) {
	hs, err := where(x.ctx, x.tx, handoversT, "state NOT IN ('done', 'failed')")
	if err != nil || len(hs) == 0 {
		return board.Handover{}, false, err
	}
	return hs[0], true, nil
}

// LastHandover : la plus récente par id décroissant, pas par UpdatedAt.
func (x txn) LastHandover(state board.HandoverState) (board.Handover, bool, error) {
	hs, err := where(x.ctx, x.tx, handoversT, "state = ?", state)
	if err != nil || len(hs) == 0 {
		return board.Handover{}, false, err
	}
	return hs[len(hs)-1], true, nil
}

// LatestHandoverText : le texte non vide de TextAt le plus récent, puis d'id le plus grand.
func (x txn) LatestHandoverText() (string, time.Time, bool, error) {
	hs, err := where(x.ctx, x.tx, handoversT, "text <> ''")
	if err != nil || len(hs) == 0 {
		return "", time.Time{}, false, err
	}
	best := hs[0]
	for _, h := range hs[1:] {
		if !h.TextAt.Before(best.TextAt) {
			best = h
		}
	}
	return best.Text, best.TextAt, true, nil
}

func (x txn) HandoversFailedSince(t time.Time) ([]board.Handover, error) {
	return where(x.ctx, x.tx, handoversT, "state = 'failed' AND updated_at >= ?", ts(t))
}

func (x txn) LastLaunchStartedAt() (time.Time, error) {
	var s sql.NullString
	if err := x.tx.QueryRowContext(x.ctx, `SELECT MAX(launch_started_at) FROM handovers WHERE launch_started_at <> ''`).Scan(&s); err != nil {
		return time.Time{}, err
	}
	var t time.Time
	if !s.Valid {
		return t, nil
	}
	err := textTime{&t}.Scan(s.String)
	return t, err
}

func (x txn) AnyUnforwardedReplyUpTo(at time.Time) (bool, error) {
	if at.IsZero() {
		return false, nil
	}
	var found bool
	err := x.tx.QueryRowContext(x.ctx,
		`SELECT EXISTS (SELECT 1 FROM point_replies WHERE forwarded_at = '' AND at <= ?)`, ts(at)).Scan(&found)
	return found, err
}

func (x txn) Chef() (board.ChefMeta, error) {
	c, _, err := get(x.ctx, x.tx, chefT, chefKey)
	return c, err
}

// Les dates sont stockées en UTC, à largeur fixe (nanosecondes toujours écrites) : l'ordre du
// texte est celui du temps, ce qui permet de comparer en SQL (purge, tri). "" : date absente.
const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

func ts(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timeLayout)
}

// textTime lit une date écrite par ts.
type textTime struct{ t *time.Time }

func (d textTime) Scan(src any) error {
	s, err := text(src)
	if err != nil || s == "" {
		return err
	}
	*d.t, err = time.Parse(time.RFC3339Nano, s)
	return err
}

// La file d'une ressource est une liste ordonnée de noms, rangée en tableau JSON dans sa colonne.
func encodeList(l []board.ID) string {
	if len(l) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(l) // une liste de chaînes s'encode toujours
	return string(b)
}

type textList struct{ l *[]board.ID }

func (d textList) Scan(src any) error {
	s, err := text(src)
	if err != nil {
		return err
	}
	var l []board.ID
	if err := json.Unmarshal([]byte(s), &l); err != nil {
		return err
	}
	if len(l) > 0 {
		*d.l = l
	}
	return nil
}

func text(src any) (string, error) {
	switch v := src.(type) {
	case string:
		return v, nil
	case []byte:
		return string(v), nil
	}
	return "", fmt.Errorf("texte attendu, lu %T", src)
}

// backupCoversBase dit si une copie de pattern est plus récente que la dernière écriture de la
// base, fichier principal ou -wal.
func backupCoversBase(pattern, path string) bool {
	copies, err := filepath.Glob(pattern)
	if err != nil {
		return false
	}
	var newestCopy, lastWrite time.Time
	for _, c := range copies {
		if fi, err := os.Stat(c); err == nil && fi.ModTime().After(newestCopy) {
			newestCopy = fi.ModTime()
		}
	}
	for _, f := range []string{path, path + "-wal"} {
		if fi, err := os.Stat(f); err == nil && fi.Size() > 0 && fi.ModTime().After(lastWrite) {
			lastWrite = fi.ModTime()
		}
	}
	return newestCopy.After(lastWrite)
}
