# Renvoi par le chef ou la session — plan d'implémentation

> **Pour les agents :** exécuter tâche par tâche (superpowers:executing-plans), cases à cocher.

**But :** le chef et la session assignée font `trial → build` avec une note ; la carte retient qui a
posé sa note et si c'est un renvoi ; la page le dit.

**Architecture :** trois champs sur `Item` (`NoteBy`, `NoteAt`, `NoteSendback`), posés par
`MoveItem` ; une migration SQLite avec rattrapage depuis le journal des gestes ; la page calcule
le « renvoi en cours » (`build`, `noteSendback`, `noteAt === stateAt`).

**Pile :** Go (domaine, `sqlitestore`, `cli`, `httpui`), JavaScript de la page
(`page_test.mjs` sous `node:test`).

**Conception :** `docs/plans/2026-12-06-renvoi-chef-design.md`, à lire avec ce plan.

## Contraintes globales

- `trial → build` : `byGabriel | byChef | byAssignee`, note non vide pour tous.
- Aucun geste écrit au nom du chef ou d'une session (`journal` le garantit déjà).
- Libellés exacts :
  - « Ta note » ;
  - « Ton retour (chat, relayé par le chef) » ;
  - « Ton retour (relayé par worker-a) », avec le nom de la session ;
  - « Note de worker-a », avec le nom de la session ;
  - « Note du chef » ;
  - « À tester ».
- Ligne du renvoi relayé :
  - « renvoyée par le chef à 10 h 12 », ou « renvoyée par ‹session› à … » ;
  - en pause complète, pour le chef seulement : « renvoyée par le chef à 10 h 12, retenue pendant
    la pause complète ».
- Une PR, tests d'abord, corrections de relecture en commits séparés, entrée de `CHANGELOG.md`.

## Points de vigilance

1. Une carte sans les trois champs (renvoi non rattrapé, son geste purgé) : « Note du chef », pas
   de ligne de renvoi, sans erreur, même si un geste `sendback` est encore dans le tableau. Test
   page (tâche 4).
2. `--note ""` hors renvoi : les trois champs effacés. Test domaine (tâche 1).
3. Import d'un renvoi à `stateAt` légèrement futur : `noteAt` ramené au même instant. Test
   domaine (tâche 1).
4. Une carte en `build` dont le geste de renvoi a été purgé : pas de rattrapage, « Note du chef ».
   Test base (tâche 2).
5. Un renvoi relayé par une session pendant une pause complète : pas de « retenue ». Test page
   (tâche 4).

---

### Tâche 1 : domaine

**Fichiers :**
- `internal/domain/board/types.go` (`Item`) ;
- `internal/domain/board/items.go` (`transitions`, `MoveItem`, `importItems`, `checkImportedItem`) ;
- tests : `internal/domain/board/items_test.go`, `gestures_test.go`.

**Produit :** les champs `Item.NoteBy string`, `Item.NoteAt time.Time` et `Item.NoteSendback bool`.

- [x] **Étape 1 : tests qui échouent.**
  - Dans `allowed`, `{trial, build}: {gabriel, chef, assignee}` : le test de la table échoue.
  - `TestMoveItemSendbackNoteFields` :
    - un renvoi par `chef`, puis par `assignee`, pose `NoteBy` à l'acteur,
      `NoteAt == StateAt == c.now` et `NoteSendback` vrai ;
    - `other` est refusé (`ErrForbidden`) ;
    - sans note : `ErrTransition`.
  - `TestMoveItemSendbackByChefWritesNoGesture` : un renvoi du chef laisse le journal vide ; celui
    de Gabriel garde `TestMoveItemJournalsSendback`.
  - `TestMoveItemNoteFieldsFollowNote` :
    - `build → review → build` sans note garde les trois champs, et `StateAt` avance ;
    - `review → trial` avec une note du chef donne `NoteBy` `chef` et `NoteSendback` faux ;
    - `trial → build` par `gabriel` avec une note, puis `build → ready` avec `--note ""` : les
      trois champs à zéro.
  - `TestImportItemNoteFields` :
    - refuse une note vide avec `NoteBy` ;
    - refuse `NoteSendback` sans `NoteBy` ;
    - refuse un `NoteAt` seul ;
    - refuse un `NoteBy` invalide (`"a b"`) ;
    - accepte une note sans les trois champs ;
    - une carte importée avec `StateAt == NoteAt == now + 1s` (dans la tolérance) ressort avec
      `NoteAt == StateAt`.
- [x] **Étape 2 :** `mise run test` : ces tests échouent pour la bonne raison (transition refusée,
  champs vides).
- [x] **Étape 3 : implémenter.**
  - `transitions` : la ligne `trial → build`.
  - `MoveItem`, quand `o.Note != nil` : poser `it.Note`, `it.NoteBy = as`, `it.NoteAt = now` et
    `it.NoteSendback = from == ItemTrial && to == ItemBuild` ; une note vide met les trois à zéro.
  - `now` est calculé avant la pose de la note : déplacer son calcul.
  - `checkImportedItem` : les refus de la conception.
  - `importItems` : ajouter `&it.NoteAt` à la boucle qui ramène les dates futures.
- [x] **Étape 4 :** `mise run test` et `mise run lint` sont verts.
- [x] **Étape 5 :** commit.

### Tâche 2 : base

**Fichiers :**
- `internal/adapters/sqlitestore/schema.go` (nouvelle migration, `itemsT`) ;
- test : `internal/adapters/sqlitestore/items_test.go`.

- [x] **Étape 1 : tests qui échouent.**
  - L'aller-retour d'une carte (`TestItemsRoundTrip`, ou le test qui pose tous les champs) inclut
    les trois champs.
  - `TestMigrateBackfillsSendbackNotes` : une base à `schemaVersion-1` (`writeOldBase`) contient :
    - une carte `a` en `build`, note « n », avec un geste `sendback` (item `a`, note « n », `at`
      égal à `state_at`) : elle ressort avec `NoteBy` `gabriel`, `NoteSendback` vrai et `NoteAt`
      égal à `StateAt` ;
    - une carte `b`, note « autre », dont le dernier geste `sendback` porte une autre note :
      champs vides ;
    - une carte `c`, note « n », sans geste (purgé) : champs vides.
- [x] **Étape 2 :** les tests échouent (colonnes absentes).
- [x] **Étape 3 : implémenter.** Ajouter une migration à la fin de `migrations` :
  - trois `ALTER TABLE items ADD COLUMN` : `note_by TEXT`, `note_at TEXT`,
    `note_sendback INTEGER`, `NOT NULL DEFAULT ''` (ou `0` pour le booléen) ;
  - un `UPDATE items SET note_by = 'gabriel', note_sendback = 1, note_at = (at du dernier geste
    sendback de la carte) WHERE note <> '' AND note = (note de ce dernier geste)`, le dernier
    geste étant celui de plus grand `id` ;
  - les colonnes s'ajoutent à `itemsT` (`cols`, `values`, `scan`), `note_at` par `ts` et
    `textTime`.
- [x] **Étape 4 :** `mise run test` est vert.
- [x] **Étape 5 :** commit.

### Tâche 3 : CLI et JSON

**Fichiers :**
- `internal/adapters/cli/import.go` (`item()`) ;
- `internal/adapters/cli/run.go` (`get items`) ;
- `internal/adapters/cli/parse.go` (usage de `item move`) ;
- `internal/adapters/httpui/board.go` (`itemJSON`) ;
- tests : ceux de ces paquets qui figent la sortie (`board_test.go`, les tests d'import et
  d'export de `cli`).

- [x] **Étape 1 : tests qui échouent.**
  - `get items --json` sort `noteBy`, `noteAt` et `noteSendback`, que l'import relit
    (aller-retour export puis import).
  - Le JSON de la page contient `noteBy`, `noteAt` et `noteSendback`, omis quand ils sont vides.
- [x] **Étape 2 :** les tests échouent.
- [x] **Étape 3 : implémenter.**
  - Les champs, nommés comme ci-dessus.
  - L'usage de `item move` ajoute : « trial → build (renvoi) : --note obligatoire ; par le chef
    ou la session assignée sur un retour de Gabriel, jamais à leur initiative ».
- [x] **Étape 4 :** `mise run test` est vert.
- [x] **Étape 5 :** commit.

### Tâche 4 : page

**Fichiers :**
- `internal/adapters/httpui/page/index.html` (`sentBack`, `noteLabel`, `noteOnFace`,
  `sendbackLine`, l'appel de `itemCard` qui choisit la classe `k-late`) ;
- test : `page_test.mjs`.

**Utilise :** `noteBy`, `noteAt` et `noteSendback` du JSON de la tâche 3.

- [x] **Étape 1 : tests qui échouent.** Les deux reproducteurs d'abord :
  - **défaut d'une heure** : la carte `build`, `note: "n"`, `noteBy: "gabriel"`,
    `noteSendback: true`, `noteAt = stateAt`, aucun geste dans le tableau. Libellé
    « Ta note : n », note sur la face malgré un `statusAt` postérieur. Échoue aujourd'hui avec
    « Note du chef ».
  - **renvoi collant** : un geste `sendback` traité il y a 10 minutes, la carte `build` avec
    `noteSendback` vrai, et `noteAt` antérieur à `stateAt` (elle est repassée par la relecture),
    un `statusAt` postérieur à `stateAt`. Attendus :
    - pas de `k-why` ;
    - pas de `k-note` sur la face ;
    - libellé du Détail « Ta note ».

    Échoue aujourd'hui.

  Puis :
  - le tableau des libellés de la conception, une carte par ligne, dont `noteBy: "worker-a"` sans
    renvoi qui donne « Note de worker-a » ;
  - `sendbackLine` d'un renvoi relayé :
    - par `chef` : « renvoyée par le chef à 9 h 31 » ;
    - par `worker-a` : « renvoyée par worker-a à 9 h 31 » ;
    - en pause complète : la forme « retenue » pour le chef, et pas pour `worker-a` ;
    - plus de ligne après un `statusAt` postérieur à `noteAt` ;
    - jamais de `k-late` ;
  - vigilance 1 : une carte `build` sans les trois champs, avec un geste `sendback` : « Note du
    chef », pas de ligne de renvoi (le test existant « Ta note après un renvoi » porte désormais
    les champs).
  - Les tests existants de `back_` reçoivent une carte en renvoi en cours de Gabriel (`noteBy`,
    `noteSendback`, `noteAt = stateAt`).
- [x] **Étape 2 :** `mise run test-js` : les reproducteurs échouent pour la bonne raison.
- [x] **Étape 3 : implémenter.**
  - `sendingBack(it)` (le nouveau `sentBack`) : `it.state === "build" && it.noteSendback &&
    it.noteAt === it.stateAt`.
  - `noteLabel` suit le tableau de la conception.
  - `sendbackLine` : rien hors renvoi en cours ; avec `noteBy` `gabriel`, la logique du geste
    d'aujourd'hui ; sinon la ligne relayée.
- [x] **Étape 4 :** `mise run test-js`, `mise run test` et `mise run lint` sont verts.
- [x] **Étape 5 :** commit avec l'entrée de `CHANGELOG.md` : « Le chef ou la session assignée peut
  renvoyer une carte à tester sur ton retour donné en chat ; la carte dit qui l'a relayé. Ta note
  de renvoi ne devient plus « Note du chef » au bout d'une heure. »

### Après la PR de code

- Réinstaller et redémarrer le serveur local après la fusion (accord permanent de Gabriel pour la
  vue web), vérifier une carte sur la page.
- PR dotfiles : `dot_claude/agents/chef.md` et `dot_claude/roles/worker.md`, selon la section
  « Consignes » de la conception, fusionnée par Gabriel.

## Handoff

Session `renvoi-chef` (06/12), carte `chef-autoriser-le-chef-a-renvoyer-une-carte-en-implementation`,
en `review`.

- **But** : le chef ou la session assignée renvoie une carte de `trial` en `build` sur un retour de
  Gabriel donné en chat ; approche B choisie par Gabriel (06/12), ouverte à la session assignée.
- **Fait** :
  - conception fusionnée (#176) ;
  - tâches 1 à 4 de ce plan dans la PR https://github.com/Crocmagnon/claude-chef-ui/pull/177,
    branche `renvoi-chef-code`, worktree `.claude/worktrees/renvoi-chef`, CI verte. Le chef la
    fait relire (relecteur `review-177`) ;
  - consignes dans https://github.com/Crocmagnon/dotfiles/pull/53, branche `chef-md-renvoi`,
    worktree `~/Projects/github.com/Crocmagnon/dotfiles-wt-renvoi-chef`, relue, retouches
    poussées, marquée prête.
- **Décisions prises sans Gabriel** (dans l'état de la carte) :
  - « Note de ‹session› » ;
  - le rattrapage des renvois de moins de 30 jours ;
  - la ligne « retenue » en pause complète ;
  - pas de repli sur le geste pour une carte sans les champs de la note.
- **Écart avec la relecture de #53** : le chef demandait que le chef écrive aussi le dernier état
  de la carte avant de transmettre. Ce n'est pas repris, car seule la session vivante écrit cet
  état (règle de `chef.md`) : le chef déplace la carte, puis transmet dans le même tour.
- **Fils ouverts** :
  1. corriger les défauts de la relecture de #177, en commits séparés, puis marquer la PR prête ;
  2. après la fusion de #177 par le chef : réinstaller et redémarrer le serveur local (accord
     permanent), vérifier la migration 19 sur la vraie base et une carte renvoyée sur la page ;
  3. ouvrir un point `pr` pour que Gabriel fusionne #53, une fois #177 déployée ;
  4. après la fusion de #53, `chezmoi apply` des deux fichiers ;
  5. proposer à Gabriel de supprimer l'artefact de conception
     (https://claude.ai/artifact/GHHs4rmnRw37ZWLqLXbYbr).
- **Ne pas refaire** : la conception, les tests reproducteurs, la vérification de la purge à
  30 jours et du format des dates (`ts()`).
