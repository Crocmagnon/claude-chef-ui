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

	"golang.org/x/sys/unix"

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
	f, err := start(cmd, size)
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

// start lance cmd sur l'esclave d'un nouveau pty, chef de sa session Unix avec ce pty pour terminal
// de contrôle, et rend le maître.
func start(cmd *exec.Cmd, size terminal.Size) (*os.File, error) {
	master, slave, err := openPTY()
	if err != nil {
		return nil, err
	}
	defer func() { _ = slave.Close() }()
	if err := setSize(master, size); err != nil {
		_ = master.Close()
		return nil, fmt.Errorf("taille du pty : %w", err)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		_ = master.Close()
		return nil, err
	}
	return master, nil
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
	return setSize(p.pty, s)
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

// openPTY ouvre une paire maître/esclave. L'esclave vient du maître par TIOCGPTPEER (Linux ≥ 4.13),
// sans passer par son chemin. creack/pty v1.1.24 lisait l'index de l'esclave par un pointeur
// converti en uintptr avant l'appel système : si le ramasse-miettes déplaçait la pile entre les
// deux, l'index lu valait 0, et l'esclave ouvert était /dev/pts/0, celui d'un autre programme
// (kwrited sous KDE, qui affichait la sortie de claude en notifications).
func openPTY() (master, slave *os.File, err error) {
	master, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("ouverture de /dev/ptmx : %w", err)
	}
	fd := int(master.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		_ = master.Close()
		return nil, nil, fmt.Errorf("déverrouillage du pty : %w", err)
	}
	index, err := unix.IoctlGetUint32(fd, unix.TIOCGPTN)
	if err != nil {
		_ = master.Close()
		return nil, nil, fmt.Errorf("index du pty : %w", err)
	}
	sfd, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TIOCGPTPEER, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC)
	if errno != 0 {
		_ = master.Close()
		return nil, nil, fmt.Errorf("ouverture de l'esclave du pty : %w", errno)
	}
	return master, os.NewFile(sfd, fmt.Sprintf("/dev/pts/%d", index)), nil
}

func setSize(f *os.File, s terminal.Size) error {
	return unix.IoctlSetWinsize(int(f.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: s.Cols(), Row: s.Rows()})
}
