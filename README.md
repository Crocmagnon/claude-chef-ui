# claude-chef-ui

Petit serveur web local qui liste les sessions Claude Code (`claude agents --json --all`) et
affiche leur transcript en direct. Il n'écoute que sur un socket Unix (mode `0600`) ; un reverse
proxy (Caddy) porte TLS et authentification.

## Construire et lancer

```sh
go build -o claude-chef-ui ./cmd/claude-chef-ui
./claude-chef-ui -socket "$XDG_RUNTIME_DIR/claude-chef-ui/ui.sock"
```

(Le binaire arrive avec la tâche 1.4 du plan.)

## Développement

`mise run lint` et `mise run test`. Le plan en cours :
[docs/plans/2026-12-04-web-view-phase1.md](docs/plans/2026-12-04-web-view-phase1.md).
