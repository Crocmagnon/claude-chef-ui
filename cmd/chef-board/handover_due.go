package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/claudecli"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/transcripts"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// Les réglages de chef handover due, par l'environnement : le chef n'a pas à les passer à chaque
// tour, l'opérateur les pose une fois.
const (
	envClaude           = "CHEF_BOARD_CLAUDE"                   // binaire claude (sinon claude du PATH)
	envHandoverAge      = "CHEF_BOARD_HANDOVER_AGE"             // durée Go, défaut 8h
	envHandoverQuiet    = "CHEF_BOARD_HANDOVER_QUIET"           // durée Go, défaut 30m
	envHandoverContext  = "CHEF_BOARD_HANDOVER_CONTEXT"         // tokens, défaut 250000
	envHandoverCeiling  = "CHEF_BOARD_HANDOVER_CONTEXT_CEILING" // tokens, défaut 340000
	claudeAgentsTimeout = 10 * time.Second
)

// handoverDueConfig : les seuils par défaut, remplacés par ceux de l'environnement.
func handoverDueConfig(getenv func(string) string) (board.HandoverDueConfig, error) {
	cfg := board.DefaultHandoverDue()
	for _, o := range []struct {
		env string
		dur *time.Duration
		n   *int64
	}{
		{envHandoverAge, &cfg.Age, nil}, {envHandoverQuiet, &cfg.Quiet, nil},
		{envHandoverContext, nil, &cfg.ContextThreshold}, {envHandoverCeiling, nil, &cfg.ContextCeiling},
	} {
		v := getenv(o.env)
		if v == "" {
			continue
		}
		var err error
		if o.dur != nil {
			*o.dur, err = time.ParseDuration(v)
		} else {
			*o.n, err = strconv.ParseInt(v, 10, 64)
		}
		if err != nil {
			return cfg, fmt.Errorf("%s=%q : %w", o.env, v, err)
		}
	}
	return cfg, cfg.Validate()
}

// handoverDue : chef handover due. Lit claude agents (le chef est-il vivant, depuis quand) et le
// transcript du chef sous $HOME/.claude/projects.
func handoverDue(ctx context.Context, c cli.Command, svc *board.Service, getenv func(string) string, stdout io.Writer) error {
	cfg, err := handoverDueConfig(getenv)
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
	v, err := svc.HandoverDue(ctx, claudecli.New(bin, 0, claudeAgentsTimeout), files, cfg)
	if err != nil {
		return err
	}
	return cli.WriteHandoverDue(stdout, v, c.JSON)
}
