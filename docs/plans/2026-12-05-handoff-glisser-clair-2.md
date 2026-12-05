# Passation de glisser-clair-2 (5/12)

Session de travail du chef, worktree `.claude/worktrees/glisser-clair` du dépôt
`Crocmagnon/claude-chef-ui`. Rôle : `~/.claude/roles/worker.md`. Ce fichier sert à la passation ;
pas de PR pour lui, il se jette une fois lu.

## Déjà livré (rien à refaire)

- #124 « Modifier une carte » : fusionnée, carte en trial.
- #125 « Attente repliée » (sous-groupe par colonne, puis par projet sous « Tous ») : fusionnée.
- #127 « relue par » sans alerte pour le relecteur d'une carte en review : fusionnée (b7ef841).

## À faire : `chef-attente-repliee`, renvoyée par Gabriel (en build, à ton nom)

Note de Gabriel : « je veux un seul groupe "en attente" tout en bas ». Lecture validée par le chef :
**sous « Tous les projets », un seul sous-groupe « En attente (N) » en bas de chaque colonne**, après
tous les projets, au lieu d'un sous-groupe par projet. Vue d'un seul projet : inchangée (déjà un
seul groupe en bas).

Partir de `origin/main` à jour, nouvelle branche (par ex. `kanban-attente-un-groupe`).

### Où est le code (`internal/adapters/httpui/page/index.html`)

- `cards(state, list)` (~l. 2363) : construit les cartes d'**un** projet ; met en tête les cartes en
  attente à l'échéance atteinte, puis les libres, puis le bouton `.k-fold` « En attente (N) ▸/▾ »
  et, déplié, les cartes en attente. Repli par colonne : `waitingOpen()` / `setWaitingOpen()`
  (en mémoire, recopié dans `localStorage` `kanban_waiting_open`, valeur non-objet → `{}`).
  Le bouton porte `data-field = "fold:<colonne>:<projet>"` pour que `refocus` lui rende le focus.
- `kanbanColumn(state, label, list, grouped)` (~l. 2403) : sous « Tous » (`grouped`), une boucle par
  projet appelle `cards(state, mine)` après `projectHead(...)` ; un projet replié (`projectFold`,
  livré par #126) ne montre aucune carte.
- Piste : séparer dans `cards` le calcul des cartes visibles et celui du sous-groupe ; sous
  `grouped`, les projets ne rendent que leurs cartes non repliées, puis la colonne ajoute **un**
  sous-groupe avec toutes les cartes en attente non échues de la colonne (rangées par projet, comme
  les autres ; à décider : rappeler le projet sur chaque carte, puisque l'en-tête de projet n'est
  plus au-dessus). Question à trancher : un projet replié par `projectFold` compte-t-il ses cartes
  en attente dans le sous-groupe du bas ? Proposition : non (replié = tout le projet caché).
  `data-field` du bouton devient `fold:<colonne>`.
- Tests à adapter dans `page_test.mjs` : « « Tous les projets » met « En attente » une fois par
  projet… » (attend aujourd'hui deux sous-groupes) ; les autres tests du repli (`fold`, `subsIn`,
  `storage: { kanban_waiting_open: … }` en 5e argument de `backlogPage`).
- CHANGELOG : entrée sous « Unreleased ».

### Attention

- #128 (`colonne-gauche`, en relecture) touche `#side`, `renderList` et `fold()` dans le même
  fichier : rebaser sur main avant chaque déploiement.
- Déploiement local (accord permanent) : prendre la ressource `chef-ui-local`
  (`chef-board resource set chef-ui-local --holder <nom> --note …`), ne déployer que depuis une
  branche rebasée sur main (le serveur peut tourner sur une PR non fusionnée d'une autre session :
  lire la note de la ressource), `go build -o ~/.local/bin/claude-chef-ui ./cmd/claude-chef-ui`,
  `systemctl --user restart claude-chef-ui`, vérifier `version=` dans le journal, libérer la
  ressource avec la note « déployé : <sha> ».
- Serveur de test : `$CLAUDE_JOB_DIR/tmp` (état et base en 700), `CLAUDE_CHEF_UI_HASH` = hash bcrypt
  de `test` (copie dans `~/.claude/jobs/36dd59e0/tmp/hash`), utilisateur `gabriel`, Playwright dans
  `~/.claude/jobs/36dd59e0/tmp/pw` (`executablePath: /usr/bin/chromium`). **Avant de relancer un
  serveur de test, tuer l'ancien sur le même port** (`pgrep -af "ui -listen"`) : sinon le nouveau
  échoue au bind et on teste l'ancien binaire. `chef-board --as gabriel` est refusé : déplacer les
  cartes par l'API de la page (`curl -k -u gabriel:test -H "Origin: https://127.0.0.1:<port>"
  -H "Content-Type: application/json" -d '{"to":"ready"}' …/api/board/items/<id>/move`).
- Au téléphone (moins de 900 px), « Prêt » est repliée par défaut : l'ouvrir dans les scripts de
  capture.
- Le faux DOM des tests JS tourne dans un autre contexte vm : comparer les objets rendus par la page
  avec `plain(…)`.

## Questions ouvertes (chez le chef / Gabriel)

- Écrasement sans contrôle de version quand une session change le texte d'une carte pendant que
  Gabriel l'édite (#124).
