// Package claudecli lit la liste des sessions par la commande `claude agents`.
package claudecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

const (
	maxStdout = 8 << 20
	maxStderr = 4 << 10
	waitDelay = time.Second
)

// Agents implémente sessions.Lister.
type Agents struct {
	bin       string
	ttl       time.Duration
	timeout   time.Duration
	maxStdout int // borne de la sortie de `claude agents` ; les tests la réduisent

	mu       sync.Mutex
	cached   []sessions.Session
	cachedAt time.Time
	inflight *run
	failing  bool            // dernier état journalisé, pour ne journaliser que les changements
	skipped  map[string]bool // entrées invalides déjà signalées à la dernière exécution réussie
}

// run est une exécution partagée par tous les appelants simultanés.
type run struct {
	done     chan struct{}
	sessions []sessions.Session
	err      error
}

// New lit la liste par `<bin> agents --json --all`. Les appels à moins de ttl du précédent
// rendent le résultat en cache (une seule exécution à la fois). Délai maximal : timeout.
func New(bin string, ttl, timeout time.Duration) *Agents {
	return &Agents{bin: bin, ttl: ttl, timeout: timeout, maxStdout: maxStdout}
}

var _ sessions.Lister = (*Agents)(nil)

// List implémente sessions.Lister.
func (a *Agents) List(ctx context.Context) ([]sessions.Session, error) {
	a.mu.Lock()
	if !a.cachedAt.IsZero() && time.Since(a.cachedAt) < a.ttl {
		s := a.cached
		a.mu.Unlock()
		return slices.Clone(s), nil
	}
	r := a.inflight
	if r == nil {
		r = &run{done: make(chan struct{})}
		a.inflight = r
		// Un appelant qui part n'annule pas l'exécution des autres.
		runCtx := context.WithoutCancel(ctx)
		go a.execute(runCtx, r)
	}
	a.mu.Unlock()

	select {
	case <-r.done:
		return slices.Clone(r.sessions), r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (a *Agents) execute(ctx context.Context, r *run) {
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	start := time.Now()
	list, skipped, err := a.runCommand(ctx)
	elapsed := time.Since(start)

	a.mu.Lock()
	if err != nil {
		if !a.failing {
			attrs := []any{"bin", a.bin, "duration", elapsed, "err", err}
			if ce := (*commandError)(nil); errors.As(err, &ce) {
				attrs = append(attrs, "exit_code", ce.exitCode, "stderr", ce.stderr)
			}
			slog.Warn("claude agents a échoué", attrs...)
		}
		a.failing = true
	} else {
		if a.failing {
			slog.Info("claude agents répond de nouveau", "bin", a.bin, "duration", elapsed)
		}
		a.failing = false
		a.warnSkipped(skipped)
		a.cached, a.cachedAt = list, time.Now()
	}
	a.inflight = nil
	a.mu.Unlock()

	r.sessions, r.err = list, err
	close(r.done)
}

// warnSkipped ne signale que les entrées invalides absentes de l'exécution précédente ; a.mu tenu.
func (a *Agents) warnSkipped(skipped []skip) {
	seen := make(map[string]bool, len(skipped))
	for _, s := range skipped {
		seen[s.key] = true
		if !a.skipped[s.key] {
			slog.Warn("session ignorée", s.attrs...)
		}
	}
	a.skipped = seen
}

func (a *Agents) runCommand(ctx context.Context) ([]sessions.Session, []skip, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, a.bin, "agents", "--json", "--all")
	cmd.WaitDelay = waitDelay
	stdout := &cappedBuffer{max: a.maxStdout, onExceed: cancel}
	stderr := &limitedBuffer{max: maxStderr}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		switch {
		case stdout.exceeded:
			err = errStdoutTooLarge
		case ctx.Err() != nil:
			err = fmt.Errorf("%w après %s", ctx.Err(), a.timeout)
		}
		ce := &commandError{bin: a.bin, err: err, stderr: strings.TrimSpace(stderr.String()), exitCode: -1}
		if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
			ce.exitCode = ee.ExitCode()
		}
		return nil, nil, ce
	}
	return parse(stdout.buf.Bytes())
}

// commandError garde stderr et le code de sortie à part, pour le journal.
type commandError struct {
	bin      string
	err      error
	stderr   string
	exitCode int // -1 : pas de code (délai dépassé, binaire introuvable)
}

func (e *commandError) Error() string {
	msg := fmt.Sprintf("%s agents --json --all : %v", e.bin, e.err)
	if e.stderr != "" {
		msg += " : " + e.stderr
	}
	return msg
}

func (e *commandError) Unwrap() error { return e.err }

// entry reprend les champs de `claude agents --json`.
type entry struct {
	ID         string `json:"id"`
	SessionID  string `json:"sessionId"`
	Name       string `json:"name"`
	Cwd        string `json:"cwd"`
	Kind       string `json:"kind"`
	State      string `json:"state"`
	StartedAt  int64  `json:"startedAt"`
	Status     string `json:"status"`
	WaitingFor string `json:"waitingFor"`
}

// skip est une entrée invalide ; key l'identifie d'une exécution à l'autre.
type skip struct {
	key   string
	attrs []any
}

func parse(data []byte) ([]sessions.Session, []skip, error) {
	var entries []entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, nil, fmt.Errorf("sortie de claude agents illisible : %w", err)
	}
	out := make([]sessions.Session, 0, len(entries))
	var skipped []skip
	for _, e := range entries {
		id, err := sessions.ParseSessionID(e.SessionID)
		if err != nil {
			skipped = append(skipped, skip{e.ID + "/" + e.SessionID, []any{"err", err}})
			continue
		}
		short, err := sessions.ParseShortID(e.ID)
		if err != nil {
			skipped = append(skipped, skip{e.ID + "/" + e.SessionID, []any{"session", id, "err", err}})
			continue
		}
		out = append(out, sessions.Session{
			ID: id, ShortID: short, Name: e.Name, Cwd: e.Cwd, Kind: sessions.SessionKind(e.Kind), State: e.State,
			Status: sessions.Status(e.Status), WaitingFor: e.WaitingFor, StartedAt: time.UnixMilli(e.StartedAt),
		})
	}
	return out, skipped, nil
}

var errStdoutTooLarge = errors.New("sortie trop volumineuse")

// cappedBuffer échoue au lieu de grossir sans limite et appelle onExceed au dépassement, pour
// que l'appelant tue la commande même si elle ignore SIGPIPE.
type cappedBuffer struct {
	buf      bytes.Buffer
	max      int
	exceeded bool
	onExceed func()
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.max {
		b.exceeded = true
		if b.onExceed != nil {
			b.onExceed()
		}
		return 0, errStdoutTooLarge
	}
	return b.buf.Write(p)
}

// limitedBuffer garde les max premiers octets écrits et jette le reste sans erreur : l'écriture
// ne doit pas bloquer la commande.
type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string { return b.buf.String() }
