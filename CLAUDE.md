# CLAUDE.md

Serveur web local (Go, bibliothèque standard seulement en phase 1) qui liste les sessions Claude
Code et streame leurs transcripts. Plan : `docs/plans/2026-12-04-web-view-phase1.md`.

## Organisation Go

- `cmd/claude-chef-ui/` : configuration et câblage des adaptateurs.
- `internal/domain/` : types et ports (interfaces), n'importe aucun adaptateur.
- `internal/adapters/` : tout ce qui parle au monde extérieur (`claudecli`, `transcripts`,
  `httpui`, `usagefile`). Les adaptateurs ne s'importent pas entre eux.
- Les ports ne prennent et ne rendent que des types du domaine ou des valeurs simples.

## Commandes

- `mise run lint` : `go vet` + `golangci-lint`.
- `mise run test` : `go test -race ./...` (`CGO_ENABLED=1`, sans `-count=1`).

## Pull requests

- Une branche et une PR en brouillon par tâche du plan.
- Les corrections de relecture sont des commits séparés (ni squash ni amend).
- Un changement visible ajoute une entrée à `CHANGELOG.md`.
- La session chef fusionne (squash) ; l'implémenteur ne fusionne jamais.
