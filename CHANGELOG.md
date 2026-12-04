# Changelog

## Unreleased

- Dépôt, outillage (mise, golangci-lint, CI) et types du domaine `sessions` (identifiants validés,
  tri des sessions).
- Adaptateur `claudecli` : liste des sessions par `claude agents --json --all`, avec cache de 2 s,
  délai maximal et journal des changements d'état seulement.
