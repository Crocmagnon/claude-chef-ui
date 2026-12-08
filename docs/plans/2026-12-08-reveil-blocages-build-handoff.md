# Les blocages réveillent le chef : passation de la construction

Session sortante : `reveil-build` (carte `chef-reveil-du-chef-par-changements-session`, projet `chef`). Plan suivi
tel quel : `docs/plans/2026-12-08-reveil-blocages.md` ; conception : `…-design.md` (#222).

## État au 8/12 (voir `gh pr list` et `chef-board get items <carte> --json` pour le vrai état)

| Tâche | PR | Branche | État |
|---|---|---|---|
| 1. Règles du domaine | #229 | `feat/blocages-regles` | fusionnée (e70f241 / 742f5e2) |
| 4. Repos du chef (transcript) | #230 | `feat/blocages-repos-chef` | brouillon, en relecture chez le chef |
| 2. Épisodes (base, synchro, CLI) | #231 | `feat/blocages-episodes` | brouillon, relecture Opus (`review-231`) via le chef ; migration de schéma |
| 3. `wait board --blockers` | — | `feat/blocages-wait` | à faire après la fusion de #231 |
| 5. Boucle du serveur | — | `feat/blocages-serveur` | après #230, #231 ; la tâche 2 d'etat-session (#226) est fusionnée |
| 6. Page | — | `feat/blocages-page` | après 5 et la tâche 3 d'etat-session (#228, en cours de fusion) |
| 7. `chef.md` (dotfiles) | — | source chezmoi | PR que Gabriel fusionne, après déploiement des tâches 3 et 5 |
| 8. Retrait de `--blockers` | — | `feat/blocages-sans-option` | après 7 appliquée |

## Règles de travail (consignes de Gabriel et du chef)

- Une PR en brouillon par tâche ; correctifs de relecture en commits séparés (ni squash ni amend) ; le chef
  fait relire, fusionne (squash) après CI verte, puis je redéploie en local (`web-view-live-deploy` ; la
  migration de la tâche 2 demande la sauvegarde du CHANGELOG). Prévenir le chef après chaque PR prête, par
  `SendMessage` (`chef`), avec le résultat, la PR, le SHA, ce qui est vérifié ou non.
- Dernier état de la carte : `chef-board item status <carte> --text - --as reveil-build` (réécrit en entier,
  1 200 caractères). Ligne du board : `chef-board session set reveil-build …`.
- Remarques de la revérification à intégrer : dans `TestSyncBlockersCardLeavesProgress`, épisode encore ouvert
  à 29 s (fait) ; `BlockersDelay` s'écrit quand il diffère, `Checked` ou non (fait) ; **l'encadré `app.js` du plan
  date de 5d04769 : relire `app.js` sur `main` au moment de la tâche 6**.
- Tests : `mise run lint`, `mise run test`, `mise run test-js` ; pas de `-count=1`. Tests d'abord.

## Décisions et pièges rencontrés

- `Blocker`, `SyncBlockers`, etc. sont dans `internal/domain/board/blockers_sync.go` ; les règles dans
  `blockers.go`. `ChefMeta.EffectiveBlockersDelay()` (45 s quand nul) a été ajouté en tâche 2 pour la CLI :
  la tâche 3 (`DueAt`) doit s'en servir au lieu de recoder le défaut.
- `memTx` de `service_test.go` (paquet `board_test`) porte les blocages ; `blockers_test.go` est dans le paquet
  `board` (interne), `blockers_sync_test.go` dans `board_test`.
- Relecture de #229 (appliquée en #231) : l'ordre des règles 1/2/3 et un point fermé en règle 3 sont verrouillés
  par test.
- `--open` de `list` vaut maintenant pour `points` et `blockers`.
- `rest.go` (tâche 4) : `stop_reason` est bien `tool_use` même pour un bloc `thinking` seul (vérifié sur un vrai
  transcript) ; mesure à froid 1,4 ms sur 68 Mo.
- Piège d'outillage : le hook de l'environnement refuse un `Bash` qui mêle heredoc et le mot « github » ou des
  commandes git composées : écrire les fichiers avec l'outil Write, lancer les commandes une par une.
- Le cache du serveur de la forge, la boucle de 10 s et le journal de `wait board` sont décrits au plan (tâches
  3 et 5) : ne pas les redécouvrir.

## À ne pas refaire

Les tâches 1, 2 (code) et 4 sont construites ; ne pas réécrire `Blockers`, `SyncBlockers`, `Rest`.
Ne pas pousser sur une PR en relecture sans que le chef le demande.

## Points ouverts

Aucun point `board` ouvert par cette session. Rien n'attend Gabriel avant les accords de production (migration
de la base au déploiement de #231 : sauvegarde d'abord).
