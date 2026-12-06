# Les gestes de la page réveillent le chef : plan d'implémentation

> **Pour les agents :** sous-skill requise : superpowers:subagent-driven-development (recommandée)
> ou superpowers:executing-plans, tâche par tâche. Les étapes se cochent (`- [ ]`).

**But :** le chef se réveille environ une minute après le dernier geste de Gabriel sur la page
qui lui donne du travail (valider sans attente, renvoyer, changer la pause, répondre à un point),
par une seule attente `chef-board wait board`, et la page dit où en est chaque geste.

**Architecture :** le domaine écrit une ligne dans un journal des gestes (`Gesture`, table
`gestures`) dans la transaction du geste, et pose sur la ligne `chef` l'heure de la dernière
écriture de la page ; `wait board` (CLI) sort quand une réponse ou un geste attend et que cette
écriture a 60 s, puis pose sur la ligne `chef` le repère de ce qu'elle a rendu ; `gesture done`
marque le journal ; la page lit le journal et ces repères dans le JSON du tableau ; `chef.md`
remplace `wait replies` et le `Monitor` de pause.

**Pile :** Go 1.27 (`modernc.org/sqlite`), page HTML/JS sans bundler testée par `node --test`,
dotfiles chezmoi.

**Conception :** `docs/plans/2026-12-06-reveil-gestes-design.md` (à lire avant toute tâche ; elle
prime sur ce plan pour le comportement).

État : plan du 06/12 (session `reveil-plan`, carte `chef-reveil-gestes-page`).

## Contraintes globales

- Gestes journalisés, acteur `board.Gabriel` seulement : `validate` (`MoveItem` `validate →
  ready` d'une carte sans `Waiting`), `sendback` (`MoveItem` `trial → build`, avec la note),
  `pause` (`SetPause` depuis la page, quand le niveau change). Une écriture de la CLI n'en écrit
  jamais, `chef set --pause` compris.
- Toute écriture réussie dont l'acteur est Gabriel pose `PageWriteAt` (valider, reprendre,
  ranger, modifier, écarter, ajouter une carte, Vu, renvoyer, pause, répondre, Lu, ajouter un
  projet), même si elle ne change rien.
- Calme : 60 s par défaut (`--quiet`), sans borne haute. Une réponse non transmise compte comme
  un geste pour le réveil et ne sort plus tout de suite.
- Battements de `wait board` : `ListeningAt` et `GesturesListeningAt`, au départ puis toutes les
  30 s (`cli.ListeningBeat`), effacés à l'interruption. Page : sourd au-delà de 90 s ; traitement
  en cours tenu pour écoute pendant au plus 15 minutes après `HandlingAt`.
- Seul le chef marque (`gesture done|hold|release`, `ErrForbidden` sinon).
- Purge : gestes traités depuis plus de 30 jours (`boardRetention`), avec la purge existante.
- Textes de la page : ceux des tableaux du § 4 de la conception, mot pour mot ; heures de Paris
  (`parisTime`).
- Ordre de démarrage des cartes prêtes : celui de la colonne « Prêt » de la page,
  `board.CompareItemsInColumn` (tenu égal entre Go et la page par `column_order_test.go`) ;
  `list items --state ready` le suit dès la tâche 2.
- Une branche et une PR en brouillon par tâche ; corrections de relecture en commits séparés ;
  entrée `CHANGELOG.md` pour ce qui se voit ; `mise run lint` et `mise run test` verts.
- Pas de numéros de tâche dans ce que Gabriel lit (page, CHANGELOG, messages).

## Ordre de livraison

| Tâche | Livre | Fusion |
|---|---|---|
| 1 | journal, `PageWriteAt`, repères, purge (domaine, base) | dès la relecture passée ; **pas de tag seul** |
| 2 | `wait board`, `gesture done/hold/release`, `list gestures` (CLI) | après 1 ; un seul tag pour 1 et 2, puis installation (ci-dessous) |
| 3 | la page | **avec la PR dotfiles (tâche 4) ou après elle**, jamais avant |
| 4 | `chef.md` (PR dotfiles) | Gabriel, une fois 1 et 2 installées ; puis la bascule par le chef |
| 5 | retrait de `wait replies` | après la bascule de la tâche 4 |

Les tâches 3 et 4 se construisent en parallèle une fois la tâche 2 fusionnée.

**Couplage de schéma.** La migration 16 est faite par le premier binaire récent qui ouvre la base,
et un binaire plus ancien refuse ensuite la base (`Lazy.Update` et `OpenExisting` exigent la
version exacte ; `ErrSchemaTooNew`) : un serveur v0.8.0 sur une base en version 16 rend la page
illisible, et un `wait replies` ancien s'arrête en erreur. D'où :

- **un seul tag** pour les tâches 1 et 2 (aucun tag entre les deux) ;
- `chef-board` et `claude-chef-ui` de ce tag **installés ensemble** (`docs/install.md`), le
  serveur redémarré aussitôt, puis le chef **relance son attente** (`wait replies`, avec le
  nouveau binaire, jusqu'à la bascule de la tâche 4) ;
- **aucun tag ne contient la tâche 3 avant la bascule** de la tâche 4 ;
- le journal ne se remplit qu'une fois le serveur à jour (c'est lui qui écrit les gestes de la
  page).

## Points de relecture

Cas que la conception implique sans qu'un test de tâche les couvre d'office ; chacun a son test
dans la tâche indiquée.

1. **Bascule de pause pendant le traitement** (`full → start` puis `start → full` dans la minute,
   pendant que le chef traite le geste précédent) : le chef est réveillé, même si le niveau final
   est celui qu'il connaissait (tâche 1, `TestPendingWakePauseFlipDuringHandling` ; tâche 2,
   `TestWaitBoardWakesOnPauseFlipDuringHandling`, de bout en bout sur une vraie base).
2. **Un rangement qui dure** : une écriture qui ne réveille pas (rang) repousse le réveil, sans
   borne (tâche 1, `TestPendingWakeAnyPageWritePushesBack`).
3. **Les écritures de la CLI** (chef, sessions, `chef set --pause`) ne journalisent rien et ne
   touchent pas `PageWriteAt` (tâche 1, `TestCLIWritesDoNotJournal`).
4. **Une réponse arrivée pendant le traitement** ne tient pas le traitement ouvert, et un
   `gesture done` qui ne marque rien l'efface quand même (tâche 1,
   `TestForwardedClearsHandlingIgnoringLaterReply`, `TestGesturesDoneClearsHandlingWhenNothingLeft`).
5. **Un chef mort en plein traitement** : `wait board` relancée efface le vieux repère et rend à
   nouveau les gestes non traités (tâche 2, `TestWaitBoardClearsStaleHandling`) ; les `ID` du
   journal ne reviennent pas après une purge (tâche 1, `TestGestureIDsNotReusedAfterPurge`).

## Choix du plan (laissés au plan par la conception)

- **L'acteur des ports de la page** : `ReplyPoint`, `MarkItemRead`, `AddProject` et `SetPause`
  gagnent un paramètre `as string`, comme `MoveItem` ; la page passe `board.Gabriel`. Le domaine
  pose `PageWriteAt` et journalise seulement pour cet acteur ; un autre `as` reste sans effet (ni
  refus, ni journal, ni `PageWriteAt`). Pas de méthodes propres à la page :
  le même garde-fou que les autres ports.
- **Repère des réponses rendues** : un horodatage, `HandlingRepliesUpto`, la plus récente `At`
  des réponses rendues (nanosecondes en base) ; une réponse écrite après la lecture a une `At`
  plus récente.
- **Mention « retenu »** : `gesture hold <id>` (marque traité et retenu un `sendback` non traité)
  et `gesture release <id>` (efface la mention une fois le renvoi transmis à la reprise).
- **Export et import** : aucun export du tableau n'existe (l'import ne lit que l'export de
  l'ancienne page artifact, antérieur au journal) : le journal n'y entre pas. `Empty()` le compte,
  pour qu'un import ne se verse pas sur une base qui a des gestes.
- **Ordre des cartes prêtes** : « dans l'ordre de la page » est celui de la colonne « Prêt »
  (`CompareItemsInColumn`), alors que `list items --state ready` triait d'abord par projet ;
  `list items --state` sans `--project` passe à l'ordre de la colonne (tâche 2), pour que le chef
  démarre les cartes dans l'ordre que Gabriel voit.
- **Bandeau de pause en normal** : la conception ajoute la ligne du geste au bandeau, qui n'existe
  qu'en pause ; une reprise non traitée ne fait donc pas apparaître de bandeau (les cartes prêtes
  disent déjà « le chef la démarre à son prochain réveil… »).

---

## Tâche 1 : le journal dans le domaine et la base

Branche `reveil-journal`.

**Fichiers :**
- Créer : `internal/domain/board/gestures.go` (types, `MarkGesturesHandled`, `HoldGesture`,
  `ReleaseGesture`, `PendingWake`, `BeginBoardWait`, `SetBoardListening`, `MarkHandling`,
  `clearHandlingIfDone`, `pageWrite`)
- Modifier : `internal/domain/board/types.go` (`ChefMeta`, `Snapshot`), `ports.go` (`Tx`),
  `items.go` (`MoveItem`, `AddItem`, `SetItem`, `RankItem`, `MarkItemRead`), `replies.go`
  (`ReplyPoint`, `MarkForwarded`), `service.go` (`SetPause`, `AddProject`, `onlyItems`)
- Modifier : `internal/adapters/sqlitestore/schema.go` (migration 16, `gesturesT`, `chefT`,
  `tableNames`), `store.go` (`Tx`, `Read`, `Empty`, `Purge`), `lazy.go` (`Purge`)
- Modifier : `cmd/claude-chef-ui/main.go` (`purger`, journal de purge),
  `internal/adapters/httpui/items.go` et `points.go` (ports et appels avec `board.Gabriel`)
- Tests : `internal/domain/board/gestures_test.go` (nouveau), `service_test.go` (`memTx`),
  `replies_test.go`, `items_test.go`, `items_status_test.go` (nouvelles signatures),
  `cmd/chef-board/wait_test.go` (appels de `ReplyPoint`),
  `internal/adapters/sqlitestore/store_test.go`, faux des tests `httpui`

**Interfaces :**
- Produit (paquet `board`) :
  - `type GestureKind string` ; `GestureValidate = "validate"`, `GestureSendback = "sendback"`,
    `GesturePause = "pause"`.
  - `type GestureID int64`.
  - `type Gesture struct { ID GestureID; At time.Time; Kind GestureKind; Item ID; Note Line;
    PauseFrom, PauseTo PauseLevel; HandledAt time.Time; Held bool }` ; `func (g Gesture)
    Pending() bool` (`HandledAt` nul).
  - `ChefMeta` gagne `PageWriteAt`, `GesturesListeningAt`, `GesturesListeningSince`,
    `HandlingAt time.Time`, `HandlingUpto GestureID`, `HandlingRepliesUpto time.Time` ; aucun ne
    touche `UpdatedAt`.
  - `Snapshot.Gestures []Gesture` : tout le journal, par `ID` croissant.
  - `Tx` gagne : `AddGesture(Gesture) (GestureID, error)` (la base pose l'`ID`, `g.ID` ignoré) ;
    `Gesture(GestureID) (Gesture, bool, error)` ; `PutGesture(Gesture) error` (remplace par
    `ID`) ; `PendingGestures() ([]Gesture, error)` (non traités, `ID` croissant) ;
    `LastGestureID() (GestureID, error)` (0 : journal vide) ;
    `AnyUnforwardedReplyUpTo(at time.Time) (bool, error)` (faux pour `at` nul).
  - Signatures changées : `ReplyPoint(ctx, id ID, as, text string)`, `MarkItemRead(ctx, id ID,
    as string, newAt time.Time)`, `AddProject(ctx, as string, p Project)`, `SetPause(ctx, as
    string, p PauseLevel)`.
  - `MarkGesturesHandled(ctx, as string, upto GestureID) (int, error)`,
    `HoldGesture(ctx, as string, id GestureID) error`, `ReleaseGesture(ctx, as string, id
    GestureID) error`.
  - `type Wake struct { Replies []PendingReply; Gestures []Gesture; GesturesUpto GestureID;
    RepliesUpto time.Time }` ;
    `func PendingWake(s Snapshot, now time.Time, quiet time.Duration) (w Wake, dueAt time.Time,
    ok bool)`.
  - `BeginBoardWait(ctx) error`, `SetBoardListening(ctx, on bool) error`,
    `MarkHandling(ctx, w Wake) error`.
- Produit (`sqlitestore`) : `type PurgeCounts struct { Points, Done, Items, Gestures int }` ;
  `Purge(ctx, before) (PurgeCounts, error)` (`Store` et `Lazy`).

- [ ] **Étape 1 : tests du domaine qui échouent**

Dans `gestures_test.go` (sur `newMem()`, dont `memTx` gagne les méthodes du `Tx`) :
- `TestMoveItemJournalsValidate` : Gabriel passe une carte sans attente `validate → ready` →
  un geste `{Kind: validate, Item: id, At: maintenant}` non traité ; `PageWriteAt == maintenant`.
- `TestMoveItemValidateWithWaitingNotJournaled` : même geste sur une carte qui a `Waiting` →
  aucun geste, `PageWriteAt` posée.
- `TestMoveItemJournalsSendback` : Gabriel `trial → build` avec la note « le bouton ne répond
  pas » → geste `sendback`, `Note` égale.
- `TestSetPauseJournalsChange` : `SetPause(Gabriel, full)` puis `(Gabriel, full)` puis
  `(Gabriel, start)` → deux gestes : `{"" → full}`, `{full → start}`.
- `TestCLIWritesDoNotJournal` : avec `as = "chef"` ou un nom de session : `SetChef` avec
  `Pause`, `MoveItem` `ready → build`, `review → trial`, `AddItem`, `SetItem`, `RankItem`,
  `SetItemStatus` → journal vide, `PageWriteAt` nulle.
- `TestPageWritesStampPageWriteAt` : chaque écriture de Gabriel (`AddItem`, `SetItem`,
  `RankItem`, `MoveItem` `ready → validate`, `→ dropped`, `trial → done`, `MarkItemRead`,
  `ReplyPoint`, `AddProject`, `SetPause` au même niveau) pose `PageWriteAt` à l'horloge du
  moment, sans écrire de geste, et ne touche pas `ChefMeta.UpdatedAt`. Une écriture refusée ne
  la pose pas.
- `TestSetPauseUpdatedAt` : `SetPause(Gabriel, start)` depuis normal pose `ChefMeta.UpdatedAt`
  à maintenant, comme `SetChef` ; `SetPause(Gabriel, start)` à nouveau, plus tard, ne la bouge
  pas (seule `PageWriteAt` avance). **Changement voulu** : aujourd'hui `SetPause` passe par
  `SetChef`, qui pose `UpdatedAt` sans condition (`service.go`, `SetChef`) ; un niveau identique
  ne la bougera plus. `SetChef` (CLI) garde son comportement. Sans effet sur la page : le JSON
  porte `chef.updatedAt` (`board.go`), mais le script ne le lit pas, et `boardKeyOf` n'en a pas
  besoin (un niveau identique ne change rien à dessiner ; `pageWriteAt`, qui avance, suffit à
  changer la clé).
- `TestGesturesDoneMarksUpto` : gestes 1 à 3 ; `MarkGesturesHandled(chef, 2)` → rend 2, 1 et 2
  traités, 3 non ; rappel → rend 0.
- `TestGesturesDoneKeepsHandledGestures` : geste 1 retenu (`HoldGesture` à t1), geste 2 traité à
  t1 ; `MarkGesturesHandled(chef, 3)` à t2 → le geste 1 garde `Held` vrai et `HandledAt == t1`,
  le geste 2 garde `HandledAt == t1`, seul le 3 prend t2 (l'ordre `hold` puis `done` en dépend).
- `TestGesturesDoneRefusals` : `as = "w"` → `ErrForbidden` ; `upto = 0` ou `upto > LastGestureID`
  → `ErrInvalid`, message qui donne le dernier `ID`.
- `TestHoldAndReleaseGesture` : `HoldGesture` d'un `sendback` non traité → `HandledAt` posée,
  `Held` vrai ; sur un `validate`, ou un geste déjà traité → `ErrTransition` ; `ReleaseGesture`
  → `Held` faux, `HandledAt` gardée ; un second `ReleaseGesture` ne change rien et ne refuse pas ;
  `ID` inconnu → `ErrNotFound` ; acteur autre que le chef → `ErrForbidden`.
- `TestPendingWake` (table) : rien en attente → `ok` faux, `dueAt` nul ; un geste, `PageWriteAt`
  il y a 59 s → `ok` faux, `dueAt = PageWriteAt + 60 s` ; il y a 60 s → `ok` vrai, `Gestures`
  et `GesturesUpto` ; une réponse non transmise seule, même règle ; `PageWriteAt` nulle → calme ;
  réponses et gestes rendus ensemble, `RepliesUpto` = la plus récente `At` rendue.
- `TestPendingWakeAnyPageWritePushesBack` : geste `validate` à t0, `RankItem` de Gabriel à
  t0 + 50 s, puis à t0 + 100 s → à t0 + 130 s, `ok` faux ; à t0 + 160 s, `ok` vrai.
- `TestPendingWakePauseFlipDuringHandling` : `SetPause(Gabriel, full)` à t0 ; à t0 + 60 s,
  `PendingWake` rend le geste 1, `MarkHandling` ; à t0 + 70 s et t0 + 80 s, `SetPause(Gabriel,
  start)` puis `(Gabriel, full)` ; `MarkGesturesHandled(chef, 1)` → le repère du traitement est
  effacé ; à t0 + 139 s `ok` faux, à t0 + 140 s `ok` vrai avec les gestes 2 (`full → start`) et 3
  (`start → full`), `GesturesUpto == 3`, alors que `Chef.Pause` vaut toujours `full`.
- `TestMarkHandlingAndBegin` : `MarkHandling(w)` pose `HandlingAt`, `HandlingUpto`,
  `HandlingRepliesUpto` ; `BeginBoardWait` les efface et pose `GesturesListeningSince`,
  `ListeningAt` et `GesturesListeningAt` à maintenant ; `SetBoardListening(false)` efface les
  deux battements et garde `GesturesListeningSince`.
- `TestGesturesDoneClearsHandlingWhenNothingLeft` : traitement ouvert jusqu'au geste 2, gestes 1
  et 2 déjà traités par la passe → `MarkGesturesHandled(chef, 2)` rend 0 et efface le repère ;
  geste 2 encore non traité et `upto = 1` → le repère reste.
- `TestForwardedClearsHandlingIgnoringLaterReply` : traitement ouvert avec `RepliesUpto` = `At`
  de la réponse 0 ; une réponse 1 arrive plus tard ; `MarkForwarded(id, chef, 1)` → le repère
  est effacé, la réponse 1 reste à transmettre. Variante : `MarkForwarded` qui ne marque rien
  (déjà transmise) efface aussi le repère.
- `TestImportRefusedWhenGesturesExist` : une base qui n'a qu'un geste n'est pas vide pour
  `Import`.

- [ ] **Étape 2 : les lancer, les voir échouer**

Run : `go test ./internal/domain/board/`
Attendu : échec de compilation (`Gesture`, `PendingWake`… inconnus).

- [ ] **Étape 3 : implémenter le domaine**

`pageWrite(tx Tx, as string, now time.Time) error` pose `PageWriteAt` quand `as == Gabriel`,
appelé dans la transaction de chaque écriture de la page, après ses refus (une transaction qui
échoue n'écrit rien). `MoveItem` ajoute le geste après `PutItem`. `SetPause` n'appelle plus
`SetChef` : il lit la meta, applique le niveau comme `SetChef`, ajoute le geste si le niveau
change et que l'acteur est Gabriel, dans la même transaction (partager l'application du niveau
avec `SetChef`). `MarkForwarded` appelle `clearHandlingIfDone` même quand il ne marque rien.
`clearHandlingIfDone(tx)` efface les trois champs `Handling*` quand aucun geste non traité
n'a d'`ID ≤ HandlingUpto` et que `AnyUnforwardedReplyUpTo(HandlingRepliesUpto)` est faux.
`onlyItems` compte `Gestures`.

- [ ] **Étape 4 : les relancer, les voir passer**

Run : `go test ./internal/domain/board/`
Attendu : PASS.

- [ ] **Étape 5 : base, tests qui échouent**

Dans `store_test.go` :
- `TestMigrationAddsGesturesKeepsChef` : une base en version 15 (`writeOldBase`) avec une ligne
  `chef` (mot, pause, battement) écrite en SQL brut (le `board.Tx` que donne `writeOldBase` se
  transtype en `txn` pour atteindre la `*sql.Tx`) migre en 16 ; la ligne garde ses champs, les
  nouveaux sont nuls, le journal est vide.
- `TestGestureRoundTrip` : `AddGesture` rend 1 puis 2 ; `Read` rend les deux, champs égaux
  (`PauseFrom`, `PauseTo`, `Note`, `Held`) ; `PendingGestures` ne rend que les non traités ;
  `PutGesture` remplace ; `LastGestureID` ; les champs `Handling*` et `PageWriteAt` de la ligne
  `chef` font l'aller-retour.
- `TestAnyUnforwardedReplyUpTo` : réponses à t1 (non transmise) et t2 → vrai pour t1 et t2,
  faux pour t0 et pour le temps nul ; faux une fois t1 transmise.
- `TestPurgeGestures` : gestes traités il y a 31 et 29 jours, un non traité d'il y a 40 jours →
  seul le premier part, `PurgeCounts.Gestures == 1`.
- `TestGestureIDsNotReusedAfterPurge` : geste 1 traité, purgé ; le suivant reçoit l'`ID` 2.
- `TestEmptyCountsGestures` : une base qui n'a qu'un geste n'est pas vide.

- [ ] **Étape 6 : implémenter la base**

Migration 16 :

```sql
CREATE TABLE gestures (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at TEXT NOT NULL,
	kind TEXT NOT NULL,
	item TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	pause_from TEXT NOT NULL DEFAULT '',
	pause_to TEXT NOT NULL DEFAULT '',
	handled_at TEXT NOT NULL DEFAULT '',
	held INTEGER NOT NULL DEFAULT 0
) STRICT;
ALTER TABLE chef ADD COLUMN page_write_at TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN gestures_listening_at TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN gestures_listening_since TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN handling_at TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN handling_upto INTEGER NOT NULL DEFAULT 0;
ALTER TABLE chef ADD COLUMN handling_replies_upto TEXT NOT NULL DEFAULT '';
```

`AUTOINCREMENT` : un `ID` purgé ne revient jamais, sinon un vieux `--upto` marquerait un geste
neuf. `AddGesture` fait un `INSERT` sans `id` et rend `LastInsertId`. La purge supprime
`handled_at <> '' AND handled_at < ?`. `cmd/claude-chef-ui` journalise `gestes` avec les autres
compteurs.

- [ ] **Étape 7 : la page passe l'acteur**

Les ports `ItemWriter` et `PointWriter` (`httpui`) prennent les nouvelles signatures ; les
gestionnaires passent `board.Gabriel` ; les faux des tests suivent. Pas de changement visible.

- [ ] **Étape 8 : tout vérifier**

Run : `mise run lint && mise run test`
Attendu : vert.

- [ ] **Étape 9 : commit et PR en brouillon**

Pas d'entrée `CHANGELOG.md` : rien ne se voit encore. PR « Gestes : le journal des gestes de la
page (domaine et base) ».

---

## Tâche 2 : `wait board` et les commandes du journal

Branche `reveil-wait-board`. Après la tâche 1.

**Fichiers :**
- Modifier : `internal/adapters/cli/wait.go` (`WaitBoard`, sortie JSON), `parse.go` (specs),
  `run.go` (`gesture done|hold|release`, `list gestures`, champs de `get chef`, ordre de
  `list items --state`)
- Modifier : `cmd/chef-board/main.go` (`wait board` comme `wait replies` : `Lazy`, signaux)
- Tests : `internal/adapters/cli/wait_board_test.go` (nouveau), `parse_test.go`,
  `cmd/chef-board/wait_board_test.go` (nouveau, vraie base), `cmd/chef-board/main_test.go`
- Modifier : `CHANGELOG.md`

**Interfaces :**
- Consomme : tout l'**Produit** de la tâche 1.
- Produit :
  - `const DefaultQuiet = 60 * time.Second`.
  - `func WaitBoard(ctx context.Context, svc *board.Service, watch func(context.Context,
    func()) error, beat, quiet time.Duration, w io.Writer) error`.
  - Commandes : `wait board [--interval <durée>] [--quiet <durée>]` ; `gesture done --upto <id>
    --as chef` ; `gesture hold <id> --as chef` ; `gesture release <id> --as chef` ;
    `list gestures [--pending] [--json]`.
  - JSON de `wait board` (une ligne) :

    ```json
    {"replies": [<forme de wait replies : point, item, session, sessionId, kind, title, upto, replies>],
     "gestures": [{"id": 3, "at": "<RFC 3339 UTC>", "kind": "sendback", "item": "p-a",
                   "itemTitle": "…", "note": "…", "pauseFrom": "", "pauseTo": ""}],
     "gesturesUpto": 3}
    ```

    `replies` et `gestures` toujours des listes ; `gesturesUpto` 0 sans geste ; `item`,
    `itemTitle`, `note`, `pauseFrom`, `pauseTo` omis à vide ; `itemTitle` vide si la carte a
    été purgée.
  - JSON de `list gestures` : les mêmes champs, plus `handledAt` et `held` (omis à vide).
    Texte : colonnes `id`, `at`, `kind`, `item`, `note`, `pause` (`from→to`), `handled`, `held`.
  - `get chef --json` gagne `pageWriteAt`, `gesturesListeningAt`, `gesturesListeningSince`,
    `handlingAt`, `handlingUpto`, `handlingRepliesUpto` (omis à vide).

- [ ] **Étape 1 : tests de `WaitBoard` qui échouent**

Dans `wait_board_test.go` (faux store qui garde la meta du chef et un `Snapshot` modifiable,
comme `listenStore`) :
- `TestWaitBoardWaitsForQuiet` : un geste, `PageWriteAt` = maintenant, `quiet` 100 ms, horloge
  réelle → ne sort pas avant 100 ms, sort avant 1 s **sans** nouvelle écriture ni signal de
  `watch` (le minuteur du calme) ; JSON attendu ; `HandlingAt`, `HandlingUpto` posés.
- `TestWaitBoardRepliesWaitForQuietToo` : une réponse non transmise, `PageWriteAt` récente → ne
  sort pas tout de suite.
- `TestWaitBoardReturnsEverythingTogether` : deux réponses de deux points et trois gestes →
  une seule sortie, tout dedans, `gesturesUpto` le plus grand `ID`.
- `TestWaitBoardClearsStaleHandling` : la meta a un vieux `HandlingAt` (geste 1 rendu, non
  traité) → au départ le repère est effacé, `GesturesListeningSince` posée ; puis le geste 1 est
  rendu à nouveau.
- `TestWaitBoardBeats` : battements au départ puis à chaque `beat` (les deux champs) ; effacés à
  l'interruption, laissés à la sortie avec du travail (comme `wait replies`).
- `TestWaitBoardSurvivesUnavailableBase`, `TestWaitBoardFatalErrors` (`ErrSchemaTooNew`),
  `TestWaitBoardStopsOnCancel`, `TestWaitBoardWatchStoppedForNoReason` : comme ceux de
  `wait replies`.
- `TestWaitBoardMarkHandlingFailureStillReturns` : `MarkHandling` échoue → journalisé, le JSON
  sort quand même.

- [ ] **Étape 2 : les lancer, les voir échouer**

Run : `go test ./internal/adapters/cli/ -run WaitBoard`
Attendu : échec de compilation (`WaitBoard` inconnue).

- [ ] **Étape 3 : implémenter `WaitBoard`**

Même boucle que `WaitReplies` (sonde, battement, base indisponible), plus : `BeginBoardWait` au
départ (à la place du premier battement) ; à chaque lecture, `PendingWake(snap, svc.Now(),
quiet)` ; si `ok`, `MarkHandling` (échec journalisé), écrire le JSON, journaliser la sortie
(`slog.Info` : réponses, gestes, âge du plus ancien geste) et rendre nil ; si en attente mais pas
calme, réarmer un `time.Timer` à `dueAt − svc.Now()`, ajouté au `select`. L'interruption appelle
`SetBoardListening(false)`.

- [ ] **Étape 4 : les relancer, les voir passer**

Run : `go test ./internal/adapters/cli/ -run WaitBoard`
Attendu : PASS.

- [ ] **Étape 5 : commandes, tests qui échouent**

Dans `parse_test.go` : `wait board --quiet 2s --interval 1s` lu ; `--quiet` négatif ou nul
refusé ; `gesture done` sans `--upto` refusé ; `gesture hold` sans id refusé ; `list gestures
--pending` lu, `--pending` refusé sur une autre collection.

Dans `cmd/chef-board/main_test.go` (fixture existante) :
- `TestGestureCommands` : avec des gestes écrits par un `board.Service` sur la même base (acteur
  `board.Gabriel`) : `list gestures --json`, `--pending`, texte ; `gesture done --upto 2 --as
  chef` → « 2 gestes marqués traités » ; `--as w` → refus ; `gesture hold 3 --as chef`,
  `gesture release 3 --as chef`.
- `TestGetChefShowsHandling` : les nouveaux champs dans `get chef --json`.
- `TestListItemsStateUsesColumnOrder` : deux projets `a` et `b`, une carte prête de `b` datée et
  une de `a` sans date → `list items --state ready --json` rend celle de `b` d'abord
  (`CompareItemsInColumn`, l'ordre de la colonne « Prêt » de la page) ; avec `--project`, ou sans
  `--state`, l'ordre reste `CompareItems`.

Dans `cmd/chef-board/wait_board_test.go`, horloge réelle, vraie base en répertoire temporaire :
- `TestWaitBoardWakesOnPauseFlipDuringHandling` : un `board.Service` « page » (acteur Gabriel)
  pose la pause `full` ; `wait board --quiet 300ms --interval 20ms` sort avec le geste 1
  (`"" → full`), `gesturesUpto` 1 ; pendant le « traitement », la page pose `start` puis `full` ;
  `gesture done --upto 1 --as chef` ; `wait board` relancée sort, pas avant 300 ms après la
  dernière écriture de la page, au plus 3 s après, avec les gestes 2 (`full → start`) et 3
  (`start → full`), `gesturesUpto` 3.

- [ ] **Étape 6 : les lancer, les voir échouer ; implémenter ; les voir passer**

Run : `go test ./internal/adapters/cli/ ./cmd/chef-board/`
Attendu : d'abord échec (commandes inconnues), puis PASS. `gesture done` écrit « N gestes
marqués traités » ; `hold` et `release` n'écrivent rien en cas de succès. `list items` trie par
`CompareItemsInColumn` quand `--state` est donné sans `--project` : `entries(snap, coll)`
(`run.go`), qui trie aujourd'hui par `CompareItems` sans connaître les filtres, doit recevoir
`--state` et `--project` (ou un choix de tri) de son appelant `list` ; `get` n'est pas concerné.

- [ ] **Étape 7 : CHANGELOG, vérifier, commit, PR en brouillon**

`CHANGELOG.md` (l'entrée couvre le tag commun des tâches 1 et 2), en tête comme v0.8.0 :
« **Changement de schéma : sauvegarde la base avant de mettre à jour.** Cette version applique
la migration 16 (le journal des gestes et six colonnes de la ligne du chef), sans retour : un
binaire plus ancien refuse ensuite la base. Installe `chef-board` et `claude-chef-ui` ensemble et
redémarre le serveur. » Puis : « `chef-board wait board` attend les réponses et les gestes de la
page (carte validée, renvoi, pause), une minute après la dernière écriture de la page ;
`gesture done`, `gesture hold`, `gesture release` et `list gestures` tiennent le journal des
gestes. `list items --state <état>` sans `--project` range désormais les cartes comme la colonne
de la page, tous projets mêlés (avant : par projet, puis par colonne) ; avec `--project`, ou sans
`--state`, rien ne change. »
Run : `mise run lint && mise run test` → vert. PR « Gestes : chef-board wait board et le journal ».

Après la fusion : le tag commun des tâches 1 et 2 et l'installation décrits sous « Couplage de
schéma », avant la tâche 4.

---

## Tâche 3 : la page

Branche `reveil-page`. Après la tâche 2. **Ne fusionne qu'avec la PR dotfiles de la tâche 4, ou
après elle** (sinon un chef sur l'ancien `chef.md` ne marque jamais les gestes, et les lignes
resteraient « en attente »).

**Fichiers :**
- Modifier : `internal/adapters/httpui/board.go` (`chefJSON`, `gestureJSON`, `boardJSON`)
- Modifier : `internal/adapters/httpui/page/index.html` (fonctions ci-dessous, rendu des cartes
  prêtes, des cartes renvoyées, du bandeau, des alertes)
- Tests : `internal/adapters/httpui/board_test.go`, `page/page_test.mjs`
- Modifier : `CHANGELOG.md`

**Interfaces :**
- Consomme : `Snapshot.Gestures`, les champs de `ChefMeta` de la tâche 1.
- Produit (JSON du tableau) :
  - `chef` gagne `pageWriteAt`, `gesturesListeningAt`, `gesturesListeningSince`, `handlingAt`,
    `handlingUpto` (nombre, omis à 0), `handlingRepliesUpto` (omis à vide).
  - `gestures` : liste toujours présente, les gestes non traités et les traités depuis moins
    d'une heure (horloge du serveur), par `ID` ; champs `id`, `at`, `kind`, `item`, `note`,
    `pauseFrom`, `pauseTo`, `handledAt`, `held` (omis à vide).
- Produit (page, fonctions pures testées) :
  - `QUIET_MS = 60000`, `HANDLING_MAX_MS = 15 * 60000` ; `GESTURE_LATE_MS = REPLY_LATE_MS`.
    `QUIET_MS` est le calme par défaut de `wait board`, écrit en dur : un chef lancé avec un autre
    `--quiet` (essais) fausse la fin du calme que la page calcule, donc son alerte de retard.
    Le commentaire de la constante le dit.
  - `handlingOn(chef, now)` : `handlingAt` posé, depuis moins de 15 minutes.
  - `chefDeaf()` devient : `deafAt(listeningAt) && !handlingOn(chef)`.
  - `hearsGestures(chef, now)` : `gesturesListeningAt` de moins de 90 s, ou `handlingOn`.
  - `renderedGesture(g, chef)` : `handlingAt` posé et `g.id <= chef.handlingUpto`.
  - `readyReason(it, board, now)` → le texte du premier cas de la table « carte prête » de la
    conception (§ 4) ; « après « <titre> » » : la carte prête sans attente qui la précède dans
    l'ordre de la colonne « Prêt » (celui de `CompareItemsInColumn`, déjà suivi par la page),
    si elle existe.
  - `sendbackLine(it, board, now)` → la table « carte renvoyée » ; le geste est le `sendback`
    de plus grand `id` de la carte ; « renvoi pris par le chef à … » tant que `statusAt` de la
    carte n'est pas plus récent que `handledAt`.
  - `pauseGestureLine(board, now)` → la table « bandeau de pause », sur le geste `pause` non
    traité de plus grand `id` ; "" sans lui ; ajoutée au texte de `pauseBanner` seulement quand
    celui-ci n'est pas vide.
  - `lateGesture(g, board, now)` et `lateReply(r, board, now)` (remplace `lateReply(r, now)`) :
    la règle « Un geste en retard » de la conception.

- [ ] **Étape 1 : test Go qui échoue**

`TestBoardJSONGestures` (`board_test.go`) : un geste non traité, un traité il y a 59 minutes, un
il y a 61 minutes → seuls les deux premiers dans `gestures` ; champs et `chef.handling*` au
format attendu ; `gestures` vaut `[]` sans geste.

- [ ] **Étape 2 : le voir échouer, implémenter, le voir passer**

Run : `go test ./internal/adapters/httpui/ -run BoardJSON` → échec puis PASS.

- [ ] **Étape 3 : tests de la page qui échouent**

Dans `page_test.mjs` (une `test(...)` par ligne, heure de Paris) :
- `prête : en pause` ; `prête : le chef n'écoute pas` (pas de battement, pas de traitement) ;
  `prête : chef sur wait replies → à sa passe` (`listeningAt` récent, `gesturesListeningAt`
  absent) ; `prête : geste rendu → le chef la démarre` ; `prête : geste rendu, une carte la
  précède → après « … »` ; `prête : geste non rendu → bientôt (ton geste de 9 h 31)` ;
  `prête : sans geste → prochain réveil ou passe`.
- `prête : traitement de plus de 15 minutes sans battement → le chef n'écoute pas`.
- `renvoi : Held → retenu` ; `renvoi : pause complète et non traité → retenu` ;
  `renvoi : chef sourd aux gestes → à sa passe` ; `renvoi : rendu → le chef s'en occupe` ;
  `renvoi : non rendu → en attente depuis 9 h 31` ; `renvoi : traité → pris à 9 h 32` ;
  `renvoi : nouvel état écrit après → plus de ligne`.
- `bandeau : geste pause non rendu → pas encore pris (depuis 23 h 10)` ; `bandeau : rendu → le
  chef prend la pause en compte` ; `bandeau : sourd aux gestes → à sa passe` ; `bandeau : geste
  traité → texte d'avant`.
- `retard : pendant un traitement, aucune alerte de geste ni de réponse` ;
  `retard : écoute, calme fini il y a 5 min 1 s → alerte` ; `retard : calme fini il y a 6 min mais
  wait board relancée il y a 4 min → pas d'alerte` ; `retard : sourd aux gestes → pas d'alerte de
  geste, réponse mesurée depuis son heure`.

- [ ] **Étape 4 : les voir échouer, implémenter, les voir passer**

Run : `mise run test-js` → échec puis PASS. Le style suit l'existant (`kcol-pause`, alertes des
réponses) ; `lateKey` compte aussi les gestes en retard, `hearsGestures(chef)` et
`handlingOn(chef)`, pour que `updateAges` redessine quand ils basculent avec le temps (sinon
« à sa passe » et « le chef s'en occupe » restent figés) ; `boardKeyOf` ignore
`gesturesListeningAt` comme `listeningAt` (il change toutes les 30 s), mais garde le passage
d'écoute à sourd. Test : `redessin : hearsGestures qui bascule après 90 s sans battement
change lateKey`, et de même pour `handlingOn` après 15 minutes.

- [ ] **Étape 5 : essai sur la pile locale**

Lancer le serveur sur une base d'essai (`run` du dépôt), valider une carte, attendre : la carte
dit « le chef la démarre à sa passe » sans `wait board`, puis « bientôt (ton geste de …) » avec
`chef-board wait board --quiet 10s` lancé à la main, puis « le chef la démarre » à sa sortie.
Le rapport dit ce qui a été vu.

- [ ] **Étape 6 : CHANGELOG, vérifier, commit, PR en brouillon**

`CHANGELOG.md` : « La page dit pourquoi une carte prête ne part pas encore, où en est un renvoi,
et si le chef a pris la pause ; un geste resté plus de 5 minutes sans être pris passe en alerte. »
Run : `mise run lint && mise run test` → vert. PR « Page : où en sont mes gestes », marquée « ne
pas fusionner avant la PR dotfiles du chef ».

---

## Tâche 4 : `chef.md` passe à `wait board` (PR dotfiles)

Dépôt chezmoi (`~/.local/share/chezmoi`), fichier `dot_claude/agents/chef.md`. Après
l'installation de `chef-board` de la tâche 2. **Gabriel fusionne** ; rien n'est appliqué
(`chezmoi apply`) avant sa fusion.

**Changements** (§ 3 de la conception, sections de `chef.md`) :

- **Page replies** devient l'attente `wait board` : lancée en fond au démarrage, relancée à la
  fin de tout tour où elle ne tourne plus, arrêtée par l'ancien chef à la passation. À sa sortie,
  dans cet ordre : (1) les réponses (transmettre, `point forwarded`) ; (2) relire
  `list gestures --pending` et sauter les gestes déjà traités, relire `get chef --json` et les
  cartes citées ; les `pause` d'abord (l'état relu décide, du niveau connu au niveau en cours ;
  un passage vers normal démarre toutes les cartes prêtes ; une reprise depuis la pause complète
  transmet les renvois retenus de `## Passation` puis `gesture release`), puis les `sendback`
  (transmettre ou relancer ; en pause complète : dans `## Passation` et `gesture hold`), puis les
  `validate` (démarrer toutes les cartes prêtes sans attente, pause relue avant chaque
  lancement) ; (3) `gesture hold` des renvois retenus d'abord, puis `gesture done --upto
  <gesturesUpto> --as chef`, **sauté quand `gesturesUpto` vaut 0** (réveil sur des réponses
  seules ; la commande refuse `--upto 0`) ; (4) relancer `wait board`. Tour sans texte dans le
  chat. Un renvoi transmis deux fois après un arrêt en plein traitement est accepté.
- **Starting work** : « take the first card » devient « démarre toutes les cartes prêtes sans
  attente, dans l'ordre de `list items --state ready` (celui de la colonne « Prêt » de la page
  depuis la tâche 2) », à chaque réveil comme à chaque passe.
- **Pause** : le `Monitor` disparaît ; un passage vers normal démarre toutes les cartes prêtes ;
  un renvoi pendant la pause complète est retenu (`## Passation`, `gesture hold`).
- **Waiting** : l'exception à « Never wait unbounded or poll in a loop » passe du `Monitor` à
  `wait board`.
- **La passe de 30 minutes** traite aussi `list gestures --pending` par la même procédure, calme
  fini ou non, et les marque.
- Toute mention de `wait replies` et du `Monitor` de pause dans le fichier.

- [ ] **Étape 1 : écrire le changement** sur une branche du dépôt chezmoi, `chezmoi diff
  ~/.claude/agents/chef.md` montre exactement ces sections.
- [ ] **Étape 2 : relecture indépendante** (le chef la lance), corrections en commits séparés.
- [ ] **Étape 3 : PR dotfiles**, ouverte avec dans sa description la bascule ci-dessous ; Gabriel
  fusionne, puis `chezmoi apply ~/.claude/agents/chef.md`.
- [ ] **Étape 4 : la bascule, une seule fois, par le chef** qui relit `chef.md` (dans cet ordre) :
  1. `chef-board list gestures --json` : noter le dernier `id` (N) ;
  2. une dernière passe à l'ancienne : renvois lus sur les cartes, état de la pause ;
  3. `chef-board gesture done --upto N --as chef` (si N > 0) ;
  4. arrêter `wait replies` et le `Monitor` de pause, lancer `chef-board wait board` en fond.
  Un renvoi fait entre (1) et (2) sera transmis deux fois : accepté.
- [ ] **Étape 5 : fusionner la PR de la page** (tâche 3) une fois la bascule faite.

Vérification réelle : une carte validée sur la page démarre en une à deux minutes ; une pause
posée sur la page est relayée sans `Monitor` ; un renvoi est transmis une seule fois.

---

## Tâche 5 : retrait de `wait replies`

Branche `reveil-retrait-wait-replies`. Après la bascule de la tâche 4.

**Fichiers :**
- Modifier : `internal/adapters/cli/wait.go` (retirer `WaitReplies`, garder `pendingOutputs`
  pour `WaitBoard`), `parse.go` (spec `wait replies`), `cmd/chef-board/main.go`
- Supprimer : les tests de `WaitReplies` (`wait_test.go`, `wait_beat_test.go`) dont `WaitBoard`
  a déjà l'équivalent ; garder les faux qu'il utilise
- Modifier : `internal/domain/board/service.go` (retirer `SetListening`, remplacée par
  `SetBoardListening`), le texte de `point forwarded --upto` (« celles que wait board a
  rendues »), `CLAUDE.md` si une mention reste
- Modifier : `CHANGELOG.md`

- [ ] **Étape 1 : test qui échoue** : `TestWaitRepliesRemoved` (`cmd/chef-board/main_test.go`) :
  `chef-board wait replies` sort en erreur et le message renvoie à `wait board`.
- [ ] **Étape 2 : le voir échouer, retirer, le voir passer.**
  Run : `mise run lint && mise run test` → vert ; `grep -rn "wait replies" --include=*.go .`
  ne rend rien.
- [ ] **Étape 3 : CHANGELOG, commit, PR en brouillon** : « `chef-board wait replies` est retirée :
  `wait board` la remplace. »

---

## Mesure du succès

Une semaine après la bascule (conception, § Mesure du succès) : délai entre `StateAt` de « prête »
et celui de `design` ou `build`, chef à l'écoute et hors pause, vers une à deux minutes ; aucun
geste resté plus de 5 minutes non traité alors que le chef écoutait (`list gestures --json`).

## Handoff

État au 06/12, 16 h 45 (session `reveil-build`, carte `chef-reveil-gestes-page`) : un instantané,
l'état courant est dans la carte du tableau (`chef-board get items chef-reveil-gestes-page --json`).
Passation vers une session neuve pour la **tâche 5**, qui ne démarre qu'après la bascule.

- **Tâches 1 et 2** : fusionnées (#158, #159), publiées dans **v0.9.0** (tag sur `e88c735`, #161),
  déployée en local par le chef à 16 h 25 (migration 16 faite, sauvegarde
  `board.db.avant-v0.9.0-20261206-1625`). La PR dotfiles de montée de version (#48) est fusionnée.
- **Tâche 3 (la page)** : PR #160 (`reveil-page`), **en brouillon**, tête `fc8b9dc`, relue puis
  retouchée (D1 renvoi retenu gardé dans le JSON jusqu'au `gesture release`, D2 ligne du geste de
  pause sur sa propre ligne, D3 tests de `lateKey` isolés). Revérification par `review-160` en
  cours à 16 h 45 (verdict : la carte). **Ne fusionne qu'après la bascule** ; aucun tag ne la contient avant. Son
  CHANGELOG est dans une section « Unreleased » au-dessus de v0.9.0. Choix de forme fait sans
  Gabriel : une seule forme d'heure dans le bandeau de pause (« 16:30 »), au lieu de « 16 h 30 »
  de la conception ; le chef l'accepte.
- **Tâche 4 (`chef.md`)** : PR dotfiles #49 (`chef-md-wait-board`), tête `2c25d29`, relue et
  retouchée (relâche en reprise, `--upto` à la passe, un seul `gesture hold`). **Gabriel
  fusionne, et cette fusion est encore attendue à 16 h 45** ; ensuite `chezmoi apply ~/.claude/agents/chef.md` si `chezmoi diff` ne montre que ce
  changement, puis **la bascule par le chef** (étape 4 de la tâche 4, dans l'ordre : dernier `id`
  du journal, dernière passe à l'ancienne, `gesture done --upto N`, arrêt de `wait replies` et du
  `Monitor`, `wait board` en fond). Seulement après : fusion de #160 (le chef fusionne sous sa
  règle).
- **Tâche 5 (retrait de `wait replies`)** : à faire, branche `reveil-retrait-wait-replies`, après
  la bascule ; le texte de la tâche ci-dessus fait foi (test `TestWaitRepliesRemoved` rouge puis
  vert, retrait de `WaitReplies` et de `SetListening`, CHANGELOG, PR en brouillon). Sortira dans un
  tag ultérieur. Après le retrait, `chef-board wait replies` sort en erreur et renvoie à `wait
  board`.
- **Remarques laissées, hors périmètre** : (a) `WaitBoard` n'appelle `BeginBoardWait` qu'au départ :
  base indisponible à ce moment-là, le vieux repère de traitement n'est pas effacé et la page
  affiche « le chef s'en occupe » jusqu'à 15 minutes ; (b) `MarkItemRead` ne valide pas `as` avec
  `checkID`. Les deux sont dans la carte `chef-wait-board-base-indispo`, à valider par Gabriel : ne
  les traite pas dans la tâche 5 sans qu'elle soit prête.
- **Vérifié pour de vrai** : essai de bout en bout de la page sur une instance séparée (base
  jetable, `-listen` local avec basic auth) : de « à sa passe » (chef sur `wait replies`) à « le
  chef la démarre » après `wait board --quiet 10s` ; capture chromium headless du bandeau à 390 et
  1280 px. **Non vérifié** : Firefox et Safari ; `chef.md` joué par un vrai chef (c'est la bascule).
- **Décidé, à ne pas rouvrir** : celles de la conception et du plan (voir ci-dessus) ; l'heure du
  bandeau de pause ; `list items --state` sans `--project` par `CompareItemsInColumn`.
- **Ce qui est propre à cette machine** : le mode auto refuse la migration de la vraie base, la
  copie de binaires construits hors du clone et `pkill -f` large (il pouvait tuer le `wait replies`
  du chef) ; l'exception existante est `go install` depuis un clone sur `origin/main`, arbre
  propre, puis `chef-board list chef`, puis `systemctl --user restart claude-chef-ui`. Pour
  essayer le serveur : instance séparée avec `-listen 127.0.0.1:<port>`, `CLAUDE_CHEF_UI_HASH`
  (bcrypt, coût 10 au moins), `-db` jetable créée d'abord par un `chef-board` (`chef set`), basic
  auth `gabriel` ; l'option `-socket` n'écrit pas.
- **Worktrees et branches de cette session** (à retirer une fois les PR fusionnées, avec
  `git worktree remove`) :
  - `~/Projects/github.com/Crocmagnon/claude-chef-ui/.claude/worktrees/reveil-build` : worktree de
    cette session, branches locales `reveil-page` (#160), `reveil-journal` (tâche 1, fusionnée, à
    supprimer), `reveil-wait-board` (fusionnée, à supprimer), `release-v0.9.0` (fusionnée, à
    supprimer), `reveil-handoff-tache5` (cette PR) ;
  - `~/Projects/github.com/Crocmagnon/claude-chef-ui/.claude/worktrees/review-160` : worktree du
    relecteur, HEAD détaché sur `fc8b9dc` (le chef le retire) ;
  - `~/Projects/github.com/Crocmagnon/dotfiles-wt-chef-wait-board` : branche `chef-md-wait-board`
    (#49).
- **Points ouverts** à 16 h 45 : aucun (le point d'approbation du déploiement a été fermé par le
  chef) ; les points du moment sont sur la carte.
- **Page de lecture** : https://claude.ai/artifact/Njny6Fxfs1BXCossTkDHBM (à supprimer sur un oui
  de Gabriel une fois la lecture finie).
