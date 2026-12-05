package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/transcripts"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/tokens"
)

// runTokens relève les tokens des transcripts de $HOME/.claude/projects ; sans base du tableau.
func runTokens(args []string, getenv func(string) string, now func() time.Time, stdout io.Writer) error {
	fs := flag.NewFlagSet("tokens", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	days := fs.Int("days", 3, "")
	top := fs.Int("top", 20, "")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w\nusage : chef-board %s", err, cli.TokensUsage)
	}
	if fs.NArg() > 0 || *days <= 0 || *top < 0 {
		return fmt.Errorf("arguments invalides\nusage : chef-board %s (--days > 0, --top >= 0)", cli.TokensUsage)
	}
	home := getenv("HOME")
	if home == "" {
		return errors.New("HOME vide : les transcripts sont dans $HOME/.claude/projects")
	}
	since := now().AddDate(0, 0, -*days)
	var src tokens.Source = transcripts.NewTokenSource(filepath.Join(home, ".claude", "projects"))
	sessions, skipped, err := src.Sessions(context.Background(), since)
	if err != nil {
		return fmt.Errorf("lecture des transcripts : %w", err)
	}
	rep := tokens.Build(sessions, since)
	rep.Skipped = skipped
	return cli.WriteTokens(stdout, rep, *asJSON, *top)
}
