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
	"strings"
	"sync"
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
	_, err = l.Read(context.Background())
	if !errors.Is(err, board.ErrUnavailable) {
		t.Errorf("lecture pendant un verrou d'écriture tenu : %v, want ErrUnavailable", err)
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
	if l.tick(ctx) {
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
