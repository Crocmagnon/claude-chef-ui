// Command claude-chef-ui sert la vue web des sessions Claude Code en HTTPS (certificat auto-signé)
// derrière une basic auth, sur un port TCP.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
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
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/forge"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/httpui"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/pastedimages"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/ptyterm"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/sqlitestore"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/transcripts"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/usagefile"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/blockers"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	cfg, err := parseConfig(os.Args[0], os.Args[1:], os.Getenv, os.Stderr)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return
	case errors.Is(err, errUsage):
		os.Exit(2)
	case err == nil:
		err = run(cfg)
	}
	if err != nil {
		slog.Error("arrêt sur erreur", "erreur", err)
		os.Exit(1)
	}
}

// config : la configuration du serveur, lue des options et de l'environnement, et contrôlée.
type config struct {
	addrs, tlsNames    []string
	oidc               oidcOptions
	maxFailures        int
	db                 string
	terminal           bool
	terminalAuthMaxAge time.Duration
	terminalMax        int
	handover           handoverOptions
	handoverDue        board.HandoverDueConfig
	blockersDelay      time.Duration
	slowRequest        time.Duration
	hash               []byte
}

// errUsage : une ligne de commande que flag refuse ; flag l'a déjà écrite, avec l'usage, sur la
// sortie d'erreur.
var errUsage = errors.New("ligne de commande invalide")

// parseConfig lit les options args (name : le nom du programme dans l'usage) et le hash du mot de
// passe dans l'environnement, et refuse une configuration incohérente. flag écrit ses refus et
// l'usage sur output.
func parseConfig(name string, args []string, getenv func(string) string, output io.Writer) (config, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(output)
	var cfg config
	var listens []string
	fs.Func("listen", "adresse TCP d'écoute, servie en HTTPS avec mot de passe (répétable ; défaut "+defaultListen+")", func(v string) error {
		listens = append(listens, v)
		return nil
	})
	fs.Func("tls-name", "nom DNS ou adresse IP à ajouter au certificat (répétable) : celui par lequel on atteint le serveur quand -listen ne le donne pas", func(v string) error {
		if err := httpui.ValidCertName(v); err != nil {
			return err
		}
		cfg.tlsNames = append(cfg.tlsNames, v)
		return nil
	})
	oidcIssuer := fs.String("oidc-issuer", "", "adresse de l'OpenID Connect (Authelia) : active la connexion par lui ; vide, mot de passe seul")
	oidcClientID := fs.String("oidc-client-id", "", "identifiant du client OpenID Connect public de cette machine")
	oidcUsers := fs.String("oidc-users", "", "utilisateurs (preferred_username) admis par OpenID Connect, séparés par des virgules")
	fs.IntVar(&cfg.maxFailures, "max-auth-failures", 10, "mots de passe refusés par minute avant de répondre 429 (global)")
	fs.StringVar(&cfg.db, "db", "", "chemin de la base du tableau (défaut : $CHEF_BOARD_DB, sinon $XDG_STATE_HOME/claude-chef-ui/board.db)")
	fs.BoolVar(&cfg.terminal, "terminal", false, "ouvre le terminal des sessions dans la page (claude attach par WebSocket)")
	fs.DurationVar(&cfg.terminalAuthMaxAge, "terminal-auth-max-age", httpui.DefaultTerminalAuthMaxAge, "âge maximal de la connexion Authelia pour ouvrir un terminal")
	fs.IntVar(&cfg.terminalMax, "terminal-max", 4, "terminaux ouverts en même temps")
	ho := &cfg.handover
	fs.StringVar(&ho.dir, "chef-dir", "", "dossier du board où le serveur lance le chef (sans lui, ni relève ni boutons)")
	fs.StringVar(&ho.env, "handover-env", defaultHandoverEnv, "variables de l'environnement du serveur passées au chef qu'il lance (séparées par des virgules)")
	fs.StringVar(&ho.name, "chef-name", "chef", "nom de la session du chef")
	fs.StringVar(&ho.agent, "chef-agent", "chef", "agent (claude --agent) du chef lancé")
	fs.BoolVar(&ho.scope, "handover-scope", true, "lance le chef dans son scope systemd, pour qu'il survive au redémarrage du service")
	fs.DurationVar(&cfg.blockersDelay, "blockers-delay", board.BlockerDelay, "délai avant qu'un blocage réveille le chef, pour les essais")
	fs.DurationVar(&cfg.slowRequest, "slow-request", time.Second, "durée à partir de laquelle une interrogation de routine (GET /api/sessions en 200) est journalisée ; plus rapide, elle n'est pas journalisée")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return config{}, err
		}
		return config{}, errUsage
	}
	if err := checkTerminal(cfg.terminal, *oidcIssuer != "", cfg.terminalAuthMaxAge, cfg.terminalMax); err != nil {
		return config{}, err
	}
	var err error
	if cfg.addrs, err = resolveListen(listens); err != nil {
		return config{}, err
	}
	if cfg.oidc, err = parseOIDC(*oidcIssuer, *oidcClientID, *oidcUsers); err != nil {
		return config{}, err
	}
	if cfg.maxFailures < 1 {
		return config{}, errors.New("-max-auth-failures doit valoir au moins 1")
	}
	if cfg.blockersDelay <= 0 {
		return config{}, errors.New("-blockers-delay doit être une durée positive")
	}
	if cfg.slowRequest <= 0 {
		return config{}, errors.New("-slow-request doit être une durée positive")
	}
	if cfg.hash, err = hashFromEnv(getenv); err != nil {
		return config{}, err
	}
	if cfg.handoverDue, err = cli.HandoverDueConfigFromEnv(getenv); err != nil {
		return config{}, err
	}
	return cfg, nil
}

// run câble les adaptateurs selon cfg et sert jusqu'au signal d'arrêt.
func run(cfg config) error {
	// Les `claude agents` lancés toutes les 2 s, et ceux de la relève, hériteraient du hash.
	if err := os.Unsetenv(hashEnv); err != nil {
		return err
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
	dbPath := sqlitestore.ResolvePath(cfg.db, os.Getenv, home)
	boardDB := sqlitestore.NewLazy(dbPath, time.Second)
	defer func() { _ = boardDB.Close() }()
	// Annulé aussi quand Serve échoue ; les différés arrêtent les tâches de fond (purge, relève,
	// blocages, page), les attendent, puis ferment la base.
	boardCtx, stopBoard := context.WithCancel(ctx)
	var background sync.WaitGroup
	defer background.Wait()
	defer stopBoard()
	boardSvc := board.New(boardDB, time.Now)
	background.Go(func() { purgeEvery(boardCtx, boardSvc, time.Hour) })
	if err := startHandover(boardCtx, &background, cfg.handover, claude, boardSvc, boardDB.Watch, os.LookupEnv); err != nil {
		return err
	}
	gate, err := newGate(cfg, home, os.Getenv)
	if err != nil {
		return err
	}
	host, _ := os.Hostname()
	dir := tlsDir(home, os.Getenv)
	certs, err := httpui.NewCertStore(dir, httpui.CertNames(cfg.addrs, host, cfg.tlsNames...), nil)
	if err != nil {
		return fmt.Errorf("certificat TLS (%s) : %w", dir, err)
	}
	lns, err := listenAll(cfg.addrs)
	if err != nil {
		return err
	}
	var terminals sync.WaitGroup
	files := transcripts.New(filepath.Join(home, ".claude", "projects"), 250*time.Millisecond, 15*time.Minute)
	deps := newDeps(cfg, claude, home, files, boardDB, boardSvc, &terminals)
	deps.Protect = gate.Protect
	runner := blockers.NewRunner(boardSvc, deps.Lister, deps.Forge, files,
		blockers.Config{ChefName: cfg.handover.name, Delay: cfg.blockersDelay}, time.Now)
	followBase(boardCtx, &background, boardDB.Watch, "blocages", runner.Run)
	ui := httpui.New(deps)
	background.Go(func() { ui.Run(boardCtx) })
	srv := &http.Server{
		Handler:   httpui.AccessLog(ui, cfg.slowRequest),
		TLSConfig: &tls.Config{GetCertificate: certs.GetCertificate, MinVersion: tls.VersionTLS12},
		// Pas de WriteTimeout : il couperait les flux SSE.
		ReadHeaderTimeout: 10 * time.Second,
		// Annulé au signal : les flux SSE se ferment au lieu de bloquer Shutdown.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	background.Go(func() { certs.Run(boardCtx, 24*time.Hour) })
	slog.Info("démarrage", "version", version(), "ecoute", cfg.addrs, "tls", dir, "echecs_max_par_minute", cfg.maxFailures,
		"claude", claude, "base", dbPath, "oidc_issuer", cfg.oidc.issuer, "oidc_client_id", cfg.oidc.clientID)
	return serve(ctx, stop, srv, lns, &terminals)
}

// newGate construit la porte : le mot de passe, et OpenID Connect s'il est configuré.
func newGate(cfg config, home string, getenv func(string) string) (*httpui.Gate, error) {
	auth, err := httpui.NewAuth(httpui.AuthConfig{User: authUser, Hash: cfg.hash, MaxFailures: cfg.maxFailures})
	if err != nil {
		return nil, fmt.Errorf("%s : %w", hashEnv, err)
	}
	gateCfg := httpui.GateConfig{Basic: auth, TerminalAuthMaxAge: cfg.terminalAuthMaxAge}
	if cfg.oidc.issuer != "" {
		if gateCfg.SigningKey, err = httpui.LoadSigningKey(stateDir(home, getenv)); err != nil {
			return nil, fmt.Errorf("clé de signature des sessions : %w", err)
		}
		gateCfg.OIDC = &httpui.OIDCConfig{Issuer: cfg.oidc.issuer, ClientID: cfg.oidc.clientID}
		gateCfg.OIDCUsers = cfg.oidc.users
		gateCfg.LoginPath = "/auth/login"
	}
	return httpui.NewGate(gateCfg)
}

// newDeps rassemble les adaptateurs de la page, sauf la porte. terminals compte les terminaux
// ouverts, que l'arrêt attend.
func newDeps(cfg config, claude, home string, files *transcripts.Store, boardDB *sqlitestore.Lazy, boardSvc *board.Service, terminals *sync.WaitGroup) httpui.Deps {
	deps := httpui.Deps{
		Lister:      claudecli.New(claude, 2*time.Second, 10*time.Second),
		Transcripts: files,
		Subagents:   files,
		Usage:       usagefile.New(usagePath(home, os.Getenv)),
		Board:       boardDB,
		Items:       boardSvc,
		Points:      boardSvc,
		Backlog:     300,
		AuthMaxAge:  cfg.terminalAuthMaxAge,
		ChefName:    cfg.handover.name,
	}
	if cfg.handover.dir != "" {
		dueLister := claudecli.New(claude, 0, 10*time.Second)
		deps.Chef = &httpui.ChefConfig{Name: cfg.handover.name, Lister: claudecli.New(claude, 0, 10*time.Second), Control: boardSvc,
			DueConfig: cfg.handoverDue,
			Due: func(ctx context.Context) (board.HandoverVerdict, error) {
				return boardSvc.HandoverDue(ctx, dueLister, files, cfg.handoverDue, cfg.handover.name)
			}}
	}
	if gh, err := exec.LookPath("gh"); err == nil {
		deps.Forge = forge.NewGitHub(gh, 45*time.Second, 10*time.Second)
	} else {
		slog.Info("gh introuvable : état des PR inconnu, pas de contradiction tirée des PR", "err", err)
	}
	if cfg.terminal {
		imagesDir := pastedimages.DefaultDir()
		deps.Terminal = &httpui.TerminalConfig{
			Spawner: ptyterm.New(claude, home), Images: pastedimages.New(imagesDir),
			AuthMaxAge: cfg.terminalAuthMaxAge, MaxOpen: cfg.terminalMax, Running: terminals,
		}
		slog.Info("terminal des sessions activé", "auth_max_age", cfg.terminalAuthMaxAge, "max", cfg.terminalMax, "images_collees", imagesDir)
	}
	return deps
}

// serve sert srv sur lns jusqu'au signal d'arrêt (ctx) ou à l'échec d'une écoute, puis l'arrête.
// stop annule ctx, ce qui ferme les flux SSE et les terminaux. Elle ne rend la main qu'une fois
// chaque écoute fermée.
func serve(ctx context.Context, stop context.CancelFunc, srv *http.Server, lns []net.Listener, terminals *sync.WaitGroup) error {
	var serveErr error
	results := serveListeners(srv, lns)
	pending := len(lns)
	select {
	case serveErr = <-results:
		pending--
		slog.Error("écoute en échec : arrêt", "erreur", serveErr)
	case <-ctx.Done():
		slog.Info("arrêt demandé")
	}
	// Un second signal pendant Shutdown tue le processus.
	stop()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	shutdownErr := srv.Shutdown(shutdownCtx)
	// Shutdown ne ferme que les écoutes déjà servies : un ServeTLS lancé mais pas encore entré
	// dans Serve ferme la sienne en voyant l'arrêt. L'attendre évite de rendre la main avec une
	// écoute qui accepte encore des connexions.
	for range pending {
		if err := <-results; !errors.Is(err, http.ErrServerClosed) {
			serveErr = errors.Join(serveErr, err)
		}
	}
	// Shutdown ne suit pas les connexions détournées : les terminaux, fermés par l'annulation de
	// ctx, sont attendus ici, même après une erreur d'arrêt (le cas lent), pour que leurs
	// claude attach soient tués avant de rendre la main.
	waitTerminals(terminals, 5*time.Second)
	if shutdownErr != nil {
		shutdownErr = fmt.Errorf("arrêt : %w", shutdownErr)
	}
	if err := errors.Join(serveErr, shutdownErr); err != nil {
		return err
	}
	slog.Info("arrêté")
	return nil
}

const (
	defaultListen = "127.0.0.1:8743"
	authUser      = "gabriel"
	hashEnv       = "CLAUDE_CHEF_UI_HASH"
)

// resolveListen choisit les adresses TCP ; une adresse en double ou sans port valide est refusée.
func resolveListen(listens []string) ([]string, error) {
	if len(listens) == 0 {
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

// checkTerminal refuse les réglages du terminal incohérents.
func checkTerminal(on bool, oidc bool, authMaxAge time.Duration, max int) error {
	switch {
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
// client et des utilisateurs.
func parseOIDC(issuer, clientID, users string) (oidcOptions, error) {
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

// stateHome : $XDG_STATE_HOME, ou ~/.local/state quand il est vide ou relatif (spécification XDG,
// que sqlitestore.ResolvePath suit aussi pour la base).
func stateHome(home string, getenv func(string) string) string {
	if state := getenv("XDG_STATE_HOME"); filepath.IsAbs(state) {
		return state
	}
	return filepath.Join(home, ".local", "state")
}

// stateDir : le dossier d'état du serveur (clé de signature des sessions).
func stateDir(home string, getenv func(string) string) string {
	return filepath.Join(stateHome(home, getenv), "claude-chef-ui")
}

// tlsDir : le dossier du certificat auto-signé.
func tlsDir(home string, getenv func(string) string) string {
	return filepath.Join(stateDir(home, getenv), "tls")
}

type purger interface {
	Purge(ctx context.Context) (board.PurgeCounts, error)
}

// purgeEvery purge le tableau tout de suite puis à chaque période, jusqu'à la fin de ctx. Une
// base absente n'est pas une erreur : la source le journalise déjà.
func purgeEvery(ctx context.Context, p purger, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		counts, err := p.Purge(ctx)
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

// usagePath : le fichier que la statusline écrit.
func usagePath(home string, getenv func(string) string) string {
	return filepath.Join(stateHome(home, getenv), "claude-usage", "rate-limits.json")
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		return info.Main.Version
	}
	return "inconnue"
}
