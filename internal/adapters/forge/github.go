// Package forge lit l'état des PR auprès de leur forge. Seul GitHub est lu aujourd'hui, par la
// commande gh ; les autres forges (Stash au bureau) restent d'état inconnu.
package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

var prPath = regexp.MustCompile(`^/[^/]+/[^/]+/pull/[0-9]+$`)

// GitHub implémente board.Forge par `gh pr view <url> --json state,mergedAt`.
type GitHub struct {
	bin          string
	ttl, timeout time.Duration
	now          func() time.Time

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	state board.PRState
	at    time.Time
}

var _ board.Forge = (*GitHub)(nil)

// NewGitHub lit chaque PR au plus une fois par ttl, échecs compris ; un appel à gh dure au plus
// timeout.
func NewGitHub(bin string, ttl, timeout time.Duration) *GitHub {
	return &GitHub{bin: bin, ttl: ttl, timeout: timeout, now: time.Now, cache: map[string]cached{}}
}

// PRStates implémente board.Forge. Les appels simultanés s'attendent : une PR n'est lue qu'une
// fois par ttl.
func (g *GitHub) PRStates(ctx context.Context, urls []string) map[string]board.PRState {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	var stale []string
	for _, u := range urls {
		if !isGitHubPR(u) || slices.Contains(stale, u) {
			continue
		}
		if c, ok := g.cache[u]; !ok || now.Sub(c.at) >= g.ttl {
			stale = append(stale, u)
		}
	}
	read := make([]board.PRState, len(stale))
	// Un appelant parti n'interrompt pas la lecture : son échec resterait en cache pour ttl.
	ctx = context.WithoutCancel(ctx)
	var wg sync.WaitGroup
	for i, u := range stale {
		wg.Go(func() { read[i] = g.view(ctx, u) })
	}
	wg.Wait()
	for i, u := range stale {
		g.cache[u] = cached{read[i], now}
	}
	out := map[string]board.PRState{}
	for _, u := range urls {
		if c, ok := g.cache[u]; ok && c.state != board.PRUnknown {
			out[u] = c.state
		}
	}
	return out
}

func isGitHubPR(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "github.com" && prPath.MatchString(u.Path)
}

// view lit une PR ; tout échec rend PRUnknown, journalisé.
func (g *GitHub) view(ctx context.Context, u string) board.PRState {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	start := time.Now()
	cmd := exec.CommandContext(ctx, g.bin, "pr", "view", u, "--json", "state,mergedAt")
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("%w après %s", ctx.Err(), g.timeout)
		}
		slog.Warn("gh pr view a échoué", "url", u, "duration", time.Since(start), "err", err,
			"stderr", strings.TrimSpace(stderr.String()))
		return board.PRUnknown
	}
	var out struct {
		State    string `json:"state"`
		MergedAt string `json:"mergedAt"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		slog.Warn("sortie de gh pr view illisible", "url", u, "err", err)
		return board.PRUnknown
	}
	slog.Debug("état de PR lu", "url", u, "state", out.State, "duration", time.Since(start))
	switch {
	case out.State == "MERGED" || out.MergedAt != "":
		return board.PRMerged
	case out.State == "OPEN":
		return board.PROpen
	case out.State == "CLOSED":
		return board.PRClosed
	}
	return board.PRUnknown
}
