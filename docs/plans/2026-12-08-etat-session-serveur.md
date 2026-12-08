# L'état d'une session calculé une seule fois, par le serveur : plan d'implémentation

> **Pour les sessions qui construisent :** une PR en brouillon par tâche, les tests d'abord, les
> corrections de relecture en commits séparés (`CLAUDE.md`). Cases `- [ ]` pour suivre. Sous-skill
> conseillé : `superpowers:executing-plans` (ou `subagent-driven-development`).

**But :** une seule définition, en Go dans le domaine, du rattachement ligne ↔ session et de
l'état d'une session ; la page, les contradictions et (plus tard) les blocages la lisent.

**Architecture :** une fonction `board.Join` reprend `joinSessions` et `stateOf` (`app.js`) sans
changer leurs règles et rend les sessions rattachées, groupées, avec leur état. Les contradictions
la lisent (tâche 1). `/api/sessions` rend ce rattachement à côté de la vue brute (tâche 2), puis
la page cesse de le calculer et relit la liste à chaque changement du tableau (tâche 3).

**Pile :** Go (bibliothèque standard), page en JS sans framework
(`internal/adapters/httpui/page/app.js`, tests `page_test.mjs` sous `node --test`).

**Conception :** `docs/plans/2026-12-08-etat-session-serveur-design.md`, approuvée par Gabriel le
08/12 (voie A). À lire avant toute tâche : ce plan ne répète pas ses raisons et ne la rediscute
pas. Le plan coupe sa PR « serveur et page » en deux (tâches 2 et 3), comme elle le permet.

**Carte jointe :** `chef-nom-du-chef-unique` : le rattachement reconnaît le chef par `-chef-name`,
et non plus par le nom `chef` en dur (tâche 1 pour le domaine et le serveur ; la page suit à la
tâche 3, quand son `joinSessions` disparaît).

## Contraintes globales

- **Rien ne change à l'écran** (mêmes états, mêmes cartes, même rangement, mêmes pastilles), sauf
  les écarts listés par la conception (§ 4, « Ce qui change à l'écran »).
- Les règles de `stateOf` et `joinSessions` passent **telles quelles** en Go ; chaque règle a son
  test.
- Le domaine trie la vue lui-même (`sessions.Sort`) avant de rattacher, sur une **copie** : sa
  tranche n'est pas modifiée, et l'ordre de l'appelant ne change pas le résultat tant que les
  sessions se distinguent par leur rang de `status` ou leur `StartedAt` (à rang et `StartedAt`
  égaux, `Sort` est stable et garde l'ordre reçu, comme la page aujourd'hui).
- L'assignée se retrouve **par id, jamais par nom** (règle « porter », ci-dessous).
- La dernière vue réussie de `claude agents` ne sert qu'à `/api/sessions` (adaptateur HTTP) ; les
  contradictions restent sur une vue inconnue quand `claude agents` échoue.
- Organisation Go du dépôt : le domaine n'importe aucun adaptateur ; les ports ne prennent que des
  types du domaine.
- `mise run lint` et `mise run test` verts avant chaque commit ; pas de `-count=1`.
- Tâches 2 et 3 : chacune une entrée de `CHANGELOG.md` sous « Non publié » (texte donné dans la
  tâche) ; la tâche 1 n'en a pas, rien n'y est visible.

## Décisions que la conception laissait au plan

| Question (conception, « Laissé au plan ») | Décision |
|---|---|
| Noms et forme | `board.Join`, `board.Joined`, `board.Entry`, `board.EntryState` (tâche 1) ; JSON de `/api/sessions` en tâche 2. |
| Ligne `reviewer` rattachée à la session du chef | **Reste ignorée** : une ligne de rôle `reviewer` n'est jamais « travaillée par », chef compris. Test en tâche 1. |
| « Un relecteur n'est pas l'assignée » | Exclusion par le nom de la ligne (`line.Name == it.Assignee`) **ou** la règle « porter » (`e.Carries(it.AssigneeID)`, début d'UUID compris). Une seule définition de « porter » pour l'assignée et pour l'exclusion ; elle contient la règle d'aujourd'hui (`line.sessionId == assigneeId`). |
| Chiffres | 35 ms et 36 ms : la même mesure. 3 500 dossiers : borne haute (≈ 750 avec 3 sessions vivantes). La relecture toutes les 3 s **passe par le même ordonnanceur** que les relectures sur changement du tableau : au plus une lecture par seconde **par onglet**, toutes causes confondues. La tâche 2 rechronomètre en Go. Une heure dans chaque réponse changerait **à chaque requête** (et non toutes les 2 s) : seule une vue périmée porte la sienne (`staleSince`), fixe tant que la panne dure. |
| Ligne supprimée, renommée ou neuve entre l'événement et la réponse | La page désigne une ligne **par son nom** (unique dans le tableau, clé de la table `sessions`) et la relit dans le tableau du moment : une entrée dont la ligne a disparu perd sa ligne (et disparaît si elle n'avait pas de session) ; une ligne neuve n'a pas d'entrée et ne s'affiche qu'à la réponse suivante (≤ 1 s). Test en tâche 3. |
| Une seule lecture à la fois | Un ordonnanceur unique `requestList()` (tâche 3) : une lecture en vol, au plus une en attente. |
| Nom du chef | `-chef-name` passe au serveur par `Deps.ChefName` (toujours rempli, même sans `-chef-dir`) ; vide vaut `chef`. |

## Points d'attention pour la relecture

Ce que la conception implique et qu'aucune règle ne dit noir sur blanc ; chacun a son test, dans
la tâche qui le porte.

1. **Deux sessions vivantes de même nom** (passation qui reprend le nom, l'ancienne pas encore
   arrêtée) dans un ordre de vue quelconque : même rattachement, même chef (tâche 1, `TestJoinIgnoresViewOrder`).
2. **La vue de l'appelant n'est pas modifiée** par le tri du domaine : `contradictionsEvent` et
   `/api/sessions` réutilisent la tranche (tâche 1, `TestJoinDoesNotMutateView`).
3. **Une réponse sur une vue inconnue** (serveur redémarré pendant une panne de `claude agents`) ne
   remplace pas la liste connue d'un onglet ouvert (tâche 2 et tâche 3).
4. **Une rafale d'événements du tableau** donne une lecture en vol et au plus une de plus, jamais
   deux boucles de relecture (tâche 3).
5. **Une ligne supprimée ou renommée** pendant la lecture ne casse pas le rendu (tâche 3).

## Fichiers

| Fichier | Tâche | Rôle |
|---|---|---|
| `internal/domain/board/join.go` (nouveau) | 1 | rattachement, état, assignée, relecteurs |
| `internal/domain/board/join_test.go` (nouveau) | 1 | les cas de `page_test.mjs` portés en Go |
| `internal/domain/board/contradictions.go` | 1 | lit `Joined` ; `sessionEnded`, `findSession`, `lineOf` disparaissent |
| `internal/domain/board/contradictions_test.go` | 1 | passe par `Join` ; cas nouveaux |
| `internal/adapters/httpui/contradictions.go`, `server.go` | 1 | `Join` avec le nom du chef ; `Deps.ChefName` |
| `cmd/claude-chef-ui/main.go` | 1 | `deps.ChefName = ho.name` |
| `internal/adapters/httpui/server.go` (ou `sessions.go` nouveau, au choix) | 2 | `/api/sessions` rend l'objet ; dernière vue réussie |
| `internal/adapters/httpui/server_test.go` | 2 | forme, vue périmée, vue inconnue, tableau illisible |
| `internal/adapters/httpui/page/app.js`, `page_test.mjs` | 2, 3 | lecture de l'objet (2) ; rattachement reçu, ordonnanceur (3) |
| `CHANGELOG.md` | 2, 3 | une entrée chacune (textes dans les tâches) |

---

### Tâche 1 : le rattachement et l'état dans le domaine ; les contradictions le lisent

Une PR : branche `feat/etat-session-domaine`. **La construction des blocages part de cette PR.**
Rien ne change à l'écran (la page garde son `joinSessions` jusqu'à la tâche 3).

**Interfaces :**

- Consomme : `board.Snapshot` (`Sessions`, `Chef.ChefSessionID`, `Items`), `board.SessionView`,
  `sessions.Sort`, `sessions.Session.Live()`.
- Produit, dans `internal/domain/board/join.go` :

```go
// EntryState : l'état d'une session tel que la page le montre.
type EntryState string

const (
	EntryStopped EntryState = "stopped"
	EntryDone    EntryState = "done"
	EntryBlocked EntryState = "blocked"
	EntryYou     EntryState = "you"
	EntryRun     EntryState = "run"
	EntryHold    EntryState = "hold"
	EntryIdle    EntryState = "idle"
)

// Entry : une session de la vue, une ligne du tableau, ou les deux rattachées.
type Entry struct {
	Session  *sessions.Session // nil : ligne sans session
	Line     *SessionLine      // nil : session sans ligne
	State    EntryState
	LineSays SessionState // l'état de la ligne quand il contredit State ; "" sinon
}

func (e Entry) Ended() bool                    // State vaut EntryStopped ou EntryDone
func (e Entry) Carries(id sessions.ShortID) bool // règle « porter » (ci-dessous) ; false pour id vide

// Joined : le rattachement. Known repris de la vue.
type Joined struct {
	Known       bool
	Chef        *Entry
	Live, Ended []Entry
}

func Join(s Snapshot, view SessionView, chefName string) Joined
func (j Joined) All() []Entry                  // Chef (s'il existe), puis Live, puis Ended
func (j Joined) Assignee(it Item) (Entry, bool) // première entrée de All() qui porte it.AssigneeID
func (j Joined) Reviewers(it Item) []Entry      // triés par nom de carte, comme la page

func Contradictions(ctx context.Context, s Snapshot, j Joined, forge Forge) map[ID][]Contradiction
```

Le contrat avec les blocages (conception § 1) est tenu ainsi : l'état au sens de la page est
`Entry.State` ; le `status` brut du processus est `Entry.Session.Status` ; l'assignée et les
relecteurs sont `Assignee` et `Reviewers` ; une vue inconnue est `Joined.Known == false`.

**Règles (reprises de `app.js`, sans changement) :**

- `stateOf(s, l, known)` (non exportée) : sans session, `stopped` si `known` et que la ligne a un
  `SessionID` et un état parmi `you`, `run`, `hold`, sinon l'état de la ligne, sinon `idle`. Avec session :
  `stopped` si `State` vaut `stopped` ou `failed`, ou si la session n'est pas vivante et que
  `State` n'est pas `done` ; `done` → `you`/`hold` de la ligne si la session vit, sinon `done` ;
  `WaitingFor == "permission prompt"` → `blocked` ; `Status` `waiting` → `you` ; `busy` → `run` ;
  sinon l'état de la ligne, sinon `you` si `State == "blocked"`, sinon `idle` (tout autre
  `Status` → `idle`).
- `LineSays` : l'état de la ligne s'il diffère de `State`, sauf `done` sur `stopped` ; vide sans
  ligne.
- Rattachement : ordre de `joinSessions` (trois passes : id exact ; début d'UUID pour les lignes à
  id de 8 caractères parmi les sessions sans id court ; nom, session vivante d'abord, une ligne
  avec id ne prenant par nom qu'une session sans id court). Chaque session ne sert qu'une fois.
- `chefName` vide vaut `chef` (défaut dans `Join` : un appelant qui l'oublie garde la règle
  d'aujourd'hui).
- Chef : la session vivante qui porte `ChefSessionID` (id court ou UUID), sinon la session vivante
  nommée `chefName`, sinon la session qui porte `ChefSessionID`. Sans `ChefSessionID`, seule la
  deuxième règle joue.
- Groupes : une entrée de session (hors chef) va dans `Live` si la session vit et que
  `!Ended()`, sinon dans `Ended`. Les entrées de session d'abord, dans l'ordre trié de la vue,
  puis les lignes orphelines dans l'ordre du tableau : `Live` si `!Ended()`, sinon `Ended`.
- Porter (`Carries(id)`) : `Line.SessionID == id`, ou `Session.ShortID == id`, ou
  (`Session.ShortID == ""` et l'UUID commence par `id`).
- Relecteurs d'une carte : parmi `Live` seulement, les entrées dont la ligne a `Role ==
  RoleReviewer`, `Item == it.ID`, `State != "done"`, et qui ne sont pas l'assignée
  (`Line.Name != it.Assignee` et `!e.Carries(it.AssigneeID)`). Triés comme la page
  (`reviewersOf`, `app.js` l. 1347, qui trie par `c.name`) : par le nom de la session, `(sans
  nom)` pour une session sans nom, et par le nom de la ligne pour une ligne sans session. Une
  fonction non exportée `cardName(e Entry) string` porte cette règle. Go compare les chaînes par
  octets (UTF-8) et la page par unités UTF-16 : les deux ordres ne diffèrent que pour des
  caractères hors du plan multilingue de base (emoji), écart accepté.
- Contradictions : « session arrêtée » si la carte demande une assignée (`needsAssignee`), que
  `j.Known`, que `AssigneeID != ""`, et que `Assignee(it)` est absente ou `Ended()`. « travaillée
  par » pour chaque entrée de `All()` dont la ligne cite la carte, n'est pas `done`, n'est pas de
  rôle `reviewer`, n'est pas l'assignée (même exclusion que les relecteurs) et n'est pas
  `Ended()` ; **triées par nom de ligne**, l'ordre d'aujourd'hui (le tableau rend ses lignes par
  nom, `sqlitestore/schema.go`, `order: "name"`). Pas l'ordre de `All()` : il suit le tri des
  sessions, et une session qui passe de `busy` à `idle` changerait l'ordre des phrases, donc le
  corps de l'événement `contradictions`, qui serait republié sans changement réel.

- [ ] **Étape 1 : écrire les tests de l'état (`join_test.go`)**

`TestStateOf`, en table : chaque assertion de `page_test.mjs` lignes 908 à 965 et 1045 à 1068
devient une ligne (session, ligne, `known`, état attendu). Les relevés `READINGS` deviennent des
`sessions.Session` (vivante = `Status` non vide). Exemples de lignes exactes :

```go
{name: "au repos, la ligne dit pourquoi (hold)", s: idle, l: line("hold"), known: true, want: EntryHold},
{name: "busy l'emporte sur la ligne done", s: busy, l: line("done"), known: true, want: EntryRun},
{name: "finie vivante, ligne you", s: doneAlive, l: line("you"), known: true, want: EntryYou},
{name: "finie morte, ligne you", s: doneDead, l: line("you"), known: true, want: EntryDone},
{name: "id absent de la vue", s: nil, l: lineWithID("abcd1234", "run"), known: true, want: EntryStopped},
{name: "id absent, vue inconnue", s: nil, l: lineWithID("abcd1234", "run"), known: false, want: EntryRun},
{name: "id absent, ligne done", s: nil, l: lineWithID("abcd1234", "done"), known: true, want: EntryDone},
{name: "status inconnu", s: &sessions.Session{State: "working", Status: "constructor"}, want: EntryIdle},
{name: "bloquée sans attente, sans ligne", s: &sessions.Session{State: "blocked", Status: "idle"}, want: EntryYou},
```

Plus `TestLineSays` : les quatre assertions du test JS « le rôle de la ligne et ce qu'elle dit
quand elle est contredite » (l. 1013).

- [ ] **Étape 2 : écrire les tests du rattachement (`join_test.go`)**

Un test Go par test JS, mêmes noms en français, mêmes données et mêmes attendus : `page_test.mjs`
l. 959 à 1011 et 1070 à 1160 (« carte : … » et « rattachement : … » qui appellent
`joinSessions`). Puis les cas que la conception ajoute :

- `TestJoinLineWithoutIDTakesAnySessionByName` : une ligne sans id se rattache par nom à une
  session **qui a** un id court.
- `TestJoinChefName` : avec `chefName = "pilote"`, la session vivante nommée `pilote` est le chef
  et une session nommée `chef` va dans `Live` ; avec `chefName = "chef"`, l'inverse ; avec
  `chefName = ""`, comme avec `"chef"`.
- `TestJoinIgnoresViewOrder` : deux sessions **vivantes** nommées `w`, sans id court, même
  `status`, `StartedAt` différents ; une ligne `w` sans id ; deux sessions **vivantes** nommées
  `chef`, sans `ChefSessionID`, `StartedAt` différents. Attendu : la ligne `w` est rattachée à la
  `w` la plus récente, et le chef est le `chef` le plus récent (l'ordre de `Sort`). Pour chaque
  permutation de la vue, `Join` rend le même résultat (`reflect.DeepEqual`). Sans le tri, le
  résultat suivrait l'ordre reçu : le test échoue si `Join` oublie `Sort`.
- `TestJoinDoesNotMutateView` : la tranche `view.Sessions` passée est identique après l'appel.
- `TestJoinUnknownView` : `Known: false`, aucune session, une ligne avec id en `run` → une entrée
  `Live`, état `run`, `Joined.Known == false`.
- `TestAssignee` : retrouvée par la ligne, par l'id court, par début d'UUID d'une session sans id
  court **et sans ligne** ; pas par le nom (une session nommée comme l'assignée, autre id → absente) ;
  le chef compris (une carte assignée au chef par son id court rend l'entrée `Chef`).
- `TestReviewers` : les cas des tests JS « backlog : … pastille … » l. 2062 à 2125 (rôle, `item`,
  ligne `done` exclue même si le processus travaille, session arrêtée ou finie exclue,
  l'assignée exclue par le nom seul ou par l'id seul), plus : un relecteur en sous-agent (ligne
  `reviewer` sans `SessionID`, orpheline, `run`) en est un ; une ligne `reviewer` rattachée au
  chef n'en est pas un ; une session interactive dont l'UUID commence par `AssigneeID` est exclue.
  Ordre : trois relecteurs, une session nommée `zz` dont la ligne s'appelle `aa`, une session
  nommée `mm` (ligne `mm`) et un sous-agent (ligne `bb`, sans session) → `bb`, `mm`, `zz` (nom de
  carte), et non `aa`, `bb`, `mm` (nom de ligne).
- `TestJoinGroupsOrder` : l'ordre des groupes, que la page affiche tel quel : dans `Live` et
  `Ended`, les entrées de session dans l'ordre de `sessions.Sort` (une `waiting`, une `busy`, une
  `idle` données dans le désordre), puis les lignes orphelines dans l'ordre du tableau.

- [ ] **Étape 3 : vérifier que les tests échouent**

Run : `go test ./internal/domain/board/ -run 'TestStateOf|TestLineSays|TestJoin|TestAssignee|TestReviewers'`
Attendu : échec de compilation (`undefined: Join`).

- [ ] **Étape 4 : écrire `join.go`**

Les signatures et les règles ci-dessus. `Join` copie `view.Sessions`, la trie par
`sessions.Sort`, rattache, désigne le chef, puis construit les entrées (copies des sessions et des
lignes : `Entry` ne pointe pas dans la tranche de l'appelant).

- [ ] **Étape 5 : vérifier que les tests passent**

Run : `go test ./internal/domain/board/`
Attendu : `ok`.

- [ ] **Étape 6 : passer les contradictions sur `Joined` (tests d'abord)**

Dans `contradictions_test.go`, le test appelle `Contradictions(ctx, snap, Join(snap, view, "chef"),
forge)` ; tous les cas existants restent verts sans changer leurs attendus. Ajouter :

```go
{name: "ligne sans id rattachée par nom à une session arrêtée : plus de travaillée par",
	item: card(ItemBuild), agents: []sessions.Session{working, {ID: "cccccccc-1111-4111-8111-111111111111", ShortID: "ccccccc3", Name: "autre", State: "stopped"}},
	lines: []SessionLine{{Name: "autre", State: "run", Item: "c"}}},
// Non-régression : l'ancien code ignorait déjà toute ligne reviewer ; ce cas passerait aussi sur lui.
{name: "ligne reviewer rattachée à la session du chef : ignorée",
	item: card(ItemBuild), agents: []sessions.Session{working, {ID: "dddddddd-1111-4111-8111-111111111111", ShortID: "ddddddd4", Name: "chef", Status: "busy", State: "working"}},
	lines: []SessionLine{review("chef", "ddddddd4", "c")}},
{name: "assignée interactive sans ligne, par début d'UUID", item: card(ItemBuild),
	agents: []sessions.Session{{ID: "aaaaaaa1-2222-4222-8222-222222222222", Status: "idle", State: "working"}}},
```

Et `TestContradictionsWorkedByOrder` : deux lignes `b-autre` et `a-autre`, fournies
**volontairement dans cet ordre** (le tableau réel les rend par nom : le test vérifie que le
domaine trie lui-même) qui citent la carte, sur deux sessions vivantes ; avec `b-autre` `busy` et `a-autre`
`idle`, puis l'inverse, le texte des contradictions vaut les deux fois `travaillée par a-autre`
puis `travaillée par b-autre`.

Les tests `TestContradictionsAsksForgeOnlyForCardsInProgress` et `TestContradictionsWithoutForge`
passent `Joined{}`. Run : `go test ./internal/domain/board/ -run TestContradictions` → échec de
compilation.

- [ ] **Étape 7 : réécrire `Contradictions`**

Nouvelle signature ; les règles « Contradictions » ci-dessus ; `sessionEnded`, `findSession` et
`lineOf` supprimés. Run : `go test ./internal/domain/board/` → `ok`. Un cas existant qui
changerait d'attendu est une alerte : le dire dans la PR, ne pas l'ajuster en silence.

- [ ] **Étape 8 : le serveur passe le nom du chef**

`Deps.ChefName string` (« nom de la session du chef, -chef-name ; vide : chef »), gardé dans
`server.chefName`. `contradictionsEvent` appelle `board.Join(snap, view, s.chefName)`. Dans
`cmd/claude-chef-ui/main.go`, `deps.ChefName = ho.name` hors du `if ho.dir != ""`. Le nom du
chef ne change aucune contradiction (il ne joue que sur les groupes et les relecteurs, et une ligne
`reviewer` n'en donne jamais) : son effet se teste à la tâche 2 (`TestSessionsChefName`). Run :
`mise run test` → vert.

- [ ] **Étape 9 : lint, commit, PR**

```bash
mise run lint && mise run test
git add internal/domain/board internal/adapters/httpui cmd/claude-chef-ui
git commit -m "Domaine : le rattachement des sessions et leur état, lus par les contradictions"
```

PR en brouillon. Sa description dit : les types exposés (l'encadré « Interfaces »), que la page ne
change pas encore, et tout cas de contradiction qui a changé. Pas d'entrée de `CHANGELOG.md` : rien
de visible (le nom du chef par `-chef-name` ne change rien avec le défaut `chef`). Prévenir la
session `reveil-chef` que la PR est ouverte.

---

### Tâche 2 : `/api/sessions` rend le rattachement

Une PR : branche `feat/etat-session-api`, après la fusion de la tâche 1. La page lit le nouvel
objet mais **garde son calcul** : rien ne change à l'écran, hormis l'onglet resté ouvert pendant
le déploiement (« Liste indisponible : réponse inattendue » jusqu'au rechargement).

**Interfaces :**

- Consomme : `board.Join`, `Joined.All`, `Joined.Assignee`, `Joined.Reviewers`, `Entry` (tâche 1).
- Produit, la réponse `200` de `GET /api/sessions` :

```json
{
  "known": true,
  "error": "claude agents : …",
  "staleSince": "2026-12-08T14:02:00Z",
  "sessions": [ /* sessionJSON, comme aujourd'hui, triées */ ],
  "chef": { "key": "…", "sessionId": "…", "line": "chef", "state": "run", "lineSays": "you" },
  "live": [ /* entrées */ ],
  "ended": [ /* entrées */ ],
  "items": { "<id de carte>": { "assignee": "<key>", "reviewers": ["<key>"] } }
}
```

- `error` et `staleSince` (RFC 3339, heure de la dernière lecture réussie) n'apparaissent **que**
  quand `claude agents` a échoué ; `staleSince` seulement si une vue réussie existe (alors
  `known` vrai, `sessions` est cette vue). Sans vue réussie : `known` faux, `sessions: []`.
- Une entrée : `key` vaut l'UUID de sa session, sinon `"line:" + nom de la ligne` ; `sessionId`,
  `line` et `lineSays` sont omis quand vides ; `chef` vaut `null` sans chef.
- `items` : toutes les cartes sauf `dropped`, seulement celles qui ont une assignée retrouvée ou
  au moins un relecteur ; `assignee` omis sans assignée, `reviewers` omis sans relecteur.
- Tableau illisible : `502 {"error": "…"}`. Sans tableau configuré (`Deps.Board` nil) : instantané
  vide.

- [ ] **Étape 1 : tests du serveur (`server_test.go`)**

- `TestSessionsJoined` : deux sessions (une avec ligne `run`, une sans), une ligne orpheline `run`,
  une carte assignée et un relecteur → `known: true`, pas de clé `error` ni `staleSince`, les
  `key` attendues, `items` exact, et `sessions` identique à l'ancienne forme (mêmes champs).
- `TestSessionsStaleView` : un lister qui réussit puis échoue → deuxième réponse `200`,
  `known: true`, `error` = message du lister, `staleSince` = heure de la première lecture,
  `sessions` = première vue ; deux réponses périmées successives ont **le même corps** ; un seul
  journal « vue périmée » pour les deux. Le serveur n'a pas d'horloge injectée : `staleSince` se
  vérifie par encadrement (heures relevées juste avant et juste après la première requête,
  tronquées à la seconde comme RFC 3339). Le journal se capte comme dans `server_test.go`
  l. 236 et 254 (`slog.SetDefault` sur un tampon, remis par `t.Cleanup`).
- `TestSessionsUnknownView` : un lister qui échoue dès le départ → `200`, `known: false`,
  `sessions: []`, `error`, entrées des seules lignes (une ligne avec id en `run` reste `run`).
- `TestSessionsChefName` : avec `Deps.ChefName = "pilote"`, la session vivante `pilote` est
  `chef` et une session vivante nommée `chef` est dans `live` ; sans `ChefName`, l'inverse.
- `TestSessionsListerError` (`server_test.go`, l. 271) attend aujourd'hui un `502` sur un échec du
  lister : il est **remplacé** par `TestSessionsUnknownView` ci-dessus.
- `TestSessionsBoardUnreadable` : `Board.Read` en erreur → `502` avec `error`.
- `TestContradictionsIgnoreStaleView` : après une vue réussie puis un échec du lister, l'événement
  `contradictions` ne signale pas « session arrêtée » pour une assignée absente (vue inconnue).

Les tests existants qui lisent `/api/sessions` comme un tableau passent à `body.sessions`.
Run : `go test ./internal/adapters/httpui/ -run 'TestSessions|TestContradictionsIgnoreStale'` →
échec.

- [ ] **Étape 2 : écrire le handler**

`server` garde, sous `s.mu`, `lastView []sessions.Session`, `lastViewAt time.Time` et
`servingStale bool`. Sur succès du lister : mémoriser, et si `servingStale`, journaliser
`slog.Info("liste des sessions : vue de nouveau à jour")`. Sur échec avec `lastView` : servir
`lastView`, et journaliser une fois `slog.Warn("liste des sessions : vue périmée servie", "lue",
lastViewAt, "âge", …)`. `view.Known` vaut vrai sur une vue périmée : c'est la page qui l'affiche ;
`contradictionsEvent` garde son propre appel au lister et ne lit jamais `lastView`. Les
sous-agents se calculent sur les sessions servies, comme aujourd'hui.

- [ ] **Étape 3 : la page lit l'objet, sans rien changer d'autre (`app.js`, tests d'abord)**

Dans `page_test.mjs`, un helper `served(agents, extra = {})` rend `ok({ known: true, sessions:
agents, chef: null, live: [], ended: [], items: {}, ...extra })` ; chaque `ok([...])` passé comme
réponse de `/api/sessions` devient `served([...])`. Nouveaux tests :

- « liste : une réponse qui n'est pas un objet avec sessions → réponse inattendue » (un tableau
  nu donne `Liste indisponible : réponse inattendue`).
- « liste : une vue périmée s'affiche avec son erreur » : `served([a], { error: "panne" })` → la
  carte de `a` est là et `list-error` dit `Liste indisponible : panne`.
- « liste : une vue inconnue ne remplace pas une liste connue » : `served([a])` puis
  `ok({ known: false, sessions: [], error: "panne", … })` → la carte de `a` reste, `loaded` reste
  vrai (« Sessions (1) »), `list-error` dit `Liste indisponible : panne`.
- « liste : une vue inconnue avant toute liste laisse la page non chargée » : « Sessions » sans
  compte, le message « aucune session » caché.

`refreshList` : refuser un corps qui n'est pas un objet avec `sessions` tableau ; une réponse
`known` faux ne touche ni `sessions` ni `loaded` si `loaded` est vrai ; sinon `sessions =
body.sessions` et `loaded ||= body.known`. `list-error` affiche `"Liste indisponible : " +
body.error` quand `error` est présent, vide sinon. Run : `mise run test-js` → vert.

- [ ] **Étape 4 : chronométrer un appel**

Sur le serveur local (skill `run`, ou `docs/install.md`), avec les sessions du moment :
`for i in $(seq 10); do curl -s -o /dev/null -w '%{time_total}\n' <url>/api/sessions; done`
(en-têtes d'authentification au besoin). Noter la médiane dans la PR. **Au-dessus de 100 ms**,
s'arrêter et le dire au chef : la conception sort alors les sous-agents de cette réponse, ce que
ce plan ne couvre pas.

- [ ] **Étape 5 : vérifier à l'œil, lint, commit, PR**

Page locale avant et après : mêmes cartes, mêmes états. `mise run lint && mise run test`.

```bash
git commit -m "/api/sessions rend les sessions rattachées et leur état"
```

Entrée de `CHANGELOG.md` sous « Non publié » : « `/api/sessions` rend un objet : la vue de
`claude agents`, les sessions rattachées à leur ligne avec leur état, l'assignée et les relecteurs
de chaque carte. Pendant une panne de `claude agents`, le serveur sert la dernière liste réussie
avec l'erreur. Un onglet ouvert pendant la mise à jour affiche « Liste indisponible : réponse
inattendue » jusqu'à ce qu'on le recharge. »

---

### Tâche 3 : la page lit le rattachement reçu

Une PR : branche `feat/etat-session-page`, après la fusion de la tâche 2. **La plus lourde** :
`page_test.mjs` change à beaucoup d'endroits.

**Interfaces :**

- Consomme : la réponse de `/api/sessions` (tâche 2).
- Produit, dans `app.js` :
  - `served` (la dernière réponse connue), à la place du calcul ;
  - `joinedFrom(resp, lines, chefMeta)` : construit `{ chef, live, ended }` de cartes **de la même
    forme qu'aujourd'hui** (`name, session, line, state: {key, label}, role, lineSays, repo, wt,
    where, now, nowAt, pr, offView`) plus `key` : session retrouvée par `sessionId` dans
    `resp.sessions`, ligne retrouvée par nom dans `lines`, mot du chef comme aujourd'hui. Une
    entrée dont la ligne n'existe plus perd sa ligne ; sans session non plus, elle est sautée ;
  - `assigneeCard(it)` et `reviewersOf(it)` gardent leur nom et leur rendu, mais lisent
    `served.items[it.id]` et retrouvent les cartes par `key` dans `joined` ;
  - `requestList()` : l'ordonnanceur unique des lectures de `/api/sessions`.

- [ ] **Étape 1 : adapter le faux DOM et les fixtures**

- Le faux DOM de `page()` : `setTimeout` rend un id unique non nul et `clearTimeout(id)` retire le
  timer. Aujourd'hui `timers` contient des fonctions et `clearTimeout` ne fait rien (id `1`) :
  `timers` devient une liste de `{ id, f }`, et `refresh()` appelle `timers.shift().f()`.
  Le timer de l'ordonnanceur se reconnaît **à sa fonction** (`f === runList`, ou `f.name ===
  "runList"`), pas à son délai : les timers du terminal (0 et 1000 ms) restent dans `delayed`, que
  lisent `page_test.mjs` l. 5061, 5087 et 5259-5267. Ce timer va dans une file `soon` ;
  `p.flushSoon()` la vide en appelant chaque fonction puis `await tick()`. `p.refresh()` (l. 188)
  devient `await tick(); timers.shift()(); p.flushSoon(); await tick();` : avec une horloge figée
  (`frozen`, `setClock`), la relecture des 3 s tombe moins d'une seconde après la lecture
  précédente et n'arme qu'un timer, que `refresh()` doit faire partir pour que les tests de la clé
  (l. 1828, 1837) voient leur lecture. Un délai nul n'arme pas de timer (appel direct, étape 3).
  L'horloge de l'ordonnanceur est celle de la page : `frozenAt` et `p.setClock`.
- `served(agents, extra)` : sans `live`/`ended`/`chef` fournis, chaque session donne une entrée
  `{ key: sessionId, sessionId, state: a.state0 ?? (a.live ? "idle" : "stopped") }`, en `live` si
  elle vit, sinon en `ended` (raccourci de fixture, sans rattachement : un test qui a des lignes
  donne ses entrées). Les tests du kanban (assignée, pastilles) donnent `items`. **Tout test qui
  dépend d'un état autre qu'`idle` ou `stopped`** donne `state0` à ses sessions : les relevés
  `READINGS` (l. 899-902 : `busy`, `doneAlive`, `done`, `permission`) et les fixtures qui portent
  `state: "done"`, `status: "waiting"` ou `waitingFor` attendaient de `stateOf` `run`, `done`,
  `you` ou `blocked` ; sans `state0`, le défaut les ferait échouer pour une mauvaise raison.
- Supprimer les tests JS qui appellent `stateOf` ou `joinSessions` (portés en Go à la tâche 1) ;
  garder ceux qui testent le rendu d'une carte, nourris d'une entrée reçue.

- [ ] **Étape 2 : écrire les tests nouveaux**

- « rattachement reçu : la carte montre l'état, le groupe et « sa ligne dit » du serveur ».
- « avant la première réponse : colonne des sessions vide, ni puce d'assignée ni pastille de
  relecteur » (`joinedFrom(null, …)` rend `{ chef: null, live: [], ended: [] }`, même avec des
  lignes au tableau et une carte assignée).
- « rattachement reçu : le kanban montre l'assignée et les relecteurs que donne `items` ».
- « rattachement reçu : une ligne supprimée avant la réponse ; l'entrée sans session disparaît,
  celle avec session perd sa ligne ; une ligne neuve n'a pas de carte avant la réponse
  suivante » (aucune exception, rendu complet).
- « liste : un changement du tableau relit la liste tout de suite si la dernière lecture a plus
  d'une seconde ».
- « liste : trois changements du tableau en 200 ms pendant une lecture → une seule lecture de plus,
  à la fin de la seconde » (compter `listFetches`).
- « liste : la relecture des 3 s passe par le même plafond » (une lecture déclenchée par le tableau
  à t, la relecture des 3 s prévue après elle, jamais deux lectures en vol).
- « liste : un battement seul (clé du tableau inchangée) ne relit pas la liste ».

Run : `mise run test-js` → échec.

- [ ] **Étape 3 : écrire l'ordonnanceur**

```js
let listInFlight = false; // une lecture de /api/sessions est en cours
let listAgain = false;    // une demande est arrivée pendant cette lecture
let listTimer = null;     // la lecture prévue à la fin de la seconde
let pollTimer = null;     // la relecture des 3 s
let listAt = -Infinity;   // début de la dernière lecture (Date.now())

// Une lecture en vol au plus ; les demandes qui arrivent pendant une lecture, ou moins d'une
// seconde après la précédente, se regroupent en une seule.
function requestList() {
  if (listInFlight) { listAgain = true; return; }
  if (listTimer) return;
  const wait = listAt + 1000 - Date.now();
  if (wait <= 0) runList();
  else listTimer = setTimeout(runList, wait);
}

async function runList() {
  clearTimeout(listTimer);
  listTimer = null;
  clearTimeout(pollTimer);
  pollTimer = null;
  listInFlight = true;
  listAt = Date.now();
  try {
    await readList(); // le corps de l'actuel refreshList, sans son finally
  } finally {
    listInFlight = false;
    // La liste sert d'horloge aux âges, ceux du tableau compris, même serveur injoignable.
    updateAges();
    const again = listAgain;
    listAgain = false;
    if (again) requestList();
    // requestList peut avoir lancé un runList imbriqué, qui a déjà armé son pollTimer.
    clearTimeout(pollTimer);
    pollTimer = setTimeout(requestList, 3000);
  }
}
```

`readList` reprend le `try`/`catch` de `refreshList` (qui disparaît) ; il n'arme aucun timer.
L'événement `board` appelle `requestList()` quand la clé du tableau change (pas sur un battement
seul). Le chargement de la page appelle `requestList()` : `listAt` vaut `-Infinity`, la première
lecture part tout de suite. Un `pollTimer` armé alors que `listAgain` vient de relancer une
lecture n'en double pas : `runList` l'annule en entrant.

- [ ] **Étape 4 : la page lit le rattachement**

`renderList` appelle `joinedFrom(served, board ? board.sessions : [], board ? board.chef : {})` ;
la clé de redessin de la liste et celle du kanban gardent les mêmes champs. Supprimer
`stateOf`, `joinSessions`, `lineStateOf`, `FROM_STATUS` et `LINE_STATES` s'ils ne servent plus.
`pauseTeam`, `counters`, `unfinished`, `railOrder`, `updateTitle` ne changent pas (ils lisent les
cartes). Run : `mise run test-js` → vert ; `grep -n "stateOf\|joinSessions" internal/adapters/httpui/page/app.js`
→ rien.

- [ ] **Étape 5 : vérifier à l'œil, lint, commit, PR**

Sur le serveur local, `main` (avant la tâche 3) puis la branche, avec les sessions du moment :
mêmes états, mêmes cartes, mêmes groupes, mêmes pastilles et puces du kanban ; une ligne
réécrite (`chef-board session set …`) change sa carte en une seconde au plus. Dire dans la PR ce
qui a été vu et ce qui ne l'a pas été. `mise run lint && mise run test`.

```bash
git commit -m "Page : l'état des sessions vient du serveur"
```

Entrée de `CHANGELOG.md` : « La page ne calcule plus l'état des sessions : elle lit celui du
serveur, le même que lisent les contradictions. Sans changement visible, sauf : une carte dont
l'assignée est une session interactive sans ligne montre sa puce ; avant la première réponse du
serveur, la colonne des sessions reste vide ; une ligne réécrite change sa carte après une lecture
de la liste (une seconde au plus). Le chef est reconnu par `-chef-name`, comme la relève. »

## Mesure du succès (conception)

- `grep stateOf app.js` ne trouve rien ; `sessionEnded` n'existe plus.
- Les blocages appellent `board.Join` sans copie ni table de cas commune.
- Sur la page, aucun état ne change par rapport à `main` : vérifié à l'œil, avant et après.
