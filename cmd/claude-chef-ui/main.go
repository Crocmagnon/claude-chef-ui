// Command claude-chef-ui sert la vue web des sessions Claude Code en HTTPS (certificat auto-signé)
// derrière une basic auth, sur un port TCP.
package main

import (
	"context"
	"crypto/tls"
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
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/claudecli"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/httpui"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/sqlitestore"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/transcripts"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/usagefile"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := run(); err != nil {
		slog.Error("arrêt sur erreur", "erreur", err)
		os.Exit(1)
	}
}

func run() error {
	listenFlag := flag.String("listen", "", "adresse TCP d'écoute, servie en HTTPS avec mot de passe (défaut "+defaultListen+")")
	socket := flag.String("socket", "", "DÉPRÉCIÉ : socket Unix sans TLS ni mot de passe, derrière un proxy (dossier parent en 0700)")
	var tlsNames []string
	flag.Func("tls-name", "nom DNS ou adresse IP à ajouter au certificat (répétable) : celui par lequel on atteint le serveur quand -listen ne le donne pas", func(v string) error {
		if err := httpui.ValidCertName(v); err != nil {
			return err
		}
		tlsNames = append(tlsNames, v)
		return nil
	})
	maxFailures := flag.Int("max-auth-failures", 10, "mots de passe refusés par minute avant de répondre 429 (global)")
	db := flag.String("db", "", "chemin de la base du tableau (défaut : $CHEF_BOARD_DB, sinon $XDG_STATE_HOME/claude-chef-ui/board.db)")
	flag.Parse()
	addr, err := resolveListen(*listenFlag, *socket)
	if err != nil {
		return err
	}
	if *maxFailures < 1 {
		return errors.New("-max-auth-failures doit valoir au moins 1")
	}
	claude, err := exec.LookPath("claude")
	if err != nil {
		return fmt.Errorf("claude introuvable dans PATH : %w", err)
	}
	home, err := os.UserHomeDir()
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
	deps := httpui.Deps{
		Lister:      claudecli.New(claude, 2*time.Second, 10*time.Second),
		Transcripts: files,
		Subagents:   files,
		Usage:       usagefile.New(usagePath(home)),
		Board:       boardDB,
		Items:       board.New(boardDB, time.Now),
		Backlog:     300,
	}
	srv := &http.Server{
		// Pas de WriteTimeout : il couperait les flux SSE.
		ReadHeaderTimeout: 10 * time.Second,
		// Annulé au signal : les flux SSE se ferment au lieu de bloquer Shutdown.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	var serve func() error
	if *socket != "" {
		ln, err := listen(*socket)
		if err != nil {
			return err
		}
		// Sans mot de passe, la page n'écrit pas : l'acteur gabriel serait à quiconque atteint le socket.
		deps.Items = nil
		srv.Handler = httpui.New(boardCtx, deps)
		slog.Warn("-socket est déprécié : ni TLS ni mot de passe, un proxy doit les porter ; passer à -listen", "socket", *socket)
		slog.Info("démarrage", "version", version(), "socket", *socket, "claude", claude, "base", dbPath)
		serve = func() error { return srv.Serve(ln) }
	} else {
		hash, err := hashFromEnv(os.Getenv)
		if err != nil {
			return err
		}
		// Les `claude agents` lancés toutes les 2 s hériteraient du hash.
		if err := os.Unsetenv(hashEnv); err != nil {
			return err
		}
		auth, err := httpui.NewAuth(httpui.AuthConfig{User: authUser, Hash: hash, MaxFailures: *maxFailures})
		if err != nil {
			return fmt.Errorf("%s : %w", hashEnv, err)
		}
		gate, err := httpui.NewGate(httpui.GateConfig{Basic: auth})
		if err != nil {
			return err
		}
		host, _ := os.Hostname()
		dir := tlsDir(home, os.Getenv)
		certs, err := httpui.NewCertStore(dir, httpui.CertNames(addr, host, tlsNames...), nil)
		if err != nil {
			return fmt.Errorf("certificat TLS (%s) : %w", dir, err)
		}
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return err
		}
		deps.Protect = gate.Protect
		srv.Handler = httpui.AccessLog(httpui.New(boardCtx, deps))
		srv.TLSConfig = &tls.Config{GetCertificate: certs.GetCertificate, MinVersion: tls.VersionTLS12}
		purging.Go(func() { certs.Run(boardCtx, 24*time.Hour) })
		slog.Info("démarrage", "version", version(), "ecoute", ln.Addr().String(), "tls", dir, "echecs_max_par_minute", *maxFailures, "claude", claude, "base", dbPath)
		serve = func() error { return srv.ServeTLS(ln, "", "") }
	}
	served := make(chan error, 1)
	go func() { served <- serve() }()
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

const (
	defaultListen = "127.0.0.1:8743"
	authUser      = "gabriel"
	hashEnv       = "CLAUDE_CHEF_UI_HASH"
)

// resolveListen choisit l'adresse TCP ; -listen et -socket ensemble sont refusés. Avec -socket
// seul, l'adresse rendue est vide.
func resolveListen(listen, socket string) (string, error) {
	switch {
	case listen != "" && socket != "":
		return "", errors.New("-listen et -socket s'excluent")
	case socket != "":
		return "", nil
	case listen == "":
		return defaultListen, nil
	}
	return listen, nil
}

// hashFromEnv lit le hash bcrypt du mot de passe ; sans lui le serveur ne démarre pas.
func hashFromEnv(getenv func(string) string) ([]byte, error) {
	h := strings.TrimSpace(getenv(hashEnv))
	if h == "" {
		return nil, fmt.Errorf("%s est vide : un hash bcrypt du mot de passe est obligatoire", hashEnv)
	}
	return []byte(h), nil
}

// tlsDir : le dossier du certificat auto-signé, sous XDG_STATE_HOME ou ~/.local/state.
func tlsDir(home string, getenv func(string) string) string {
	state := getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "claude-chef-ui", "tls")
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
