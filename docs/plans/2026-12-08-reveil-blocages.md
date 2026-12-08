# Les blocages réveillent le chef : plan d'implémentation

> **Pour les sessions qui construisent :** une PR en brouillon par tâche, les tests d'abord, les
> corrections de relecture en commits séparés (`CLAUDE.md`). Cases `- [ ]` pour suivre. Sous-skill
> conseillé : `superpowers:executing-plans` (ou `subagent-driven-development`).

**But :** quand l'une des quatre règles reste fausse (une carte en cours sans personne qui agit,
toutes ses PR closes, une session bloquée sans point, un point sans priorité), le chef est réveillé
environ une minute après, par `chef-board wait board --blockers`, sans compter sur ce que les
sessions écrivent.

**Architecture :** une fonction pure du domaine (`board.Blockers`) juge les règles sur
l'instantané du tableau, le rattachement des sessions (`board.Join`, #225) et l'état des PR. Une
boucle du serveur la lance toutes les 10 s, même sans page ouverte, lit l'état du chef dans la
queue de son transcript, et synchronise les épisodes dans une collection `blockers` de la base
(`Service.SyncBlockers`). `wait board --blockers` rend au chef les épisodes dus ; il les marque
traités (`blocker done`, `blocker note`). La page dit où en est chaque épisode.

**Pile :** Go (bibliothèque standard, `modernc.org/sqlite`), page en JS sans framework
(`internal/adapters/httpui/page/app.js`, tests `page_test.mjs` sous `node --test`), `chef.md` dans
la source chezmoi.

**Conception :** `docs/plans/2026-12-08-reveil-blocages-design.md` (#222), approuvée par Gabriel le
08/12. **À lire avant toute tâche** : ce plan ne répète pas ses raisons et ne la rediscute pas.
Les numéros de paragraphe (§ 1 à § 5) renvoient à elle.

## Contraintes globales

- Valeurs fixées par la conception, à reprendre telles quelles : vérification **toutes les 10 s**
  et sur changement du tableau ; fermeture d'un épisode après **30 s** sans être vu ; délai de
  **45 s** avant qu'un épisode soit dû (**0** pour la règle 2), réglable par une option du serveur ;
  battement de la vérification **au plus une fois par minute**, périmé au-delà de **3 minutes** ;
  alerte d'un épisode en retard après **5 minutes** ; cache de la forge à **45 s** ; un `user` resté
  sans réponse après une fin de tour tient le chef au travail **30 s** au plus ; purge des épisodes
  fermés depuis plus de **30 jours** (la rétention existante, `boardRetention`) ; le JSON du tableau
  porte les épisodes ouverts et ceux fermés depuis moins de **deux minutes**.
- Le mécanisme **n'ouvre aucun point, ne déplace aucune carte** ; il n'écrit que les épisodes, et
  sur la ligne du chef son état et ses battements.
- Aucune de ses écritures ne pose `PageWriteAt` ni ne touche `ChefMeta.UpdatedAt`.
- La synchronisation **n'écrit que ce qui change** : deux vérifications de suite sur le même état
  n'écrivent rien la seconde fois (la boucle est réveillée par ses propres écritures).
- L'état d'une session vient de `board.Join` (`Entry.State`, `Entry.Session.Status`,
  `Joined.Assignee`, `Joined.Reviewers`, `Joined.Known`), **sans copie** de ses règles.
- Organisation Go du dépôt : le domaine n'importe aucun adaptateur ; les ports ne prennent et ne
  rendent que des types du domaine ou des valeurs simples ; les adaptateurs ne s'importent pas.
- `mise run lint` et `mise run test` verts avant chaque commit ; pas de `-count=1`. Page :
  `mise run test-js`.
- Entrée de `CHANGELOG.md` sous « Non publié » pour les tâches 2, 3, 5 et 6 (texte dans la tâche) ;
  les tâches 1 et 4 n'ont rien de visible.

## Décisions que la conception laissait au plan

| Question (« Laissé au plan ») | Décision |
|---|---|
| Noms | `board.Blocker`, `BlockerID`, `BlockerRule` (le nom `Rule` est déjà pris par la collection des règles), `Finding`, `BlockerCheck`, `BlockerSync`, `ChefRest`, `BlockerChanges` ; table `blockers`. |
| Fondre les épisodes dans le journal des gestes | **Non** : collection à part, comme la conception le propose. |
| Qui écrit les épisodes | Une méthode du service sans acteur, `Service.SyncBlockers`, appelée par le seul serveur (comme `BeginBoardWait` pour `wait board`) ; le serveur la reçoit par un port `httpui.BlockerWriter`. |
| Export et import | **Sans objet** : `chef-board` n'a pas d'export, et l'import ne lit que l'ancienne page artifact. |
| Formes de commande | `chef-board blocker done <id>[,<id>…] [--listed] --as chef`, `chef-board blocker note <id> --text … --as chef`, `chef-board list blockers [--open] [--json]`, `chef-board wait board --blockers`. |
| L'épisode vu à la passe, jamais rendu par `wait board` | La conception fait traiter à la passe les épisodes de `list blockers --open`, mais `blocker done` ignore un id sans `NotifiedAt` (revérification de #222). **`--listed`** (la passe seulement) pose `NotifiedAt` sur les ids nommés qui n'en ont pas, puis les marque : le chef les a lus dans la liste. Sans `--listed`, un id sans `NotifiedAt` est ignoré. *(Choix de ce plan.)* |
| Le délai réglable « option du serveur », alors que `wait board` calcule ce qui est dû | Le serveur écrit le délai dans la ligne du chef (`BlockersDelay`) avec son battement ; `wait board` et la page le lisent (0 : 45 s). |
| Se souvenir qu'un `UnseenAt` vient d'une vue inconnue | Un champ de plus, `Unjudged` : à la première vérification qui juge de nouveau, un épisode non revu reçoit l'heure de cette vérification (§ 1, « vue inconnue »). |
| Ce qui est « dû », pour `wait board` et pour la page | Une seule définition en Go, `Blocker.DueAt(ChefMeta)` ; le JSON du tableau porte `dueAt`, la page ne le recalcule pas. |
| « Fini » sur la page (§ Objectifs) | La table du § 5 ne le dit pas : un épisode fermé **après avoir été rendu** garde deux minutes la ligne « réglé à 9 h 40 : <situation> » ; un épisode fermé sans avoir été rendu ne montre rien (il s'est réglé seul). *(Choix de ce plan.)* |
| Textes des situations | Fixés à la tâche 1. |
| « Ses épisodes ouverts se ferment à l'entrée en pause complète » | En pause complète, la règle 1 est jugée sans rien trouver : ses épisodes reçoivent `UnseenAt` à la vérification suivante (ils ne sont donc plus dus) et se ferment 30 s plus tard, par la synchronisation ordinaire, sans cas à part. |
| Retrait de `--blockers` | En deux temps (tâche 8) : l'option devient sans effet (blocages toujours rendus), puis, une fois `chef.md` sans elle, refusée avec un message. |

## Points d'attention pour la relecture

Ce que la conception implique sans le dire, le plus probable d'abord ; chacun a son test dans la
tâche qui le porte.

1. **Un blocage dû pendant le calme des gestes** : `wait board` sort avec les seuls épisodes ; les
   gestes et réponses encore dans leur calme restent non rendus, et `HandlingUpto` ne les couvre pas
   (tâche 3, `TestPendingWakeBlockersDuringQuiet`).
2. **La boucle réveillée par ses propres écritures** : une seconde synchronisation sur le même
   état n'écrit rien (tâche 2, `TestSyncBlockersIdempotent`).
3. **Un serveur redémarré** au milieu d'un épisode : la première vérification ne rouvre pas
   d'épisode en double, pose ou efface `UnseenAt` (tâche 2, `TestSyncBlockersAfterRestart`).
4. **Le transcript du chef en cours d'écriture ou à lignes énormes** : dernière ligne incomplète
   ignorée, ligne de 1,5 Mio lue, au-delà du plafond repli (tâche 4).
5. **Une relève du chef** : le serveur suit le nouveau chef dès qu'il vit ; sans transcript, son
   repos se compte depuis son `StartedAt` (tâche 5, `TestBlockersFollowNewChef`).

## Ordre, branches et coordination

| Tâche | Branche | Part de | Déployable seule |
|---|---|---|---|
| 1. Les règles (domaine) | `feat/blocages-regles` | `main` | oui (rien n'appelle la fonction) |
| 2. Les épisodes : base, synchronisation, CLI | `feat/blocages-episodes` | 1 fusionnée | oui |
| 3. `wait board --blockers` | `feat/blocages-wait` | 2 fusionnée | oui (sans l'option, rien ne change) |
| 4. Le repos du chef dans son transcript | `feat/blocages-repos-chef` | `main` (indépendante de 1 à 3) | oui (rien ne l'appelle) |
| 5. La boucle du serveur | `feat/blocages-serveur` | 2 et 4 fusionnées, **et la tâche 2 d'`etat-session-serveur`** | oui |
| 6. La page | `feat/blocages-page` | 5 fusionnée, **et la tâche 3 d'`etat-session-serveur`** | se déploie avec 7 ou après |
| 7. `chef.md` (dotfiles) | dans la source chezmoi | 3 et 5 **déployées** | PR que Gabriel fusionne |
| 8. Retrait de `--blockers` | `feat/blocages-sans-option` | 7 appliquée | deux PR |

Fichiers partagés avec la session `etat-build` (plan `2026-12-08-etat-session-serveur.md`, tâches 2
et 3) : `internal/adapters/httpui/server.go` (`Deps`, `New`), `cmd/claude-chef-ui/main.go`,
`internal/adapters/httpui/board.go`, `page/app.js`, `page/page_test.mjs`. D'où l'ordre ci-dessus ;
la tâche 5 ne touche à `/api/sessions` en rien, et **ne lit jamais la dernière vue réussie** que la
tâche 2 d'`etat-session-serveur` y garde.

> [!WARNING]
> La tâche 6 décrit `app.js` tel qu'il est sur `main` à l'écriture de ce plan (`5d04769`) ; la
> tâche 3 d'`etat-session-serveur`, en cours, le réécrit en partie (rattachement reçu du serveur,
> ordonnanceur des lectures). Avant d'écrire la tâche 6, relire les fonctions qu'elle nomme
> (`chefDeaf`, `handlingOn`, `deafAt`, `gestureWhen`, `boardKeyOf`, `offCardBlock`, la clé du
> kanban, le rendu des contradictions et des cartes de session) sur le `main` du moment, et adapter
> les noms sans changer les règles. La tâche 8 ne touche pas `app.js`.

## Fichiers

| Fichier | Tâche | Rôle |
|---|---|---|
| `internal/domain/board/blockers.go` (nouveau) | 1, 2, 3 | types, règles, `DueAt`, `DueBlockers` |
| `internal/domain/board/blockers_test.go` (nouveau) | 1, 3 | règles, échéance |
| `internal/domain/board/contradictions.go` | 1 | `PRsInProgress` extrait, réutilisé |
| `internal/domain/board/blockers_sync.go` (nouveau) | 2 | `SyncBlockers`, `MarkBlockersHandled`, `NoteBlocker` |
| `internal/domain/board/blockers_sync_test.go` (nouveau) | 2 | synchronisation, marquage |
| `internal/domain/board/types.go`, `ports.go` | 2 | `ChefMeta`, `Snapshot.Blockers`, méthodes de `Tx` |
| `internal/domain/board/service_test.go` | 2 | `memTx` : les méthodes nouvelles |
| `internal/domain/board/gestures.go`, `gestures_test.go` | 3 | `PendingWake`, `Wake`, `MarkHandling`, battements, `clearHandlingIfDone` |
| `internal/adapters/sqlitestore/schema.go`, `store.go`, tests | 2 | migration, table, `Tx`, purge |
| `internal/adapters/cli/parse.go`, `run.go`, `wait.go`, tests | 2, 3, 8 | commandes, sortie de `wait board` |
| `cmd/chef-board/main.go` | 3 | `--blockers` passé à `WaitBoard` |
| `internal/domain/sessions/transcript.go` | 4 | port `RestReader`, type `Rest` |
| `internal/adapters/transcripts/rest.go`, `rest_test.go` (nouveaux) | 4 | queue du transcript |
| `internal/adapters/httpui/blockers.go`, `blockers_test.go` (nouveaux) | 5 | la boucle |
| `internal/adapters/httpui/server.go`, `board.go`, `contradictions.go` | 5, 6 | `Deps`, câblage, JSON |
| `cmd/claude-chef-ui/main.go` | 2, 5 | journal de purge (`purgeEvery`) ; option, câblage, cache de la forge |
| `internal/adapters/httpui/page/app.js`, `page_test.mjs`, `page.css` (ou le style en place) | 6 | lignes de blocage |
| `~/.local/share/chezmoi/dot_claude/agents/chef.md` | 7, 8 | réveil et passe du chef |
| `CHANGELOG.md` | 2, 3, 5, 6, 8 | entrées |

## Tâches

### Tâche 1 : les règles, fonction pure du domaine

Une PR, branche `feat/blocages-regles`. Rien n'appelle encore la fonction.

**Interfaces :**

- Consomme : `board.Snapshot`, `board.Joined` et ses méthodes `Assignee`, `Reviewers`, `Entry.State`,
  `Entry.Session`, `Entry.Carries` (`join.go`) ; `prContradictions` et `needsAssignee` (non
  exportées, même paquet).
- Produit, dans `internal/domain/board/blockers.go` :

```go
type BlockerRule string

const (
	BlockerUnattended     BlockerRule = "unattended"      // règle 1
	BlockerPRsClosed      BlockerRule = "prs-closed"      // règle 2
	BlockerSessionWaiting BlockerRule = "session-waiting" // règle 3
	BlockerPointUntriaged BlockerRule = "point-untriaged" // règle 4
)

// Finding : une règle fausse. Subject : la carte (1, 2), le nom de la ligne de session (3), le
// point (4). Item : la carte concernée, vide sans carte.
type Finding struct {
	Rule          BlockerRule
	Subject, Item ID
	Situation     string
}

// BlockerCheck : ce qu'une vérification a jugé. UnjudgedRules : règles non jugées en entier (vue
// inconnue) ; UnjudgedItems : cartes dont la règle 2 n'est pas jugée (une PR d'état inconnu).
type BlockerCheck struct {
	Found         []Finding
	UnjudgedRules []BlockerRule
	UnjudgedItems []ID
}

func Blockers(s Snapshot, j Joined, prs map[string]PRState) BlockerCheck
func PRsInProgress(s Snapshot) []string // les PR des cartes en conception, construction, relecture

// Les situations, montrées au chef et sur la page.
const (
	SituationNoAssignee     = "sans session assignée"
	SituationStopped        = "session arrêtée"
	SituationDone           = "session finie"
	SituationHold           = "session en hold sans relecteur ni point"
	SituationIdle           = "session au repos sans relecteur ni point"
	SituationIdleLineRun    = "session au repos, ligne en run"
	SituationBlockedNoPoint = "session bloquée sans point"
	SituationYouNoPoint     = "session t'attend sans point"
	SituationUntriaged      = "point sans priorité"
)
```

**Règles :**

- **Règle 1**, pour chaque carte `needsAssignee` (conception, construction, relecture), seulement
  si `j.Known` (sinon `UnjudgedRules` contient `BlockerUnattended`) et si `s.Chef.Pause !=
  PauseFull` (en pause complète : jugée, rien de trouvé ; ses épisodes se ferment par la
  synchronisation). La carte va bien si l'un de ceci tient :
  - l'assignée `a, ok := j.Assignee(it)` agit : `a.State` vaut `EntryBlocked` ou `EntryYou`
    (règle 3), ou `EntryRun` avec `a.Session == nil || a.Session.Status == "busy"` ;
  - `len(j.Reviewers(it)) > 0` ;
  - un point ouvert a `Item == it.ID`, ou `it.Assignee != "" && Session == it.Assignee`, ou
    `SessionID != "" && SessionID == it.AssigneeID`.

  Sinon une `Finding{Rule: BlockerUnattended, Subject: it.ID, Item: it.ID}` dont la situation est,
  au premier cas : `AssigneeID == ""` → `SituationNoAssignee` ; assignée introuvable ou
  `EntryStopped` → `SituationStopped` ; `EntryDone` → `SituationDone` ; `EntryHold` →
  `SituationHold` ; `EntryRun` (processus pas `busy`) → `SituationIdleLineRun` ; sinon
  (`EntryIdle`) → `SituationIdle`.
- **Règle 2**, pour chaque carte `needsAssignee` seulement (celles dont `PRsInProgress` demande les
  PR à la forge) : si l'une de ses PR est absente de `prs` (état inconnu), la carte va dans
  `UnjudgedItems` ; sinon `prContradictions(it, prs)` ; une contradiction rendue donne
  `Finding{Rule: BlockerPRsClosed, Subject: it.ID, Item: it.ID, Situation: c.Text}` (« PR
  fusionnée », « fusionnée, à passer À tester », « PR fermée sans fusion »). Une carte sans PR
  n'est ni jugée fausse ni non jugée. **Une carte qui n'est plus en cours** (passée « À tester »,
  prête, faite, écartée) est jugée sans rien trouver, jamais non jugée : ses PR ne sont plus
  demandées, et son épisode de règle 2 doit se fermer par la synchronisation (30 s), pas rester
  ouvert jusqu'à la purge.
- **Règle 3**, seulement si `j.Known` (sinon `BlockerSessionWaiting` dans `UnjudgedRules`) : pour
  chaque entrée de `j.Live` qui a une ligne (le chef, à part dans `j.Chef`, n'en est jamais), d'état
  `EntryBlocked` ou `EntryYou`, et qu'aucun point ouvert ne nomme (`p.Session == string(e.Line.Name)`
  ou `e.Carries(p.SessionID)`) : `Finding{Rule: BlockerSessionWaiting, Subject: e.Line.Name,
  Item: e.Line.Item}`, situation `SituationBlockedNoPoint` ou `SituationYouNoPoint`.
- **Règle 4** : chaque point ouvert de `Priority == 0` donne `Finding{Rule: BlockerPointUntriaged,
  Subject: p.ID, Item: p.Item, Situation: SituationUntriaged}`. Toujours jugée.
- Au plus une `Finding` par règle et sujet. Ordre : règle 1, 2, 3, 4, puis l'ordre du tableau.
- `Contradictions` appelle `PRsInProgress` au lieu de sa boucle (aucun attendu ne change).

- [ ] **Étape 1 : écrire les tests (`blockers_test.go`)**

`TestBlockers`, en table, chaque cas construit `Snapshot`, une vue, et appelle
`Blockers(snap, Join(snap, view, "chef"), prs)` ; il compare `Found` entier. Cas exacts :

| Cas | Attendu |
|---|---|
| carte `review`, assignée vivante en `hold` (`Status: "idle"`), sans relecteur ni point (l'exemple de Gabriel) | `{unattended, c, c, SituationHold}` |
| même carte, la session arrêtée (`State: "stopped"`) | `SituationStopped` |
| même carte, un relecteur `reviewer` vivant sur la carte | rien |
| même carte, un sous-agent relecteur (ligne `reviewer` sans `SessionID`, `run`) | rien |
| même carte, la ligne du relecteur `done` | `SituationHold` |
| même carte, un point ouvert `Item: c` | rien |
| même carte, un point ouvert sans carte, `Session` = l'assignée | rien |
| même carte, un point ouvert sans carte, `SessionID` = `AssigneeID` | rien |
| même carte, un point **fermé** `Item: c` | `SituationHold` |
| carte `build`, assignée `busy` | rien |
| carte `build`, assignée ligne `run`, processus `idle` | `SituationIdleLineRun` |
| carte `build`, assignée `Status: "waiting"` (t'attend) | rien en règle 1 ; règle 3 `SituationYouNoPoint` (sujet : la ligne) |
| carte `build`, assignée `WaitingFor: "permission prompt"` | règle 3 `SituationBlockedNoPoint` |
| carte `build`, assignée `State: "done"`, `Status: ""` (finie, processus terminé), ligne `run` | `SituationDone` |
| carte `design` sans `AssigneeID` | `SituationNoAssignee` |
| carte `design`, `AssigneeID` qu'aucune session ne porte | `SituationStopped` |
| carte `build`, une attente (`Waiting` non vide), assignée en `hold` | `SituationHold` (pas d'exemption) |
| carte `ready`, `trial`, `done` | rien |
| carte `trial`, deux PR fusionnées, **absentes de `prs`** (la forge ne les demande plus) | `Found` vide **et** `UnjudgedItems` vide (`TestBlockers` compare aussi `UnjudgedItems` et `UnjudgedRules` pour chaque cas) |
| pause complète, carte `review` en `hold` | rien, et `UnjudgedRules` vide |
| pause démarrage, même carte | `SituationHold` |
| vue inconnue (`Known: false`), carte `review` en `hold`, session `you` sans point | rien en règles 1 et 3 ; `UnjudgedRules == [unattended, session-waiting]` |
| carte `review`, deux PR fusionnées | règle 2 `{prs-closed, c, c, "fusionnée, à passer À tester"}` (et la règle 1 selon l'assignée) |
| carte `build`, une PR fusionnée, `MorePRs` | rien en règle 2 |
| carte `review`, une PR fusionnée, une absente de `prs` | `UnjudgedItems == [c]` |
| point ouvert sans priorité, sur la carte `c` | `{point-untriaged, p, c, SituationUntriaged}` |
| point ouvert de priorité 2 ; point fermé sans priorité | rien |
| session `you` sans ligne | rien (règle 3 exige une ligne) |
| session `you` avec ligne, un point ouvert `SessionID` = son id court | rien |
| la session du chef `waiting` | rien |

- [ ] **Étape 2 : vérifier l'échec**

Run : `go test ./internal/domain/board/ -run TestBlockers` → échec de compilation (`undefined: Blockers`).

- [ ] **Étape 3 : écrire `blockers.go`**, puis faire appeler `PRsInProgress` par `Contradictions`.

- [ ] **Étape 4 : vérifier**

Run : `go test ./internal/domain/board/` → `ok` (les tests des contradictions inchangés).

- [ ] **Étape 5 : lint, commit, PR**

```bash
mise run lint && mise run test
git add internal/domain/board
git commit -m "Domaine : les règles des blocages"
```

PR en brouillon ; sa description reprend l'encadré « Interfaces » et la table des situations.

---

### Tâche 2 : les épisodes : base, synchronisation, CLI

Une PR, branche `feat/blocages-episodes`, après la fusion de la tâche 1. Le serveur n'appelle pas
encore la synchronisation ; `list blockers` reste vide en production.

**Interfaces :**

- Consomme : `Finding`, `BlockerCheck`, `BlockerRule` (tâche 1).
- Produit, dans `types.go` et `blockers_sync.go` :

```go
type BlockerID int64

// Blocker : un épisode de blocage (§ 2). Identifié par Rule, Subject et Situation.
type Blocker struct {
	ID            BlockerID
	Rule          BlockerRule
	Subject, Item ID
	Situation     string
	StartedAt     time.Time
	UnseenAt      time.Time // première vérification qui ne l'a plus vu ou n'a pas pu le juger
	Unjudged      bool      // UnseenAt vient d'une vérification qui n'a pas pu le juger
	EndedAt       time.Time
	NotifiedAt    time.Time // posé par wait board (tâche 3) ou blocker done --listed
	HandledAt     time.Time
	Note          Line
}

func (b Blocker) Open() bool // EndedAt nul

// ChefMeta, champs ajoutés (aucun ne touche UpdatedAt) :
//   ChefBusy bool              // le chef travaille (lu dans son transcript, tâche 5)
//   ChefIdleSince time.Time    // passage au repos ; nul : au travail, ou aucun chef vivant
//   BlockersCheckedAt time.Time // battement de la vérification
//   BlockersDelay time.Duration // le délai que le serveur applique ; 0 : BlockerDelay
//   BlockersListeningAt time.Time // battement de wait board --blockers (tâche 3)
// Snapshot.Blockers []Blocker : tous les épisodes, par ID croissant.

const (
	BlockerCloseAfter = 30 * time.Second
	BlockerDelay      = 45 * time.Second
	BlockerBeat       = time.Minute
)

// ChefRest : l'état du chef à écrire. Busy faux et IdleSince nul : aucun chef vivant.
type ChefRest struct {
	Busy      bool
	IdleSince time.Time
}

type BlockerSync struct {
	Check BlockerCheck
	Chef  *ChefRest     // nil : ne rien changer (vue inconnue)
	// Checked : la vérification a réussi (tableau, claude agents) ; le battement n'est posé que
	// dans ce cas, au plus une fois par BlockerBeat, avec Delay.
	Checked bool
	Delay   time.Duration
}

type BlockerChanges struct{ Opened, Closed []Blocker }

func (s *Service) SyncBlockers(ctx context.Context, in BlockerSync) (BlockerChanges, error)
func (s *Service) MarkBlockersHandled(ctx context.Context, as string, ids []BlockerID, listed bool) (int, error)
func (s *Service) NoteBlocker(ctx context.Context, as string, id BlockerID, note Line) error
```

- `Tx` gagne : `AddBlocker(Blocker) (BlockerID, error)` (la base pose l'ID, AUTOINCREMENT),
  `Blocker(BlockerID) (Blocker, bool, error)`, `PutBlocker(Blocker) error`,
  `OpenBlockers() ([]Blocker, error)` (fermés exclus, par ID croissant).
- `clearHandlingIfDone` (dans `gestures.go`) ne vide aussi le traitement que si aucun épisode
  ouvert n'a `NotifiedAt` posé et `HandledAt` vide.

**Synchronisation (`SyncBlockers`, une transaction, `now = s.nowUTC()`)** : une clé est
(`Rule`, `Subject`) ; au plus un épisode ouvert par clé. Une clé est non jugée si sa règle est dans
`UnjudgedRules`, ou si c'est la règle 2 et que son sujet est dans `UnjudgedItems`.

| Calcul | Épisode ouvert de la clé | Écriture |
|---|---|---|
| trouvé | aucun | ouvrir, `StartedAt = now` |
| trouvé | même situation | si `UnseenAt` posé : l'effacer, `Unjudged = false` |
| trouvé | autre situation | fermer l'ancien (`EndedAt = now`) ; ouvrir le nouveau avec `StartedAt` = celui de l'ancien s'il n'était pas traité (`HandledAt` nul), sinon `now` |
| trouvé, clé non jugée | — | impossible : une clé non jugée ne produit pas de `Finding` |
| non trouvé, clé non jugée | ouvert | `Unjudged = true` (écrit seulement s'il était faux) ; `UnseenAt = now` s'il était nul, **gardé** s'il était déjà posé : un épisode déjà non vu qui passe en vue inconnue retrouve ses 30 s entières à la première vérification qui juge de nouveau (ligne suivante) |
| non trouvé, clé jugée | ouvert, `UnseenAt` nul ou `Unjudged` | `UnseenAt = now`, `Unjudged = false` |
| non trouvé, clé jugée | ouvert, `UnseenAt` posé, `!Unjudged`, `now - UnseenAt >= BlockerCloseAfter` | `EndedAt = now` |

Puis la ligne du chef, écrite seulement si un champ change : `in.Chef` non nil et différent de
(`ChefBusy`, `ChefIdleSince`), les heures comparées par **`time.Time.Equal`**, jamais par `==` ni
`!=` sur la structure (après un passage par SQLite, une heure revient en UTC à une autre précision :
`==` la croirait changée et réécrirait la ligne à chaque vérification, ce qui relance `Watch`) ; de
même pour toute heure d'un épisode que la synchronisation compare ; `in.Checked` et `now - BlockersCheckedAt >= BlockerBeat` →
`BlockersCheckedAt = now` ; `BlockersDelay = in.Delay` **dès qu'il diffère**, sans attendre le
battement (un serveur relancé avec un autre `-blockers-delay` l'applique à sa première
vérification). Enfin `clearHandlingIfDone` si un épisode
s'est fermé. Rend les épisodes ouverts et fermés (le serveur les journalise, tâche 5).

**Marquage :**

- `MarkBlockersHandled` : réservé au chef (`ErrForbidden` sinon) ; `ids` vide → `ErrInvalid` ; un
  id inconnu → `ErrNotFound`, rien n'est marqué. Pour chaque id : fermé ou déjà traité → ignoré ;
  `NotifiedAt` nul → ignoré, sauf `listed` (alors `NotifiedAt = now`) ; sinon `HandledAt = now`.
  Rend le nombre marqué ; appelle `clearHandlingIfDone`.
- `NoteBlocker` : réservé au chef ; note vide → `ErrInvalid` ; inconnu → `ErrNotFound` ; fermé →
  `ErrTransition` (« épisode fini : rien à noter ») ; sinon `Note = note`, `HandledAt = now` s'il
  était nul. Pas d'exigence de `NotifiedAt` : le chef l'a jugé.

**Base :** une migration (la suivante de `migrations`, jamais une publiée modifiée) :

```sql
CREATE TABLE blockers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	rule TEXT NOT NULL, subject TEXT NOT NULL, item TEXT NOT NULL DEFAULT '',
	situation TEXT NOT NULL, started_at TEXT NOT NULL,
	unseen_at TEXT NOT NULL DEFAULT '', unjudged INTEGER NOT NULL DEFAULT 0,
	ended_at TEXT NOT NULL DEFAULT '', notified_at TEXT NOT NULL DEFAULT '',
	handled_at TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX blockers_open ON blockers(ended_at);
ALTER TABLE chef ADD COLUMN chef_busy INTEGER NOT NULL DEFAULT 0;
ALTER TABLE chef ADD COLUMN chef_idle_since TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN blockers_checked_at TEXT NOT NULL DEFAULT '';
ALTER TABLE chef ADD COLUMN blockers_delay INTEGER NOT NULL DEFAULT 0; -- nanosecondes
ALTER TABLE chef ADD COLUMN blockers_listening_at TEXT NOT NULL DEFAULT '';
```

`blockers` entre dans `tableNames` (donc dans `Empty`), `Read` remplit `Snapshot.Blockers`, et
`Purge` supprime `ended_at <> '' AND ended_at < ?` (`PurgeCounts.Blockers`, journalisé par
`purgeEvery` : `"blocages", counts.Blockers`).

**CLI :**

- `blocker done <id>[,<id>…] [--listed] --as chef` : une liste d'entiers séparés par des virgules,
  chacun ≥ 1 (sinon : « blocage %q : des identifiants entiers à partir de 1, séparés par des
  virgules (chef-board list blockers) ») ; sortie `"%d épisode(s) marqué(s) traité(s)"` avec le
  `plural` existant (« épisode marqué traité » / « épisodes marqués traités »).
- `blocker note <id> --text … --as chef` (`text` lisible sur l'entrée standard comme les autres).
- `list blockers [--open] [--json]` : champs `id`, `rule`, `subject`, `item`, `itemTitle`,
  `situation`, `startedAt`, `unseenAt`, `unjudged`, `endedAt`, `notifiedAt`, `handledAt`, `note`,
  `open` (le filtre `--open` générique s'en sert) ; résumé texte : `id`, `open`, `rule`, `subject`,
  `situation`, `startedAt`, `handledAt`, `note`. `blockers` entre dans `collections`.
- `get chef --json` gagne `chefBusy`, `chefIdleSince`, `blockersCheckedAt`, `blockersDelay` (en
  secondes, effectif : 45 quand nul), `blockersListeningAt`.

- [ ] **Étape 1 : tests de la synchronisation (`blockers_sync_test.go`, `memStore` de `service_test.go`)**

Avec l'horloge des tests du service (`newService`), chaque test avance l'horloge et rappelle
`SyncBlockers` :

- `TestSyncBlockersOpens` : une `Finding` → un épisode, `StartedAt` = maintenant, `Opened` le rend.
- `TestSyncBlockersClosesAfter30s` : trouvé à 0 s, absent à 10 s (`UnseenAt` = 10 s), absent à
  30 s (encore ouvert), absent à 40 s → `EndedAt` = 40 s, `Closed` le rend.
- `TestSyncBlockersSeenAgainWithin30s` : trouvé, absent à 10 s, trouvé à 20 s → même ID,
  `UnseenAt` vide, pas de second épisode.
- `TestSyncBlockersSituationChangeKeepsStart` : `SituationHold` à 0 s, `SituationStopped` à 40 s →
  l'ancien fermé à 40 s, le nouveau ouvert avec `StartedAt` = 0 s.
- `TestSyncBlockersSituationChangeAfterHandled` : même suite, l'ancien traité à 20 s → nouveau
  `StartedAt` = 40 s.
- `TestSyncBlockersUnjudged` : ouvert à 0 s ; à 10 s, règle non jugée → `UnseenAt` = 10 s,
  `Unjudged` ; à 60 s, toujours non jugée → pas fermé ; à 70 s, jugée, absent → `UnseenAt` = 70 s,
  `Unjudged` faux, toujours ouvert ; à 100 s → fermé. Variante : jugée et revue à 70 s → `UnseenAt`
  vide.
- `TestSyncBlockersUnjudgedAfterUnseen` : ouvert à 0 s ; absent et jugé à 10 s (`UnseenAt` =
  10 s) ; non jugé de 20 s à 200 s (`Unjudged` vrai, `UnseenAt` reste 10 s, pas fermé) ; jugé absent
  à 210 s → **pas fermé**, `UnseenAt` = 210 s, `Unjudged` faux ; fermé à 240 s.
- `TestSyncBlockersUnjudgedItem` : même chose par `UnjudgedItems` pour une règle 2 ; un épisode de
  règle 1 de la même carte est jugé normalement.
- `TestSyncBlockersCardLeavesProgress` (de bout en bout, `Blockers` puis `SyncBlockers`) : carte
  `review`, deux PR fusionnées → épisode `prs-closed` ouvert ; la carte passe en `trial` et `prs` ne
  contient plus ses PR (comme `PRsInProgress` ne les demande plus) → `UnseenAt` posé à la
  vérification suivante, l'épisode fermé 30 s plus tard.
- `TestSyncBlockersIdempotent` : deux appels de suite, même entrée, horloge identique →
  l'instantané (`Read`) est identique après le second, `BlockerChanges` vide.
- `TestSyncBlockersAfterRestart` : un épisode ouvert dans la base (comme laissé par un serveur
  arrêté), puis un `SyncBlockers` qui le trouve → pas de second épisode ; qui ne le trouve pas →
  `UnseenAt` posé, fermé 30 s plus tard.
- `TestSyncBlockersChefRest` : `Chef: &ChefRest{IdleSince: t}` écrit ; le même une seconde fois
  n'écrit rien ; `Chef: nil` ne touche rien ; `PageWriteAt` et `UpdatedAt` restent nuls.
- `TestSyncBlockersBeat` : `Checked` à 0 s → `BlockersCheckedAt` = 0 s, `BlockersDelay` posé ; à
  30 s → inchangé ; à 61 s → 61 s ; `Checked` faux à 200 s → inchangé.
- `TestSyncBlockersDelayChange` : battement posé à 0 s avec `Delay` 45 s ; à 10 s, `Delay` 10 s →
  `BlockersDelay` = 10 s tout de suite, `BlockersCheckedAt` reste 0 s.
- `TestSyncBlockersClearsHandling` : un traitement en cours (`HandlingAt`) dont le seul reste est
  un épisode rendu non traité ; l'épisode se ferme → `HandlingAt` effacé.

Tests du marquage :

- `TestMarkBlockersHandled` : trois épisodes : 1 rendu, 2 jamais rendu, 3 rendu puis fermé ;
  `done 1,2,3` → rend 1, seul le 1 a `HandledAt` ; un second `done 1` → 0.
- `TestMarkBlockersHandledListed` : `done 2 --listed` → `NotifiedAt` et `HandledAt` posés, rend 1.
- `TestMarkBlockersHandledUnknown` : `done 1,99` → `ErrNotFound`, le 1 reste non traité.
- `TestMarkBlockersHandledChefOnly` : `--as w` → `ErrForbidden`.
- `TestNoteBlocker` : note posée et `HandledAt` posé ; une seconde note remplace la première sans
  changer `HandledAt` ; épisode fermé → `ErrTransition` ; note vide → `ErrInvalid`.

Run : `go test ./internal/domain/board/ -run 'TestSyncBlockers|TestMarkBlockers|TestNoteBlocker'`
→ échec de compilation.

- [ ] **Étape 2 : écrire les types, les méthodes de `Tx` dans `memTx`, et `blockers_sync.go`**

Run : `go test ./internal/domain/board/` → `ok`.

- [ ] **Étape 3 : tests de la base (`sqlitestore`), puis la migration**

- Aller-retour d'un `Blocker` complet (tous les champs, `Unjudged` vrai) et de `ChefMeta` avec les
  cinq champs nouveaux (`BlockersDelay` = 45 s).
- `TestSyncBlockersIdempotentOnSQLite` : un `board.Service` sur une vraie base (`sqlitestore`),
  dont le `Store` est enveloppé pour compter les écritures (une `Tx` qui embarque `board.Tx` et
  compte `PutChef`, `PutBlocker`, `AddBlocker`) ; deux `SyncBlockers` de suite, même entrée, même
  horloge, avec un `ChefRest{IdleSince: …}` en heure de Paris à la nanoseconde et un épisode ouvert →
  le second n'écrit rien. `memTx` ne fait pas ce voyage par SQLite : ce test-ci le fait.
- `OpenBlockers` exclut un épisode fermé ; `AddBlocker` rend des ID croissants, jamais réutilisés
  après une purge.
- `Purge` : un épisode fermé il y a 31 jours disparaît, un fermé il y a 29 jours et un ouvert
  restent ; `PurgeCounts.Blockers` vaut 1.
- La migration d'une base de la version précédente (le test de migration en place) garde ses
  lignes.

Run : `go test ./internal/adapters/sqlitestore/` → échec, puis vert après la migration.

- [ ] **Étape 4 : tests de la CLI, puis les commandes**

`parse_test.go` : `blocker done 3,5 --as chef` donne les ids ; `blocker done 3,x` et `blocker done
0` refusés avec le message ci-dessus ; `blocker note 3 --text - --as chef` lit l'entrée standard.
Un test de bout en bout dans `cmd/chef-board` (comme `gestures_test.go`) : `list blockers --json`
sur une base où un épisode a été écrit par le service, puis `blocker done`, `blocker note`, `list
blockers --open`.

Run : `go test ./internal/adapters/cli/ ./cmd/chef-board/` → échec, puis vert.

- [ ] **Étape 5 : lint, commit, PR**

Entrée de `CHANGELOG.md` : « `chef-board` connaît les épisodes de blocage : `list blockers`,
`blocker done <id>[,<id>…] [--listed]`, `blocker note <id> --text …` (réservés au chef). Rien ne les
écrit encore. Change le schéma de la base : sauvegarde-la avant (`docs/install.md`), mets à jour
`chef-board` d'abord (il migre), puis redémarre le serveur. »

```bash
mise run lint && mise run test
git commit -m "Base et CLI : les épisodes de blocage"
```

---

### Tâche 3 : `wait board --blockers`

Une PR, branche `feat/blocages-wait`, après la fusion de la tâche 2. Sans `--blockers`, la sortie
et le comportement de `wait board` ne changent pas (hormis la clé `blockers: []` dans le JSON).

**Interfaces :**

- Consomme : `Blocker`, `ChefMeta.ChefBusy`, `ChefIdleSince`, `BlockersDelay`,
  `BlockersListeningAt`, `BlockerDelay` (tâche 2).
- Produit :

```go
// DueAt : l'heure où l'épisode est dû (§ 3) ; faux s'il ne peut pas l'être (fermé, traité, pas vu
// à la dernière vérification, chef au travail). Le plus tardif de StartedAt et ChefIdleSince
// (nul : StartedAt seul), plus le délai (c.BlockersDelay, 0 : BlockerDelay ; règle 2 : aucun).
func (b Blocker) DueAt(c ChefMeta) (time.Time, bool)

// DueBlockers : les épisodes dus à now, par ID croissant, et l'heure du prochain à venir (nul
// sans).
func DueBlockers(s Snapshot, now time.Time) (due []Blocker, nextAt time.Time)

// Wake gagne Blockers []Blocker.
func PendingWake(s Snapshot, now time.Time, quiet time.Duration, blockers bool) (w Wake, dueAt time.Time, ok bool)
func (s *Service) BeginBoardWait(ctx context.Context, blockers bool) error
func (s *Service) SetBoardListening(ctx context.Context, on, blockers bool) error
func WaitBoard(ctx context.Context, svc *board.Service, watch func(context.Context, func()) error,
	beat, quiet time.Duration, blockers bool, w io.Writer) error
```

**Règles :**

- `PendingWake` sans `blockers` : inchangée (`w.Blockers` vide). Avec : `due, next :=
  DueBlockers(s, now)`. Le calme est passé quand `PageWriteAt` est nul ou `now >= PageWriteAt +
  quiet`. Si `due` n'est pas vide : `ok`, `w.Blockers = due`, et les réponses et gestes en attente
  seulement si le calme est passé (sinon `w.Replies`, `w.Gestures` vides, `GesturesUpto` 0,
  `RepliesUpto` nul). Sinon, comportement d'aujourd'hui pour les réponses et gestes. `dueAt`, quand
  rien ne sort : le plus tôt de la fin du calme (s'il y a des réponses ou gestes) et de `next`.
- `MarkHandling(w)` : en plus de ce qu'il fait, pose `NotifiedAt = now` sur chaque épisode de
  `w.Blockers` encore ouvert, non traité, sans `NotifiedAt` ; `HandlingAt` posé dès que `w` rend
  quelque chose.
- Battements : `BeginBoardWait(ctx, true)` et `SetBoardListening(ctx, true, true)` posent aussi
  `BlockersListeningAt` ; avec `blockers` faux, ou `on` faux, il est effacé.
- Sortie JSON (`wakeOut`) : `blockers` toujours une liste, chaque élément `{"id", "rule", "subject",
  "item" (omis vide), "itemTitle" (omis vide), "situation", "startedAt" (RFC 3339)}`.
- Journal de sortie : `slog.Info("wait board : sortie", …, "blocages", n, "blocagePlusAncien",
  âge du plus ancien StartedAt arrondi à la seconde)`.
- `cmd/chef-board` : `wait board [--interval …] [--quiet …] [--blockers]` ; usage : « --blockers :
  rend aussi les épisodes de blocage dus (le chef les marque par blocker done) ». `get chef --json`
  montre déjà `blockersListeningAt` (tâche 2).

- [ ] **Étape 1 : tests du domaine**

Dans `blockers_test.go` :

- `TestBlockerDueAt`, en table (chef au repos depuis `r`, délai 45 s sauf mention) :
  ouvert, `StartedAt` 0 s, `r` = 10 s → 55 s ; `r` nul (aucun chef vivant) → 45 s ;
  `ChefBusy` → faux ; `UnseenAt` posé → faux ; traité → faux ; fermé → faux ; règle 2,
  `StartedAt` 0 s, `r` = 10 s → 10 s ; `BlockersDelay` = 5 s → 15 s ; rendu (`NotifiedAt`) non
  traité → encore dû (55 s).
- `TestDueBlockers` : deux épisodes, l'un dû, l'autre à 70 s → `due` = le premier, `nextAt` = 70 s.

Dans `gestures_test.go` :

- `TestPendingWakeBlockers` : un épisode dû, rien d'autre → `ok`, `w.Blockers` de longueur 1.
- `TestPendingWakeBlockersDuringQuiet` : un épisode dû, un geste en attente, `PageWriteAt` il y a
  5 s (calme de 15 s) → `ok`, `w.Blockers` rendu, `w.Gestures` vide, `GesturesUpto` 0.
- `TestPendingWakeBlockersWithCalmGestures` : même chose, `PageWriteAt` il y a 20 s → épisode et
  geste rendus ensemble.
- `TestPendingWakeWithoutBlockersFlag` : un épisode dû, `blockers` faux → pas `ok`, `dueAt` nul.
- `TestPendingWakeNextBlocker` : un épisode dû dans 30 s, rien d'autre → pas `ok`, `dueAt` = dans
  30 s.
- `TestMarkHandlingNotifiesBlockers` : `NotifiedAt` posé sur les épisodes rendus ; un épisode déjà
  rendu garde son premier `NotifiedAt`.
- `TestBoardListeningBlockers` : `BeginBoardWait(ctx, true)` pose `BlockersListeningAt` ;
  `SetBoardListening(ctx, false, true)` l'efface ; `BeginBoardWait(ctx, false)` l'efface.

Run : `go test ./internal/domain/board/` → échec de compilation.

- [ ] **Étape 2 : écrire `DueAt`, `DueBlockers`, puis `PendingWake`, `MarkHandling`, les battements**

Run : `go test ./internal/domain/board/` → `ok`.

- [ ] **Étape 3 : tests de `WaitBoard` (`wait_board_test.go`)**

Sur le modèle des tests existants :

- `TestWaitBoardReturnsBlockers` : un épisode dû → sortie avec `blockers[0]` aux champs attendus,
  `NotifiedAt` posé en base.
- `TestWaitBoardWakesWhenBlockerBecomesDue` : un épisode dû dans 200 ms (délai réduit par
  `BlockersDelay`), rien d'autre → `WaitBoard` sort sans changement de la base (minuterie).
- `TestWaitBoardBlockersFlagOff` : un épisode dû, `blockers` faux → pas de sortie avant
  l'annulation.
- `TestWaitBoardBeatsBlockers` : `BlockersListeningAt` posé au départ et à chaque battement avec
  `--blockers`, effacé à l'interruption.
- Les tests existants passent `false` pour `blockers` et attendent `"blockers":[]` dans le JSON.

Run : `go test ./internal/adapters/cli/ ./cmd/chef-board/` → échec, puis vert.

- [ ] **Étape 4 : lint, commit, PR**

Entrée de `CHANGELOG.md` : « `chef-board wait board --blockers` rend aussi les épisodes de blocage
dus (`blockers` : id, règle, sujet, carte, situation, début) et les marque rendus ; le chef les
marque traités par `blocker done`. Un épisode dû fait sortir l'attente sans attendre le calme de la
page ; les gestes encore dans leur calme attendent le réveil suivant. Sans l'option, rien ne
change. » *(périmé : la tâche 8 rend les épisodes sans l'option ; l'entrée du CHANGELOG est réécrite.)*

```bash
git commit -m "wait board --blockers : rendre les épisodes de blocage dus"
```

---

### Tâche 4 : le repos du chef, lu dans la queue de son transcript

Une PR, branche `feat/blocages-repos-chef`, depuis `main` (indépendante des tâches 1 à 3). Rien ne
l'appelle encore.

**Interfaces :**

- Consomme : `findTranscript` (`find.go`), `sessions.ErrNoTranscript`.
- Produit, dans `internal/domain/sessions/transcript.go` :

```go
// Rest : l'état du tour d'une session, lu dans la queue de son transcript.
type Rest struct {
	Idle     bool
	Since    time.Time // passage au repos, quand Idle
	Fallback bool      // fin de tour illisible : Idle vrai, Since = dernière modification du fichier
}

// RestReader lit le repos d'une session. ErrNoTranscript : pas de fichier.
type RestReader interface {
	Rest(ctx context.Context, id SessionID, now time.Time) (Rest, error)
}
```

- Dans `internal/adapters/transcripts/rest.go` : `func (s *Store) Rest(ctx context.Context, id
  sessions.SessionID, now time.Time) (sessions.Rest, error)`, `*Store` implémente donc
  `sessions.RestReader`.

**Les entrées qui comptent** (§ 1), chaque ligne JSON lue par son `type` :

- `assistant` : fin de tour si `message.stop_reason` n'est pas `tool_use` (`end_turn`,
  `stop_sequence`…), sinon « outil ».
- `user` : on ne regarde que `message.content` quand c'est une chaîne, ou ses blocs de `type`
  `text` (jamais un `tool_result`, qui peut citer n'importe quoi). Contient
  `<local-command-stdout>`, `<local-command-caveat>` ou `<command-name>` → **ignorée**. Commence par
  `[Request interrupted by user` → **interruption** (fin de tour). Sinon `user`.
- `system` de `subtype` `turn_duration` : marque de fin de tour.
- Tout le reste, et toute ligne illisible ou sans `timestamp` : ignorée.

**Lecture à rebours** (seul algorithme que la signature ne fixe pas) :

```text
e0 := dernière entrée qui compte
assistant outil                  → au travail
assistant fin de tour            → repos, depuis e0.timestamp
interruption                     → repos, depuis e0.timestamp
turn_duration                    → repos, depuis l'heure de repos de cette marque (*)
user                             → userAt := e0.timestamp ; remonter les user (pas les
                                   interruptions) jusqu'à l'entrée e1 qui compte avant eux :
    aucune / assistant outil     → au travail
    assistant fin / interruption → « user en suspens », repos depuis e1.timestamp
    turn_duration                → « user en suspens », repos depuis (*) de e1
(*) l'heure de repos d'une marque turn_duration : le timestamp de la première entrée qui compte,
    autre qu'un turn_duration, avant elle ; aucune dans la queue lue → le timestamp de la marque.
Rest(now) : « user en suspens » → au travail si now - userAt < 30 s, sinon repos depuis
            userAt + 30 s (décision de Gabriel : le repos ne compte qu'après le temps de travail tenu).
```

**Lecture du fichier :**

- La queue se lit par blocs de 64 Kio depuis la fin, sans limite de taille de ligne, jusqu'à ce que
  l'algorithme ait décidé ; **plafond de 8 Mio lus** : au-delà sans décision, repli.
- Une dernière ligne sans `\n` final (en cours d'écriture) est ignorée.
- Repli (`Idle` vrai, `Since` = heure de modification, `Fallback` vrai) : aucune entrée qui compte
  dans la queue lue, plafond atteint, ou erreur de lecture après un `stat` réussi.
- Cache **d'une seule session** (le chef), sous un `sync.Mutex` du `Store` : id, chemin, taille,
  heure de modification, et le résultat de la lecture **avant** l'application de `now` (genre,
  heure de repos, `userAt`). Même taille et même heure de modification → pas de lecture, le cache
  sert (avec le `now` de l'appel : la règle des 30 s change sans que le fichier change). Le chemin se
  cherche (`findTranscript`) quand l'id change ou que le `stat` du chemin gardé échoue. Un autre id
  remplace le cache.

- [ ] **Étape 1 : tests (`rest_test.go`)**

Chaque test écrit un transcript dans `t.TempDir()/<projet>/<uuid>.jsonl` avec des lignes JSON
minimales (`type`, `timestamp`, `message`…) et appelle `New(dir, …).Rest(ctx, id, now)` :

- `TestRestEndTurn` : `user`, `assistant end_turn` à T → `{Idle: true, Since: T}`.
- `TestRestTurnDurationGoesBack` : `assistant end_turn` à T, `system/turn_duration` à T+1,8 s,
  puis `last-prompt` sans timestamp, `custom-title`, `attachment` → `Since: T`.
- `TestRestToolUse` : dernier `assistant` en `tool_use` → `Idle` faux.
- `TestRestToolResult` : `assistant tool_use`, puis `user` à contenu `tool_result` → `Idle` faux.
- `TestRestToolResultQuotingLocalCommand` : même chose, le `tool_result` contient
  `<command-name>` → `Idle` faux (pas ignoré).
- `TestRestApiError` : dernier `assistant` en `stop_sequence` avec `isApiErrorMessage` → repos.
- `TestRestInterrupted` : `assistant tool_use`, puis `user` « [Request interrupted by user for tool
  use] » à T → `{Idle: true, Since: T}`.
- `TestRestLocalCommandIgnored` : fin de tour à T, `turn_duration`, puis un `user` contenant
  `<local-command-stdout>` → `Since: T`.
- `TestRestPendingUser` : fin de tour à T, `turn_duration`, `user isMeta` à U → `now = U+10s` :
  `Idle` faux ; `now = U+31s` : `{Idle: true, Since: U+30s}`.
- `TestRestPartialLastLine` : fin de tour à T, puis `{"type":"assistant","timestamp":…` sans fin de
  ligne → `Since: T`.
- `TestRestLongLine` : un `assistant end_turn` de 1,5 Mio à T → `Since: T`.
- `TestRestBeyondCap` : 9 Mio de lignes `attachment` après la dernière fin de tour → `Fallback`,
  `Since` = heure de modification.
- `TestRestNoCountingEntry` : un fichier de lignes `mode` seules → `Fallback`.
- `TestRestNoTranscript` → `errors.Is(err, sessions.ErrNoTranscript)`.
- `TestRestUsesCacheWhenUnchanged` : un premier appel, puis le fichier réécrit à la même taille
  avec un autre contenu et remis à la même heure (`os.Chtimes`) → le résultat est celui du premier
  (preuve que la lecture a été sautée) ; une ligne ajoutée → relu.
- `TestRestFindsMovedFile` : le fichier supprimé du projet A et recréé dans le projet B → trouvé.

Run : `go test ./internal/adapters/transcripts/ -run TestRest` → échec de compilation.

- [ ] **Étape 2 : écrire le port et `rest.go`**

Run : `go test ./internal/adapters/transcripts/` → `ok`.

- [ ] **Étape 3 : mesurer sur un vrai transcript**

Sur le transcript du chef du moment (le plus gros des `~/.claude/projects/*/<uuid>.jsonl`), un
test temporaire ou un petit `go run` hors du dépôt appelle `Rest` dix fois : noter dans la PR la
taille du fichier, la durée d'un appel à froid et d'un appel servi par le cache. **Au-delà de
50 ms à froid**, le dire au chef. Ne rien committer de la mesure.

- [ ] **Étape 4 : lint, commit, PR**

```bash
git commit -m "Transcripts : le repos d'une session, lu dans la queue de son transcript"
```

Pas d'entrée de `CHANGELOG.md`.

---

### Tâche 5 : la boucle du serveur

Une PR, branche `feat/blocages-serveur`, après la fusion des tâches 2 et 4 **et de la tâche 2
d'`etat-session-serveur`** (`server.go`). Après son déploiement, les épisodes s'écrivent en base ;
personne ne les rend tant que le chef ne passe pas `--blockers` (tâche 7).

**Interfaces :**

- Consomme : `board.Blockers`, `PRsInProgress`, `Join` (tâche 1, #225) ; `Service.SyncBlockers`,
  `BlockerSync`, `ChefRest`, `BlockerChanges` (tâche 2) ; `sessions.RestReader` (tâche 4).
- Produit, dans `internal/adapters/httpui` :

```go
// BlockerWriter écrit les épisodes et l'état du chef ; *board.Service l'implémente.
type BlockerWriter interface {
	SyncBlockers(ctx context.Context, in board.BlockerSync) (board.BlockerChanges, error)
}

// Deps, champs ajoutés :
//   Blockers BlockerWriter      // nil, ou Board nil : pas de vérification des blocages
//   Rest sessions.RestReader    // nil : le chef vivant est tenu au repos depuis son StartedAt
//   BlockersEvery time.Duration // zéro : 10 s
//   BlockersDelay time.Duration // zéro : board.BlockerDelay ; écrit dans la ligne du chef

func (s *server) watchBlockers(ctx context.Context, every time.Duration)
func (s *server) checkBlockers(ctx context.Context) error
```

**Règles :**

- `New` lance `go s.watchBlockers(ctx, every)` quand `Board` et `Blockers` sont donnés, **qu'il y
  ait un abonné ou non**. Le suivi du tableau (`s.boards.run(…, after)`) appelle après chaque
  changement `kickContradictions` **et** un `kickBlockers` (canal de capacité 1, comme `recheck`).
  La boucle vérifie au démarrage, à chaque `every` et à chaque coup de pied.
- `checkBlockers` : lit le tableau (échec : rendu, aucune écriture) ; fait **son propre appel**
  `s.lister.List(ctx)` (vue connue si nul ; jamais la dernière vue réussie de `/api/sessions`) ;
  `j := board.Join(snap, view, s.chefName)` ; `prs := s.forge.PRStates(ctx,
  board.PRsInProgress(snap))` si la forge existe et que la liste n'est pas vide (sinon une table
  vide : les cartes qui ont des PR sont non jugées en règle 2) ; `check := board.Blockers(snap, j, prs)` ;
  `chef := s.chefRest(ctx, j, view.Known, now)` ; `SyncBlockers(ctx, BlockerSync{check, chef,
  view.Known, delay})`.
- `chefRest` : vue inconnue → `nil`. `j.Chef` nil, sans session, ou session non vivante →
  `&ChefRest{}` (aucun chef vivant). Sinon `s.rest.Rest(ctx, j.Chef.Session.ID, now)` : réussi →
  `{Busy: !r.Idle, IdleSince: r.Since}` ; `ErrNoTranscript`, autre erreur, ou `s.rest` nil →
  `{IdleSince: j.Chef.Session.StartedAt}`.
- Journaux (`slog`, en français, comme le reste du serveur) : chaque épisode ouvert
  (`"blocage ouvert"`, règle, sujet, situation) et fermé (`"blocage fermé"`, règle, sujet,
  situation, durée depuis `StartedAt`) ; le passage du chef au travail et au repos (gardé en
  mémoire par la boucle, journalisé au changement) ; l'entrée dans le repli (`r.Fallback`, pas de
  transcript, erreur) **une fois**, et la sortie une fois ; un échec répété de la vérification une
  fois par message, comme `watchContradictions`.
- `main.go` : `deps.Blockers = boardSvc`, `deps.Rest = files`, option `-blockers-delay`
  (`flag.Duration`, défaut `board.BlockerDelay`, « délai avant qu'un blocage réveille le chef, pour
  les essais ») passée à `deps.BlockersDelay` ; `forge.NewGitHub(gh, 45*time.Second, …)` ; le
  commentaire de `defaultContradictionsEvery` dit 45 s et « moins d'une minute et quart ».

- [ ] **Étape 1 : tests (`blockers_test.go` du paquet `httpui`)**

Avec des faux (lister, `RestReader`, `BlockerWriter` qui garde chaque `BlockerSync` reçu,
`BoardSource` dont `Watch` peut appeler `changed`), `BlockersEvery` d'une heure sauf mention :

- `TestBlockersRunWithoutSubscriber` : aucun abonné SSE → un `BlockerSync` reçu au démarrage.
- `TestBlockersKickedByBoardChange` : `changed()` appelé → un second `BlockerSync` en moins d'une
  seconde.
- `TestBlockersOwnListerCall` : un faux lister dont le résultat ne dépend pas de l'ordre des
  appels mais d'un interrupteur du test (`atomic.Bool` « en panne ») : en marche, une requête
  `/api/sessions` (qui garde la vue réussie) et une vérification ; puis le test met le lister en
  panne, et la vérification suivante (coup de pied) a `Checked` faux, `Chef` nil, `UnjudgedRules` =
  règles 1 et 3 ; une requête `/api/sessions` faite pendant la panne n'y change rien.
- `TestBlockersChefRest` : chef vivant, `Rest` rend repos depuis T → `Chef == &ChefRest{IdleSince:
  T}` ; au travail → `Busy` vrai ; `ErrNoTranscript` → `IdleSince` = `StartedAt` du chef ; aucun
  chef vivant → `&ChefRest{}`.
- `TestBlockersFollowNewChef` : `ChefSessionID` d'une session arrêtée, une session vivante nommée
  `chef` → `Rest` appelé avec l'UUID de la vivante.
- `TestBlockersForgeOnlyInProgress` : la forge reçoit les seules PR des cartes en cours.
- `TestBlockersLogsFallbackOnce` : trois vérifications en `ErrNoTranscript` → un seul journal
  d'entrée dans le repli ; puis un `Rest` réussi → un journal de sortie (journal capté comme dans
  `server_test.go`, `slog.SetDefault` sur un tampon, remis par `t.Cleanup`).
- `TestBlockersBoardUnreadable` : `Read` en erreur → aucun `BlockerSync`.

Run : `go test ./internal/adapters/httpui/ -run TestBlockers` → échec de compilation.

- [ ] **Étape 2 : écrire `blockers.go`, le câblage de `New` et de `main.go`**

Run : `mise run test` → vert.

- [ ] **Étape 3 : essai sur le serveur local**

Serveur local (skill `run`, ou `docs/install.md`) sur une **copie** de la base (`-db`), avec
`-blockers-delay 10s` : passer une carte d'essai en `review` avec une assignée en `hold` sans
relecteur ni point (`chef-board … --db` sur la copie) ; en moins de 15 s, `list blockers --open`
montre l'épisode ; le journal dit « blocage ouvert » ; après `point open … --item <carte>`, il se
ferme en 30 à 40 s. Noter dans la PR ce qui a été vu.

- [ ] **Étape 4 : lint, commit, PR**

Entrée de `CHANGELOG.md` : « Le serveur vérifie toutes les 10 s, même sans page ouverte, les
quatre règles des blocages (carte en cours sans personne qui agit, PR toutes closes, session
bloquée sans point, point sans priorité) et note chaque épisode dans la base ; il suit l'état du
chef (au travail ou au repos) dans son transcript. Nouvelle option `-blockers-delay` (45 s). Le
cache de la forge passe de 2 minutes à 45 s : une PR fusionnée se voit en moins d'une minute. »

```bash
git commit -m "Serveur : la vérification des blocages"
```

---

### Tâche 6 : la page

Une PR, branche `feat/blocages-page`, après la fusion de la tâche 5 **et de la tâche 3
d'`etat-session-serveur`** (`app.js`). Elle se déploie avec la tâche 7 ou après.

**Interfaces :**

- Consomme : `Snapshot.Blockers`, `Blocker.DueAt`, les champs de `ChefMeta` (tâches 2, 3).
- Produit : dans le JSON du tableau (`toBoardJSON`), `blockers` : les épisodes ouverts et ceux
  fermés depuis moins de deux minutes (par rapport au `now` de `toBoardJSON`), chacun `{id, rule,
  subject, item?, situation, startedAt, unseenAt?, endedAt?, notifiedAt?, handledAt?, note?,
  dueAt?}` (dates RFC 3339, omises nulles ; `dueAt` de `DueAt(snap.Chef)`) ; dans `chef` :
  `chefBusy`, `chefIdleSince`, `blockersCheckedAt`, `blockersListeningAt`, `blockersDelayMs`.
- Dans `app.js` : `BLOCKERS_STALE_MS = 3 * 60 * 1000`, `blockersStale(chef, now)`,
  `hearsBlockers(chef, now)`, `blockerLine(bl, b, now)`, `lateBlocker(bl, b, now)`,
  `blockersOf(it)` (les épisodes à montrer sur la carte).

**Règles :**

- `blockerLine`, au premier cas qui s'applique (§ 5 ; heures par `gestureWhen`) :

| Cas | Texte |
|---|---|
| fermé, rendu (`notifiedAt`) | « réglé à 9 h 40 : <situation> » *(choix de ce plan)* |
| fermé, jamais rendu | `""` (pas de ligne) |
| traité, avec note | « vu par le chef à 9 h 33 : <note> » |
| traité | « chef prévenu à 9 h 32 : <situation> » |
| `blockersStale` | « <situation>, vu à 9 h 31 : la vérification ne tourne plus » (l'heure : `blockersCheckedAt`) |
| `chefDeaf` (aucun chef n'écoute) | « <situation> : aucun chef pour le voir » |
| `!hearsBlockers` | « <situation> : le chef le verra à sa passe (h13, h43) » |
| rendu, non traité | « <situation> : le chef s'en occupe » |
| sinon | « <situation> depuis 9 h 31 : le chef sera prévenu » (`startedAt`) |

- `hearsBlockers` : `!deafAt(chef.blockersListeningAt, now) || handlingOn(chef, now)`.
- `lateBlocker` : ouvert, ni rendu ni traité, `dueAt` présent, `hearsBlockers`, pas de
  `handlingOn`, et `now - max(dueAt, gesturesListeningSince)` > `GESTURE_LATE_MS` (5 minutes ;
  `BeginBoardWait` pose `gesturesListeningSince` au départ de toute attente, blocages compris : un
  chef qui vient de reprendre l'écoute n'est pas en retard). Une ligne en retard prend la classe
  d'alerte des gestes en retard (`k-late`).
- Placement : sur la carte, les épisodes ouverts ou réglés dont `item` est la carte (règles 1 à 4),
  une ligne chacun, classe `k-block`, à la place de la ligne `k-contra` pour les contradictions de
  même sens : un épisode de règle 1 masque `session-ended`, un de règle 2 masque `pr-merged`,
  `all-merged`, `all-closed` ; `worked-by` reste. Sans carte : règle 3 sur la carte de la session
  (colonne des sessions, retrouvée par le nom de sa ligne), règle 4 sous le point dans « Hors
  carte ».
- Clés de redessin : `blockersCheckedAt` et `blockersListeningAt` changent à chaque battement : ils
  sortent de `boardKeyOf` comme `listeningAt`, qui y ajoute à la place `blockersStale` et
  `hearsBlockers` (booléens) ; la clé du kanban ajoute `board.blockers` et les retards.
- Style : celui des lignes existantes (`k-contra`, `k-why`), sans couleur nouvelle.

- [ ] **Étape 1 : tests Go du JSON (`board_test.go`)**

`TestBoardJSONBlockers` : un épisode ouvert, un fermé il y a 30 min, un fermé il y a 2 h → les deux
premiers ; `dueAt` présent sur l'ouvert dû, absent quand `ChefBusy` ; les cinq champs du chef.

- [ ] **Étape 2 : tests de la page (`page_test.mjs`)**

- « blocage : chaque cas de la ligne, dans l'ordre » : une fixture par ligne de la table
  ci-dessus, texte exact attendu.
- « blocage : la ligne de règle 1 remplace « session arrêtée » sur la carte, « travaillée par »
  reste ».
- « blocage : la ligne de règle 2 remplace « fusionnée, à passer À tester » ».
- « blocage : règle 3 sans carte sur la carte de la session ; règle 4 hors carte sous le point ».
- « blocage : en retard 5 minutes après dueAt, le chef écoutant les blocages → alerte ; pas
  d'alerte pendant un traitement ni quand il n'écoute que les gestes ».
- « blocage : un battement de la vérification seul ne redessine pas le kanban ; son passage au-delà
  de 3 minutes le redessine ».

Run : `mise run test-js` → échec.

- [ ] **Étape 3 : écrire le JSON et la page**

Run : `mise run test` et `mise run test-js` → vert.

- [ ] **Étape 4 : vérifier à l'œil, lint, commit, PR**

Sur le serveur local avec une copie de la base, l'épisode d'essai de la tâche 5 : la carte montre
« … depuis 9 h 31 : le chef sera prévenu », puis, après `blocker done 1 --listed --as chef` sur la
copie, « chef prévenu à … » ; le serveur arrêté 4 minutes, la ligne dit que la vérification ne
tourne plus. Dire dans la PR ce qui a été vu.

Entrée de `CHANGELOG.md` : « Page : une carte en cours bloquée (personne qui agit, PR toutes closes,
session bloquée sans point, point sans priorité) dit où en est le blocage : depuis quand, si le
chef a été prévenu, ce qu'il en a dit, ou qu'il ne le verra qu'à sa passe ; au bout de 5 minutes
sans que le chef soit prévenu alors qu'il écoute, la ligne passe en alerte. Elle remplace sur la
carte « session arrêtée » et les alertes de PR fusionnée ou fermée. »

```bash
git commit -m "Page : où en est chaque blocage"
```

---

### Tâche 7 : `chef.md` (dotfiles, PR que Gabriel fusionne)

Dans la source chezmoi (`~/.local/share/chezmoi`, fichier `dot_claude/agents/chef.md`), une branche
et une PR en brouillon dans ce dépôt. **Elle ne fusionne qu'une fois les tâches 3 et 5 déployées**
(binaire `chef-board` et serveur à jour) : la PR le dit en tête. Gabriel la fusionne, puis
`chezmoi diff ~/.claude/agents/chef.md` et `chezmoi apply ~/.claude/agents/chef.md` (seul ce
fichier). Le chef en cours la prend à sa relève suivante (le dire dans la PR).

Changements (§ 4), en anglais comme le reste de `chef.md`, au même ton :

- La section « Page wake-ups » devient « Wake-ups » ; ses renvois (« see Page wake-ups ») suivent.
- `chef-board wait board --blockers` partout où le chef la lance (départ, étape 6 de la reprise,
  fin du traitement, relève).
- La description de la sortie ajoute `blockers` (`id`, `rule` `unattended`, `prs-closed`,
  `session-waiting` ou `point-untriaged`, `subject`, `item` et `itemTitle`, `situation`,
  `startedAt`) et dit qu'un épisode dû fait sortir l'attente sans attendre le calme.
- Au réveil, une étape après les gestes et avant `gesture done` : chaque épisode relu dans l'état
  en cours (`get items <carte> --json`, `list sessions`, `claude agents --json --all`), puis :
  règle 1 (lancer la relecture attendue ; relancer ou réassigner une session arrêtée ou finie sans
  rapport, comme « A session stopped with its work handed back » ; ouvrir le point qui manque ; ou
  `chef-board blocker note <id> --text "…" --as chef` si l'attente est légitime) ; règle 2 (comme
  les contradictions : passer « À tester » ou demander à la session) ; règle 3 (ouvrir le point pour
  la session, « Your cases ») ; règle 4 (vérifier la forme du point, `point priority`). En pause
  complète : ne lancer ni relancer aucune session, noter le blocage dans la liste de passation des
  choses retenues. Puis `chef-board blocker done <ids rendus, séparés par des virgules> --as chef`
  (les ids déjà notés n'ont pas besoin d'y être ; les y laisser est sans effet).
- Le tour se termine sans texte dans le chat (règle du flux).
- La passe de 30 minutes lit aussi `chef-board list blockers --open --json` : un épisode non traité
  se traite comme au réveil, puis `blocker done <ids> --listed --as chef` (`--listed` : il n'a pas
  été rendu par `wait board`) ; un épisode traité sans note, encore ouvert depuis plus d'une passe,
  est revu (une relance qui a échoué) ; un épisode noté n'est pas revu. Un épisode dont
  `unseenAt` est posé (la dernière vérification ne l'a pas vu, ou n'a pas pu le juger) n'est pas
  traité à la passe et n'entre pas dans `--listed` : il se ferme seul, ou redevient vu et
  `wait board` le rendra.
- Un épisode traité qui revient est un nouveau blocage : sa situation a changé.
- À chaque passe, `get chef --json` : un `blockersCheckedAt` de plus de 3 minutes veut dire que la
  vérification des blocages ne tourne plus (serveur arrêté, `claude agents` en échec) : le dire
  dans le mot du chef, avec l'heure.

- [ ] **Étape 1 : écrire le changement**, relire `chezmoi diff ~/.claude/agents/chef.md` (seul
  ce fichier doit changer).
- [ ] **Étape 2 : commit et PR en brouillon** dans le dépôt chezmoi, sans `chezmoi apply`.
- [ ] **Étape 3 : ouvrir un point `pr`** pour Gabriel (titre : « chef.md : le chef traite les
  blocages (à fusionner après le déploiement des tâches 3 et 5) »).

---

### Tâche 8 : retrait de `--blockers`

Deux PR, après l'application de la tâche 7 (le chef relancé sur le nouveau `chef.md`).

- [x] **PR 1 (`feat/blocages-sans-option`, #236)** : `wait board` rend toujours les épisodes ;
  `--blockers` reste accepté sans effet (usage : « sans effet : les blocages sont toujours
  rendus ; retirée quand chef.md ne la passe plus »), `WaitBoard` perd son paramètre `blockers`.
  Tests : `TestWaitBoardReturnsBlockers` sans l'option ; `wait board --blockers` toujours accepté.
  Entrée de `CHANGELOG.md` : « `wait board` rend toujours les épisodes de blocage ; `--blockers`
  est sans effet. » Dans la même foulée, une PR dotfiles retire `--blockers` de `chef.md` (point
  `pr` pour Gabriel).
- [x] **PR 2** (#237), une fois cette PR dotfiles (#69) appliquée : `--blockers` passe dans `removed` de la
  spec (« --blockers est retirée : les blocages sont toujours rendus »). Entrée de `CHANGELOG.md`.
  Suite : le paramètre `blockers`, toujours vrai, de `PendingWake`, `BeginBoardWait` et
  `SetBoardListening` est retiré.

## Mesure du succès (conception)

Une semaine après la tâche 7 : `chef-board list blockers --json` montre, pour chaque épisode d'une
carte en cours, `handledAt - startedAt` sous 5 minutes quand le chef écoutait, et le nombre
d'épisodes par jour avec la part de ceux que le chef a notés normaux, par règle.
