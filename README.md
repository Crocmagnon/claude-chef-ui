# claude-chef-ui

Petit serveur web local qui liste les sessions Claude Code (`claude agents --json --all`) et
affiche leur transcript en direct. Il n'écoute que sur un socket Unix (mode `0600`) ; un reverse
proxy (Caddy) porte TLS et authentification.

## Construire et lancer

```sh
go build -o claude-chef-ui ./cmd/claude-chef-ui
./claude-chef-ui -socket "$XDG_RUNTIME_DIR/claude-chef-ui/ui.sock"
```

## Tableau du chef

Le serveur lit aussi le tableau du chef dans une base SQLite, sans jamais la créer ni la migrer
(c'est le rôle de `chef-board`). Chemin : option `-db`, sinon `CHEF_BOARD_DB`, sinon
`${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/board.db`. Une base absente ou illisible ne
l'empêche pas de démarrer : il la rouvre dès qu'elle devient lisible.

- `GET /api/board` : le tableau en JSON (points ouverts, sessions, ressources, plus tard, notes,
  faits, consignes, `chef`, `readAt`) ; 502 avec `{"error": …}` si la base est illisible.
- `GET /api/board/stream` : SSE, `event: board` (le tableau entier) ou `event: error` à
  l'ouverture puis à chaque changement (base sondée chaque seconde), `: ping` toutes les 15 s.
- Purge au démarrage puis toutes les heures : points fermés et faits de plus de 30 jours.

La police Inter (SIL OFL 1.1, licence servie sous `/fonts/LICENSE.txt`) est embarquée et servie
sous `/fonts/inter.woff2`.

## Développement

`mise run lint` et `mise run test`. Le plan en cours :
[docs/plans/2026-12-04-web-view-phase1.md](docs/plans/2026-12-04-web-view-phase1.md).
