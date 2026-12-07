package claudecli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/handover"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// DefaultLaunchTimeout borne chaque commande du lanceur.
const DefaultLaunchTimeout = 60 * time.Second

// launchPrompt : la consigne fixe du chef lancé par le serveur ; rien n'y vient de la page.
const launchPrompt = "Reprends depuis la dernière passation (chef-board get handover)."

// backgrounded : la première ligne de `claude --bg`, « backgrounded · <id> · <nom> ».
var backgrounded = regexp.MustCompile(`(?m)^backgrounded\s+·\s+([0-9a-f]{8})\b`)

// Launcher implémente handover.Claude : arrêter, supprimer et lancer le chef. Chaque commande tourne
// sans shell, dans Dir, avec Env pour seul environnement, bornée par Timeout.
type Launcher struct {
	Bin, Dir, Agent, Name string
	Env                   []string
	// Scope lance `claude --bg` dans son propre scope systemd (`systemd-run --user --scope`) : un
	// démon `claude` créé par ce lancement vit hors du cgroup du service et survit à son redémarrage.
	// Env doit alors contenir XDG_RUNTIME_DIR et DBUS_SESSION_BUS_ADDRESS.
	Scope   bool
	Timeout time.Duration
	// SystemdRun : le binaire de Scope ; "systemd-run" par défaut.
	SystemdRun string
	// Now date le nom du scope ; time.Now par défaut.
	Now func() time.Time
}

var _ handover.Claude = (*Launcher)(nil)

func (l *Launcher) timeout() time.Duration {
	if l.Timeout > 0 {
		return l.Timeout
	}
	return DefaultLaunchTimeout
}

// run exécute name args, rend la sortie standard (même partielle) et l'erreur.
func (l *Launcher) run(ctx context.Context, name string, args ...string) (stdout string, err error) {
	ctx, cancel := context.WithTimeout(ctx, l.timeout())
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = l.Dir, l.Env, waitDelay
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &limited{b: &out, max: maxStdout}, &limited{b: &errb, max: maxStderr}
	err = cmd.Run()
	if err != nil {
		detail := strings.TrimSpace(errb.String())
		if ctx.Err() != nil {
			err = fmt.Errorf("%w : délai de %s dépassé", err, l.timeout())
		}
		if detail != "" {
			err = fmt.Errorf("%w : %s", err, detail)
		}
	}
	return out.String(), err
}

type limited struct {
	b   *bytes.Buffer
	max int
}

func (w *limited) Write(p []byte) (int, error) {
	if room := w.max - w.b.Len(); room > 0 {
		w.b.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (l *Launcher) Stop(ctx context.Context, id sessions.ShortID) error {
	if _, err := l.run(ctx, l.Bin, "stop", string(id)); err != nil {
		return fmt.Errorf("claude stop %s : %w", id, err)
	}
	return nil
}

func (l *Launcher) Remove(ctx context.Context, id sessions.ShortID) error {
	if _, err := l.run(ctx, l.Bin, "rm", string(id)); err != nil {
		return fmt.Errorf("claude rm %s : %w", id, err)
	}
	return nil
}

// Launch lance le chef et rend l'id affiché, même quand la commande échoue ensuite (délai dépassé
// compris) : une session créée puis coupée garde son id. Si une session `Name` vit déjà, il la rend
// sans rien lancer : un second `claude --bg` en créerait une deuxième.
func (l *Launcher) Launch(ctx context.Context) (sessions.ShortID, error) {
	list, err := New(l.Bin, 0, l.timeout()).List(ctx)
	if err != nil {
		return "", fmt.Errorf("liste des sessions avant le lancement : %w", err)
	}
	for _, s := range list {
		if s.Name == l.Name && s.Live() {
			return s.ShortID, nil
		}
	}
	args := []string{l.Bin, "--bg", "--agent", l.Agent, "-n", l.Name, launchPrompt}
	name := l.Bin
	if l.Scope {
		now := time.Now
		if l.Now != nil {
			now = l.Now
		}
		name = "systemd-run"
		if l.SystemdRun != "" {
			name = l.SystemdRun
		}
		args = append([]string{"--user", "--scope", "--collect", "--unit", fmt.Sprintf("claude-chef-%d", now().Unix()), "--"}, args...)
	} else {
		args = args[1:]
	}
	stdout, runErr := l.run(ctx, name, args...)
	var id sessions.ShortID
	if m := backgrounded.FindStringSubmatch(stdout); m != nil {
		id = sessions.ShortID(m[1])
	}
	// Un enfant de `claude --bg` (le démon qu'il crée) garde stdout ouvert : la commande a réussi,
	// seule la fermeture du tube a expiré.
	if id != "" && errors.Is(runErr, exec.ErrWaitDelay) {
		runErr = nil
	}
	if runErr != nil {
		return id, fmt.Errorf("claude --bg : %w", runErr)
	}
	if id == "" {
		return "", errors.New("claude --bg : id de la session introuvable dans sa sortie")
	}
	return id, nil
}
