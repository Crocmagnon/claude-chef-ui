package sqlitestore

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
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
	path := tempPath(t)
	l, ch := newLazy(t, path)
	_, err := l.Read(context.Background())
	want := "base absente (" + path + ") : elle naît au premier appel de chef-board"
	if !errors.Is(err, fs.ErrNotExist) || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}

	cli := open(t, path)
	putNote(t, cli, "n1")
	eventually(t, l, ch, "base apparue", hasNote("n1"))
}

func TestLazySeesDeletion(t *testing.T) {
	path := tempPath(t)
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

func TestLazySeesMigrationInPlace(t *testing.T) {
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
	path := tempPath(t)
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
