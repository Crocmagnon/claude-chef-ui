package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func tempPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "state", "claude-chef-ui", "board.db")
}

func open(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func putNote(t *testing.T, s *Store, id string) {
	t.Helper()
	err := s.Update(context.Background(), func(tx board.Tx) error {
		return tx.PutNote(board.Note{ID: board.ID(id), Title: "Note", UpdatedAt: time.Now()})
	})
	if err != nil {
		t.Fatal(err)
	}
}

// setVersion écrit schema_version à la main, comme un binaire d'une autre version, sans passer
// par la migration d'Open.
func setVersion(t *testing.T, path string, v int) {
	t.Helper()
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := open(t, path).Close(); err != nil {
			t.Fatal(err)
		}
	}
	s, err := connect(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE schema_version SET version = ?`, v); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenCreatesPrivateFiles(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	s := open(t, path)
	putNote(t, s, "n1")
	fi, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o700 {
		t.Errorf("dossier en %o, want 700", got)
	}
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		fi, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != 0o600 {
			t.Errorf("%s en %o, want 600", filepath.Base(name), got)
		}
	}
}

func TestOpenRefusesOpenDir(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "ouvert")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Open(filepath.Join(dir, "board.db"))
	if err == nil || !strings.Contains(err.Error(), "chmod 700") {
		t.Fatalf("got %v, want un refus qui dit chmod 700", err)
	}
}

func TestOpenRefusesOpenFiles(t *testing.T) {
	t.Parallel()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		path := tempPath(t)
		// Le Store reste ouvert : -wal et -shm existent.
		putNote(t, open(t, path), "n1")
		if err := os.Chmod(path+suffix, 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Open(path)
		if err == nil || !strings.Contains(err.Error(), "chmod 600 "+path+suffix) {
			t.Errorf("%q : got %v, want un refus qui dit chmod 600", suffix, err)
		}
	}
}

func TestOpenRefusesNewerSchema(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	setVersion(t, path, 99)
	_, err := Open(path)
	if !errors.Is(err, board.ErrSchemaTooNew) {
		t.Fatalf("got %v, want ErrSchemaTooNew", err)
	}
	want := fmt.Sprintf("base en version 99, ce binaire connaît %d : mets à jour claude-chef-ui", schemaVersion)
	if err.Error() != want {
		t.Errorf("message %q, want %q", err, want)
	}
}

// Le passage en WAL d'une base neuve est la course à couvrir : plusieurs Open simultanés sur
// plusieurs bases neuves la rendent presque certaine.
func TestConcurrentOpenMigratesOnce(t *testing.T) {
	t.Parallel()
	for i := range 10 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			testConcurrentOpen(t, tempPath(t))
		})
	}
}

func testConcurrentOpen(t *testing.T, path string) {
	t.Helper()
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() {
			s, err := Open(path)
			if err == nil {
				err = s.Close()
			}
			errs[i] = err
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	s := open(t, path)
	var n, v int
	if err := s.db.QueryRow(`SELECT COUNT(*), MAX(version) FROM schema_version`).Scan(&n, &v); err != nil {
		t.Fatal(err)
	}
	if n != 1 || v != schemaVersion {
		t.Errorf("schema_version : %d lignes, version %d", n, v)
	}
}

func TestOpenExistingRefusesOlderAndNewer(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	_, err := OpenExisting(path)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("absente : got %v, want fs.ErrNotExist", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("OpenExisting a créé le dossier : %v", err)
	}

	setVersion(t, path, schemaVersion-1)
	_, err = OpenExisting(path)
	want := fmt.Sprintf("base en version %d, ce serveur attend %d : elle migre au prochain appel de chef-board",
		schemaVersion-1, schemaVersion)
	if err == nil || err.Error() != want {
		t.Errorf("plus ancienne : got %v, want %q", err, want)
	}

	setVersion(t, path, 99)
	_, err = OpenExisting(path)
	want = fmt.Sprintf("base en version 99, ce binaire connaît %d : mets à jour claude-chef-ui", schemaVersion)
	if !errors.Is(err, board.ErrSchemaTooNew) || err.Error() != want {
		t.Errorf("plus récente : got %v, want %q", err, want)
	}

	setVersion(t, path, schemaVersion)
	s, err := OpenExisting(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
}

// v1Snapshot remplit chaque table de la version 1 du schéma.
func v1Snapshot(t *testing.T) board.Snapshot {
	t.Helper()
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	at := func(h int) time.Time { return time.Date(2026, 12, 4, h, 30, 15, 123456789, paris) }
	return board.Snapshot{
		Points: []board.Point{
			{ID: "worker-a-port", Author: "worker-a", Session: "worker-a", SessionID: "1a2b3c4d",
				Kind: "question", Title: "Quel port ?", Context: "Deux choix\nsur deux lignes",
				Where: "claude attach 1a2b3c4d", Priority: 2, Open: true, CreatedAt: at(9),
				UpdatedAt: at(10)},
			{ID: "worker-b-pr", Author: "chef", Session: "worker-b", Kind: "pr", Title: "PR #3",
				CreatedAt: at(11), ClosedAt: at(12), Outcome: "fusionnée", UpdatedAt: at(12)},
		},
		Sessions: []board.SessionLine{{Name: "worker-a", SessionID: "1a2b3c4d", Repo: "depot",
			Worktree: "/tmp/wt", PR: "#3", State: "run", Label: "Phase 1", Now: "teste",
			UpdatedAt: at(9)}},
		Resources: []board.Resource{{ID: "stack", Name: "Pile locale", Holder: "worker-a",
			Queue: []string{"worker-c", "worker-b"}, Note: "port fixe", UpdatedAt: at(9)}},
		Notes: []board.Note{{ID: "n1", Title: "Note", Text: "durable", UpdatedAt: at(9)}},
		Done:  []board.DoneItem{{ID: "d1", Title: "Fait", Text: "ok", At: at(13), UpdatedAt: at(13)}},
		Rules: []board.Rule{{ID: "r1", Title: "Consigne", Text: "texte", Given: "le 04/12",
			UpdatedAt: at(9)}},
		Chef: board.ChefMeta{Word: "Bonne nuit", WordAt: at(20), CheckedAt: at(21),
			ChefSessionID: "5e6f7a8b", Reminders: "rien", UpdatedAt: at(21)},
	}
}

// putV1Session écrit une ligne de session avec les colonnes des versions 1 à 4, sans role.
func putV1Session(tx board.Tx, l board.SessionLine) error {
	_, err := tx.(txn).tx.Exec(`INSERT INTO sessions (name, session_id, repo, worktree, pr, state, label,
		now, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.Name, l.SessionID, l.Repo, l.Worktree, l.PR, l.State, l.Label, l.Now, ts(l.UpdatedAt))
	return err
}

// putV1Point écrit un point avec les colonnes des versions 1 à 11, sans item ni réponses.
func putV1Point(tx board.Tx, p board.Point) error {
	_, err := tx.(txn).tx.Exec(`INSERT INTO points (id, author, session, session_id, kind, title, context,
		"where", priority, open, created_at, closed_at, outcome, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Author, p.Session, p.SessionID, p.Kind, p.Title, p.Context, p.Where,
		p.Priority, p.Open, ts(p.CreatedAt), ts(p.ClosedAt), p.Outcome, ts(p.UpdatedAt))
	return err
}

// putV1 écrit les lignes des tables de la version 1.
func putV1(tx board.Tx, snap board.Snapshot) error {
	return errors.Join(
		putV1Point(tx, snap.Points[0]), putV1Point(tx, snap.Points[1]),
		putV1Session(tx, snap.Sessions[0]), tx.PutResource(snap.Resources[0]),
		tx.PutNote(snap.Notes[0]), tx.PutDone(snap.Done[0]),
		tx.PutRule(snap.Rules[0]), putV1Chef(tx, snap.Chef),
	)
}

// putV1Chef écrit la ligne chef avec les colonnes des versions 1 à 9, sans pause.
func putV1Chef(tx board.Tx, c board.ChefMeta) error {
	_, err := tx.(txn).tx.Exec(`INSERT INTO chef (id, word, word_at, checked_at, chef_session_id, reminders,
		updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		chefKey, c.Word, ts(c.WordAt), ts(c.CheckedAt), c.ChefSessionID, c.Reminders, ts(c.UpdatedAt))
	return err
}

// Une base v9 migre en 10 : la ligne chef garde mot, rappels et id, sans pause ; la pause, une
// fois posée, se relit avec sa date.
func TestMigrationAddsPauseKeepsChef(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	chef := v1Snapshot(t).Chef
	writeOldBase(t, path, 9, func(tx board.Tx) error { return putV1Chef(tx, chef) })
	s := open(t, path)
	got, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := board.Snapshot{Chef: chef}
	toUTC(&want)
	if got.Chef != want.Chef || got.Chef.Pause != board.PauseNone || !got.Chef.PauseAt.IsZero() {
		t.Fatalf("chef = %+v, want %+v", got.Chef, want.Chef)
	}
	pause := want.Chef
	pause.Pause, pause.PauseAt = board.PauseFull, time.Date(2026, 12, 5, 22, 10, 0, 7, time.UTC)
	err = s.Update(context.Background(), func(tx board.Tx) error {
		if err := tx.PutChef(pause); err != nil {
			return err
		}
		c, err := tx.Chef()
		if err == nil && c != pause {
			err = fmt.Errorf("relu %+v, want %+v", c, pause)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Une base v14 migre en 15 : le battement du chef est vide, puis se relit à la nanoseconde.
func TestMigrationAddsListeningAt(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	chef := v1Snapshot(t).Chef
	writeOldBase(t, path, 14, func(tx board.Tx) error { return putV1Chef(tx, chef) })
	s := open(t, path)
	ctx := context.Background()
	got, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Chef.ListeningAt.IsZero() {
		t.Fatalf("ListeningAt = %v, want zero", got.Chef.ListeningAt)
	}
	at := time.Date(2026, 12, 6, 9, 30, 0, 7, time.UTC)
	err = s.Update(ctx, func(tx board.Tx) error {
		c, err := tx.Chef()
		if err != nil {
			return err
		}
		c.ListeningAt = at
		return tx.PutChef(c)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err = s.Read(ctx); err != nil || !got.Chef.ListeningAt.Equal(at) {
		t.Fatalf("ListeningAt = %v (err %v), want %v", got.Chef.ListeningAt, err, at)
	}
}

func TestRoundTripAllCollections(t *testing.T) {
	t.Parallel()
	want := v1Snapshot(t)
	want.Projects = []board.Project{
		{ID: "vue-web", Title: "Vue web", Repo: "claude-chef-ui", Phase: "Phase 2",
			UpdatedAt: time.Date(2026, 12, 4, 21, 0, 0, 1, time.UTC)},
		{ID: "autre", Title: "Autre"},
	}
	day := time.Date(2026, 12, 2, 11, 0, 0, 0, time.UTC)
	frictions := []board.Friction{
		{ID: "fm-2026-12-02-01", At: day, Author: "gabriel", Text: "Ancienne", CreatedAt: day, UpdatedAt: day},
		{ID: "recente", At: day.Add(48 * time.Hour), Author: "atelier", Text: "(soir) Récente",
			CreatedAt: day, UpdatedAt: day.Add(time.Nanosecond)},
		{ID: "fm-2026-12-02-02", At: day, Author: "gabriel", Text: "Même jour"},
	}
	s := open(t, migratedPath(t))
	err := s.Update(context.Background(), func(tx board.Tx) error {
		return errors.Join(putV1(tx, want), tx.PutProject(want.Projects[0]), tx.PutProject(want.Projects[1]),
			putAllFrictions(tx, frictions))
	})
	if err != nil {
		t.Fatal(err)
	}
	// Les projets sont lus par identifiant ; les frictions de la plus récente à la plus ancienne,
	// puis par identifiant décroissant.
	want.Projects[0], want.Projects[1] = want.Projects[1], want.Projects[0]
	want.Frictions = []board.Friction{frictions[1], frictions[2], frictions[0]}
	got, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	toUTC(&want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("relu :\n%+v\nwant :\n%+v", got, want)
	}
}

func toUTC(s *board.Snapshot) {
	u := func(t *time.Time) {
		if !t.IsZero() {
			*t = t.UTC()
		}
	}
	for i := range s.Points {
		p := &s.Points[i]
		u(&p.CreatedAt)
		u(&p.ClosedAt)
		u(&p.UpdatedAt)
	}
	for i := range s.Sessions {
		u(&s.Sessions[i].UpdatedAt)
	}
	for i := range s.Resources {
		u(&s.Resources[i].UpdatedAt)
	}
	for i := range s.Notes {
		u(&s.Notes[i].UpdatedAt)
	}
	for i := range s.Done {
		u(&s.Done[i].At)
		u(&s.Done[i].UpdatedAt)
	}
	for i := range s.Rules {
		u(&s.Rules[i].UpdatedAt)
	}
	for i := range s.Projects {
		u(&s.Projects[i].UpdatedAt)
	}
	for i := range s.Frictions {
		u(&s.Frictions[i].At)
		u(&s.Frictions[i].CreatedAt)
		u(&s.Frictions[i].UpdatedAt)
	}
	u(&s.Chef.WordAt)
	u(&s.Chef.CheckedAt)
	u(&s.Chef.PauseAt)
	u(&s.Chef.UpdatedAt)
}

// writeOldBase écrit à path une base en version version du schéma, remplie par fill.
func writeOldBase(t *testing.T, path string, version int, fill func(board.Tx) error) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old, err := connect(path, true)
	if err != nil {
		t.Fatal(err)
	}
	err = old.inTx(context.Background(), func(tx *sql.Tx) error {
		qs := append([]string{
			`CREATE TABLE schema_version (version INTEGER NOT NULL) STRICT`,
			fmt.Sprintf(`INSERT INTO schema_version (version) VALUES (%d)`, version),
		}, migrations[:version]...)
		for _, q := range qs {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return fill(txn{context.Background(), tx})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
}

// openMigrated ouvre la base, vérifie qu'elle est passée à la version de ce binaire et que rien
// n'est perdu.
func openMigrated(t *testing.T, path string, want board.Snapshot) *Store {
	t.Helper()
	s := open(t, path)
	var v int
	if err := s.db.QueryRow(`SELECT version FROM schema_version`).Scan(&v); err != nil || v != schemaVersion {
		t.Fatalf("version %d, %v ; want %d", v, err, schemaVersion)
	}
	got, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	toUTC(&want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("relu après migration :\n%+v\nwant :\n%+v", got, want)
	}
	return s
}

// Une base v1 remplie migre à l'ouverture sans rien perdre, et gagne la table des projets.
func TestMigrateV1KeepsRows(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	want := v1Snapshot(t)
	writeOldBase(t, path, 1, func(tx board.Tx) error { return putV1(tx, want) })
	s := openMigrated(t, path, want)
	err := s.Update(context.Background(), func(tx board.Tx) error {
		return tx.PutProject(board.Project{ID: "p", Title: "Après migration"})
	})
	if err != nil {
		t.Fatalf("écriture d'un projet après migration : %v", err)
	}
}

// putV2Project écrit un projet dans la table projects des versions 2 et 3, celle des avancements
// et des textes « fait » et « reste ».
func putV2Project(tx board.Tx, id, title, done, left string, updatedAt time.Time) error {
	_, err := tx.(txn).tx.Exec(`INSERT INTO projects (id, title, repo, phase, progress_done, progress_total,
		done_text, left_text, next, updated_at) VALUES (?, ?, '', '', 1, 2, ?, ?, '', ?)`,
		id, title, done, left, ts(updatedAt))
	return err
}

// Une base v2 remplie passe à la version de ce binaire sans rien perdre, et gagne la table des
// frictions.
func TestMigrateV2ToV3KeepsRows(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	want := v1Snapshot(t)
	updated := time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC)
	want.Projects = []board.Project{{ID: "vue-web", Title: "Vue web", UpdatedAt: updated}}
	writeOldBase(t, path, 2, func(tx board.Tx) error {
		return errors.Join(putV1(tx, want), putV2Project(tx, "vue-web", "Vue web", "", "", updated))
	})
	s := openMigrated(t, path, want)
	err := s.Update(context.Background(), func(tx board.Tx) error {
		return tx.PutFriction(board.Friction{ID: "f", At: time.Now(), Author: "a", Text: "Après migration"})
	})
	if err != nil {
		t.Fatalf("écriture d'une friction après migration : %v", err)
	}
}

// Une base v4 remplie passe à la version de ce binaire sans rien perdre : les lignes de session
// gagnent un rôle vide, qui s'écrit ensuite.
func TestMigrateV4ToV5AddsEmptyRole(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	want := v1Snapshot(t)
	writeOldBase(t, path, 4, func(tx board.Tx) error { return putV1(tx, want) })
	s := openMigrated(t, path, want)
	line := want.Sessions[0]
	line.Role = "reviewer"
	if err := s.Update(context.Background(), func(tx board.Tx) error { return tx.PutSession(line) }); err != nil {
		t.Fatalf("écriture d'un rôle après migration : %v", err)
	}
	got, err := s.Read(context.Background())
	if err != nil || got.Sessions[0].Role != "reviewer" {
		t.Errorf("rôle relu : %+v, %v", got.Sessions, err)
	}
}

// vueWebDone et vueWebLeft sont les textes « fait » et « reste » du projet vue-web de la vraie
// base au 04/12 au soir, avant la migration 4, casse et ponctuation comprises.
const (
	vueWebDone = "Page de lecture des sessions ; base locale et commande chef-board ; page tableau à la place de l'artifact ; bloc Projets ; messages repliés, Plus tard, Ressources compactes ; ancien artifact supprimé ; frictions dans la base et la page."
	vueWebLeft = "Accès depuis Tailscale (en cours) ; étapes cochées des projets ; favicon ; petits défauts d'affichage ; écrire depuis la page ; terminal des sessions dans la page ; serveur sans Caddy ; accès depuis le bureau."
)

// La migration 4 change les textes « fait » et « reste » de chaque projet en étapes, faites puis
// à faire, sans perdre de libellé. Jouée seule : la migration 7 refuse une base qui a des étapes.
func TestMigrateV3ToV4MakesSteps(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	updated := time.Date(2026, 12, 4, 21, 30, 9, 0, time.UTC)
	writeOldBase(t, path, 3, func(tx board.Tx) error {
		_, err := tx.(txn).tx.Exec(`INSERT INTO projects (id, title, repo, phase, progress_done, progress_total,
			done_text, left_text, next, updated_at) VALUES (?, ?, ?, ?, 7, 14, ?, ?, ?, ?)`,
			"vue-web", "Vue web du chef (claude-chef-ui)", "Crocmagnon/claude-chef-ui",
			"Finitions de la page tableau", vueWebDone, vueWebLeft,
			"Étapes cochées des projets (phase2-build)", ts(updated))
		return errors.Join(err,
			putV2Project(tx, "vide", "Sans texte", "", "", updated),
			putV2Project(tx, "bords", "Fins de ligne",
				" un\r\ndeux ;; ; trois.\u2028quatre\u0085cinq ; . ; six..",
				"sept\nhuit\rneuf\u2029dix ;", updated))
	})
	s, err := connect(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if _, err := s.db.Exec(migrations[3]); err != nil {
		t.Fatal(err)
	}
	rows, err := s.db.Query(`SELECT project_id, rank, title, done FROM project_steps ORDER BY project_id, rank`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	byProject := map[string][]string{}
	for rows.Next() {
		var project, title string
		var rank, done int
		if err := rows.Scan(&project, &rank, &title, &done); err != nil {
			t.Fatal(err)
		}
		byProject[project] = append(byProject[project], fmt.Sprintf("%d %s %d", rank, title, done))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	wantBords := []string{"1 un deux 1", "2 trois. quatre cinq 1", "3 six. 1", "4 sept huit neuf dix 0"}
	if got := byProject["bords"]; !reflect.DeepEqual(got, wantBords) {
		t.Errorf("bords : %q, want %q", got, wantBords)
	}
	if got := byProject["vide"]; len(got) != 0 {
		t.Errorf("vide : %q, want aucune étape", got)
	}
	vw := byProject["vue-web"]
	if len(vw) != 15 || vw[0] != "1 Page de lecture des sessions 1" || vw[6] != "7 frictions dans la base et la page 1" ||
		vw[7] != "8 Accès depuis Tailscale (en cours) 0" || vw[14] != "15 accès depuis le bureau 0" {
		t.Errorf("vue-web : %q", vw)
	}
}

// writeV6Base écrit une base en version 6, la dernière avant le retrait des étapes : un projet
// avec son champ next, et steps étapes.
func writeV6Base(t *testing.T, path string, steps int, next string) {
	t.Helper()
	writeOldBase(t, path, 6, func(tx board.Tx) error {
		x := tx.(txn).tx
		_, err := x.Exec(`INSERT INTO projects (id, title, repo, phase, next, updated_at)
			VALUES ('p', 'Projet', 'repo', 'Phase', ?, '2026-12-05T10:00:00Z')`, next)
		for i := range steps {
			_, e := x.Exec(`INSERT INTO project_steps (project_id, id, title, done, rank) VALUES ('p', ?, 'Étape', 0, ?)`,
				fmt.Sprintf("e%d", i+1), i+1)
			err = errors.Join(err, e)
		}
		return err
	})
}

func tableExists(t *testing.T, s *Store, name string) bool {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = ?`, name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func projectsHaveNext(t *testing.T, s *Store) bool {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('projects') WHERE name = 'next'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

// Sans étape, la migration 7 supprime project_steps et la colonne next, et garde les projets.
func TestMigrateV6DropsStepsAndNext(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeV6Base(t, path, 0, "")
	want := board.Snapshot{Projects: []board.Project{{ID: "p", Title: "Projet", Repo: "repo", Phase: "Phase",
		UpdatedAt: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}}}
	s := openMigrated(t, path, want)
	if tableExists(t, s, "project_steps") || projectsHaveNext(t, s) {
		t.Error("project_steps ou la colonne next est restée")
	}
}

// Une seule étape suffit à refuser la migration 7 : la base reste telle quelle, en version 6.
func TestMigrateV6RefusesWhileStepsRemain(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeV6Base(t, path, 1, "Ensuite")
	_, err := Open(path)
	if err == nil {
		t.Fatal("base avec une étape migrée sans erreur")
	}
	for _, want := range []string{"version 7 refusée", "1 étapes de projet restent", "docs/plans/2026-12-05-backlog-migration.sh"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("erreur %q sans %q", err, want)
		}
	}
	s, err := connect(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if v, err := readVersion(context.Background(), s.db); err != nil || v != 6 {
		t.Errorf("version %d, %v ; want 6", v, err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM project_steps`).Scan(&n); err != nil || n != 1 {
		t.Errorf("étapes restantes : %d, %v ; want 1", n, err)
	}
	if !projectsHaveNext(t, s) {
		t.Error("la colonne next a été supprimée malgré le refus")
	}
}

// Un next non vide, même sans étape, refuse aussi la migration 7 : il serait perdu.
func TestMigrateV6RefusesWhileNextRemains(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeV6Base(t, path, 0, "suite")
	_, err := Open(path)
	if err == nil {
		t.Fatal("base avec un next migrée sans erreur")
	}
	if !strings.Contains(err.Error(), "1 projets ont encore un next") {
		t.Errorf("erreur %q sans le compte des next", err)
	}
	s, err := connect(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if v, err := readVersion(context.Background(), s.db); err != nil || v != 6 {
		t.Errorf("version %d, %v ; want 6", v, err)
	}
}

func TestEmptyCountsProjects(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	err := s.Update(context.Background(), func(tx board.Tx) error {
		if err := tx.PutProject(board.Project{ID: "p", Title: "Seul"}); err != nil {
			return err
		}
		if empty, err := tx.Empty(); err != nil || empty {
			return fmt.Errorf("un seul projet : empty=%v, %w", empty, err)
		}
		if found, err := tx.DeleteProject("p"); err != nil || !found {
			return fmt.Errorf("suppression : found=%v, %w", found, err)
		}
		if _, found, err := tx.Project("p"); err != nil || found {
			return fmt.Errorf("projet supprimé : found=%v, %w", found, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func putAllFrictions(tx board.Tx, fs []board.Friction) error {
	for _, f := range fs {
		if err := tx.PutFriction(f); err != nil {
			return err
		}
	}
	return nil
}

func TestEmptyAndAnyFrictionCountFrictions(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	err := s.Update(context.Background(), func(tx board.Tx) error {
		if found, err := tx.AnyFriction(); err != nil || found {
			return fmt.Errorf("base neuve : any=%v, %w", found, err)
		}
		if err := tx.PutNote(board.Note{ID: "n", Title: "Autre collection"}); err != nil {
			return err
		}
		if found, err := tx.AnyFriction(); err != nil || found {
			return fmt.Errorf("une note seule : any=%v, %w", found, err)
		}
		if _, err := tx.DeleteNote("n"); err != nil {
			return err
		}
		if err := tx.PutFriction(board.Friction{ID: "f", At: time.Now(), Author: "a", Text: "Seule"}); err != nil {
			return err
		}
		if empty, err := tx.Empty(); err != nil || empty {
			return fmt.Errorf("une seule friction : empty=%v, %w", empty, err)
		}
		if found, err := tx.AnyFriction(); err != nil || !found {
			return fmt.Errorf("une friction : any=%v, %w", found, err)
		}
		if f, found, err := tx.Friction("f"); err != nil || !found || f.Text != "Seule" {
			return fmt.Errorf("lecture : %+v, found=%v, %w", f, found, err)
		}
		if found, err := tx.DeleteFriction("f"); err != nil || !found {
			return fmt.Errorf("suppression : found=%v, %w", found, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTxGetAndDelete(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	err := s.Update(context.Background(), func(tx board.Tx) error {
		if _, found, err := tx.Note("n1"); err != nil || found {
			return fmt.Errorf("note absente : found=%v, %w", found, err)
		}
		if empty, err := tx.Empty(); err != nil || !empty {
			return fmt.Errorf("base neuve : empty=%v, %w", empty, err)
		}
		if err := tx.PutNote(board.Note{ID: "n1", Title: "Note"}); err != nil {
			return err
		}
		if n, found, err := tx.Note("n1"); err != nil || !found || n.Title != "Note" {
			return fmt.Errorf("note relue : %+v, found=%v, %w", n, found, err)
		}
		if empty, err := tx.Empty(); err != nil || empty {
			return fmt.Errorf("une note : empty=%v, %w", empty, err)
		}
		if found, err := tx.DeleteNote("n1"); err != nil || !found {
			return fmt.Errorf("suppression : found=%v, %w", found, err)
		}
		if found, err := tx.DeleteNote("n1"); err != nil || found {
			return fmt.Errorf("seconde suppression : found=%v, %w", found, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestUpdateRollsBackOnError(t *testing.T) {
	t.Parallel()
	s := open(t, migratedPath(t))
	boom := errors.New("boom")
	err := s.Update(context.Background(), func(tx board.Tx) error {
		if err := tx.PutNote(board.Note{ID: "n1", Title: "Note"}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("got %v, want boom", err)
	}
	snap, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Notes) != 0 {
		t.Errorf("note gardée malgré l'erreur : %+v", snap.Notes)
	}
}

func TestConcurrentMergesKeepBothFields(t *testing.T) {
	t.Parallel()
	path := migratedPath(t)
	stores := []*Store{open(t, path), open(t, path)}
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 100)
	for i := range 50 {
		for j, s := range stores {
			svc := board.New(s, time.Now)
			wg.Go(func() {
				var p board.SessionPatch
				if j == 0 {
					label := fmt.Sprintf("label-%d", i)
					p.Label = &label
				} else {
					now := fmt.Sprintf("now-%d", i)
					p.Now = &now
				}
				errs <- svc.SetSession(ctx, "worker-a", p)
			})
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	line := func() board.SessionLine {
		t.Helper()
		snap, err := stores[0].Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Sessions) != 1 {
			t.Fatalf("sessions : %+v", snap.Sessions)
		}
		return snap.Sessions[0]
	}
	written := func(prefix, v string) bool {
		var i int
		_, err := fmt.Sscanf(v, prefix+"%d", &i)
		return err == nil && v == fmt.Sprintf(prefix+"%d", i) && i >= 0 && i < 50
	}
	if l := line(); !written("label-", l.Label) || !written("now-", l.Now) {
		t.Errorf("champ perdu ou jamais écrit : %+v", l)
	}

	// Dernières écritures, l'une après l'autre, chacune par un Store : aucune ne doit effacer
	// l'autre.
	label, now := "label-final", "now-final"
	if err := board.New(stores[0], time.Now).SetSession(ctx, "worker-a", board.SessionPatch{Label: &label}); err != nil {
		t.Fatal(err)
	}
	if err := board.New(stores[1], time.Now).SetSession(ctx, "worker-a", board.SessionPatch{Now: &now}); err != nil {
		t.Fatal(err)
	}
	if l := line(); l.Label != label || l.Now != now {
		t.Errorf("écriture perdue : %+v", l)
	}
}

func TestPurge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	days := func(n int) time.Time { return now.AddDate(0, 0, -n) }
	s := open(t, migratedPath(t))
	ctx := context.Background()
	err := s.Update(ctx, func(tx board.Tx) error {
		return errors.Join(
			tx.PutPoint(board.Point{ID: "ferme-31", Kind: "pr", Title: "T", CreatedAt: days(40), ClosedAt: days(31)}),
			tx.PutPoint(board.Point{ID: "ferme-29", Kind: "pr", Title: "T", CreatedAt: days(40), ClosedAt: days(29)}),
			tx.PutPoint(board.Point{ID: "ouvert", Kind: "pr", Title: "T", Open: true, CreatedAt: days(60)}),
			tx.PutDone(board.DoneItem{ID: "fait-31", Title: "T", At: days(31)}),
			tx.PutDone(board.DoneItem{ID: "fait-29", Title: "T", At: days(29)}),
			tx.PutProject(board.Project{ID: "vieux-projet", Title: "T", UpdatedAt: days(400)}),
			tx.PutFriction(board.Friction{ID: "vieille-friction", At: days(400), Author: "a", Text: "T"}),
			tx.PutItem(board.Item{ID: "ecartee-31", Project: "vieux-projet", Title: "T", State: board.ItemDropped,
				PRs: []string{"https://example.test/pr/1"}, CreatedAt: days(60), StateAt: days(31), UpdatedAt: days(31)}),
			tx.PutItem(board.Item{ID: "ecartee-29", Project: "vieux-projet", Title: "T", State: board.ItemDropped,
				PRs: []string{"https://example.test/pr/2"}, CreatedAt: days(60), StateAt: days(29), UpdatedAt: days(29)}),
			tx.PutItem(board.Item{ID: "fait-ancien", Project: "vieux-projet", Title: "T", State: board.ItemDone,
				CreatedAt: days(90), StateAt: days(90), UpdatedAt: days(90)}),
		)
	})
	if err != nil {
		t.Fatal(err)
	}
	counts, err := s.Purge(ctx, days(30))
	if err != nil {
		t.Fatal(err)
	}
	if want := (PurgeCounts{Points: 1, Done: 1, Items: 1}); counts != want {
		t.Errorf("purge : %+v, want %+v", counts, want)
	}
	snap, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []board.ID
	for _, p := range snap.Points {
		ids = append(ids, p.ID)
	}
	for _, d := range snap.Done {
		ids = append(ids, d.ID)
	}
	for _, p := range snap.Projects {
		ids = append(ids, p.ID)
	}
	for _, f := range snap.Frictions {
		ids = append(ids, f.ID)
	}
	for _, it := range snap.Items {
		ids = append(ids, it.ID)
	}
	want := []board.ID{"ouvert", "ferme-29", "fait-29", "vieux-projet", "vieille-friction", "fait-ancien", "ecartee-29"}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("restent %v, want %v", ids, want)
	}
	var orphans int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM item_prs WHERE item_id = 'ecartee-31'`).Scan(&orphans); err != nil || orphans != 0 {
		t.Errorf("PR de la carte purgée : %d (err %v), want 0", orphans, err)
	}
}

// Seul board.db est supprimé, pendant qu'une connexion (le serveur) le tient : -wal et -shm
// restent, avec des écritures pas encore reportées dans la base.
func TestRemovedBaseWithStaleWAL(t *testing.T) {
	t.Parallel()
	path := migratedPath(t)
	old := open(t, path)
	putNote(t, old, "ancienne")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	testStaleWAL(t, path, old.Close)
}

// Même cas sans connexion : -wal et -shm d'une base supprimée restent seuls (arrêt brutal).
func TestRemovedBaseWithOrphanWAL(t *testing.T) {
	t.Parallel()
	path := migratedPath(t)
	old := open(t, path)
	putNote(t, old, "ancienne")
	saved := map[string][]byte{}
	for _, name := range []string{path + "-wal", path + "-shm"} {
		b, err := os.ReadFile(name)
		if err != nil || len(b) == 0 {
			t.Fatalf("%s : %d octets, %v (le test suppose des écritures dans le WAL)", name, len(b), err)
		}
		saved[name] = b
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for name, b := range saved {
		if err := os.WriteFile(name, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	testStaleWAL(t, path, func() error { return nil })
}

// testStaleWAL : Open crée board.db vide avant que SQLite ne l'ouvre, et SQLite ignore et
// supprime le WAL d'une base de zéro page au lieu de le rejouer.
func testStaleWAL(t *testing.T, path string, closeOld func() error) {
	t.Helper()
	for _, name := range []string{path + "-wal", path + "-shm"} {
		if _, err := os.Stat(name); err != nil {
			t.Fatalf("%s : %v (le test suppose le WAL encore là)", name, err)
		}
	}

	if _, err := OpenExisting(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("OpenExisting : %v, want base absente", err)
	}
	fresh := open(t, path)
	readIDs := func(s *Store) []board.ID {
		t.Helper()
		snap, err := s.Read(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var ids []board.ID
		for _, n := range snap.Notes {
			ids = append(ids, n.ID)
		}
		return ids
	}
	if ids := readIDs(fresh); len(ids) != 0 {
		t.Fatalf("base neuve : %v, want vide (WAL périmé rejoué)", ids)
	}
	putNote(t, fresh, "nouvelle")

	// L'ancienne connexion se ferme ensuite (arrêt du serveur) : elle ne doit pas toucher à la
	// nouvelle base.
	if err := closeOld(); err != nil {
		t.Fatal(err)
	}
	if err := fresh.Close(); err != nil {
		t.Fatal(err)
	}
	again := open(t, path)
	if ids := readIDs(again); !reflect.DeepEqual(ids, []board.ID{"nouvelle"}) {
		t.Errorf("après réouverture : %v, want [nouvelle]", ids)
	}
	var check string
	if err := again.db.QueryRow(`PRAGMA integrity_check`).Scan(&check); err != nil || check != "ok" {
		t.Errorf("integrity_check : %q, %v", check, err)
	}
}

// writeV8Base écrit une base en version 8, la dernière avec la table later, et n entrées « Plus
// tard ».
func writeV8Base(t *testing.T, path string, n int) {
	t.Helper()
	writeOldBase(t, path, 8, func(tx board.Tx) error {
		var err error
		for i := range n {
			_, e := tx.(txn).tx.Exec(`INSERT INTO later (id, kind, title, text, "when", due, project, created_at, updated_at)
				VALUES (?, 'idea', 'Idée', '', '', '', '', '2026-12-05T10:00:00Z', '2026-12-05T10:00:00Z')`,
				fmt.Sprintf("l%d", i+1))
			err = errors.Join(err, e)
		}
		return err
	})
}

// Vide, la table later disparaît à la migration 9.
func TestMigrateV8DropsEmptyLater(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeV8Base(t, path, 0)
	s := openMigrated(t, path, board.Snapshot{})
	if tableExists(t, s, "later") {
		t.Error("la table later est restée")
	}
}

// Une seule entrée « Plus tard » refuse la migration 9 : la base reste en version 8, entrée
// comprise, et l'erreur renvoie au script de bascule.
func TestMigrateV8RefusesWhileLaterRemains(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeV8Base(t, path, 1)
	_, err := Open(path)
	if err == nil {
		t.Fatal("base avec une entrée later migrée sans erreur")
	}
	for _, want := range []string{"version 9 refusée", "entrées restantes dans « Plus tard » : 1",
		"docs/plans/2026-12-05-cartes-attente-migration.sh", "cmd/chef-board@e1b03c7"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("erreur %q sans %q", err, want)
		}
	}
	s, err := connect(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if v, err := readVersion(context.Background(), s.db); err != nil || v != 8 {
		t.Errorf("version %d, %v ; want 8", v, err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM later`).Scan(&n); err != nil || n != 1 {
		t.Errorf("entrées restantes : %d, %v ; want 1", n, err)
	}
}

// Une base plus ancienne passe la migration 8 puis bute sur la garde 9 : la transaction entière
// est annulée, la base reste dans sa version.
func TestMigrateV7RefusesWhileLaterRemains(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	writeOldBase(t, path, 7, func(tx board.Tx) error {
		_, err := tx.(txn).tx.Exec(`INSERT INTO later (id, kind, title, text, "when", due, project, created_at, updated_at)
			VALUES ('l1', 'idea', 'Idée', '', '', '', '', '2026-12-05T10:00:00Z', '2026-12-05T10:00:00Z')`)
		return err
	})
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "version 9 refusée") {
		t.Fatalf("erreur %v, want le refus de la version 9", err)
	}
	s, err := connect(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if v, err := readVersion(context.Background(), s.db); err != nil || v != 7 {
		t.Errorf("version %d, %v ; want 7", v, err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('items') WHERE name = 'waiting'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("colonne waiting : %d, %v ; want la migration 8 annulée", n, err)
	}
}
