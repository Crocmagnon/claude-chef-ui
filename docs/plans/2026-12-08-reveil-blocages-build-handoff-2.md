# Les blocages réveillent le chef : seconde passation de la construction

Session sortante : `reveil-build` (id 60b09537, carte `chef-reveil-du-chef-par-changements-session`, projet
`chef`). Plan suivi tel quel : `docs/plans/2026-12-08-reveil-blocages.md` ; conception : `…-design.md`. La première
passation (`…-build-handoff.md`) reste valable pour les règles de travail et les pièges d'outillage.

## État au 8/12 (voir `gh pr list` et `chef-board get items <carte> --json` pour le vrai état)

| Tâche | PR | Branche | État |
|---|---|---|---|
| 1, 2, 3, 4, 5 | #229, #231, #232, #230, #233 | — | fusionnées |
| Trous de test de #230 + correctif `restPending` | #234 | `feat/blocages-repos-tour` | brouillon : les 4 tests sont poussés (c969fbb) ; le **correctif attend la décision de Gabriel** (point `reveil-build-restpending`, option A recommandée : au-delà de 30 s, `Since = userAt + 30 s`) |
| 6. Page | — | `feat/blocages-page` (worktree `reveil-build`) | **en cours, non terminée** (ci-dessous) |
| 7. `chef.md` (dotfiles) | — | source chezmoi | après déploiement des tâches 3 et 5 ; PR que Gabriel fusionne |
| 8. Retrait de `--blockers` | — | `feat/blocages-sans-option` | après 7 appliquée |

Déploiement : **pas encore fait**, en une fois quand le chef le décide (sauvegarde de la base, puis `chef-board`,
puis le serveur ; migration 21→22). Ne pas le lancer sans que le chef le dise.

## Tâche 6 : où j'en suis (branche `feat/blocages-page`, tout committé, rien de poussé en PR)

Fait :

- Go : `blockers` et les champs `chefBusy`, `chefIdleSince`, `blockersCheckedAt`, `blockersListeningAt`,
  `blockersDelayMs` (brut, omis à zéro) dans `toBoardJSON` (`board.go`) ; `TestBoardJSONBlockers` et les attentes de
  `TestBoardJSON`/`…EmptyCollections` mises à jour. Tests Go verts, `mise run lint` vert.
- `app.js` : `BLOCKERS_STALE_MS`, `blockersStale`, `hearsBlockers`, `blockerLine`, `lateBlocker`, `blockersOf`,
  `blockerNode`, `looseBlockers`, `BLOCKER_MASKS`, `lateKey` étendu, ligne sur la carte du kanban (masque
  `session-ended` pour la règle 1 ; `pr-merged`, `all-merged`, `all-closed` pour la règle 2), ligne sur la carte de
  session (règle 3 sans carte, par le nom de la ligne), ligne sous le point dans « Hors carte » (règle 4), clé du
  kanban (`board.blockers`), `boardKeyOf` (les deux battements en sortent, `blockersStale` et `hearsBlockers` y
  entrent), mise à jour du battement seul au flux du tableau, `updateAges` qui rappelle `renderList()` après
  `renderBoard()` (les cartes de session suivent les mêmes seuils).
- `mise run test-js` : les 553 tests existants passent avec ce code.

Reste :

1. **Les tests de la page** (`page_test.mjs`, étape 2 de la tâche 6 du plan) : un test par cas de `blockerLine`
   dans l'ordre de la table (utiliser `gfn("blockerLine", bl, board, GNOW)`, `hearing()` et `gboard` de la section
   « Les gestes de la page ») ; la ligne de règle 1 remplace « session arrêtée » et « travaillée par » reste ; règle 2
   remplace « fusionnée, à passer À tester » ; règle 3 sans carte sur la carte de session, règle 4 sous le point hors
   carte ; retard 5 minutes après `dueAt` (pas pendant un traitement ni si le chef n'écoute que les gestes) ; un
   battement seul ne redessine pas le kanban, son passage au-delà de 3 minutes oui. Les écrire d'abord et les
   montrer échouer pour la bonne raison est impossible (le code existe déjà) : prouver chaque test par mutation du
   code (retirer un cas de `blockerLine`, le masque, `lateBlocker`, la sortie des battements de `boardKeyOf`).
2. Vérifier que `mise run test-js` ne dépasse pas ses 100 s habituels (il a bouclé sans fin une fois, quand j'avais
   mis `renderList()` dans `renderBoard()` : `renderList` rappelle `updateAges`, qui rappelle `renderBoard`).
3. Entrée de `CHANGELOG.md` (texte au plan, étape 4), `mise run lint`, `mise run test`, `mise run test-js`.
4. Vérifier à l'œil (étape 4 du plan) : serveur local sur une **copie** de la base (`sqlite3 board.db ".backup copie"`,
   dossier en 700 et fichier en 600 : `chef-board` refuse sinon), `-socket` et `-blockers-delay 10s`, une carte en
   `build` avec une assignée absente de `claude agents` (règle 1) : la carte montre « … depuis 9 h 31 : le chef sera
   prévenu » ; après `blocker done 1 --listed --as chef` sur la copie, « chef prévenu à … » ; serveur arrêté 4
   minutes, « la vérification ne tourne plus ». Aucun navigateur n'est disponible dans cette session : si on ne
   peut pas voir la page, le dire dans la PR (ce qui est vérifié : tests de la page et du JSON ; pas à l'œil).
   Arrêter le serveur d'essai **par son PID**, jamais `pkill -f` (il tue le shell de l'outil).
5. Ouvrir la PR en brouillon (`feat/blocages-page`), l'ajouter à la carte (`chef-board item pr add`), passer la carte
   en `review` (si la dernière PR de la carte n'est pas encore là, voir `--more-prs`), prévenir le chef.

## Décisions et pièges

- Épisode fermé jamais rendu : aucune ligne (et il ne masque pas de contradiction) ; fermé et rendu : « réglé à … ».
  Les contradictions ne sont masquées que par un épisode qui a une ligne.
- « chef prévenu à » prend `notifiedAt` (repli `handledAt`) ; « vu par le chef à » prend `handledAt`.
- `blockersDelayMs` sort tel quel de la base (omis s'il vaut zéro : le délai par défaut) ; la page ne s'en sert pas.
- Ne jamais pousser sur une PR en relecture sans que le chef le demande ; les retouches de relecture sont des commits
  séparés ; le chef fusionne.
- Idées vues et non faites : si `MarkHandling` échoue, un épisode sort sans `NotifiedAt` et `blocker done` sans
  `--listed` l'ignore en silence (le chef a proposé que la commande dise combien elle en ignore : PR suivante, si
  utile).
- Rien n'attend Gabriel pour la tâche 6 ; il attend seulement la décision `reveil-build-restpending`.

## Points ouverts

`reveil-build-restpending` (ouvert par le chef, sur ma carte) : à ne pas fermer ni modifier ; à la réponse, le chef la
transmet, puis écrire le correctif dans #234 (mettre à jour la phrase de la conception § 1, lignes 230-232, et
`TestRestPendingUser`).
