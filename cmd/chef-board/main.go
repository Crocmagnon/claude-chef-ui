// Command chef-board écrit et lit le tableau de bord du chef, dans la base SQLite locale que
// claude-chef-ui affiche.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	_ "time/tzdata" // le jour, minuit et midi de Paris ne dépendent pas de la base de fuseaux de l'hôte

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/sqlitestore"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, time.Now, signalContext, os.Stdin, os.Stdout, os.Stderr))
}

// waitContextFunc donne le contexte de `wait board`.
type waitContextFunc func() (context.Context, context.CancelFunc)

func run(args []string, getenv func(string) string, now func() time.Time, waitContext waitContextFunc, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("chef-board", flag.ContinueOnError)
	// Les messages de flag sont en anglais : on les tait et on écrit les nôtres.
	fs.SetOutput(io.Discard)
	db := fs.String("db", "", "")
	usage := cli.Usage() + "\n" + cli.TokensUsage + " : relevé des tokens des transcripts (sans la base)\n-db <base> : chemin de la base (sinon $CHEF_BOARD_DB, sinon ${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/board.db)\n"
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = io.WriteString(stderr, usage)
			return 0
		}
		_, _ = fmt.Fprintf(stderr, "chef-board : option globale inconnue ou sans valeur : seule « -db <base> » existe, avant la commande\n%s", usage)
		return 1
	}
	if err := execute(*db, fs.Args(), getenv, now, waitContext, stdin, stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "chef-board : %v\n", err)
		return 1
	}
	return 0
}

func execute(db string, args []string, getenv func(string) string, now func() time.Time, waitContext waitContextFunc, stdin io.Reader, stdout io.Writer) (err error) {
	if len(args) > 0 && args[0] == "tokens" {
		return runTokens(args[1:], getenv, now, stdout)
	}
	c, err := cli.Parse(args)
	if err != nil {
		return err
	}
	path := sqlitestore.ResolvePath(db, getenv, getenv("HOME"))
	if !filepath.IsAbs(path) && db == "" && getenv("CHEF_BOARD_DB") == "" {
		return errors.New("HOME vide : donne le chemin de la base par -db ou CHEF_BOARD_DB")
	}
	if c.Object == "wait" {
		return wait(waitContext, c, path, now, stdout)
	}
	ctx := context.Background()
	store, err := sqlitestore.Open(ctx, path)
	if err != nil {
		return fmt.Errorf("base %s : %w", path, err)
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	if c.Object == "chef" && c.Verb == "handover due" {
		return handoverDue(ctx, c, board.New(store, now), getenv, stdout)
	}
	return cli.Execute(ctx, c, board.New(store, now), stdin, stdout)
}

// signalContext est le contexte de `wait board` en production, que SIGINT et SIGTERM terminent ;
// seule cette commande les attrape : pour les autres, Ctrl-C garde son effet par défaut (une
// commande bloquée sur l'entrée standard ou sur un verrou SQLite doit rester interrompable).
func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// wait n'ouvre pas la base par sqlitestore.Open (il la créerait ou la migrerait, et garderait une
// connexion des heures) : un Lazy la suit, même si elle n'existe pas encore.
func wait(waitContext waitContextFunc, c cli.Command, path string, now func() time.Time, stdout io.Writer) error {
	ctx, stop := waitContext()
	defer stop()
	interval := c.Interval
	if interval == 0 {
		interval = cli.DefaultWaitInterval
	}
	lazy := sqlitestore.NewLazy(path, interval)
	defer func() { _ = lazy.Close() }()
	svc := board.New(lazy, now)
	quiet := c.Quiet
	if quiet == 0 {
		quiet = board.WakeQuiet
	}
	return cli.WaitBoard(ctx, svc, lazy.Watch, cli.ListeningBeat, quiet, stdout)
}
