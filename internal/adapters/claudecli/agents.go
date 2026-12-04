// Package claudecli lit la liste des sessions par la commande `claude agents`.
package claudecli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

const (
	maxStderr = 4 << 10
	waitDelay = time.Second
)

// Agents implémente sessions.Lister.
type Agents struct {
	bin     string
	ttl     time.Duration
	timeout time.Duration

	mu       sync.Mutex
	cached   []sessions.Session
	cachedAt time.Time
	hasCache bool
	inflight *run
	failing  bool // dernier état journalisé, pour ne journaliser que les changements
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
	return &Agents{bin: bin, ttl: ttl, timeout: timeout}
}

var _ sessions.Lister = (*Agents)(nil)

// List implémente sessions.Lister.
func (a *Agents) List(ctx context.Context) ([]sessions.Session, error) {
	a.mu.Lock()
	if a.hasCache && time.Since(a.cachedAt) < a.ttl {
		s := a.cached
		a.mu.Unlock()
		return s, nil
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
		return r.sessions, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (a *Agents) execute(ctx context.Context, r *run) {
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	start := time.Now()
	list, err := a.runCommand(ctx)
	elapsed := time.Since(start)

	a.mu.Lock()
	if err != nil {
		if !a.failing {
			slog.Warn("claude agents a échoué", "bin", a.bin, "duration", elapsed, "err", err)
		}
		a.failing = true
	} else {
		if a.failing {
			slog.Info("claude agents répond de nouveau", "bin", a.bin, "duration", elapsed)
		}
		a.failing = false
		a.cached, a.cachedAt, a.hasCache = list, time.Now(), true
	}
	a.inflight = nil
	a.mu.Unlock()

	r.sessions, r.err = list, err
	close(r.done)
}

func (a *Agents) runCommand(ctx context.Context) ([]sessions.Session, error) {
	cmd := exec.CommandContext(ctx, a.bin, "agents", "--json", "--all")
	cmd.WaitDelay = waitDelay
	var stdout bytes.Buffer
	stderr := &limitedBuffer{max: maxStderr}
	cmd.Stdout = &stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("%w après %s", ctx.Err(), a.timeout)
		}
		msg := strings.TrimSpace(stderr.String())
		return nil, fmt.Errorf("%s agents --json --all : %w : %s", a.bin, err, msg)
	}
	return parse(stdout.Bytes())
}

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

func parse(data []byte) ([]sessions.Session, error) {
	var entries []entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("sortie de claude agents illisible : %w", err)
	}
	out := make([]sessions.Session, 0, len(entries))
	for _, e := range entries {
		id, err := sessions.ParseSessionID(e.SessionID)
		if err != nil {
			slog.Warn("session ignorée", "err", err)
			continue
		}
		short, err := sessions.ParseShortID(e.ID)
		if err != nil {
			slog.Warn("session ignorée", "session", id, "err", err)
			continue
		}
		out = append(out, sessions.Session{
			ID: id, ShortID: short, Name: e.Name, Cwd: e.Cwd, Kind: e.Kind, State: e.State,
			Status: e.Status, WaitingFor: e.WaitingFor, StartedAt: time.UnixMilli(e.StartedAt),
		})
	}
	return out, nil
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
