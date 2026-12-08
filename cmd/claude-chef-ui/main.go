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
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/claudecli"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/forge"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/httpui"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/pastedimages"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/ptyterm"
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
	var listens []string
	flag.Func("listen", "adresse TCP d'écoute, servie en HTTPS avec mot de passe (répétable ; défaut "+defaultListen+")", func(v string) error {
		listens = append(listens, v)
		return nil
	})
	socket := flag.String("socket", "", "DÉPRÉCIÉ : socket Unix sans TLS ni mot de passe, derrière un proxy (dossier parent en 0700)")
	var tlsNames []string
	flag.Func("tls-name", "nom DNS ou adresse IP à ajouter au certificat (répétable) : celui par lequel on atteint le serveur quand -listen ne le donne pas", func(v string) error {
		if err := httpui.ValidCertName(v); err != nil {
			return err
		}
		tlsNames = append(tlsNames, v)
		return nil
	})
	oidcIssuer := flag.String("oidc-issuer", "", "adresse de l'OpenID Connect (Authelia) : active la connexion par lui ; vide, mot de passe seul")
	oidcClientID := flag.String("oidc-client-id", "", "identifiant du client OpenID Connect public de cette machine")
	oidcUsers := flag.String("oidc-users", "", "utilisateurs (preferred_username) admis par OpenID Connect, séparés par des virgules")
	maxFailures := flag.Int("max-auth-failures", 10, "mots de passe refusés par minute avant de répondre 429 (global)")
	db := flag.String("db", "", "chemin de la base du tableau (défaut : $CHEF_BOARD_DB, sinon $XDG_STATE_HOME/claude-chef-ui/board.db)")
	terminalOn := flag.Bool("terminal", false, "ouvre le terminal des sessions dans la page (claude attach par WebSocket) ; refusé avec -socket")
	terminalAuthMaxAge := flag.Duration("terminal-auth-max-age", httpui.DefaultTerminalAuthMaxAge, "âge maximal de la connexion Authelia pour ouvrir un terminal")
	terminalMax := flag.Int("terminal-max", 4, "terminaux ouverts en même temps")
	var ho handoverOptions
	flag.StringVar(&ho.dir, "chef-dir", "", "dossier du board où le serveur lance le chef (sans lui, ni relève ni boutons)")
	flag.StringVar(&ho.env, "handover-env", defaultHandoverEnv, "variables de l'environnement du serveur passées au chef qu'il lance (séparées par des virgules)")
	flag.StringVar(&ho.name, "chef-name", "chef", "nom de la session du chef")
	flag.StringVar(&ho.agent, "chef-agent", "chef", "agent (claude --agent) du chef lancé")
	flag.BoolVar(&ho.scope, "handover-scope", true, "lance le chef dans son scope systemd, pour qu'il survive au redémarrage du service")
	blockersDelay := flag.Duration("blockers-delay", board.BlockerDelay, "délai avant qu'un blocage réveille le chef, pour les essais")
	flag.Parse()
	if err := checkTerminal(*terminalOn, *socket, *oidcIssuer != "", *terminalAuthMaxAge, *terminalMax); err != nil {
		return err
	}
	addrs, err := resolveListen(listens, *socket)
	if err != nil {
		return err
	}
	oidcOpts, err := parseOIDC(*oidcIssuer, *oidcClientID, *oidcUsers, *socket)
	if err != nil {
		return err
	}
	if *maxFailures < 1 {
		return errors.New("-max-auth-failures doit valoir au moins 1")
	}
	if *blockersDelay <= 0 {
		return errors.New("-blockers-delay doit être une durée positive")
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
	boardSvc := board.New(boardDB, time.Now)
	if err := startHandover(boardCtx, &purging, ho, claude, boardSvc, boardDB.Watch, os.LookupEnv); err != nil {
		return err
	}
	files := transcripts.New(filepath.Join(home, ".claude", "projects"), 250*time.Millisecond, 15*time.Minute)
	deps := httpui.Deps{
		Lister:        claudecli.New(claude, 2*time.Second, 10*time.Second),
		Transcripts:   files,
		Subagents:     files,
		Usage:         usagefile.New(usagePath(home)),
		Board:         boardDB,
		Items:         boardSvc,
		Points:        boardSvc,
		Backlog:       300,
		AuthMaxAge:    *terminalAuthMaxAge,
		ChefName:      ho.name,
		Blockers:      boardSvc,
		Rest:          files,
		BlockersDelay: *blockersDelay,
	}
	if ho.dir != "" {
		deps.Chef = &httpui.ChefConfig{Name: ho.name, Lister: claudecli.New(claude, 0, 10*time.Second), Control: boardSvc}
	}
	if gh, err := exec.LookPath("gh"); err == nil {
		deps.Forge = forge.NewGitHub(gh, 45*time.Second, 10*time.Second)
	} else {
		slog.Info("gh introuvable : état des PR inconnu, pas de contradiction tirée des PR", "err", err)
	}
	srv := &http.Server{
		// Pas de WriteTimeout : il couperait les flux SSE.
		ReadHeaderTimeout: 10 * time.Second,
		// Annulé au signal : les flux SSE se ferment au lieu de bloquer Shutdown.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	var terminals sync.WaitGroup
	var served <-chan error
	if *socket != "" {
		ln, err := listen(*socket)
		if err != nil {
			return err
		}
		// Sans mot de passe, la page n'écrit pas : l'acteur gabriel serait à quiconque atteint le socket.
		deps = withoutWrites(deps)
		srv.Handler = httpui.New(boardCtx, deps)
		slog.Warn("-socket est déprécié : ni TLS ni mot de passe, un proxy doit les porter ; passer à -listen", "socket", *socket)
		slog.Info("démarrage", "version", version(), "socket", *socket, "claude", claude, "base", dbPath)
		one := make(chan error, 1)
		go func() { one <- srv.Serve(ln) }()
		served = one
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
		gateCfg := httpui.GateConfig{Basic: auth, TerminalAuthMaxAge: *terminalAuthMaxAge}
		if oidcOpts.issuer != "" {
			gateCfg.SigningKey, err = httpui.LoadSigningKey(stateDir(home, os.Getenv))
			if err != nil {
				return fmt.Errorf("clé de signature des sessions : %w", err)
			}
			gateCfg.OIDC = &httpui.OIDCConfig{Issuer: oidcOpts.issuer, ClientID: oidcOpts.clientID}
			gateCfg.OIDCUsers = oidcOpts.users
			gateCfg.LoginPath = "/auth/login"
		}
		gate, err := httpui.NewGate(gateCfg)
		if err != nil {
			return err
		}
		host, _ := os.Hostname()
		dir := tlsDir(home, os.Getenv)
		certs, err := httpui.NewCertStore(dir, httpui.CertNames(addrs, host, tlsNames...), nil)
		if err != nil {
			return fmt.Errorf("certificat TLS (%s) : %w", dir, err)
		}
		lns, err := listenAll(addrs)
		if err != nil {
			return err
		}
		deps.Protect = gate.Protect
		if *terminalOn {
			imagesDir := pastedimages.DefaultDir()
			deps.Terminal = &httpui.TerminalConfig{
				Spawner: ptyterm.New(claude, home), Images: pastedimages.New(imagesDir),
				AuthMaxAge: *terminalAuthMaxAge, MaxOpen: *terminalMax, Running: &terminals,
			}
			slog.Info("terminal des sessions activé", "auth_max_age", *terminalAuthMaxAge, "max", *terminalMax, "images_collees", imagesDir)
		}
		srv.Handler = httpui.AccessLog(httpui.New(boardCtx, deps))
		srv.TLSConfig = &tls.Config{GetCertificate: certs.GetCertificate, MinVersion: tls.VersionTLS12}
		purging.Go(func() { certs.Run(boardCtx, 24*time.Hour) })
		slog.Info("démarrage", "version", version(), "ecoute", addrs, "tls", dir, "echecs_max_par_minute", *maxFailures, "claude", claude, "base", dbPath, "oidc_issuer", oidcOpts.issuer, "oidc_client_id", oidcOpts.clientID)
		served = serveListeners(srv, lns)
	}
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
	shutdownErr := srv.Shutdown(shutdownCtx)
	// Shutdown ne suit pas les connexions détournées : les terminaux, fermés par l'annulation de
	// ctx, sont attendus ici, même après une erreur d'arrêt (le cas lent), pour que leurs
	// claude attach soient tués avant de rendre la main.
	waitTerminals(&terminals, 5*time.Second)
	if shutdownErr != nil {
		return fmt.Errorf("arrêt : %w", shutdownErr)
	}
	slog.Info("arrêté")
	return nil
}

const (
	defaultListen = "127.0.0.1:8743"
	authUser      = "gabriel"
	hashEnv       = "CLAUDE_CHEF_UI_HASH"
)

// resolveListen choisit les adresses TCP ; -listen et -socket ensemble sont refusés, comme une
// adresse en double ou sans port valide. Avec -socket seul, la liste rendue est vide.
func resolveListen(listens []string, socket string) ([]string, error) {
	switch {
	case len(listens) > 0 && socket != "":
		return nil, errors.New("-listen et -socket s'excluent")
	case socket != "":
		return nil, nil
	case len(listens) == 0:
		return []string{defaultListen}, nil
	}
	for i, l := range listens {
		if _, port, err := net.SplitHostPort(l); err != nil {
			return nil, fmt.Errorf("-listen %q : %w", l, err)
		} else if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("-listen %q : port invalide", l)
		}
		if slices.Contains(listens[:i], l) {
			return nil, fmt.Errorf("-listen %q répété", l)
		}
	}
	return listens, nil
}

// listenAll ouvre une écoute par adresse ; si l'une échoue, les ouvertes sont refermées.
func listenAll(addrs []string) ([]net.Listener, error) {
	var lns []net.Listener
	for _, a := range addrs {
		ln, err := net.Listen("tcp", a)
		if err != nil {
			for _, l := range lns {
				_ = l.Close()
			}
			return nil, err
		}
		lns = append(lns, ln)
	}
	return lns, nil
}

// serveListeners sert srv en TLS sur chaque écoute ; le canal rend le résultat de chacune.
func serveListeners(srv *http.Server, lns []net.Listener) <-chan error {
	out := make(chan error, len(lns))
	for _, ln := range lns {
		go func() { out <- srv.ServeTLS(ln, "", "") }()
	}
	return out
}

type oidcOptions struct {
	issuer, clientID string
	users            []string
}

// waitTerminals attend la fermeture des terminaux ouverts, au plus d.
func waitTerminals(wg *sync.WaitGroup, d time.Duration) {
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		slog.Warn("des terminaux ne se sont pas fermés à temps", "delai", d)
	}
}

// checkTerminal refuse les réglages du terminal incohérents : -socket n'a ni TLS ni mot de passe.
func checkTerminal(on bool, socket string, oidc bool, authMaxAge time.Duration, max int) error {
	switch {
	case on && socket != "":
		return errors.New("-terminal et -socket s'excluent : le terminal exige la connexion par TLS et mot de passe")
	case on && !oidc:
		return errors.New("-terminal exige -oidc-issuer : sans OIDC, la porte ne sait pas dater la connexion et chaque terminal serait refusé")
	case authMaxAge <= 0:
		return errors.New("-terminal-auth-max-age doit être positif")
	case max < 1:
		return errors.New("-terminal-max doit valoir au moins 1")
	}
	return nil
}

// parseOIDC lit les options -oidc-* : toutes vides, OIDC est désactivé ; un issuer exige un
// client et des utilisateurs, et exclut -socket (sans TLS, les cookies Secure n'y marchent pas).
func parseOIDC(issuer, clientID, users, socket string) (oidcOptions, error) {
	var list []string
	for u := range strings.SplitSeq(users, ",") {
		if u = strings.TrimSpace(u); u != "" {
			list = append(list, u)
		}
	}
	if issuer == "" {
		if clientID != "" || len(list) > 0 {
			return oidcOptions{}, errors.New("-oidc-client-id et -oidc-users exigent -oidc-issuer")
		}
		return oidcOptions{}, nil
	}
	if u, err := url.Parse(issuer); err != nil || u.Scheme != "https" || u.Host == "" {
		return oidcOptions{}, fmt.Errorf("-oidc-issuer %q : une URL https:// avec un hôte est attendue", issuer)
	}
	switch {
	case clientID == "":
		return oidcOptions{}, errors.New("-oidc-issuer exige -oidc-client-id")
	case len(list) == 0:
		return oidcOptions{}, errors.New("-oidc-issuer exige -oidc-users")
	case socket != "":
		return oidcOptions{}, errors.New("-oidc-issuer et -socket s'excluent : -socket n'a pas de TLS")
	}
	return oidcOptions{issuer: issuer, clientID: clientID, users: list}, nil
}

// hashFromEnv lit le hash bcrypt du mot de passe ; sans lui le serveur ne démarre pas.
func hashFromEnv(getenv func(string) string) ([]byte, error) {
	h := strings.TrimSpace(getenv(hashEnv))
	if h == "" {
		return nil, fmt.Errorf("%s est vide : un hash bcrypt du mot de passe est obligatoire", hashEnv)
	}
	return []byte(h), nil
}

// stateDir : le dossier d'état du serveur (clé de signature des sessions), sous XDG_STATE_HOME ou
// ~/.local/state.
func stateDir(home string, getenv func(string) string) string {
	state := getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "claude-chef-ui")
}

// tlsDir : le dossier du certificat auto-signé.
func tlsDir(home string, getenv func(string) string) string {
	return filepath.Join(stateDir(home, getenv), "tls")
}

// withoutWrites retire les écritures de la page (cartes, réponses aux points) : sans mot de passe,
// elles seraient à quiconque atteint le socket.
func withoutWrites(d httpui.Deps) httpui.Deps {
	d.Items = nil
	d.Points = nil
	d.Chef = nil
	return d
}

// boardRetention : un point fermé, un fait ou une carte écartée plus anciens sortent du tableau.
const boardRetention = 30 * 24 * time.Hour

type purger interface {
	Purge(ctx context.Context, before time.Time) (sqlitestore.PurgeCounts, error)
}

// purgeEvery purge le tableau tout de suite puis à chaque période, jusqu'à la fin de ctx. Une
// base absente n'est pas une erreur : la source le journalise déjà.
func purgeEvery(ctx context.Context, p purger, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		counts, err := p.Purge(ctx, time.Now().Add(-boardRetention))
		switch {
		case errors.Is(err, fs.ErrNotExist) || ctx.Err() != nil:
		case err != nil:
			slog.Warn("purge du tableau impossible", "erreur", err)
		default:
			slog.Info("purge du tableau", "points", counts.Points, "faits", counts.Done, "cartes", counts.Items,
				"gestes", counts.Gestures, "blocages", counts.Blockers)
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
