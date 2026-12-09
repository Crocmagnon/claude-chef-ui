package sqlitestore

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func newLazy(t *testing.T, path string) (*Lazy, <-chan struct{}) {
	t.Helper()
	l := NewLazy(path, testInterval)
	t.Cleanup(func() { _ = l.Close() })
	ch, changed := signals()
	runWatch(t, func(ctx context.Context) error { return l.Watch(ctx, changed) })
	return l, ch
}

// eventually attend, changement après changement, que le tableau lu par l satisfasse ok.
func eventually(t *testing.T, l *Lazy, ch <-chan struct{}, what string, ok func(board.Snapshot, error) bool) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case <-ch:
			if ok(l.Read(context.Background())) {
				return
			}
		case <-deadline:
			snap, err := l.Read(context.Background())
			t.Fatalf("%s : pas atteint en deux secondes (dernier Read : %+v, %v)", what, snap, err)
		}
	}
}

func hasNote(id board.ID) func(board.Snapshot, error) bool {
	return func(s board.Snapshot, err error) bool {
		return err == nil && len(s.Notes) == 1 && s.Notes[0].ID == id
	}
}

func TestLazyAppearsLater(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	l, ch := newLazy(t, path)
	_, err := l.Read(context.Background())
	want := "base absente (" + path + ") : elle naît au premier appel de chef-board"
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}

	cli := open(t, path)
	putNote(t, cli, "n1")
	eventually(t, l, ch, "base apparue", hasNote("n1"))
}

// Read dit « indisponible » comme Update : une base absente ou en migration n'est pas une panne, et
// `chef-board wait board` en dépend pour continuer d'attendre ; une base plus récente reste
// ErrSchemaTooNew, fatale pour lui.
func TestLazyReadUnavailableWhileMissing(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	l := NewLazy(path, time.Hour)
	t.Cleanup(func() { _ = l.Close() })
	_, err := l.Read(context.Background())
	if !errors.Is(err, board.ErrUnavailable) || errors.Is(err, board.ErrSchemaTooNew) {
		t.Errorf("base absente : %v", err)
	}
	putNote(t, open(t, path), "n1")
	setVersion(t, path, 99)
	_, err = l.Read(context.Background())
	if !errors.Is(err, board.ErrUnavailable) || !errors.Is(err, board.ErrSchemaTooNew) {
		t.Errorf("base plus récente : %v", err)
	}
}

// Une autre connexion qui tient le verrou d'écriture plus longtemps que busy_timeout fait échouer
// la lecture en SQLITE_BUSY : c'est une indisponibilité passagère, pas une panne, sans quoi
// `chef-board wait board` sortirait en erreur au lieu de continuer d'attendre.
func TestLazyReadBusyIsUnavailable(t *testing.T) {
	t.Parallel()
	path := migratedPath(t)
	putNote(t, open(t, path), "n1")
	l := NewLazy(path, time.Hour)
	t.Cleanup(func() { _ = l.Close() })
	if _, err := l.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	holdWriteLock(t, path)
	_, err := l.Read(context.Background())
	if !errors.Is(err, board.ErrUnavailable) {
		t.Errorf("lecture pendant un verrou d'écriture tenu : %v, want ErrUnavailable", err)
	}
}

// holdWriteLock prend le verrou d'écriture de path par une autre connexion ; la fonction rendue le
// relâche.
func holdWriteLock(t *testing.T, path string) (release func()) {
	t.Helper()
	holder, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close() })
	conn, err := holder.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := conn.ExecContext(context.Background(), "BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	return func() {
		if _, err := conn.ExecContext(context.Background(), "ROLLBACK"); err != nil {
			t.Fatal(err)
		}
	}
}

func putDone(t *testing.T, s *Store, items ...board.DoneItem) {
	t.Helper()
	err := s.Update(context.Background(), func(tx board.Tx) error {
		for _, d := range items {
			if err := tx.PutDone(d); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func doneIDs(t *testing.T, l *Lazy) (ids []board.ID) {
	t.Helper()
	snap, err := l.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range snap.Done {
		ids = append(ids, d.ID)
	}
	return ids
}

// Purge ouvre la base au besoin, comme Read : le serveur purge dès son démarrage.
func TestLazyPurgeOpensAndPurges(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	path := migratedPath(t)
	putDone(t, open(t, path),
		board.DoneItem{ID: "fait-31", Title: "T", At: now.AddDate(0, 0, -31)},
		board.DoneItem{ID: "fait-29", Title: "T", At: now.AddDate(0, 0, -29)})
	l := NewLazy(path, time.Hour)
	t.Cleanup(func() { _ = l.Close() })

	counts, err := l.Purge(context.Background(), now.AddDate(0, 0, -30))
	if err != nil {
		t.Fatal(err)
	}
	if counts != (board.PurgeCounts{Done: 1}) {
		t.Errorf("compte %+v, want une ligne faite", counts)
	}
	if got := doneIDs(t, l); !slices.Equal(got, []board.ID{"fait-29"}) {
		t.Errorf("lignes faites après la purge : %v", got)
	}
}

// Une base absente n'est pas créée par la purge : elle naît au premier appel de chef-board.
func TestLazyPurgeWithoutBase(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	l := NewLazy(path, time.Hour)
	t.Cleanup(func() { _ = l.Close() })
	if _, err := l.Purge(context.Background(), time.Now()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("purge sans base : %v, want fs.ErrNotExist", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("la purge a créé la base : %v", err)
	}
}

// Une base occupée fait échouer la purge sans rien casser : la suivante passe.
func TestLazyPurgeBusyThenRecovers(t *testing.T) {
	t.Parallel()
	now := time.Now()
	path := migratedPath(t)
	putDone(t, open(t, path), board.DoneItem{ID: "vieux", Title: "T", At: now.AddDate(0, 0, -31)})
	l := NewLazy(path, time.Hour)
	t.Cleanup(func() { _ = l.Close() })
	if _, err := l.Read(context.Background()); err != nil {
		t.Fatal(err)
	}

	release := holdWriteLock(t, path)
	if _, err := l.Purge(context.Background(), now.AddDate(0, 0, -30)); !isBusy(err) {
		t.Errorf("purge pendant un verrou d'écriture tenu : %v, want SQLITE_BUSY", err)
	}
	release()
	counts, err := l.Purge(context.Background(), now.AddDate(0, 0, -30))
	if err != nil || counts != (board.PurgeCounts{Done: 1}) {
		t.Errorf("purge après le verrou : %+v, %v", counts, err)
	}
	if got := doneIDs(t, l); len(got) != 0 {
		t.Errorf("lignes faites après la purge : %v", got)
	}
}

func TestLazySeesDeletion(t *testing.T) {
	t.Parallel()
	path := migratedPath(t)
	cli := open(t, path)
	putNote(t, cli, "avant")
	if err := cli.Close(); err != nil {
		t.Fatal(err)
	}
	l, ch := newLazy(t, path)
	if _, err := l.Read(context.Background()); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	eventually(t, l, ch, "base supprimée", func(_ board.Snapshot, err error) bool {
		return errors.Is(err, fs.ErrNotExist)
	})

	cli = open(t, path)
	putNote(t, cli, "apres")
	eventually(t, l, ch, "base recréée", hasNote("apres"))
}

func TestLazyRetriesOlderSchema(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	// Un fichier vide est une base en version 0 : celle que la CLI vient de créer sans l'avoir
	// encore migrée.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l, ch := newLazy(t, path)
	if _, err := l.Read(context.Background()); err == nil {
		t.Fatal("base plus ancienne lue sans erreur")
	}
	cli := open(t, path)
	putNote(t, cli, "migree")
	eventually(t, l, ch, "base migrée", hasNote("migree"))
}

// Le serveur ne migre pas : sur une base qui garde des étapes, Lazy rend l'erreur de version et la
// journalise, sans paniquer.
func TestLazyReportsBaseWithStepsPending(t *testing.T) {
	path := tempPath(t)
	writeV6Base(t, path, 1, "Ensuite")
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	l := NewLazy(path, testInterval)
	t.Cleanup(func() { _ = l.Close() })
	_, err := l.Read(context.Background())
	if err == nil || !strings.Contains(err.Error(), "migre au prochain appel de chef-board") {
		t.Errorf("Read : %v", err)
	}
	if !strings.Contains(logs.String(), "base illisible") {
		t.Errorf("journal : %q", logs.String())
	}
}

// cancelledAfterCheck est un contexte que l'ouverture trouve vivant à son premier contrôle, puis
// annulé : une requête de la page interrompue pendant OpenExisting.
type cancelledAfterCheck struct {
	context.Context
	checked atomic.Bool
	done    chan struct{}
}

func (c *cancelledAfterCheck) Err() error {
	if c.checked.Swap(true) {
		return context.Canceled
	}
	return nil
}

func (c *cancelledAfterCheck) Done() <-chan struct{} {
	if c.checked.Load() {
		return c.done
	}
	return nil
}

// Une ouverture interrompue par l'annulation de son contexte n'est pas une base illisible : rien
// n'est journalisé, et la base s'ouvre à l'appel suivant.
func TestLazyOpenCancelledIsNotLogged(t *testing.T) {
	path := migratedPath(t)
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	l := NewLazy(path, testInterval)
	t.Cleanup(func() { _ = l.Close() })
	ctx := &cancelledAfterCheck{Context: context.Background(), done: make(chan struct{})}
	close(ctx.done)
	if _, err := l.Read(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Read annulé : %v", err)
	}
	if strings.Contains(logs.String(), "base illisible") {
		t.Errorf("annulation journalisée : %q", logs.String())
	}
	if _, err := l.Read(context.Background()); err != nil {
		t.Fatalf("Read suivant : %v", err)
	}
}

func TestLazySeesMigrationInPlace(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	putNote(t, open(t, path), "n1")
	l, ch := newLazy(t, path)
	if _, err := l.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	setVersion(t, path, 99)
	eventually(t, l, ch, "base migrée par un binaire plus récent", func(_ board.Snapshot, err error) bool {
		return errors.Is(err, board.ErrSchemaTooNew)
	})
}

// Le serveur suit la même base pour la page et la relève : chaque écriture doit réveiller chacun
// de ses abonnés, pas seulement le premier qui sonde.
func TestLazyWatchWakesEverySubscriber(t *testing.T) {
	t.Parallel()
	path := migratedPath(t)
	cli := open(t, path)
	l := NewLazy(path, testInterval)
	t.Cleanup(func() { _ = l.Close() })
	var a, b atomic.Int64
	runWatch(t, func(ctx context.Context) error { return l.Watch(ctx, func() { a.Add(1) }) })
	runWatch(t, func(ctx context.Context) error { return l.Watch(ctx, func() { b.Add(1) }) })

	for i := range 5 {
		wa, wb := a.Load(), b.Load()
		putNote(t, cli, fmt.Sprintf("n%d", i))
		deadline := time.Now().Add(time.Second)
		for a.Load() == wa || b.Load() == wb {
			if time.Now().After(deadline) {
				t.Fatalf("écriture %d : réveils A %d → %d, B %d → %d", i, wa, a.Load(), wb, b.Load())
			}
			time.Sleep(testInterval / 4)
		}
	}
}

// Le ticker et la fin du contexte peuvent être prêts ensemble : la sonde ne doit pas rouvrir une
// base que l'arrêt va fermer.
func TestLazyTickDoesNotReopenAfterCancel(t *testing.T) {
	path := migratedPath(t)
	open(t, path)
	l := NewLazy(path, testInterval)
	t.Cleanup(func() { _ = l.Close() })
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if l.tick(ctx) != 0 {
		t.Error("changement signalé après l'annulation")
	}
	if l.s != nil {
		t.Error("base ouverte après l'annulation")
	}
	if logs.Len() != 0 {
		t.Errorf("journal après l'annulation : %s", logs.String())
	}
}

func lazyPutNote(l *Lazy, id string) error {
	return l.Update(context.Background(), func(tx board.Tx) error {
		return tx.PutNote(board.Note{ID: board.ID(id), Title: "Note", UpdatedAt: time.Now()})
	})
}

func TestLazyUpdateWithoutBase(t *testing.T) {
	t.Parallel()
	l := NewLazy(tempPath(t), testInterval)
	t.Cleanup(func() { _ = l.Close() })
	err := lazyPutNote(l, "n1")
	if !errors.Is(err, board.ErrUnavailable) || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("got %v, want ErrUnavailable et ErrNotExist", err)
	}
}

// Une écriture de la page qui suit le remplacement de la base, avant que la sonde l'ait vu, va
// dans la nouvelle base, pas dans le fichier supprimé.
func TestLazyUpdateAfterReplacement(t *testing.T) {
	t.Parallel()
	path := migratedPath(t)
	cli := open(t, path)
	putNote(t, cli, "avant")
	if err := cli.Close(); err != nil {
		t.Fatal(err)
	}
	l := NewLazy(path, testInterval)
	t.Cleanup(func() { _ = l.Close() })
	if _, err := l.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	cli = open(t, path)
	if err := lazyPutNote(l, "page"); err != nil {
		t.Fatal(err)
	}
	snap, err := cli.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Notes) != 1 || snap.Notes[0].ID != "page" {
		t.Fatalf("notes de la nouvelle base : %+v, want la seule note page", snap.Notes)
	}
}

// La page et la CLI écrivent en même temps : aucune écriture ne se perd.
func TestLazyUpdateDuringCLIWrites(t *testing.T) {
	t.Parallel()
	path := migratedPath(t)
	cli := open(t, path)
	l := NewLazy(path, testInterval)
	t.Cleanup(func() { _ = l.Close() })
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := range 10 {
		wg.Go(func() { errs <- lazyPutNote(l, fmt.Sprintf("page%d", i)) })
		wg.Go(func() {
			errs <- cli.Update(context.Background(), func(tx board.Tx) error {
				return tx.PutNote(board.Note{ID: board.ID(fmt.Sprintf("cli%d", i)), Title: "Note", UpdatedAt: time.Now()})
			})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	snap, err := l.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Notes) != 20 {
		t.Fatalf("%d notes, want 20", len(snap.Notes))
	}
}

// Une CLI plus récente migre en place (même inode) : une écriture de la page qui précède la sonde
// est refusée, au lieu d'effacer les colonnes qu'elle ne connaît pas.
func TestLazyUpdateAfterMigrationInPlace(t *testing.T) {
	t.Parallel()
	path := tempPath(t)
	putNote(t, open(t, path), "n1")
	l := NewLazy(path, time.Hour)
	t.Cleanup(func() { _ = l.Close() })
	if _, err := l.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	setVersion(t, path, 99)
	err := lazyPutNote(l, "page")
	if !errors.Is(err, board.ErrUnavailable) || !errors.Is(err, board.ErrSchemaTooNew) {
		t.Fatalf("got %v, want ErrUnavailable et ErrSchemaTooNew", err)
	}
	setVersion(t, path, schemaVersion)
	snap, err := open(t, path).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Notes) != 1 {
		t.Fatalf("notes : %+v, want la seule n1", snap.Notes)
	}
}
