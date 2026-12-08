// Package ptyterm lance `claude attach <id court>` dans un pseudo-terminal.
package ptyterm

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/terminal"
)

// killAfter : délai entre le SIGHUP de Close et le SIGKILL.
const killAfter = 2 * time.Second

// allowedEnv : seules ces variables du serveur passent au processus, avec TERM et COLORTERM.
// LC_* est ajouté par préfixe.
var allowedEnv = []string{
	"HOME", "USER", "LOGNAME", "PATH", "SHELL", "LANG",
	"XDG_RUNTIME_DIR", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME",
}

// Spawner lance le binaire claude, sans shell.
type Spawner struct {
	claude    string
	home      string
	environ   func() []string
	killAfter time.Duration
}

// New : claude est le chemin du binaire, home le dossier de travail des terminaux.
func New(claude, home string) *Spawner {
	return &Spawner{claude: claude, home: home, environ: os.Environ, killAfter: killAfter}
}

// Env filtre environ par la liste blanche et ajoute TERM et COLORTERM.
func Env(environ []string) []string {
	var out []string
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "LC_") || contains(allowedEnv, name) {
			out = append(out, kv)
		}
	}
	return append(out, "TERM=xterm-256color", "COLORTERM=truecolor")
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Start lance `claude attach <id>` à la taille donnée, dans sa propre session Unix.
func (s *Spawner) Start(id sessions.ShortID, size terminal.Size) (terminal.Process, error) {
	if id == "" {
		return nil, errors.New("identifiant court vide")
	}
	cmd := exec.Command(s.claude, "attach", string(id))
	cmd.Env = Env(s.environ())
	cmd.Dir = s.home
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: size.Cols(), Rows: size.Rows()})
	if err != nil {
		return nil, fmt.Errorf("lancement de claude attach : %w", err)
	}
	p := &process{cmd: cmd, pty: f, killAfter: s.killAfter, done: make(chan struct{})}
	go func() {
		p.waitErr = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

type process struct {
	cmd       *exec.Cmd
	pty       *os.File
	killAfter time.Duration
	done      chan struct{} // fermé quand Wait du processus est revenu
	waitErr   error
	closeOnce sync.Once
}

func (p *process) Read(b []byte) (int, error)  { return p.pty.Read(b) }
func (p *process) Write(b []byte) (int, error) { return p.pty.Write(b) }

func (p *process) Resize(s terminal.Size) error {
	return pty.Setsize(p.pty, &pty.Winsize{Cols: s.Cols(), Rows: s.Rows()})
}

func (p *process) Wait() (int, error) {
	<-p.done
	if p.cmd.ProcessState == nil {
		return -1, p.waitErr
	}
	return p.cmd.ProcessState.ExitCode(), nil
}

// Close envoie SIGHUP au groupe de processus, ferme le pseudo-terminal, puis tue le groupe s'il
// vit encore après killAfter. Fermer le pty ne suffit pas à raccrocher : tant qu'un Read est en
// cours, le fd reste ouvert et le noyau n'envoie pas de SIGHUP.
func (p *process) Close() error {
	p.closeOnce.Do(func() {
		pid := p.cmd.Process.Pid
		select {
		case <-p.done:
			// Déjà attendu : son numéro de groupe a pu être recyclé, on ne signale rien.
		default:
			_ = syscall.Kill(-pid, syscall.SIGHUP)
		}
		_ = p.pty.Close()
		select {
		case <-p.done:
		case <-time.After(p.killAfter):
			slog.Warn("claude attach tué après le délai de raccrochage", "pid", pid, "delai", p.killAfter)
			_ = syscall.Kill(-pid, syscall.SIGKILL)
			<-p.done
		}
	})
	return nil
}
