# Phase 2, bascule du tableau de bord du chef vers la vue web : plan d'implémentation

> **Pour les agents qui l'exécutent :** sous-skill requis : `superpowers:subagent-driven-development`
> (recommandé) ou `superpowers:executing-plans`, tâche par tâche. Les étapes se cochent (`- [ ]`).

État : plan du 04/12 (session bascule-plan-2), à relire.

**But :** la vue web locale remplace complètement la page artifact du chef : le tableau vit dans
une base SQLite locale, écrite par une CLI `chef-board`, lue et poussée en direct par
`claude-chef-ui` dans une page refaite (disposition B, verre dépoli, Inter).

**Architecture :** deux binaires du même module. `chef-board` écrit directement dans
`board.db` (mode WAL) par des commandes par objet qui valident, posent les dates et fusionnent ;
`claude-chef-ui` lit la base, sonde `PRAGMA data_version` chaque seconde, purge, et pousse le
tableau entier par SSE. Le domaine `internal/domain/board` porte types, règles et ports ;
`internal/adapters/sqlitestore` et `internal/adapters/cli` les implémentent ou les appellent ; le
câblage est dans `cmd/`.

**Technique :** Go 1.27, `modernc.org/sqlite` (pur Go, sans CGO), HTML/CSS/JS sans build dans
`page/index.html`, Inter (SIL OFL 1.1) embarquée, chezmoi, systemd utilisateur.

**Spec :** `docs/plans/2026-12-04-phase2-bascule-design.md` (conception approuvée par Gabriel le
04/12). Maquettes v2 : https://claude.ai/artifact/8dAxyKA1apqSXEzsSkKeLh (référence visuelle ; son
HTML se lit par `read_artifact` ; **jamais copié dans le dépôt** : il porte des noms réels).
Agent du chef : `dot_claude/agents/chef.md` de la source chezmoi (`~/.local/share/chezmoi`).

## Contraintes globales

- Toutes celles de la phase 1 (`docs/plans/2026-12-04-web-view-phase1.md`, « Contraintes
  globales ») restent, sauf « aucune dépendance hors bibliothèque standard » : seule
  `modernc.org/sqlite` est ajoutée.
- Gabarit Go : `cmd/<nom>/` lit la configuration et câble ; `internal/domain/` n'importe aucun
  adaptateur ; `internal/adapters/` ne s'importent pas entre eux ; les ports ne prennent et ne
  rendent que des types du domaine ou des valeurs simples. Identifiants, sortes, états et
  priorité sont des types nommés construits par une fonction `Parse…` qui valide.
- Base : `${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/board.db`, dossier `0700`, fichier
  `0600`, même défaut pour les deux binaires ; option `-db` et variable `CHEF_BOARD_DB` (l'option
  l'emporte). WAL, `busy_timeout` 5000 ms. Une table par collection, colonnes typées, clé primaire
  texte. Table `schema_version`. Dates stockées en UTC (RFC 3339), affichées en heure de Paris.
- Valeurs fermées : `kind` d'un point `question`, `decision`, `approval`, `pr`, `trial` ; `state`
  d'une session `run`, `you`, `hold`, `done` ; `kind` de plus tard `commitment`, `idea` ; priorité
  1 à 3. Un titre tient sur une ligne (aucun `\n` ni `\r`). Un identifiant : non vide, au plus
  128 octets, sans `/` ni caractère de contrôle (les noms de session restent ceux de
  `claude agents`).
- Purge par le serveur, au démarrage puis toutes les heures : points fermés depuis plus de
  30 jours (`closed_at`), lignes `done` de plus de 30 jours (`at`), nombres journalisés.
- Page : aucune ressource externe ; texte inséré par `textContent` ; Inter servie par le binaire
  avec sa licence ; CSP gagne `font-src 'self'` ; `"Codelia", monospace` par son nom seulement ;
  `backdrop-filter` jamais animé ; lisible à 400 px ; clair ou sombre selon
  `prefers-color-scheme`.
- Couleurs d'état : orange t'attend (`you`, `waiting`), bleu travaille (`run`, `busy`), violet
  attend (`hold`), vert fini (`done`) ; `idle` : au repos (neutre).
- Dépôt public : aucune donnée réelle (noms de sessions, ids, textes du tableau, export de
  l'artifact) dans les commits, les PR et les fixtures. L'export de l'artifact vit hors dépôt.
- Une branche et une PR en brouillon par tâche ; corrections de relecture en commits séparés ;
  `CHANGELOG.md` pour tout changement visible ; le chef fusionne (squash) les PR de ce dépôt après
  relecture indépendante et CI verte ; Gabriel fusionne les PR dotfiles.
- Vérification : `mise run lint`, `mise run test` (lance d'abord `mise run test-js`).

## Moments où Gabriel intervient

Regroupés (conception, « Autonomie et ordre ») ; chacun se demande **dans la session qui agit**,
jamais relayé par le chef. Tout le reste avance sans lui.

1. **Au début de la construction** (avant la première fin de tâche) : accord direct pour les
   redéploiements locaux (règle `web-view-live-deploy`), y compris l'installation de `chef-board`
   dans `~/.local/bin` (tâche 2.2) et l'essai du mode auto qu'elle permet.
2. **Seulement si le mode auto refuse `chef-board`** (tâche 2.2, étape 6) : sa décision sur une
   exception du mode auto, par une PR dotfiles qu'il relit. La construction s'arrête à ce point.
3. **Avant la bascule, en une fois** (tâche 2.7 puis 2.8) : relire et fusionner la PR dotfiles
   (`chef.md`, consigne des workers, `v0.3.0` des deux binaires), accord pour `chezmoi apply`,
   choix du moment calme ; puis un coup d'œil à la page.
4. **Une semaine après la bascule** : oui pour supprimer l'artifact et `dashboard.html`.
5. **Au bureau** (tâche 2.9, à partir du 07/12) : choix de l'accès et essai avec lui.

Le dosage fin du verre dépoli se règle ensuite à l'essai avec lui, par petites PR, sans bloquer.

## Points à surveiller en relecture

Entrées que les tests nominaux ne couvrent pas et qui mordraient Gabriel, par probabilité :

1. **Écritures simultanées** (le chef et un worker, deux workers, le chef qui fusionne une ligne
   pendant que la session la met à jour) : aucune erreur « database is locked » sous 5 s
   d'attente, aucun champ perdu quand deux écritures touchent des champs différents de la même
   ligne. Test : tâche 2.1, `TestConcurrentMergesKeepBothFields`.
2. **Base absente, supprimée, créée après le serveur, ou d'un schéma plus récent** : le serveur
   démarre quand même ; `/api/board` répond 502 avec un message qui dit quoi faire ; il se remet
   seul dès que la base apparaît ; la page garde le dernier tableau qui vieillit visiblement.
   Tests : tâche 2.1, `TestOpenRefusesNewerSchema` ; tâche 2.3, `TestBoardMissingDatabase`,
   `TestBoardRecoversWhenDatabaseAppears`.
3. **Export réel de l'artifact** : champs inconnus, titre absent, `priority` en texte, `queue`
   absente, dates écrites à la main (heure de Paris suffixée `Z`, date sans heure) : rien n'est
   perdu sans être vu, l'import est tout ou rien et liste chaque écart. Tests : tâche 2.2,
   `TestImportReportsUnknownFields`, `TestImportIsAllOrNothing` ; essai sur une copie réelle,
   tâche 2.7.
4. **Sous-agents** : `meta.json` sans `finished` mais jsonl muet depuis plus de 15 min (tué),
   `meta.json` illisible ou au format changé, centaines de dossiers `subagents/` : rien de faux
   affiché, « format inconnu » journalisé une fois, seuls les dossiers des sessions vivantes lus.
   Tests : tâche 2.4, `TestRunningSubagentsSkipsStale`, `TestRunningSubagentsUnknownFormat`.
5. **Jour de Paris** : « Fait aujourd'hui » et « faits aujourd'hui » comptent le jour civil de
   Paris, pas le jour UTC (un fait à 00 h 30 Paris est d'aujourd'hui ; à 23 h 30 UTC la veille
   aussi) ; un `due` `AAAA-MM-JJ` reste une date sans heure. Tests : tâche 2.6,
   `doneToday` aux bornes, `groupLater` avec `due`.

---

## Découpage

Une tâche = une branche `phase-2-N-<sujet>` et une PR dans ce dépôt (la 2.7 a aussi une PR
dotfiles), relisible seule. Ordre et parallélisme :

```
2.0 (liens cliquables, indépendante, tôt)
2.1 ──► 2.2 ──────────────┐
  └───► 2.3 ──┐           ├─► 2.7 ──► 2.8 (bascule)     2.9 (bureau, à partir du 07/12)
2.4 ──────────┴─► 2.5 ──► 2.6 ┘
```

La 2.0 part tout de suite, seule ou à côté de la 2.1 (elle ne touche que la page). La 2.4 peut
partir en même temps que la 2.1 (fichiers disjoints) ; la 2.2 et la 2.3 en parallèle
après la 2.1 (seul `CHANGELOG.md` peut entrer en conflit, à rebaser).

| Tâche | Livre | Vérifié par |
|---|---|---|
| 2.0 | URL brutes cliquables dans le transcript | tests node |
| 2.1 | Domaine `board`, adaptateur `sqlitestore` (schéma, migrations, transactions, purge, sonde) | tests Go sur base temporaire |
| 2.2 | CLI `chef-board` (commandes, import), essai du mode auto | tests de bout en bout, essai réel |
| 2.3 | Serveur : `/api/board`, flux, purge, `-db`, police | tests `httptest` |
| 2.4 | Sous-agents en cours dans `/api/sessions` | tests sur fichiers temporaires |
| 2.5 | Page : style, disposition B, barre latérale, carte de session | tests node, capture Chromium |
| 2.6 | Page : le tableau | tests node, capture Chromium |
| 2.7 | `v0.3.0`, PR dotfiles (`chef.md`, consigne, déploiement), essai de l'import sur une copie | essai local, relecture de Gabriel |
| 2.8 | Bascule à la maison | Gabriel regarde la page |
| 2.9 | Bureau | essai avec Gabriel |

Après chaque tâche fusionnée qui touche le serveur : redéploiement local (règle
`web-view-live-deploy`, accord du moment 1) : `GOBIN=$HOME/.local/bin mise exec go@1.27 -- go
install ./cmd/claude-chef-ui ./cmd/chef-board`, `systemctl --user restart claude-chef-ui`,
`version=` dans `journalctl --user -u claude-chef-ui`, puis une ligne à Gabriel sur quoi regarder.
Tant que la bascule n'a pas eu lieu, la base locale ne contient que des données d'essai.

---

### Tâche 2.0 : URL brutes cliquables

Demande de Gabriel (04/12, relayée par le chef, décidée) : une URL donnée telle quelle dans un
message (l'URL d'une PR donnée par le chef, par exemple) doit s'ouvrir d'un clic, sans la
sélectionner. Petite tâche, sans dépendance, faite tôt ; la 2.6 réutilise la fonction.

**Fichiers :** modifier `internal/adapters/httpui/page/index.html`, `page_test.mjs`,
`CHANGELOG.md`.

**Interfaces produites :** `linkify(parent, text)` ajoute à `parent` des nœuds texte et des
`<a>` créés par `createElement` (jamais `innerHTML`) ; `href` posé seulement pour une URL
`http://` ou `https://` ; `target="_blank"`, `rel="noopener noreferrer"`. Appelée par le rendu
markdown pour tout texte hors code (blocs et code en ligne restent du texte), donc aussi pour la
partie `(url)` d'un lien `[texte](url)`, qui reste affiché `texte (url)` ; et pour le texte
brut des commandes `!` et `/`.

Règles de découpe : une URL commence à `http://` ou `https://` et s'arrête au premier blanc, à
`<`, `>` ou `"` ; la ponctuation finale `.` `,` `;` `:` `!` `?` et les guillemets français ou
apostrophes finales restent hors du lien ; une `)` finale reste hors du lien sauf si l'URL
contient une `(` non fermée (lien Wikipédia).

- [ ] **Étape 1 : tests node** : `https://github.com/o/r/pull/20.` → lien sans le point, point
  en texte ; `(voir https://ex.org/a)` → parenthèse hors du lien ;
  `https://fr.wikipedia.org/wiki/Go_(langage)` → parenthèse gardée ; `javascript:alert(1)` et
  `ftp://x` → texte ; URL dans du code en ligne → texte ; `<a>` créé avec `target` et `rel` ;
  `TestPageHasNoUnsafeSinks` reste vert. Échec attendu.
- [ ] **Étape 2 : implémenter** ; `mise run test-js` vert ; CHANGELOG (« les URL des messages
  sont cliquables »).
- [ ] **Étape 3 :** lint et tests ; PR en brouillon `phase-2-0-links`, relecture indépendante,
  corrections en commits séparés, PR prête, rapport au chef ; redéploiement local après fusion,
  avec une ligne à Gabriel (cliquer l'URL d'une PR dans un transcript).

### Tâche 2.1 : domaine `board` et adaptateur `sqlitestore`

**Fichiers :**
- Créer : `internal/domain/board/types.go` (identifiants, valeurs fermées, entités, `Snapshot`),
  `internal/domain/board/ports.go` (`Store`, `Tx`, `Watcher`),
  `internal/domain/board/service.go` (règles d'écriture) ; tests `types_test.go`,
  `service_test.go` (avec un faux `Store` en mémoire dans le fichier de test).
- Créer : `internal/adapters/sqlitestore/store.go` (ouverture, pragmas, `Read`, `Update`,
  `Purge`), `schema.go` (migrations), `watch.go` (sonde) ; tests `store_test.go`, `watch_test.go`.
- Modifier : `go.mod`, `go.sum` (`modernc.org/sqlite`, dernière version publiée) ; `CLAUDE.md`
  (plan de la phase 2, adaptateurs `sqlitestore` et `cli`, dépendance SQLite).

**Interfaces produites** (package `board`) :

```go
type ID string               // ParseID : non vide, ≤ 128 octets, sans '/' ni contrôle
type PointKind string        // ParsePointKind
type SessionState string     // ParseSessionState
type LaterKind string        // ParseLaterKind
type Priority int            // ParsePriority : 1 à 3 ; 0 = pas encore triée
type Title string            // ParseTitle : non vide, une seule ligne

type Point struct {
	ID ID; Author, Session string; SessionID string // court, 8 car. ou vide
	Kind PointKind; Title Title; Context, Where string; Priority Priority
	Open bool; CreatedAt, ClosedAt time.Time; Outcome string; UpdatedAt time.Time
}
type SessionLine struct {
	Name ID; SessionID, Repo, Worktree, PR string; State SessionState
	Label, Now string; UpdatedAt time.Time // depuis quand l'état tient
}
type Resource struct { ID ID; Name, Holder string; Queue []string; Note string; UpdatedAt time.Time }
type LaterItem struct {
	ID ID; Kind LaterKind; Title Title; Text, When string; Due string // "AAAA-MM-JJ" ou vide
	Project string; CreatedAt, UpdatedAt time.Time
}
type Note struct { ID ID; Title Title; Text string; UpdatedAt time.Time }
type DoneItem struct { ID ID; Title Title; Text string; At time.Time; UpdatedAt time.Time }
type Rule struct { ID ID; Title Title; Text, Given string; UpdatedAt time.Time }
type ChefMeta struct {
	Word string; WordAt, CheckedAt time.Time; ChefSessionID string; Reminders string
	UpdatedAt time.Time
}
type Snapshot struct {
	Points []Point; Sessions []SessionLine; Resources []Resource; Later []LaterItem
	Notes []Note; Done []DoneItem; Rules []Rule; Chef ChefMeta
}

var ErrExists, ErrNotFound, ErrNotAuthor, ErrSchemaTooNew error

type Store interface {
	Read(ctx context.Context) (Snapshot, error)             // tout, base déjà purgée
	Update(ctx context.Context, fn func(Tx) error) error    // une transaction d'écriture
	Purge(ctx context.Context, before time.Time) (points, done int, err error)
}
type Tx interface {
	// Get rend (valeur, trouvé, erreur) ; Put crée ou remplace la ligne entière ;
	// Delete rend trouvé. Une paire Get/Put/Delete par collection :
	Point(ID) (Point, bool, error);            PutPoint(Point) error
	Session(ID) (SessionLine, bool, error);    PutSession(SessionLine) error; DeleteSession(ID) (bool, error)
	Resource(ID) (Resource, bool, error);      PutResource(Resource) error;   DeleteResource(ID) (bool, error)
	Later(ID) (LaterItem, bool, error);        PutLater(LaterItem) error;     DeleteLater(ID) (bool, error)
	Note(ID) (Note, bool, error);              PutNote(Note) error;           DeleteNote(ID) (bool, error)
	Done(ID) (DoneItem, bool, error);          PutDone(DoneItem) error
	Rule(ID) (Rule, bool, error);              PutRule(Rule) error;           DeleteRule(ID) (bool, error)
	Chef() (ChefMeta, error);                  PutChef(ChefMeta) error
	Empty() (bool, error)                      // aucune ligne dans aucune collection
}
type Watcher interface {
	// Watch appelle changed après chaque écriture d'un autre processus ou d'une autre
	// connexion, jusqu'à l'annulation de ctx ; rend nil sur annulation.
	Watch(ctx context.Context, changed func()) error
}
```

Le `Service` (`board.New(store Store, now func() time.Time) *Service`) porte les règles de la
CLI ; les champs optionnels des correctifs sont des pointeurs (`nil` = inchangé) :

```go
func (s *Service) OpenPoint(ctx, p Point) error                       // ErrExists ; Author = Session = --as ; CreatedAt, UpdatedAt, Open=true ; Where par défaut "claude attach <SessionID>"
func (s *Service) ClosePoint(ctx, id ID, as, outcome string) error    // ErrNotAuthor si as ∉ {Author, "chef"} ; ClosedAt
func (s *Service) SetPriority(ctx, id ID, p Priority) error
func (s *Service) EditPoint(ctx, id ID, as string, e PointEdit) error // auteur seulement, point ouvert seulement
func (s *Service) SetSession(ctx, name ID, p SessionPatch) error      // crée ou fusionne ; UpdatedAt posé à la création ou si State change
func (s *Service) RemoveSession(ctx, name ID) error
func (s *Service) SetResource(ctx, id ID, p ResourcePatch) error;  RemoveResource(ctx, id ID) error
func (s *Service) AddLater(ctx, l LaterItem) error /* ErrExists */; EditLater(ctx, id ID, p LaterPatch) error; RemoveLater(ctx, id ID) error
func (s *Service) SetNote(ctx, id ID, p NotePatch) error;  RemoveNote(ctx, id ID) error
func (s *Service) AddDone(ctx, d DoneItem) error                       // ErrExists ; At par défaut maintenant
func (s *Service) SetRule(ctx, id ID, p RulePatch) error;  RemoveRule(ctx, id ID) error
func (s *Service) SetChef(ctx, p ChefPatch) error                     // Word posé ⇒ WordAt ; Checked ⇒ CheckedAt = maintenant
func (s *Service) Snapshot(ctx) (Snapshot, error)
```

Adaptateur : `sqlitestore.Open(path string) (*Store, error)` crée le dossier en `0700` s'il
manque (refuse un dossier existant plus ouvert que `0700`), crée le fichier en `0600`, pose WAL et
`busy_timeout`, migre dans une transaction ; rend une erreur qui enveloppe `board.ErrSchemaTooNew`
avec le message `base en version N, ce binaire connaît M : mets à jour claude-chef-ui` si la base
est plus récente. `Update` ouvre la transaction en `BEGIN IMMEDIATE` (la lecture-modification-
écriture ne se fait pas doubler). `(*Store).Watcher() board.Watcher` sonde `PRAGMA data_version`
chaque seconde **sur une connexion dédiée** (`db.Conn`) : la valeur est propre à la connexion,
et la purge du serveur, faite par une autre connexion du pool, est vue par la sonde. Les deux
binaires migrent à l'ouverture (même code, même version) ; le serveur n'écrit rien d'autre que
la purge. Les fichiers `-wal` et `-shm` héritent des droits du fichier (comportement de SQLite,
vérifié par un test).

- [ ] **Étape 1 : tests du domaine.** `TestParseIDRejects` (`""`, `a/b`, `a\nb`, 129 octets),
  `TestParseTitleRejectsNewline`, `TestParsePriorityRange` (0 et 4 refusés par `ParsePriority`),
  et sur le faux `Store` : `TestOpenPointRefusesExisting` (`ErrExists`),
  `TestOpenPointDefaultWhere` (`claude attach 1a2b3c4d`), `TestClosePointOnlyAuthorOrChef`
  (`ErrNotAuthor` pour un tiers ; `chef` passe), `TestEditPointRefusesClosed`,
  `TestSetSessionUpdatedAtOnlyOnStateChange` (`--now` seul ne bouge pas `UpdatedAt`),
  `TestSetChefWordSetsWordAt`, `TestSetChefEmptyWordClears`. Les lancer : échec (paquet absent).
- [ ] **Étape 2 : implémenter le domaine** ; tests verts.
- [ ] **Étape 3 : tests de l'adaptateur** (base dans `t.TempDir()`) :
  - `TestOpenCreatesPrivateFiles` : dossier `0700`, `board.db`, `-wal`, `-shm` en `0600` après
    une écriture ;
  - `TestOpenRefusesNewerSchema` : `schema_version` mise à `99` à la main → `errors.Is(err,
    board.ErrSchemaTooNew)` et le message cité ;
  - `TestRoundTripAllCollections` : chaque entité écrite par `Update` revient identique par
    `Read` (dates en UTC, `Queue` dans l'ordre) ;
  - `TestConcurrentMergesKeepBothFields` : deux `*Store` ouverts sur le même fichier, 50
    goroutines chacun appellent `board.Service.SetSession` sur la même ligne, l'un avec `Label`,
    l'autre avec `Now` ; aucune erreur, les deux derniers champs présents ;
  - `TestPurge` : point fermé il y a 31 jours et `done` de 31 jours supprimés, point fermé il y a
    29 jours, point ouvert ancien et `done` de 29 jours gardés ; compte rendu `1, 1` ;
  - `TestWatchSeesOtherConnection` : un `Watch` sur un `Store`, une écriture par un second
    `Store` → `changed` appelé en moins de 3 s ; une écriture par `Purge` du même `Store` aussi.
- [ ] **Étape 4 : implémenter `sqlitestore`** ; tests verts ; `mise run lint`, `mise run test`.
- [ ] **Étape 5 :** PR en brouillon `phase-2-1-board-store` (pas d'entrée CHANGELOG : rien de
  visible), relecture indépendante, corrections en commits séparés, PR prête, rapport au chef.

### Tâche 2.2 : CLI `chef-board`

**Fichiers :**
- Créer : `internal/adapters/cli/parse.go` (`Parse(args []string) (Command, error)`),
  `internal/adapters/cli/run.go` (`Execute`), `internal/adapters/cli/import.go` (lecture de
  l'export) ; test `parse_test.go`.
- Créer : `cmd/chef-board/main.go` (chemin de la base, ouverture de `sqlitestore`, `board.New`,
  `cli.Execute`) ; test `cmd/chef-board/main_test.go` (de bout en bout sur base temporaire).
- Modifier : `internal/domain/board/service.go` (`Import`), `README.md` (la CLI),
  `CHANGELOG.md`.

**Interfaces :**
- Consomme : `board.Service` et ses types (tâche 2.1), `sqlitestore.Open`.
- Produit :
  ```go
  // cli
  type Command struct { /* collection, verbe, id, champs donnés, --as, --json, --open */ }
  func Parse(args []string) (Command, error)
  func Execute(ctx context.Context, c Command, svc *board.Service, stdin io.Reader, stdout io.Writer) error
  // board
  type Export map[string][]ExportItem // clé : nom de collection de l'artifact
  type ExportItem struct { ID string; Data map[string]any }
  type ImportReport struct { Counts map[string]int; Unknown []string /* "later/x.foo" */ }
  func (s *Service) Import(ctx context.Context, e Export) (ImportReport, error)
  ```
  `cmd/chef-board` : `run(args []string, env func(string) string, stdin io.Reader, stdout,
  stderr io.Writer) int` ; code 0 en succès, 1 sur toute erreur, message en français sur stderr
  qui dit quoi corriger.

Commandes et options : exactement la table « La CLI `chef-board` » de la conception, plus
l'option globale `-db` (avant la commande). Les textes passent par l'argument ou par `-` (entrée
standard, un seul champ par commande). `list <collection> [--open] [--json]` et `get <collection>
<id> [--json]` : collections `points`, `sessions`, `resources`, `later`, `notes`, `done`,
`rules`, `chef` ; la sortie JSON garde les noms de champs de `chef.md` (`createdAt`,
`sessionId`…), la sortie texte une ligne par entrée (forme au choix).

Import (`import <fichier.json>`) : base vide exigée (`Tx.Empty`), sinon refus ; collections de
l'artifact `points`, `sessions`, `resources`, `later`, `notes`, `done`, `rules`, `meta` (seul
`meta/chef` est lu) ; champs de `chef.md` versés ; champs inconnus (dont `pageSha256`) listés
dans `ImportReport.Unknown` ; `priority` nombre ou texte `"1"`–`"3"` ; `queue` liste ou texte ;
`reminders` texte ou liste (jointe par `\n`) ; une date est RFC 3339 ou `AAAA-MM-JJ` (minuit
Paris). **Tout ou rien** : la moindre entrée invalide (titre absent ou multiligne, valeur fermée
inconnue, date illisible) annule l'import et le rapport liste toutes les entrées en cause, pour
corriger l'export à la main. Le rapport imprime le compte par collection.

- [ ] **Étape 1 : tests d'analyse** (`parse_test.go`) : `TestParsePointOpen` (tous les champs),
  `TestParseRejectsUnknownFlag`, `TestParseRejectsMissingID`, `TestParseQueueSplitsCommas`
  (`a,b` → `["a","b"]`), `TestParseStdinDash` (`--context -`), `TestParseWordEmptyClears`
  (`--word ""` distinct d'absent). Échec attendu.
- [ ] **Étape 2 : implémenter `Parse`** ; tests verts.
- [ ] **Étape 3 : tests de bout en bout** (`cmd/chef-board/main_test.go`, `-db` dans
  `t.TempDir()`) :
  - `TestPointLifecycle` : `point open` → `list points --open --json` le montre avec
    `createdAt` ; `point close --as <autre>` → code 1 et message qui nomme l'auteur ;
    `point close --as chef` → fermé, `closedAt` posé ;
  - `TestPointOpenExistingSuggestsAnotherTopic` : code 1, message « choisis un autre sujet » ;
  - `TestRejectsBadValues` : `--kind demande`, `point priority x 4`, `--title $'a\nb'`,
    `later add --due 12/04` → code 1, rien d'écrit ;
  - `TestSessionSetMerges` : deux `session set` de champs différents → les deux présents ;
  - `TestDbFlagAndEnv` : `CHEF_BOARD_DB` utilisé, `-db` l'emporte ;
  - `TestImportReportsUnknownFields` : export de fixture (données inventées) avec un champ
    `foo` et `meta/chef.pageSha256` → import fait, les deux listés, comptes justes ;
  - `TestImportIsAllOrNothing` : une entrée `later` sans titre → code 1, base toujours vide,
    l'entrée nommée ;
  - `TestImportRefusesNonEmptyBase`.
- [ ] **Étape 4 : implémenter** `Execute`, `Import`, `cmd/chef-board` ; tests verts ;
  `mise run lint`, `mise run test` ; README et CHANGELOG.
- [ ] **Étape 5 :** PR en brouillon `phase-2-2-chef-board`, relecture indépendante, corrections
  en commits séparés, PR prête, rapport au chef.
- [ ] **Étape 6 : essai du mode auto** (après fusion, accord du moment 1) : installer
  `chef-board` (`GOBIN=$HOME/.local/bin mise exec go@1.27 -- go install ./cmd/chef-board`), puis,
  **depuis la session qui construit, en mode auto**, sur le chemin par défaut :
  `chef-board session set essai-mode-auto --state run --now "essai"`, `chef-board list sessions`,
  `chef-board session rm essai-mode-auto`. Noter le résultat dans la PR et au chef.
  **Si le mode auto refuse** : arrêter la construction, ouvrir un point `decision` pour Gabriel
  (exception du mode auto pour `chef-board`, PR dotfiles qu'il relit ; repli sur l'approche socket
  seulement s'il refuse) et attendre.

### Tâche 2.3 : serveur, tableau en direct

**Fichiers :**
- Modifier : `internal/adapters/httpui/server.go` (dépendances, routes, CSP),
  `cmd/claude-chef-ui/main.go` (`-db`, `CHEF_BOARD_DB`, ouverture, purge, câblage),
  `CHANGELOG.md`, `README.md`.
- Créer : `internal/adapters/httpui/board.go` (JSON, diffusion), `internal/adapters/httpui/fonts/`
  (`InterVariable.woff2`, `LICENSE.txt` d'Inter, dernière version publiée par rsms/inter ;
  empreinte SHA-256 du woff2 dans le message de commit) ; test `board_test.go`.

**Interfaces :**
- Consomme : `board.Snapshot`, `board.Watcher`, `board.ErrSchemaTooNew` (2.1).
- Produit :
  ```go
  // httpui : New prend désormais un contexte (durée de vie de la diffusion) et ses dépendances
  type Deps struct {
  	Lister sessions.Lister; Transcripts sessions.Transcripts; Usage usage.Reader
  	Board BoardSource; Subagents sessions.Subagents /* tâche 2.4, nil accepté avant */ ; Backlog int
  }
  type BoardSource interface {
  	Read(ctx context.Context) (board.Snapshot, error)
  	Watch(ctx context.Context, changed func()) error
  }
  func New(ctx context.Context, d Deps) http.Handler
  ```
  JSON de `GET /api/board` (noms de champs de `chef.md`, dates RFC 3339 UTC, champs vides omis) :
  `{"points":[…ouverts…],"sessions":[…],"resources":[…],"later":[…],"notes":[…],"done":[…],
  "rules":[…],"chef":{…},"readAt":"…"}` ; `later[].project` ; `points[].priority` absent si 0.

Comportement :
- Une goroutine (lancée par `New`) relit le tableau à l'ouverture et à chaque `changed`, garde le
  dernier résultat (instantané ou erreur) et le diffuse aux abonnés ; chaque abonné a un canal de
  taille 1 où le plus récent remplace l'ancien (un client lent ne bloque personne).
- `BoardSource` est fourni par `cmd` : une petite enveloppe qui ouvre `sqlitestore` à la demande.
  Base absente : erreur `base absente (<chemin>) : elle naît au premier appel de chef-board` ;
  l'enveloppe retente l'ouverture chaque seconde, et le premier succès compte comme un
  changement. Le serveur ne crée jamais la base.
- `GET /api/board` : 200 et le JSON, ou 502 `{"error": "<message>"}`.
- `GET /api/board/stream` : SSE ; `: ouvert` d'abord, puis `event: board` avec le JSON entier, ou
  `event: error` avec `{"error": …}` ; à chaque changement le dernier état ; `: ping` toutes les
  15 s (réutiliser `stream` et `pingEvery`).
- `GET /fonts/inter.woff2` (`font/woff2`), `GET /fonts/LICENSE.txt` (`text/plain`).
- CSP : `font-src 'self'` ajouté, le reste inchangé.
- Purge : `cmd` appelle `Purge(now - 30 jours)` au démarrage (si la base existe) puis toutes les
  heures ; journal `purge du tableau` avec `points=` et `faits=`.

- [ ] **Étape 1 : tests** (`board_test.go`, faux `BoardSource` en mémoire) :
  `TestBoardJSON` (champs et noms attendus, points fermés exclus, priorité absente si 0),
  `TestBoardMissingDatabase` (502 et message), `TestBoardStreamSendsInitialAndChanges` (`: ouvert`,
  puis un `event: board`, puis un second après `changed`), `TestBoardStreamSlowClientKeepsLatest`,
  `TestBoardRecoversWhenDatabaseAppears` (erreur puis instantané sur le flux),
  `TestFontsServed` (type et corps non vide), `TestSecurityHeaders` mis à jour (`font-src 'self'`).
  Dans `cmd/claude-chef-ui/main_test.go` : `TestDbPathPrecedence` (`-db` > `CHEF_BOARD_DB` >
  `XDG_STATE_HOME` > `~/.local/state`).
- [ ] **Étape 2 : implémenter** ; tests verts ; `mise run lint`, `mise run test` ; CHANGELOG.
- [ ] **Étape 3 :** PR en brouillon `phase-2-3-board-server`, relecture indépendante,
  corrections en commits séparés, PR prête, rapport au chef ; redéploiement local après fusion.

### Tâche 2.4 : sous-agents en cours

**Fichiers :**
- Modifier : `internal/domain/sessions/session.go` (type et port), `internal/adapters/httpui/
  server.go` (`subagents` dans `/api/sessions`), `cmd/claude-chef-ui/main.go`, `CHANGELOG.md`.
- Créer : `internal/adapters/transcripts/subagents.go` ; test `subagents_test.go`.

**Interfaces produites** (package `sessions`) :

```go
type Subagent struct {
	Description, Type string
	StartedAt time.Time
	Unknown bool // meta.json illisible ou au format inattendu
}
type Subagents interface {
	Running(ctx context.Context, id SessionID) ([]Subagent, error)
}
```

Adaptateur : `(*transcripts.Reader).Running` (même racine `projectsDir` que les transcripts)
cherche `projectsDir/*/<id>/subagents/agent-*.meta.json` par `os.ReadDir` + `Stat`, comme
`findTranscript`. En cours = pas de champ `finished` **et** `agent-<id>.jsonl` modifié depuis
moins de 15 min (paramètre du constructeur). `Type` = `agentType`, `StartedAt` = date de
modification du `meta.json` à défaut de mieux (Linux ne donne pas la création de façon
portable), sinon horodatage de la première ligne du jsonl. `meta.json` illisible ou sans
`description` ni `agentType` : entrée `Unknown`, avertissement journalisé une fois par fichier.
JSON : `"subagents":[{"description","type","startedAt","unknown"}]`, seulement pour les sessions
vivantes (`Live()`), triés par `startedAt` ; tableau vide sinon.

- [ ] **Étape 1 : tests** (arbre dans `t.TempDir()`, `os.Chtimes` pour les âges) :
  `TestRunningSubagents` (un en cours rendu avec ses champs), `TestRunningSubagentsSkipsFinished`,
  `TestRunningSubagentsSkipsStale` (pas de `finished`, jsonl de 16 min → absent),
  `TestRunningSubagentsUnknownFormat` (`meta.json` tronqué → `Unknown`, un seul avertissement
  sur deux appels), `TestRunningSubagentsNoDir` (aucun dossier → vide, pas d'erreur) ; côté
  `httpui` : `TestSessionsIncludeSubagents` (vivante : liste ; arrêtée : `[]`, `Running` pas
  appelé).
- [ ] **Étape 2 : implémenter** ; tests verts ; lint et tests ; CHANGELOG.
- [ ] **Étape 3 :** PR en brouillon `phase-2-4-subagents`, relecture indépendante, corrections
  en commits séparés, PR prête, rapport au chef ; redéploiement local après fusion.

### Tâche 2.5 : page, style et barre latérale

**Fichiers :**
- Modifier : `internal/adapters/httpui/page/index.html` (style, structure, script),
  `internal/adapters/httpui/page/page_test.mjs` (faux DOM étendu : `/api/board/stream`),
  `CHANGELOG.md`.

**Interfaces :**
- Consomme : `/api/sessions` avec `subagents` (2.4), `/api/board` et son flux (2.3), la police.
- Produit (fonctions pures du script, testées par node, réutilisées par la 2.6) :
  ```js
  stateOf(agentSession, boardLine)   // → {key: "you"|"run"|"hold"|"done"|"idle", label: "t'attend"|"travaille"|"attend"|"finie"|"au repos"}
  joinSessions(agents, lines, chef)  // → {chef: carte|null, live: [carte…], ended: [carte…]}
  repoAndWorktree(cwd, worktree)     // → "dépôt · worktree" (derniers éléments)
  parisTime(iso), parisDay(iso)      // heure "HH:MM" et jour "AAAA-MM-JJ" de Paris (Intl, Europe/Paris)
  ```
  `joinSessions` rattache une ligne du tableau à une session par `sessionId` court, sinon par
  nom ; carte du chef : la session nommée `chef`, ou celle de `chef.chefSessionId` ; `ended` :
  sessions non vivantes et lignes en `done` ; une ligne sans session dans `claude agents` va
  dans `live` (ou `ended` si `done`) avec la mention « hors de la vue agents ».

Rendu (d'après la maquette v2 et la conception, « La page ») :
- `@font-face` Inter (`/fonts/inter.woff2`, `font-display: swap`) ; texte en Inter, identifiants
  et code en `"Codelia", monospace`.
- Fond : dégradé doux pêche, lilas, menthe en clair, leurs teintes de nuit en sombre ; panneaux
  en verre dépoli moins opaques et moins saturés que la maquette (valeurs en variables CSS en tête
  de feuille, pour les réglages à l'essai) ; thème Catppuccin retiré partout, transcript compris.
- Barre latérale : « Tableau » avec pastille du nombre de points ouverts ; carte du chef
  épinglée, filet, sessions vivantes ; « Terminées (N) » replié par défaut ; quotas en bas. À
  400 px elle passe au-dessus, repliable.
- Carte : ligne 1 nom et pastille d'état ; ligne 2 `dépôt · worktree` ; ligne 3 `now` et son
  âge, la PR, `waitingFor` ; filet pointillé puis les sous-agents en cours (description, âge,
  « format inconnu » pour `unknown`) ; sélection : fond teinté de la couleur d'état.
- Zone principale : `#tableau` (par défaut ; le contenu du tableau arrive à la 2.6, ici un
  emplacement) ou `#<sessionId>` (transcript restylé). Le fragment d'URL garde la vue.

- [ ] **Étape 1 : tests node** : `stateOf` (ligne `you` l'emporte sur `busy` ; sans ligne
  `waiting`/`busy`/`idle` traduits), `joinSessions` (rattachement par id court puis par nom ;
  chef épinglé par nom et par `chefSessionId` ; ligne orpheline marquée ; `done` dans `ended`),
  `repoAndWorktree` (`/home/x/Projects/r/.claude/worktrees/w` → `r · w`, sans worktree → `r`),
  `parisDay("2026-12-04T23:30:00Z") === "2026-12-05"`, et un test qu'aucune chaîne venue de
  l'API n'est passée à `innerHTML` (le test existant `TestPageHasNoUnsafeSinks` reste vert).
- [ ] **Étape 2 : implémenter** ; `mise run test-js` vert.
- [ ] **Étape 3 : capture** dans Chromium sans interface (`chromium --headless=new
  --screenshot`, clair et sombre, 1400 px et 400 px) sur une copie hors dépôt nourrie de
  données inventées ; comparer à la maquette v2 ; joindre la description des captures à la PR
  (pas les images si elles montrent des données réelles).
- [ ] **Étape 4 :** lint et tests ; CHANGELOG ; PR en brouillon `phase-2-5-page-style`,
  relecture indépendante, corrections en commits séparés, PR prête, rapport au chef ;
  redéploiement local après fusion, avec une ligne à Gabriel (le tableau arrive à la 2.6).

### Tâche 2.6 : page, le tableau

**Fichiers :**
- Modifier : `internal/adapters/httpui/page/index.html`, `page_test.mjs`, `CHANGELOG.md`.

**Interfaces :**
- Consomme : `/api/board/stream` (2.3), les fonctions de la 2.5.
- Produit (fonctions pures testées) :
  ```js
  sortPoints(points)                 // priorité 1,2,3 puis non triés ; à égalité createdAt croissant
  doneToday(done, now)               // {today: [...] (jour de Paris, plus récents d'abord), earlier: [...]}
  groupLater(items)                  // [{project, items}] ; "Autres" (project vide) en dernier ; dans un groupe : datées par due, puis commitment, puis idea
  headline(openCount)                // "Rien ne t'attend" | "1 point t'attend" | "N points t'attendent"
  counters(cards, done, now)         // {sessions, travaillent, attendent, faitsAujourdhui}
  ```

Rendu (conception, « Le tableau ») : en-tête (titre, compteurs, mot du chef avec `parisTime` de
`wordAt`) ; colonne gauche **T'attend** (chaque point dépliable : contexte complet, « où
répondre », bouton Copier par `navigator.clipboard.writeText` ; les URL du contexte et des
textes passent par `linkify` de la 2.0) puis **Fait aujourd'hui** replié,
5 plus récents puis « Voir les N autres » ; colonne droite **Plus tard** groupé (intertitre,
compteur, filet ; 3 entrées puis « Voir les N autres » par groupe) puis **Ressources** ; repliés
en bas : consignes, notes, jours précédents ; « sessions vues il y a N min » d'après
`chef.checkedAt`. Sur `event: error` ou flux coupé : bandeau en tête avec le message, dernier
tableau gardé et son âge affiché (« tableau lu il y a N min »), reconnexion comme le transcript.

- [ ] **Étape 1 : tests node** : `sortPoints` (priorités mêlées, non triés à la fin),
  `doneToday` aux bornes (`now` = `2026-12-05T00:10:00+01:00` : un fait à
  `2026-12-04T23:20:00Z` est d'aujourd'hui, un à `2026-12-04T22:50:00Z` d'hier),
  `groupLater` (ordre des groupes alphabétique, « Autres » dernier, ordre interne avec `due`),
  `headline` (0, 1, 2), rendu du flux : un `board` puis un `error` → bandeau visible, points
  toujours là ; « Voir les N autres » avec 7 faits → 5 visibles, bouton « Voir les 2 autres ».
- [ ] **Étape 2 : implémenter** ; `mise run test-js` vert.
- [ ] **Étape 3 : capture** Chromium comme à la 2.5, avec une base d'essai remplie par
  `chef-board` (données inventées, `-db` hors dépôt) servie par un serveur local sur un socket
  d'essai.
- [ ] **Étape 4 :** lint et tests ; CHANGELOG ; PR en brouillon `phase-2-6-page-board`,
  relecture indépendante, corrections en commits séparés, PR prête, rapport au chef ;
  redéploiement local après fusion, avec une ligne à Gabriel sur quoi regarder.

### Tâche 2.7 : `v0.3.0`, PR dotfiles, essai de l'import sur une copie

**Fichiers (ce dépôt) :** `CHANGELOG.md` (`## v0.3.0 - <date>`), `README.md` ; tag annoté
`v0.3.0` après fusion.

**Fichiers (source chezmoi, une PR, branche `claude-chef-ui-bascule`, worktree par
`git wt-add`) :**
- `.chezmoidata/claude-chef-ui.yaml` : `claudeChefUi.version: v0.3.0`.
- `run_onchange_after_claude-chef-ui.sh.tmpl` : installer aussi
  `github.com/Crocmagnon/claude-chef-ui/cmd/chef-board@{{ .claudeChefUi.version }}` (même
  `GOBIN`) ; le reste inchangé.
- `dot_claude/agents/chef.md` : section Board réécrite pour la base locale et la CLI (conception,
  « Chef et workers ») : outils MCP, slug, `ifVersion`, publication de la page, `pageSha256` et
  déclaration de capacités retirés ; démarrage en quatre cas (CLI absente, import depuis
  l'artifact, migration de l'ancien `BOARD.md`, lecture et réconciliation) ; ménage des 30 jours
  retiré (fait par le serveur) ; `project` posé sur chaque « plus tard » ; `BOARD.md` garde
  `## Passation` et `## Vue`. Le paragraphe de consigne des workers devient :

  > When you need the user (a question, a decision, an approval to give in your session, a PR
  > to merge or review, a trial), open a point on the chef's board with the `chef-board` CLI:
  > `chef-board point open <name>-<topic> --as <name> --kind <question|decision|approval|pr|trial>
  > --title "<one self-sufficient line>" --context "<a few lines: options, your recommendation,
  > links>" [--session-id <id>] [--where "<where to answer>"]`. Your session id is the short
  > `id` (8 characters) of your entry in `claude agents --json` (same cwd); `--where` defaults to
  > `claude attach <id>`. If the id exists, pick another topic. Name the point in your report to
  > the chef. Once answered, close it yourself: `chef-board point close <id> --as <name>
  > --outcome "<one line>"`. Never touch a point you did not open.
  >
  > Keep your line true with `chef-board session set <name> --state <run|you|hold|done>
  > --label "<a few words>" --now "<one sentence>" [--pr <url>] [--session-id <id>]` each time
  > your state changes: `you` when you ask the user something, `run` as soon as you work again,
  > `done` last. Without `chef-board` on your PATH, send the point's fields and your state to
  > the chef with `SendMessage` instead.

- [ ] **Étape 1 :** PR `v0.3.0` de ce dépôt (CHANGELOG, README) ; relecture ; le chef fusionne ;
  tag annoté `v0.3.0` poussé.
- [ ] **Étape 2 : essai de l'import sur une copie** (sans Gabriel) : exporter la base de
  l'artifact `02be1e52-460f-4abc-819b-0f3e01e79776` (`db_list` de chaque collection, lecture
  seule) dans `$CLAUDE_JOB_DIR/tmp/export.json` au format `{"<collection>": [{"id","data"}…]}` ;
  `chef-board -db $CLAUDE_JOB_DIR/tmp/board.db import …` ; comparer les comptes à l'export et
  lire la liste des champs inconnus ; lancer le serveur sur cette copie (socket d'essai) et
  vérifier `/api/board`. Tout écart corrigé par une PR avant la bascule ; le résultat (comptes,
  champs inconnus, sans données) va dans la PR dotfiles. Supprimer l'export et la copie après.
- [ ] **Étape 3 :** PR dotfiles en brouillon ; relecture indépendante ; corrections en commits
  séparés ; PR prête. Point `pr` pour Gabriel (moment 3) : relire et fusionner, puis choisir le
  moment calme de la bascule.

### Tâche 2.8 : la bascule (maison)

Par le chef sortant et la session qui construit, au moment choisi par Gabriel (conception, « La
bascule ») :

- [ ] **Étape 1 :** Gabriel fusionne la PR dotfiles ; `chezmoi apply` avec son accord direct
  (dans la session qui l'exécute) ; `chef-board` et `claude-chef-ui` `v0.3.0` installés
  (`version=` dans le journal, `chef-board list chef` répond).
- [ ] **Étape 2 :** le chef sortant cesse d'écrire dans l'artifact, l'exporte (même format qu'à
  la 2.7) hors dépôt, `chef-board import` dans la base réelle (vide) ; comptes comparés à
  l'export ; champs inconnus lus.
- [ ] **Étape 3 :** passation vers un nouveau chef, qui démarre sur la base locale (cas 4 de son
  démarrage), envoie la nouvelle consigne aux workers vivants et met `## Vue` dans `BOARD.md`.
- [ ] **Étape 4 :** Gabriel regarde la page (point `trial`). L'artifact reste figé une semaine.
- [ ] **Étape 5 :** une semaine après, sur le oui de Gabriel (point `approval`), suppression de
  la page artifact puis de `~/.claude/chef/dashboard.html` (PR dotfiles si le fichier vient de
  chezmoi), une à la fois.

### Tâche 2.9 : bureau

À partir du 07/12, la seule tâche qui attend une décision et une date ; rien n'en dépend.

- [ ] **Étape 1 :** Gabriel choisit l'accès (tunnel SSH, ou port NATé avec `basic_auth`) et
  rend sa décision de conformité ; la PR dotfiles étend le déploiement à l'hôte du bureau sous la
  condition `work` (`bind` sur l'adresse retenue, `basic_auth` selon l'accès, linger).
- [ ] **Étape 2 :** essai avec Gabriel ; le chef du bureau démarre et verse son board existant
  (cas 2 ou 3 de son démarrage) ; Gabriel regarde la page.

## Après la phase 2

- Phase 3 : terminal `claude attach` (PTY, WebSocket, xterm.js embarqué), avec l'essai de
  `/voice` à travers le terminal, à la maison puis au bureau.
- Une phase à part, après quelques jours d'usage : écritures depuis la page (marquer vu,
  repousser, priorité, notes par conversation).
