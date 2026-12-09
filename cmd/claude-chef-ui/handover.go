package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/claudecli"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/handover"
)

// defaultHandoverEnv : les variables du serveur que le chef lancé par lui reçoit, et rien d'autre.
const defaultHandoverEnv = "PATH,HOME,USER,LANG,XDG_RUNTIME_DIR,DBUS_SESSION_BUS_ADDRESS,SSH_AUTH_SOCK,GITHUB_API_TOKEN,ANTHROPIC_BASE_URL"

// handoverEnv construit l'environnement exact du chef : les variables nommées, avec leur valeur
// dans l'environnement du serveur. Un nom sans valeur est journalisé et omis.
func handoverEnv(names string, lookup func(string) (string, bool)) (env []string, missing []string) {
	for _, n := range strings.Split(names, ",") {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if v, ok := lookup(n); ok && v != "" {
			env = append(env, n+"="+v)
		} else {
			missing = append(missing, n)
		}
	}
	return env, missing
}

// checkHandoverEnv : avec Scope, systemd-run --user a besoin de XDG_RUNTIME_DIR et de
// DBUS_SESSION_BUS_ADDRESS.
func checkHandoverEnv(env []string, scope bool) error {
	if !scope {
		return nil
	}
	for _, need := range []string{"XDG_RUNTIME_DIR=", "DBUS_SESSION_BUS_ADDRESS="} {
		found := false
		for _, e := range env {
			found = found || strings.HasPrefix(e, need)
		}
		if !found {
			return fmt.Errorf("-handover-scope exige %s dans -handover-env, avec une valeur dans l'environnement du serveur", strings.TrimSuffix(need, "="))
		}
	}
	return nil
}

// checkConfigDir : CLAUDE_CONFIG_DIR choisit le démon `claude`. Défini pour le serveur sans figurer
// dans l'environnement du chef, il ferait lire au runner une autre liste de sessions que celle où
// le chef naît : un chef serait relancé à chaque relève.
func checkConfigDir(env []string, lookup func(string) (string, bool)) error {
	if v, ok := lookup("CLAUDE_CONFIG_DIR"); ok && v != "" && !slices.Contains(env, "CLAUDE_CONFIG_DIR="+v) {
		return errors.New("CLAUDE_CONFIG_DIR est défini pour le serveur : ajoute-le à -handover-env, ou retire-le (le serveur et le chef doivent parler au même démon claude)")
	}
	return nil
}

type handoverOptions struct {
	dir, env, name, agent string
	scope                 bool
}

// startHandover lance la relève du chef : sans -chef-dir, rien.
func startHandover(ctx context.Context, wg *sync.WaitGroup, o handoverOptions, claude string, svc *board.Service,
	watch func(context.Context, func()) error, lookup func(string) (string, bool)) error {
	if o.dir == "" {
		return nil
	}
	if o.name == "" || o.agent == "" {
		return errors.New("-chef-name et -chef-agent ne peuvent pas être vides")
	}
	env, missing := handoverEnv(o.env, lookup)
	for _, n := range missing {
		slog.Warn("relève : variable de -handover-env sans valeur dans l'environnement du serveur", "variable", n)
	}
	if err := checkHandoverEnv(env, o.scope); err != nil {
		return err
	}
	if err := checkConfigDir(env, lookup); err != nil {
		return err
	}
	launcher := &claudecli.Launcher{Bin: claude, Dir: o.dir, Agent: o.agent, Name: o.name, Env: env, Scope: o.scope}
	runner := handover.NewRunner(svc, claudecli.New(claude, 0, 10*time.Second), launcher, handover.Config{Name: o.name}, time.Now)
	changes := watchChanges(ctx, wg, watch, "relève")
	wg.Go(func() { runner.Run(ctx, changes) })
	slog.Info("relève du chef activée", "dossier", o.dir, "nom", o.name, "agent", o.agent, "scope", o.scope, "variables", len(env))
	return nil
}

// watchChanges suit la base dans wg et rend un canal qui signale qu'elle a pu changer ; who nomme
// celui qui l'écoute dans le journal.
func watchChanges(ctx context.Context, wg *sync.WaitGroup, watch func(context.Context, func()) error, who string) <-chan struct{} {
	changes := make(chan struct{}, 1)
	wg.Go(func() {
		if err := watch(ctx, func() {
			select {
			case changes <- struct{}{}:
			default:
			}
		}); err != nil && ctx.Err() == nil {
			slog.Warn(who+" : suivi de la base arrêté, ne réagit plus qu'à son sondage", "erreur", err)
		}
	})
	return changes
}
