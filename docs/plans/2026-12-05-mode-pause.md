# Mode pause du chef : plan d'implémentation

> **Pour les agents :** sous-skill requise : superpowers:subagent-driven-development (recommandée)
> ou superpowers:executing-plans, tâche par tâche. Les étapes se cochent (`- [ ]`).

**But :** un état de pause global (normal, pause démarrage, pause complète) posé depuis la page ou
par `chef-board`, qui bloque le démarrage des cartes prêtes et se voit sur le Tableau et le
Backlog ; le relais de la pause complète par le chef, proposé dans les dotfiles.

**Architecture :** l'état vit dans la ligne `chef` (domaine `ChefMeta`, table `chef`) ;
`MoveItem` refuse `ready → design|build` tant qu'il n'est pas normal ; la CLI le pose par
`chef set`, la page par `POST /api/board/pause` et le lit dans le JSON du tableau ; le chef et les
sessions suivent des consignes ajoutées à leurs rôles.

**Pile :** Go 1.27 (`modernc.org/sqlite`), page HTML/JS sans bundler testée par `node --test`,
dotfiles chezmoi.

**Conception :** `docs/plans/2026-12-05-mode-pause-design.md` (à lire avant toute tâche ; elle
prime sur ce plan pour le comportement).

État : plan du 05/12 (session `pause-chef`, carte `chef-mode-pause`). Les décisions proposées par
le chef (relecteur, reprises en pause démarrage) sont approuvées par Gabriel le 05/12.

## Contraintes globales

- Valeurs de `pause` : `""` (normal), `start`, `full` ; JSON `pause` et `pauseAt` (RFC 3339 UTC,
  omis à vide).
- `PauseAt` : posée quand le niveau change, gardée quand on repose le même niveau, vidée au
  retour à normal.
- Refus : `ready → design` ou `ready → build`, tout acteur, tant que `pause` n'est pas vide ;
  `ErrTransition` ; texte « carte <id> : pause démarrage : aucune carte ne démarre ; Gabriel la
  lève depuis la page, ou le chef à sa demande : chef-board chef set --resume » (« pause
  complète » pour `full`). Pas d'heure dans le message.
- CLI : `chef set --pause start|full`, `chef set --resume` ; exclusives ; `--pause ""` et toute
  autre valeur refusés, le message renvoie à `--resume`.
- Textes de la page : « Normal », « Pause démarrage », « Pause complète » ; bandeau « Pause
  démarrage depuis <quand> : le chef ne démarre aucune carte. » et « Pause complète depuis
  <quand> : les sessions finissent leur étape — <suite> » (suite : voir tâche 2) ; « en pause » à
  côté du titre de « Prêt ».
- Une branche et une PR en brouillon par tâche ; corrections de relecture en commits séparés ;
  entrée `CHANGELOG.md` pour ce qui se voit ; `mise run lint` et `mise run test` verts.
- Pas de numéros de tâche dans ce que Gabriel lit (page, CHANGELOG, messages).

## Points de relecture

Cas que la conception implique sans qu'un test de tâche les couvre d'office ; chacun a son test
dans la tâche indiquée.

1. Base d'avant (schéma 9) migrée : la ligne `chef` existante garde mot, rappels et id, et lit
   `pause` vide (tâche 1, `TestMigrationAddsPauseKeepsChef`).
2. Base sans ligne `chef` : `MoveItem` ne refuse rien, `SetChef --pause` crée la ligne (tâche 1,
   `TestMoveItemNoChefRowNotPaused`, `TestSetPauseOnEmptyBase`).
3. Reposer le même niveau ne déplace pas « depuis » (tâche 1, `TestSetPauseSameLevelKeepsPauseAt`).
4. Pause posée la veille ou avant : « hier 23:10 », « ven. 04/12 23:10 » dans le bandeau
   (tâche 2, `bandeau : pause d'un autre jour`).
5. Liste `claude agents` pas encore chargée : le bandeau ne dit pas « plus aucune session ne
   travaille » (tâche 2, `bandeau : liste non chargée`).

---

## Tâche 1 : la pause dans le domaine, la base et la CLI

Branche `mode-pause-domaine`.

**Fichiers :**
- Modifier : `internal/domain/board/types.go` (type et champs), `internal/domain/board/service.go`
  (`ChefPatch`, `SetChef`, `validateSnapshot`), `internal/domain/board/items.go` (`MoveItem`)
- Modifier : `internal/adapters/sqlitestore/schema.go` (migration 10, `chefT`)
- Modifier : `internal/adapters/cli/parse.go` (spec `chef set`), `internal/adapters/cli/run.go`
  (exécution, `chefFields`, colonnes texte de `chef`), `internal/adapters/cli/import.go`
  (`pause`, `pauseAt` facultatifs)
- Modifier : `internal/adapters/httpui/board.go` (`chefJSON`)
- Tests : `internal/domain/board/service_test.go`, `internal/domain/board/items_test.go`,
  `internal/adapters/sqlitestore/store_test.go`, `internal/adapters/cli/parse_test.go`,
  `cmd/chef-board/main_test.go`, `internal/adapters/httpui/board_test.go`
- Modifier : `CHANGELOG.md`

**Interfaces :**
- Produit (domaine, paquet `board`) :
  - `type PauseLevel string` ; `const PauseNone PauseLevel = ""`, `PauseStart PauseLevel =
    "start"`, `PauseFull PauseLevel = "full"` ; `func checkPause(p PauseLevel) error` (refuse
    toute autre valeur).
  - `ChefMeta` gagne `Pause PauseLevel` et `PauseAt time.Time`.
  - `ChefPatch` gagne `Pause *PauseLevel`.
  - `func (s *Service) SetPause(ctx context.Context, p PauseLevel) error` : raccourci de
    `SetChef(ctx, ChefPatch{Pause: &p})`, pour la page.
- Produit (JSON du tableau, `chefJSON`) : `pause string \`json:"pause,omitempty"\``,
  `pauseAt string \`json:"pauseAt,omitempty"\`` (même `stamp` que `wordAt`).

- [ ] **Étape 1 : tests du domaine qui échouent**

Dans `service_test.go` :
- `TestSetPauseStampsPauseAt` : `SetChef(ChefPatch{Pause: &start})` → `Chef.Pause == "start"`,
  `PauseAt == maintenant` ; puis `&full` → `PauseAt` reposée ; puis `&none` → `Pause == ""`,
  `PauseAt.IsZero()`.
- `TestSetPauseSameLevelKeepsPauseAt` : `start` à t0, `start` à t1 → `PauseAt == t0`.
- `TestSetPauseRejectsUnknown` : `Pause: &"stop"` → erreur, ligne inchangée.
- `TestSetPauseOnEmptyBase` : base neuve, `SetPause(start)` → `Chef.Pause == "start"`.
- Dans `TestImportValidatesEntries`, ajouter `"pause": {Chef: board.ChefMeta{Pause: "stop"}}`.
- `TestImportWithoutPause` : un import dont le `Chef` n'a ni `Pause` ni `PauseAt` passe, état
  normal.
- `TestImportPauseWithoutPauseAt` : un import dont le `Chef` a `Pause: "start"` mais pas de
  `PauseAt` est refusé (`ErrInvalid`), la base reste inchangée.

Dans `items_test.go` :
- `TestMoveItemRefusedDuringPause` : pour `start` et `full`, une carte `ready` sans attente,
  `MoveItem(id, design|build, chef, {Assignee: w})` → `errors.Is(err, ErrTransition)`, message
  contenant `"pause démarrage"` (resp. `"pause complète"`) et `"chef-board chef set --resume"`,
  carte toujours `ready`.
- `TestMoveItemDuringPauseOtherMovesAllowed` : en `full`, `validate → ready` (Gabriel),
  `design → build`, `build → review`, `ready → validate`, `ready → dropped` passent ; `item set
  --assignee` sur une carte `build` passe.
- `TestMoveItemNoChefRowNotPaused` : base sans ligne `chef`, `ready → build` passe.

- [ ] **Étape 2 : les lancer, les voir échouer**

Run : `go test ./internal/domain/board/ -run 'Pause|ValidatesEntries'`
Attendu : échec de compilation (`PauseLevel`, `ChefPatch.Pause` inconnus).

- [ ] **Étape 3 : implémenter le domaine**

`SetChef` applique `Pause` après `checkPause` ; ne touche `PauseAt` que si le niveau change
(zéro pour `PauseNone`). `MoveItem` lit `tx.Chef()` dans la même transaction, juste après le
refus de l'attente, et refuse `ready → design|build` si `Pause != ""`. `validateSnapshot` ajoute
`checkPause(snap.Chef.Pause)` sous l'entrée `chef`, et refuse (`ErrInvalid`) une `Pause` non vide
sans `PauseAt`. `onlyItems` compare toujours `ChefMeta` à sa
valeur zéro : vérifier qu'il compile encore.

- [ ] **Étape 4 : les relancer, les voir passer**

Run : `go test ./internal/domain/board/`
Attendu : PASS.

- [ ] **Étape 5 : base, test qui échoue puis migration**

`TestMigrationAddsPauseKeepsChef` (`store_test.go`, sur le modèle des tests de migration
existants) : une base en version 9 (`writeOldBase`) dont la ligne `chef` (mot, rappels, id) est
écrite en SQL brut migre en 10 ; la ligne garde ses champs, `Pause == ""`, `PauseAt.IsZero()` ;
un aller-retour `PutChef` / `Chef()` conserve `Pause` et `PauseAt`.
Migration 10 : `ALTER TABLE chef ADD COLUMN pause TEXT NOT NULL DEFAULT '';` et `ALTER TABLE
chef ADD COLUMN pause_at TEXT NOT NULL DEFAULT '';` ; `chefT.cols` gagne `pause`, `pause_at`
avant `updated_at`, `values` et `scan` suivent (`ts`, `textTime` pour `pause_at`).

Étendre `chefT` casse les tests qui écrivent une base d'avant par `tx.PutChef` : `putV1`
(`store_test.go:243`) l'appelle sur une base sans colonnes `pause`, et `writeOldBase` ne joue que
`migrations[:version]` (`TestMigrateV1KeepsRows`, `V2ToV3`, `V3ToV4`, `V4ToV5`, et
`items_test.go:170`, `:189`). Ajouter `putV1Chef(tx board.Tx, c board.ChefMeta) error` en SQL
brut avec les colonnes des versions 1 à 9, sur le modèle de `putV1Session` (l.229), et l'appeler
dans `putV1` à la place de `tx.PutChef`. Ajouter `u(&s.Chef.PauseAt)` dans `toUTC` (l.283-322).
Run : `go test ./internal/adapters/sqlitestore/` → PASS, anciens tests de migration compris.

- [ ] **Étape 6 : CLI, tests qui échouent**

- `parse_test.go` : `chef set --pause start` et `--pause full` acceptés ; `--resume` accepté ;
  `--pause start --resume` refusé (« s'excluent ») ; `--pause ""` et `--pause stop` refusés avec
  un message qui contient `--resume`.
- `cmd/chef-board/main_test.go` : `chef set --pause full` puis `get chef --json` → `"pause":
  "full"` et `pauseAt` présent ; `chef set --resume` → `pause` et `pauseAt` absents ;
  `item move <carte prête> build --assignee w --as chef` en pause → code de sortie non nul,
  message de l'erreur du domaine. Ajouter `"pause"`, `"pauseAt"` à la liste de champs l.379.
- `board_test.go` : le JSON du tableau porte `chef.pause` et `chef.pauseAt` quand la pause est
  posée, ni l'un ni l'autre sinon.

Run : `go test ./internal/adapters/cli/ ./cmd/chef-board/ ./internal/adapters/httpui/ -run 'Chef|Pause|Board'`
Attendu : FAIL.

- [ ] **Étape 7 : CLI et JSON**

Spec `chef set` : usage `chef set [--word …] [--checked] [--session-id …] [--reminders …]
[--pause start|full | --resume]`, `values` + `pause`, `bools` + `resume` ; la validation de
`parse.go` refuse les deux ensemble et toute valeur de `--pause` hors `start|full`. `run.go`
passe `Pause` (`PauseNone` pour `--resume`) ; `chefFields` ajoute `pause` et `pauseAt` ; les
colonnes texte de `chef` (l.323) ajoutent `pause`. `import.go` lit `pause` (texte) et `pauseAt`
(date) facultatifs, comme `wordAt`. `chefJSON` porte `pause` et `pauseAt`.
Run : `mise run lint && mise run test` → vert.

- [ ] **Étape 8 : CHANGELOG et commit**

Entrée : « Pause du chef : `chef-board chef set --pause start|full` et `--resume` ; pendant une
pause, aucune carte prête ne démarre. »
`git commit -m "Mode pause : état dans le tableau, refus du démarrage, chef set --pause"`, PR en
brouillon.

## Tâche 2 : la pause sur la page

Branche `mode-pause-page`, après la fusion de la tâche 1.

**Fichiers :**
- Modifier : `internal/adapters/httpui/items.go` (port, gestionnaire), `internal/adapters/httpui/server.go` (route)
- Modifier : `internal/adapters/httpui/page/index.html` (sélecteur, bandeau, « Prêt », colonne de gauche)
- Tests : `internal/adapters/httpui/items_test.go`, `internal/adapters/httpui/page/page_test.mjs`
- Modifier : `CHANGELOG.md`

**Interfaces :**
- Consomme : `board.PauseLevel`, `(*board.Service).SetPause`, JSON `chef.pause`/`chef.pauseAt`
  (tâche 1).
- Produit : `ItemWriter` gagne `SetPause(ctx context.Context, p board.PauseLevel) error` ;
  route `POST /api/board/pause`, corps `{"pause": "" | "start" | "full"}`, même protection et
  même `s.write` que les cartes ; `s.write` prend un `*board.ID` qu'il journalise : lui passer
  `id := board.ID("pause")`. Erreur `ErrInvalid` du domaine → 400 avec son texte, comme `itemMove` (`writeStatus` : 409 pour
  `ErrTransition` et `ErrExists`). Le seul
  faux `ItemWriter` des tests est `fakeItems` (`internal/adapters/httpui/items_test.go`) : il
  gagne `SetPause` (aucun dans `cmd/claude-chef-ui`, qui câble le vrai `*board.Service`).
- Produit (JS) : `function pauseBanner(chef, team, viewKnown, now) → string` (texte du bandeau,
  `""` en normal) ; `team` : les cartes de session de `joinSessions` dont la ligne a le rôle
  `worker` ou `reviewer` et un `sessionId`, et dont la session vit.

- [ ] **Étape 1 : tests qui échouent**

Go, `items_test.go` : `TestPauseWriteCallsDomain` (corps `{"pause":"full"}` → `SetPause(full)`),
`TestPauseWriteDomainError` (le faux domaine renvoie `board.ErrInvalid` → 400 et son texte ;
`writeStatus` renvoie 409 pour `ErrTransition` et `ErrExists`, pas pour ce cas), et la route absente
sans `Items`, sur le modèle de `TestItemWritesAsGabriel` et `TestItemWriteDomainErrors`.

JS, `page_test.mjs`, `pauseBanner` (heure figée avec `frozenAt`) :
- normal → `""` ;
- `start` posée le jour même à 22:10Z (hiver) → « Pause démarrage depuis 23:10 : le chef ne
  démarre aucune carte. » (« depuis » formaté par `wordWhen`) ;
- `bandeau : pause d'un autre jour` : deux « now » figés distincts. Posée la veille (`pauseAt`
  22:10Z de la veille, « now » le lendemain) → « depuis hier 23:10 » ; posée avant (`pauseAt` le
  04/12 22:10Z, « now » au moins deux jours après) → « depuis ven. 04/12 23:10 » (vendredi 4
  décembre 2026) ;
- `full`, `bandeau : liste non chargée` (`viewKnown` faux) → se termine par « état des sessions
  en cours de chargement. » ;
- `full`, 2 sessions `busy`, 1 bloquée sur une permission sans label `en pause`, 1 bloquée avec,
  2 au repos sans label → « … — 2 travaillent encore, 1 bloquée sur une permission. » ;
- `full`, 1 `busy` seule → « … — 1 travaille encore. » ;
- `full`, 1 session à la fois `busy` et `waitingFor === "permission prompt"` (sans label `en
  pause`) → comptée une seule fois, dans « bloquée(s) sur une permission » (M), pas dans « travaille(nt)
  encore » (N) : « … — 1 bloquée sur une permission. » ;
- `full`, aucune `busy` ni bloquée sans label, des sessions au repos sans label → « … — plus
  aucune session ne travaille. » ;
- une session sans ligne, une ligne sans `sessionId`, un rôle autre que `worker`/`reviewer`, ou
  une session arrêtée, n'est pas comptée ;
- rendu : en pause, le bandeau apparaît dans `#board` et `#backlog`, le titre de « Prêt » porte
  « en pause », `#nav-board` et `#nav-backlog` portent l'icône pause ; rien de tout cela en
  normal ;
- le sélecteur marque le niveau courant (`aria-pressed`) et un clic poste `{"pause": …}` sur
  `/api/board/pause`.

Run : `go test ./internal/adapters/httpui/ -run Pause && mise run test-js`
Attendu : FAIL.

- [ ] **Étape 2 : serveur**

`SetPause` dans `ItemWriter` (le `*board.Service` du câblage de `cmd/claude-chef-ui` le fournit
déjà) ; gestionnaire `pauseSet` qui décode `{"pause": string}` et appelle
`s.items.SetPause(ctx, board.PauseLevel(body.Pause))`.

- [ ] **Étape 3 : page**

Sélecteur à trois boutons (« Normal », « Pause démarrage », « Pause complète ») dans les deux
`.hero-top`, sans confirmation, posté par `postJSON` ; bandeau sous `.hero-top` des deux vues,
une couleur par niveau, tokens définis pour les deux thèmes ; `busy` se lit `s.status ===
"busy"` (pas `stateOf`) ; « bloquée sur une permission » : `s.waitingFor === "permission
prompt"` et ligne sans label `en pause` ; une session au repos n'est jamais comptée. Icône pause (nouveau `<symbol>`) sur les deux liens de navigation, visible aussi en
rail. À 390 px, le sélecteur passe sous le titre sans défilement horizontal.

- [ ] **Étape 4 : vérifier**

Run : `mise run lint && mise run test` → vert. Captures Chromium à 390 et 1280 px, clair et
sombre, de la page en normal, en pause démarrage et en pause complète (instance à part, copie
de la base, autre port).

- [ ] **Étape 5 : CHANGELOG et commit**

Entrée : « Pause du chef depuis la page : sélecteur Normal, Pause démarrage, Pause complète sur le
Tableau et le Backlog, bandeau qui dit depuis quand et ce qui tourne encore. »
`git commit -m "Mode pause : sélecteur et bandeau sur le Tableau et le Backlog"`, PR en brouillon.

Après fusion : `go install` du serveur et de `chef-board`, redémarrage du serveur local (accord
permanent de la vue web). La première commande `chef-board` migre la vraie base : sauvegarde
avant (`sqlite3 <base> ".backup <base>.avant-pause-<AAAAMMJJ-HHMM>"`).

## Tâche 3 : les consignes du chef et des sessions (dotfiles)

Dans le dépôt chezmoi (`~/.local/share/chezmoi`), branche `mode-pause-roles`, après le
déploiement de la tâche 1 (le chef ne doit pas lire une consigne que son `chef-board` ignore).
Gabriel fusionne les PR dotfiles ; personne ne lance `chezmoi apply` avant.

**Fichiers :**
- Modifier : `dot_claude/agents/chef.md` (partie `items`, puce « Starting work » ; puce
  « Waiting: » de « ## Workers » ; `chef set` dans la liste des collections)
- Modifier : `dot_claude/roles/worker.md`, `dot_claude/roles/reviewer.md`

- [ ] **Étape 1 : `chef.md`**

Reprendre, en anglais comme le reste du fichier, chaque puce de la section « Le chef » de la
conception : lire la pause à chaque tour ; la poser ou la lever seulement à la demande de
Gabriel ; course entre choix et pause (relire avant de lancer ; si le `item move` est refusé,
`claude stop <id>`, `claude rm <id>`, puis `chef-board session rm <nom>`) ; le `Monitor` (boucle `until` sur `chef-board get chef --json`,
30 s, sortie seulement sur une valeur lue différente de celle du départ, échecs ignorés,
réarmé à chaque réveil et passation) et son exception à « Never wait unbounded or poll in a
loop » ; rattraper l'état à chaque tour ; messages de pause et de reprise, distincts pour worker
et relecteur, texte exact de la conception ; pendant la pause complète ; ce qui est retenu,
écrit dans `## Passation` de `BOARD.md`, avec l'exception à la règle qui retire `## Passation`
une fois lue (`chef.md`, « drops `## Passation` once acted on ») : la liste des sessions
messagées et des rapports retenus reste jusqu'à la reprise ; la reprise ; les reprises permises
en pause démarrage. Ajouter `[--pause
start|full] [--resume]` à la ligne `chef set`.

- [ ] **Étape 2 : `worker.md` et `reviewer.md`**

Les deux paragraphes « Pause complète » de la conception, mot pour mot.

- [ ] **Étape 3 : vérifier et proposer**

`chezmoi diff ~/.claude/agents/chef.md ~/.claude/roles/worker.md ~/.claude/roles/reviewer.md`
ne montre que ces ajouts. PR en brouillon dans les dotfiles ; rebaser sur la PR de la carte du
flux du chef si elle a fusionné avant (elle touche aussi `chef.md`).

- [ ] **Étape 4 : essai réel, après `chezmoi apply` par Gabriel ou à sa demande**

Le scénario « Essai » de la conception, points 1 à 4, avec une vraie session de l'équipe ; le
rapport dit ce qui a été vu et ce qui ne l'a pas été.
