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
	"path/filepath"
	"time"
	_ "time/tzdata" // le jour, minuit et midi de Paris ne dépendent pas de la base de fuseaux de l'hôte

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/sqlitestore"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, time.Now, os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, now func() time.Time, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("chef-board", flag.ContinueOnError)
	fs.SetOutput(stderr)
	db := fs.String("db", "", "chemin de la base (sinon $CHEF_BOARD_DB, sinon ${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/board.db)")
	fs.Usage = func() {
		_, _ = io.WriteString(stderr, cli.Usage()+"\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if err := execute(*db, fs.Args(), getenv, now, stdin, stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "chef-board : %v\n", err)
		return 1
	}
	return 0
}

func execute(db string, args []string, getenv func(string) string, now func() time.Time, stdin io.Reader, stdout io.Writer) (err error) {
	c, err := cli.Parse(args)
	if err != nil {
		return err
	}
	path := sqlitestore.ResolvePath(db, getenv, getenv("HOME"))
	if !filepath.IsAbs(path) && db == "" && getenv("CHEF_BOARD_DB") == "" {
		return errors.New("HOME vide : donne le chemin de la base par -db ou CHEF_BOARD_DB")
	}
	store, err := sqlitestore.Open(path)
	if err != nil {
		return fmt.Errorf("base %s : %w", path, err)
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	return cli.Execute(context.Background(), c, board.New(store, now), stdin, stdout)
}
