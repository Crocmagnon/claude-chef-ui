# Changelog

## Unreleased

- Dépôt, outillage (mise, golangci-lint, CI) et types du domaine `sessions` (identifiants validés,
  tri des sessions).
- Adaptateur `claudecli` : liste des sessions par `claude agents --json --all`, avec cache de 2 s,
  délai maximal et journal des changements d'état seulement.
- Adaptateur `transcripts` : recherche, lecture et suivi des transcripts Claude Code (reprise à un
  octet, backlog borné, lignes incomplètes retenues).
- Suites de relecture des adaptateurs : sortie de `claude agents` bornée, entrées invalides
  signalées une fois, suivi qui repart de zéro si le transcript est tronqué ou remplacé, tests
  sous détecteur de courses (`-race`).
