# CLAUDE.md

Serveur web local (Go) qui liste les sessions Claude Code, streame leurs transcripts et montre le
tableau du chef. Plans : `docs/plans/2026-12-04-web-view-phase1.md` (fait), phase 2 en cours :
`docs/plans/2026-12-04-phase2-bascule.md` (conception : `docs/plans/2026-12-04-phase2-bascule-design.md`).

Vision du projet (pour qui, ce que Gabriel veut et ne veut pas, décisions durables, ordre des
prochains chantiers) : `docs/vision.md`. À lire avant un choix de conception ou d'ordre.

Préférer la bibliothèque standard est une recommandation, pas une règle : une dépendance entre
quand elle est vraiment pertinente (`docs/vision.md`). Dépendances hors bibliothèque standard :
`modernc.org/sqlite` (pilote SQLite pur Go, sans CGO), pour la base du tableau ;
`golang.org/x/crypto` (bcrypt), pour le mot de passe de la page ; `github.com/coreos/go-oidc/v3` et
`golang.org/x/oauth2`, pour la connexion par Authelia ; `github.com/creack/pty` (pseudo-terminal) et
`github.com/coder/websocket`, pour le terminal des sessions (`docs/plans/2026-12-06-terminal-design.md`).

## Organisation Go

- `cmd/claude-chef-ui/` (serveur), `cmd/chef-board/` (CLI du tableau) : configuration et câblage
  des adaptateurs.
- `internal/domain/` : types et ports (interfaces), n'importe aucun adaptateur.
- `internal/adapters/` : tout ce qui parle au monde extérieur (`claudecli`, `transcripts`,
  `httpui`, `usagefile`, `sqlitestore` pour la base du tableau, `cli` pour la CLI `chef-board`,
  `forge` pour l'état des PR par `gh`, `ptyterm` pour `claude attach` dans un pseudo-terminal).
  Les adaptateurs ne s'importent pas entre eux.
- Les ports ne prennent et ne rendent que des types du domaine ou des valeurs simples.

## Commandes

- `mise run lint` : `go vet` + `golangci-lint`.
- `mise run test` : `go test -race ./...` (`CGO_ENABLED=1`, sans `-count=1`).

## Pull requests

- Une branche et une PR en brouillon par tâche du plan.
- Les corrections de relecture sont des commits séparés (ni squash ni amend).
- Un changement visible ajoute une entrée à `CHANGELOG.md`.
- La session chef fusionne (squash) ; l'implémenteur ne fusionne jamais.
