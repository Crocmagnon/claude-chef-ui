# Changelog

## Unreleased

## v0.1.0 - 2026-12-04

- Dépôt, outillage (mise, golangci-lint, CI) et types du domaine `sessions` (identifiants validés,
  tri des sessions).
- Adaptateur `claudecli` : liste des sessions par `claude agents --json --all`, avec cache de 2 s,
  délai maximal et journal des changements d'état seulement.
- Adaptateur `transcripts` : recherche, lecture et suivi des transcripts Claude Code (reprise à un
  octet, backlog borné, lignes incomplètes retenues).
- Suites de relecture des adaptateurs : sortie de `claude agents` bornée, entrées invalides
  signalées une fois, suivi qui repart de zéro si le transcript est tronqué ou remplacé, tests
  sous détecteur de courses (`-race`).
- Serveur `claude-chef-ui -socket <chemin>` sur socket Unix (0600, dossier 0700) : page web
  embarquée (liste des sessions rafraîchie toutes les 3 s, transcript en direct par SSE avec
  reprise après coupure), API `/api/sessions` et `/api/sessions/{id}/transcript`, en-têtes de
  sécurité et refus des autres origines. Couleurs Catppuccin (Latte en clair, Mocha en sombre,
  selon le thème du système).
