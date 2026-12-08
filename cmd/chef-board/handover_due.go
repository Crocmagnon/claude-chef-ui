package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/claudecli"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/transcripts"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

const (
	envClaude           = "CHEF_BOARD_CLAUDE" // binaire claude (sinon claude du PATH)
	claudeAgentsTimeout = 10 * time.Second
)

// handoverDue : chef handover due. Lit claude agents (le chef est-il vivant, depuis quand) et le
// transcript du chef sous $HOME/.claude/projects.
func handoverDue(ctx context.Context, c cli.Command, svc *board.Service, getenv func(string) string, stdout io.Writer) error {
	cfg, err := cli.HandoverDueConfigFromEnv(getenv)
	if err != nil {
		return err
	}
	home := getenv("HOME")
	if home == "" {
		return errors.New("HOME vide : les transcripts sont dans $HOME/.claude/projects")
	}
	bin := getenv(envClaude)
	if bin == "" {
		if bin, err = exec.LookPath("claude"); err != nil {
			return fmt.Errorf("claude introuvable dans PATH (ou %s) : %w", envClaude, err)
		}
	}
	files := transcripts.New(filepath.Join(home, ".claude", "projects"), 0, 0)
	v, err := svc.HandoverDue(ctx, claudecli.New(bin, 0, claudeAgentsTimeout), files, cfg, "chef")
	if err != nil {
		return err
	}
	return cli.WriteHandoverDue(stdout, v, c.JSON)
}
