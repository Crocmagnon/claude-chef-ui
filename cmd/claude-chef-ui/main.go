// Command claude-chef-ui sert la vue web des sessions Claude Code sur un socket Unix.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/claudecli"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/httpui"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/sqlitestore"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/transcripts"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/usagefile"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := run(); err != nil {
		slog.Error("arrêt sur erreur", "erreur", err)
		os.Exit(1)
	}
}

func run() error {
	socket := flag.String("socket", "", "chemin du socket Unix (obligatoire ; dossier parent en 0700)")
	db := flag.String("db", "", "chemin de la base du tableau (défaut : $CHEF_BOARD_DB, sinon $XDG_STATE_HOME/claude-chef-ui/board.db)")
	flag.Parse()
	if *socket == "" {
		return errors.New("-socket est obligatoire")
	}
	claude, err := exec.LookPath("claude")
	if err != nil {
		return fmt.Errorf("claude introuvable dans PATH : %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	ln, err := listen(*socket)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	dbPath := sqlitestore.ResolvePath(*db, os.Getenv, home)
	boardDB := sqlitestore.NewLazy(dbPath, time.Second)
	defer func() { _ = boardDB.Close() }()
	// Annulé aussi quand Serve échoue ; les différés arrêtent la purge et le suivi du tableau,
	// attendent la purge, puis ferment la base.
	boardCtx, stopBoard := context.WithCancel(ctx)
	var purging sync.WaitGroup
	defer purging.Wait()
	defer stopBoard()
	purging.Go(func() { purgeEvery(boardCtx, boardDB, time.Hour) })
	files := transcripts.New(filepath.Join(home, ".claude", "projects"), 250*time.Millisecond, 15*time.Minute)
	srv := &http.Server{
		Handler: httpui.New(boardCtx, httpui.Deps{
			Lister:      claudecli.New(claude, 2*time.Second, 10*time.Second),
			Transcripts: files,
			Subagents:   files,
			Usage:       usagefile.New(usagePath(home)),
			Board:       boardDB,
			Backlog:     300,
		}),
		// Pas de WriteTimeout : il couperait les flux SSE.
		ReadHeaderTimeout: 10 * time.Second,
		// Annulé au signal : les flux SSE se ferment au lieu de bloquer Shutdown.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	slog.Info("démarrage", "version", version(), "socket", *socket, "claude", claude, "base", dbPath)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	// Un second signal pendant Shutdown tue le processus.
	stop()

	slog.Info("arrêt demandé")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("arrêt : %w", err)
	}
	slog.Info("arrêté")
	return nil
}

// boardRetention : un point fermé, un fait ou une carte écartée plus anciens sortent du tableau.
const boardRetention = 30 * 24 * time.Hour

type purger interface {
	Purge(ctx context.Context, before time.Time) (points, done, items int, err error)
}

// purgeEvery purge le tableau tout de suite puis à chaque période, jusqu'à la fin de ctx. Une
// base absente n'est pas une erreur : la source le journalise déjà.
func purgeEvery(ctx context.Context, p purger, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		points, done, items, err := p.Purge(ctx, time.Now().Add(-boardRetention))
		switch {
		case errors.Is(err, fs.ErrNotExist) || ctx.Err() != nil:
		case err != nil:
			slog.Warn("purge du tableau impossible", "erreur", err)
		default:
			slog.Info("purge du tableau", "points", points, "faits", done, "cartes", items)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// usagePath : le fichier que la statusline écrit, sous XDG_STATE_HOME ou ~/.local/state.
func usagePath(home string) string {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "claude-usage", "rate-limits.json")
}

// listen crée le socket en 0600 dans un dossier qui doit être en 0700, en retirant d'abord un
// socket laissé par un processus précédent (jamais un autre type de fichier).
func listen(path string) (net.Listener, error) {
	dir := filepath.Dir(path)
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		return nil, fmt.Errorf("le dossier %s est en %#o, 0700 attendu", dir, perm)
	}
	switch info, err := os.Lstat(path); {
	case err == nil && info.Mode().Type() != fs.ModeSocket:
		return nil, fmt.Errorf("%s existe et n'est pas un socket", path)
	case err == nil:
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		return info.Main.Version
	}
	return "inconnue"
}
