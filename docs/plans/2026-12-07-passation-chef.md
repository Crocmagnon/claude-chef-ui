# La passation du chef par le serveur : plan d'implémentation

> **Pour les sessions qui construisent :** une PR en brouillon par phase, les tests d'abord,
> les corrections de relecture en commits séparés (`CLAUDE.md`). Cases `- [ ]` pour suivre.

**But :** le serveur mène la relève du chef (arrêt de l'ancien, lancement du nouveau, jamais deux
vivants), déclenchée par le chef lui-même, par le bouton « Nouveau chef », ou par « Lancer un
chef » quand aucun ne vit ; la passation vit dans la base.

**Architecture :** une relève est une ligne `handovers` de la base. Le domaine `board` valide les
demandes (page, CLI) et les transitions ; une machine à états (`internal/domain/handover`), qui
tourne dans le serveur, fait avancer la relève **selon son état, pas selon ce qui l'a
déclenchée**. Elle lit les sessions par le port `sessions.Lister` et agit sur `claude` par un
nouveau port `handover.Claude`, implémenté dans `claudecli`. La page et la CLI n'écrivent que des
demandes ; seul le serveur arrête et lance.

**Pile :** Go (bibliothèque standard, `modernc.org/sqlite`), page en JS sans framework
(`internal/adapters/httpui/page/app.js`).

**Conception :** `docs/plans/2026-12-07-passation-chef-design.md` (décisions de Gabriel du
07/12 : approche A, passation dans la base). À lire avant toute phase : ce plan ne répète pas ses
raisons.

## Contraintes globales

- Commande de lancement fixe, sans rien venir de la page : `claude --bg --agent <chef-agent> -n
  <chef-name> "Reprends depuis la dernière passation (chef-board get handover)."`, dans le
  dossier du board (`<chef-agent>` et `<chef-name>` valent `chef`, réglables seulement par la
  configuration du serveur).
- Le chef lancé par le serveur **survit à un redémarrage du service** (décision du chef, 07/12 :
  `chezmoi apply` et chaque déploiement redémarrent l'unité).
- Le serveur n'arrête et ne supprime que des sessions en arrière-plan nommées `<chef-name>` ;
  l'ancien chef est trouvé par ce nom dans `claude agents --json --all`, jamais par
  `ChefSessionID` (vide ou périmé possible, et faux sur une copie de la base).
- Délais par défaut, en configuration du serveur : inactivité de l'ancien 2 min ; arrêt de
  l'ancien 2 min ; vie du nouvel id 2 min ; lancement inconnu tenu pour « peut démarrer » 5 min ;
  garde anti-boucle 5 min ; `requested` sans réponse 10 min (affichage de la page) ; pas de
  relève automatique avant 1 h de vie ; moment calme 30 min sans message de Gabriel.
- Boutons qui lancent ou arrêtent : session OIDC de moins de 12 h, ou auth basic depuis la
  machine ; confirmation à chaque clic.
- Pas de numéro de phase dans ce que lit Gabriel (page, CHANGELOG, points).
- Chaque PR visible ajoute une entrée à `CHANGELOG.md`.
- Les changements de `~/.claude/agents/chef.md`, de la fonction fish `chef` et de l'unité du
  service passent par des PR dotfiles (source chezmoi), que Gabriel relit et fusionne.
- Au bureau, rien ne change : sans `-chef-dir`, pas de relève ni de boutons, le lanceur du
  bureau reste tel quel.

## Points de relecture

Cas que la conception implique sans qu'un test de tâche les couvre d'office ; chacun a son test
dans la phase indiquée.

1. Un `claude --bg` qui rend une erreur après avoir créé la session (id affiché puis code ≠ 0) :
   l'id est noté quand même, sinon la garde du doublon ne le voit pas (phase 3,
   `TestLaunchNotesIDOnError`).
2. Serveur arrêté entre `claude --bg` et l'écriture de `NewID` : au redémarrage, la relève est en
   `launching` avec `LaunchStartedAt` mais sans `NewID` ; ni second lancement aveugle, ni
   blocage (phase 3, `TestLaunchInterruptedAdoptsLiveChef`, `TestLaunchInterruptedWaits`).
3. Deux clics « Lancer un chef » simultanés (deux onglets) : une seule relève, un seul lancement
   (phase 2, `TestStartLaunchTwiceOneHandover`).
4. Passation de plusieurs Ko avec retours à la ligne et caractères non ASCII : rendue telle quelle
   par `get handover` et par la page (phase 2, `TestReadyKeepsTextVerbatim`).
5. Une session interactive nommée `chef` : elle compte comme « chef vivant » (pas de lancement),
   le serveur ne tente ni `stop` ni `rm` dessus, la relève échoue avec la raison, et la page dit
   « un chef tourne dans un terminal : relève impossible depuis la page » (phase 3,
   `TestInteractiveChefBlocks` ; phase 4, test de page).

---

## Phase 0 : essais à la main du lancement depuis le service

Aucun code. Résultat écrit dans ce plan (« Résultat des essais »), par une PR doc.

- [x] Lire l'unité (`systemctl --user cat claude-chef-ui`) et l'environnement réel du serveur
  (`/proc/<pid>/environ`). Aujourd'hui : `EnvironmentFile=…/hash.env`, `PATH` fixé, ni
  `KillMode` ni `Delegate` (donc `KillMode=control-group` : tout le groupe meurt au redémarrage).
- [x] **Ce qui porte les sessions.** `claude --bg` ne garde pas lui-même la session : il la
  confie à un démon, `claude daemon run --origin transient` (constaté le 07/12 : pid 731068,
  parent `systemd --user`, cgroup `app.slice/kitty-1716-0.scope`, **le scope du terminal où il
  est né**), dont chaque session est un `claude bg-pty-host` enfant. L'environnement et le cgroup
  qui comptent sont donc ceux du démon, pas ceux de `claude --bg`. Relever pour chaque essai :
  le démon existait-il avant ? `ps -o pid,ppid,args`, `/proc/<pid>/cgroup` et
  `/proc/<pid>/environ` du démon et du `bg-pty-host` de la session d'essai. **Ne jamais arrêter
  le démon en place** : il porte le vrai chef et les workers.
- [x] **Environnement.** Créer une unité jetable identique (`~/.config/systemd/user/
  essai-releve.service` : même `EnvironmentFile`, même `PATH`, `WorkingDirectory=` le dossier du
  board, pour éprouver sa confiance, `ExecStart` = un script qui lance
  `claude --bg -n essai-releve --model haiku "<consigne>"` puis dort), avec la consigne :
  `git -C <un clone de code> fetch --dry-run`, `gh auth status`, `chef-board get chef --json`,
  `claude agents --json`, puis s'arrêter. **Pas** `--agent chef` : un chef jetable agirait sur
  le vrai tableau. Lire `claude logs essai-releve` : chaque commande a-t-elle marché ? un prompt
  de permission ? une confiance de dossier demandée ? Noter les variables manquantes
  (`SSH_AUTH_SOCK` attendu ; peut-être `DBUS_SESSION_BUS_ADDRESS`, `GH_*`) et pourquoi chacune.
- [ ] **Survie au redémarrage, démon déjà vivant** (le cas courant) : `systemctl --user restart
  essai-releve` ; la session `essai-releve` vit-elle encore ? Attendu : oui, elle est chez le
  démon ; l'essai le confirme sans rien prouver pour l'autre cas.
- [x] **Survie au redémarrage, sans démon** : le premier `claude --bg` du service crée alors le
  démon **dans le cgroup de l'unité**, et un redémarrage le tuerait avec toutes ses sessions,
  workers compris. Chercher d'abord si le démon s'isole (variable ou option qui déplace son socket
  `/tmp/cc-daemon-<uid>` ou son dossier, `claude daemon --help`) : si oui, l'essai se fait avec
  un démon jetable isolé, sans toucher au vrai. Sinon, l'essai attend un moment sans aucune
  session vivante, avec l'accord de Gabriel donné dans la session (point `approval`). Essayer
  sans parade, puis avec la parade par défaut : le lanceur passe par `systemd-run --user --scope
  --collect --unit claude-chef-<horodatage> -- claude --bg …`, de sorte qu'un démon créé là vit
  dans ce scope, hors de l'unité ; refaire le redémarrage. Parade de repli : `KillMode=process`
  dans l'unité (PR dotfiles). Noter aussi que le démon actuel vit dans le scope d'une fenêtre
  kitty : la fermer pourrait tuer toutes les sessions, hors de ce chantier mais à dire à Gabriel
  (carte à valider).
- [ ] **Environnement selon le cas** (attente non vérifiée, voir « Non vérifié ») : avec un démon déjà vivant, l'environnement de la session
  est celui du démon (celui du terminal qui l'a créé), et `Env` du lanceur ne compte pas ; sans
  démon, c'est celui du lanceur. La liste des variables vaut pour ce second cas.
- [x] Ménage : fait (`claude stop`/`claude rm` de la session, démon jetable arrêté, unité jetable
  retirée, `systemctl --user daemon-reload`).
- [x] Écrire le résultat ici : liste des variables (réduite : à faire en phase 3), mode de permission, parade de survie
  retenue. Si un chef lancé ainsi ne peut pas travailler, ou ne survit à aucune parade,
  **arrêter** et ouvrir un point à Gabriel : l'approche A ne tient pas en l'état.

### Résultat des essais

Faits le 07/12 (Europe/Paris, vers 12 h 30), à la main, sur la machine de Gabriel. Le vrai
démon (pid 731068) et ses sessions n'ont pas été touchés.

**Isolation du démon : le dossier de socket dérive de `CLAUDE_CONFIG_DIR`.** Le démon écoute dans
`/tmp/cc-daemon-<uid>/<sha256(dossier de config)[0:8]>/`. Un `CLAUDE_CONFIG_DIR` jetable (avec
`.credentials.json` en lien symbolique et une copie de `~/.claude.json`) donne donc un démon et
des sessions entièrement séparés du vrai : l'essai « sans démon » s'est fait ainsi, **sans accord
de Gabriel à demander** (rien de vivant n'était en jeu). `claude daemon stop --any` lancé avec ce
même `CLAUDE_CONFIG_DIR` n'a arrêté que le démon jetable. Les phases 5 et 6 (vrai chef) restent à
accorder.

**Environnement : suffisant avec l'environnement complet de l'unité (pas encore avec la liste réduite de la phase 3).** Unité jetable (`EnvironmentFile`, `PATH` et `WorkingDirectory` du
service réel, ici le dossier du board), session `claude --bg --model haiku` : `git fetch --dry-run`,
`gh auth status`, `chef-board get chef --json` et `claude agents --json` ont marché ; le mode de
permission est **`auto`** (« auto mode on »), aucun prompt de permission, aucune confiance de
dossier demandée. L'environnement d'une unité `--user` n'est pas minimal : il hérite de celui que
le gestionnaire utilisateur a importé à l'ouverture de la session (≈ 100 variables), dont
`SSH_AUTH_SOCK`, `DBUS_SESSION_BUS_ADDRESS`, `XDG_RUNTIME_DIR` et `GITHUB_API_TOKEN`. Variables du
démon actuel **absentes** du démon lancé par l'unité : `ANTHROPIC_BASE_URL`
(`http://localhost:13862`, le proxy `claude-proxy.service` ; la session d'essai a parlé à l'API
sans lui), `CLAUDE_CODE_TMPDIR`, `GOROOT`/`GOBIN`, `CARGO_HOME`, `HERDR_*`, `GPG_TTY`. Aucune n'a
manqué aux quatre commandes ; à réévaluer en phase 3 (ajouter `Environment=ANTHROPIC_BASE_URL=…` à
l'unité si le proxy compte pour le chef lancé par le serveur).

**Survie au redémarrage, sans démon** (le premier `claude --bg` de l'unité crée le démon) :
- sans parade : `systemctl --user restart` tue le démon **et** sa session (cgroup de l'unité,
  `KillMode=control-group`) ; confirmé.
- avec la parade `systemd-run --user --scope --collect --unit claude-chef-<horodatage> -- claude
  --bg …` : le démon naît dans `app.slice/claude-chef-<horodatage>.scope`, hors de l'unité ; après
  `restart`, même démon (pid inchangé) et même session (même id, `state: done`, toujours
  listée). **Parade retenue** ; `KillMode=process` n'a pas été nécessaire.
- le lanceur doit tester d'abord `claude agents --json` (ou accepter qu'un second `claude --bg`
  rejoigne le démon existant) : un `claude --bg` relancé par le script après le redémarrage a
  créé une seconde session dans l'essai sans parade.

**Non vérifié** : la survie d'une session **active** au redémarrage (la session d'essai était
`done` : seul le pid inchangé du démon prouve qu'il n'est pas mort) ; la survie avec le démon
**déjà vivant** (le cas courant). Dans ce cas, le chef lancé par le serveur est un enfant du
vrai démon, qui vit dans le scope de la fenêtre kitty : il ne survit qu'autant que cette fenêtre
(carte `chef-demon-claude-dans-kitty`), pas grâce à la parade ; le comportement d'un
vrai `--agent chef` (non essayé, il agirait sur le vrai tableau) ; la durée de vie d'un démon
lancé ainsi (« exits once no client is connected and no background session is running »).

**Conclusion : l'approche A tient.** Le chantier continue en phase 1.

À signaler à Gabriel (hors chantier) : `env | grep GITHUB` dans la consigne d'essai a écrit le
début de `GITHUB_API_TOKEN` dans le transcript de la session jetable (supprimée par `claude rm`,
dossier de config effacé) ; le démon réel exporte ce jeton à toutes ses sessions.

---

## Phase 1 : contrôle d'authentification commun au terminal et aux écritures sensibles

Une PR. Aucun changement visible : refactor qui prépare les routes `POST` de la phase 4.

**Fichiers :**
- Modifier : `internal/adapters/httpui/terminal.go` (type `termAuth`, l. 82, et le bloc
  `if auth.method == "oidc"` de `termRun.run`), `internal/adapters/httpui/server.go` (l'âge
  maximal connu même sans `-terminal`), `cmd/claude-chef-ui/main.go`.
- Créer : `internal/adapters/httpui/freshauth.go`, `internal/adapters/httpui/freshauth_test.go`.

**Interfaces :**
- `func freshAuth(ctx context.Context, maxAge time.Duration) (termAuth, time.Duration, bool)` :
  rend l'auth, son âge, et `ok` vrai pour `method == "basic"` (que la barrière ne pose que pour
  une requête locale, `gate.go`) ou pour `method == "oidc"` avec `authAt != 0` et âge ≤ `maxAge`.
- `func (s *server) requireFreshAuth(w http.ResponseWriter, r *http.Request) (termAuth, bool)` :
  répond `403` avec `{"error":"reconnexion Authelia requise","reauth":true}` et journalise comme
  le terminal quand `freshAuth` refuse.
- L'âge maximal vient de la configuration du terminal quand `-terminal` est posé, sinon de
  `DefaultTerminalAuthMaxAge` (12 h) : les boutons de la phase 4 n'exigent pas `-terminal`.

- [ ] Tests : `TestFreshAuthBasicLocal` (basic → ok), `TestFreshAuthOIDCYoung` (11 h, max 12 h
  → ok), `TestFreshAuthOIDCOld` (13 h → refus, âge 13 h rendu), `TestFreshAuthOIDCNoAuthAt`
  (authAt 0 → refus), `TestFreshAuthMissing` (contexte sans auth → refus),
  `TestFreshAuthMaxAgeWithoutTerminal` (serveur sans `-terminal` → 12 h).
- [ ] Les voir échouer (`go test ./internal/adapters/httpui -run FreshAuth`).
- [ ] Écrire `freshAuth`, `requireFreshAuth` ; `termRun.run` appelle `freshAuth` (même code de
  fermeture `CloseReauthRequired` qu'aujourd'hui).
- [ ] `mise run test` et `mise run lint` verts (les tests du terminal passent sans changement).
- [ ] Commit.

---

## Phase 2 : la relève dans le domaine, la base et la CLI

Une PR. Visible dans la CLI ; **change le schéma**.

**Fichiers :**
- Créer : `internal/domain/board/handover.go`, `internal/domain/board/handover_test.go`.
- Modifier : `internal/domain/board/ports.go` (méthodes de `Tx`),
  `internal/adapters/sqlitestore/schema.go` (nouvelle entrée de
  `migrations`), `internal/adapters/sqlitestore/store.go` (lecture, écriture, `handovers` dans
  `tableNames`, l. 563), `internal/adapters/cli/run.go` et `parse.go`, `docs/install.md`
  (table des versions de schéma, l. 345), `CHANGELOG.md`.
- Tests : `internal/adapters/sqlitestore/handover_test.go`,
  `internal/adapters/cli/handover_test.go`.

**Interfaces (domaine, package `board`) :**
- `type HandoverID int64` (posé par la base, croissant).
- `type HandoverState string` : `requested`, `ready`, `stopping`, `launching`, `done`, `failed`.
  `func (s HandoverState) Open() bool` : ni `done` ni `failed`.
- `type HandoverTrigger string` : `auto` (le chef), `page` (« Nouveau chef »), `launch`
  (« Lancer un chef »), `restart` (« Arrêter et relancer »), `seed` (reprise unique de
  `## Passation`, phase 5).
- `type Handover struct { ID HandoverID; Trigger HandoverTrigger; State HandoverState;
  Text string; TextAt time.Time; Stale bool; OldID, NewID sessions.ShortID; LaunchStartedAt,
  LaunchEndedAt, LaunchedAt, CreatedAt, UpdatedAt time.Time; Reason string }`. `OldID` est posé
  par le runner (phase 3), jamais par le domaine. `Stale` : le texte n'a pas été écrit pour
  cette relève (`launch`, `restart`) ; `TextAt` dit quand il l'a été. `LaunchStartedAt` est
  écrit **avant** l'appel à `claude --bg`, `LaunchEndedAt` dès qu'il rend (succès ou échec),
  `NewID` et `LaunchedAt` s'il a rendu un id : `LaunchStartedAt` sans `LaunchEndedAt` veut dire
  « lancement interrompu » (plantage du serveur), `LaunchEndedAt` sans `NewID` « lancement
  refusé net ».
- Les relèves ne sont pas dans `Snapshot` (ni export, ni `Import`, ni `onlyItems`, qui restent
  inchangés) : la page les lit par `Service.HandoverView(ctx) (open, last *Handover, err
  error)` (la relève ouverte, la dernière fermée). `Empty()` les compte (`tableNames`) : un
  import exige toujours une base vide.
- `Tx` : `AddHandover(Handover) (HandoverID, error)`, `Handover(HandoverID) (Handover, bool,
  error)`, `PutHandover(Handover) error`, `OpenHandover() (Handover, bool, error)` (au plus une),
  `LastHandover(state HandoverState) (Handover, bool, error)` (la plus récente dans cet état,
  **par id décroissant**, pas par `UpdatedAt` : une reprise `seed` créée pendant un `launching`
  ouvert reste la dernière `done` quand ce lancement aboutit après elle),
  `LatestHandoverText() (text string, at time.Time, ok bool, err error)` (le texte non vide le
  plus récent, toutes relèves confondues, par `TextAt` décroissant puis id décroissant),
  `HandoversFailedSince(t time.Time) ([]Handover, error)`.
- `Service` (garde des 5 min : option `WithHandoverCooldown`, défaut 5 min, comptée depuis le
  dernier `LaunchStartedAt`) :
  - `RequestHandover(ctx, as string) (HandoverID, error)` : `as == Gabriel` ; `ErrConflict` si
    une relève est ouverte ou dans la garde ; crée `requested` (trigger `page`). Pas encore de
    geste : il vient en phase 5.
  - `ReadyHandover(ctx, as string, text string) (HandoverID, error)` : `as == "chef"` ; texte
    vide ou blanc → `ErrInvalid` ; passe la `requested` ouverte en `ready` avec le texte, ou,
    sans relève ouverte, en crée une `ready` (trigger `auto`, garde des 5 min) ; `ErrConflict`
    si la relève ouverte est au-delà de `requested`.
  - `StartLaunch(ctx, as string, trigger HandoverTrigger) (HandoverID, error)` : `as == Gabriel`,
    trigger `launch` ou `restart`. Une relève ouverte en `requested` ou `ready` passe en `failed`
    (« remplacée par un lancement direct ») ; en `stopping` ou `launching` → `ErrConflict`
    (« relève en cours »). `restart` subit la garde des 5 min, `launch` non. Crée la relève en
    `stopping` (`restart`) ou `launching` sans `LaunchStartedAt` (`launch`), avec `Text` et
    `TextAt` = **le texte non vide le plus récent de toutes les relèves** (`LatestHandoverText` :
    `done`, `failed`, remplacée ; le texte qu'un chef vient d'envoyer avant un échec n'est pas
    perdu), vide s'il n'y en a aucun, et `Stale = true`. Elle ne lance rien : seul le runner lance.
  - `SeedHandover(ctx, as string, text string) (HandoverID, error)` : `as == "chef"` ; refusé
    (`ErrConflict`) dès qu'une relève a un texte non vide (pas seulement dès qu'une ligne existe :
    un « Lancer un chef » cliqué avant la bascule crée une ligne au texte vide) ; crée une relève
    `done`, trigger `seed`. `get handover` rend la dernière `done`, donc la reprise.
  - `AdvanceHandover(ctx, id HandoverID, to HandoverState, patch HandoverPatch) error` : réservé
    au runner ; transitions permises : `ready→stopping`, `ready→launching` (ancien déjà parti),
    `stopping→launching`, `launching→done`, tout état ouvert → `failed` (raison obligatoire) ;
    un patch sans changement d'état est permis (`OldID`, `LaunchStartedAt`, `LaunchEndedAt`,
    `NewID`, `LaunchedAt`). `HandoverPatch{OldID, NewID *sessions.ShortID; LaunchStartedAt,
    LaunchEndedAt, LaunchedAt *time.Time; Reason *string}`.

**Base :** une nouvelle entrée de `migrations` (jamais une modification d'une publiée) :
`CREATE TABLE handovers (id INTEGER PRIMARY KEY AUTOINCREMENT, trigger TEXT NOT NULL, state TEXT
NOT NULL, text TEXT NOT NULL, stale INTEGER NOT NULL, old_id TEXT NOT NULL, new_id TEXT NOT NULL,
text_at TEXT NOT NULL, launch_started_at TEXT NOT NULL, launch_ended_at TEXT NOT NULL,
launched_at TEXT NOT NULL, created_at TEXT NOT NULL, updated_at
TEXT NOT NULL, reason TEXT NOT NULL) STRICT` (valeurs vides plutôt que `NULL`, comme les autres
tables), et `CREATE UNIQUE INDEX handovers_one_open ON handovers((1)) WHERE state NOT IN
('done','failed')`.

**CLI :**
- `chef-board chef handover ready --text - --as chef` → `relève <id> : prête`.
- `chef-board chef handover seed --text - --as chef` → `passation reprise (relève <id>)`.
- `chef-board chef handover status [--json]` → la relève ouverte ; sinon `aucune relève
  ouverte` (texte) ou `null` (JSON) ; code 0 dans les deux cas.
- `chef-board get handover [--json]` → la dernière relève `done` (`id`, `text`, `stale`,
  `oldId`, `newId`, `at`) ; sans relève `done` : `aucune passation` (texte) ou `null` (JSON),
  code 0. Une `done` au texte vide (lancement direct sans passation antérieure) est rendue telle
  quelle, `stale: true`.

**CHANGELOG :** « Change le schéma de la base : sauvegarde-la avant (`docs/install.md`). Mets à
jour `chef-board` d'abord (il migre), puis redémarre le serveur » (un serveur plus ancien que la
base démarre mais `/api/board` répond « base indisponible : base en version N, ce binaire connaît
N-1 » jusqu'à son redémarrage ; seul l'ancien `chef-board` refuse, `ErrSchemaTooNew`).

- [ ] Tests domaine : `TestRequestHandoverCreatesRequested`, `TestRequestHandoverRefusesWhenOpen`,
  `TestRequestHandoverCooldown` (lancement il y a 4 min → `ErrConflict` ; 6 min → ok),
  `TestReadyEmptyTextRefused`, `TestReadyFromRequested`, `TestReadyAutoCreates`,
  `TestReadyAfterStoppingRefused`, `TestStartLaunchReplacesRequested` (→ `failed` « remplacée par
  un lancement direct », nouvelle en `launching`, `Stale`), `TestStartLaunchConflictsWhenLaunching`,
  `TestStartLaunchNoCooldown`, `TestRestartCooldown`, `TestStartLaunchEmptyTextWithoutDone`,
  `TestStartLaunchTakesFreshestText` (`ready` puis `failed` avec texte « B » après une `done`
  « A » → « B », `Stale`, `TextAt` de « B »), `TestSeedAfterEmptyLaunch` (une `done` au texte
  vide → seed accepté), `TestSeedRefusedAfterText`, `TestHandoverView`, `TestAdvanceOnlyAllowedTransitions` (table de toutes les paires),
  `TestFailedNeedsReason`.
- [ ] Tests base : `TestHandoverRoundTrip`, `TestOneOpenHandoverEnforced`,
  `TestStartLaunchTwiceOneHandover` (point 3), `TestReadyKeepsTextVerbatim` (point 4 : 8 Ko,
  `\n`, « é », emoji), `TestMigrationKeepsExistingRows`, `TestEmptyCountsHandovers`.
- [ ] Tests CLI : `TestHandoverReadyStdin`, `TestHandoverSeed`, `TestHandoverStatusNone`,
  `TestGetHandoverJSON`, `TestGetHandoverNone`.
- [ ] Les voir échouer, écrire le code, les voir passer ; `mise run test`, `mise run lint`.
- [ ] `docs/install.md` (version → schéma), CHANGELOG, commit.

---

## Phase 3 : le serveur mène la relève

Une PR ici, et une PR dotfiles pour l'unité du service.

**Fichiers :**
- Créer : `internal/domain/handover/runner.go`, `runner_test.go` (faux pour les ports, horloge
  réglable), `internal/adapters/claudecli/launch.go`, `launch_test.go`.
- Modifier : `cmd/claude-chef-ui/main.go` (configuration et câblage).

**Interfaces :**
- Port (package `handover`) :
  ```go
  type Claude interface {
      Stop(ctx context.Context, id sessions.ShortID) error
      Remove(ctx context.Context, id sessions.ShortID) error
      // Launch lance le chef et rend l'id affiché, même quand la commande échoue ensuite.
      Launch(ctx context.Context) (sessions.ShortID, error)
  }
  ```
- `type Config struct { Name string; IdleWait, StopWait, LiveWait, UnknownStartWait
  time.Duration }` (défauts `chef`, 2 min, 2 min, 2 min, 5 min).
- `func NewRunner(b *board.Service, l sessions.Lister, c Claude, cfg Config, now func()
  time.Time) *Runner`. Le `Lister` donné au runner est un `claudecli.Agents` à part, **sans
  cache** (TTL 0) : le contrôle « aucun chef vivant » ne lit jamais une liste vieille de 2 s.
- `func (r *Runner) Step(ctx context.Context) error` : un pas, idempotent ; appelé au démarrage
  du serveur (c'est la réconciliation), toutes les 5 s et à chaque changement de la base.
- `func (r *Runner) Run(ctx context.Context, changes <-chan struct{})`. Le canal est nourri par
  `sqlitestore.(*Store).Watch` (`watch.go`), le même sondage de la version de la base que le flux
  de la page : il voit les écritures de `chef-board`, autre processus.
- Adaptateur `claudecli.Launcher{Bin, Dir, Agent, Name string; Env []string; Scope bool;
  Timeout time.Duration}` : `claude stop <id>`, `claude rm <id>`, et le lancement fixe dans
  `Dir`, avec `Env` exactement, sans shell, chaque commande bornée par `Timeout` (défaut 60 s ;
  dépassé : processus tué, erreur rendue, le pas suivant reprend) ; avec `Scope`, préfixé de
  `systemd-run --user --scope --collect --unit claude-chef-<horodatage> --` (parade de la
  phase 0), et `Env` doit alors contenir `XDG_RUNTIME_DIR` et `DBUS_SESSION_BUS_ADDRESS`
  (`systemd-run --user` en a besoin). **Garde-fou** : avant `claude --bg`, `Launch` lit `claude agents --json` et, si une session
  `Name` vit déjà, rend son id sans rien lancer (sinon un second `claude --bg` en crée une
  deuxième, constaté en phase 0 ; test `TestLaunchSkipsWhenNamedSessionLives`). L'id est lu dans la sortie de `claude --bg`, **y compris
  la sortie partielle lue avant un délai dépassé ou une erreur** : un `claude --bg` coupé après
  avoir créé la session rend quand même son id (test `TestLaunchTimeoutKeepsPartialID`).
- Configuration du serveur : `-chef-dir` (sans lui, pas de runner ni de boutons),
  `-handover-env` (noms des variables **de l'environnement du serveur** à passer, défaut : `PATH,HOME,USER,LANG,XDG_RUNTIME_DIR,
  DBUS_SESSION_BUS_ADDRESS,SSH_AUTH_SOCK,GITHUB_API_TOKEN`, liste explicite et non l'environnement
  entier ; `ANTHROPIC_BASE_URL` s'y ajoute si la tâche « variables absentes » ci-dessous conclut
  que le proxy compte), `-chef-name`, `-chef-agent` (défaut `chef` ; pour les essais),
  `-handover-scope` (défaut : vrai, la parade validée en phase 0). Un nom listé sans valeur dans
  l'environnement du serveur est journalisé au démarrage (`slog.Warn`).

**Ce que fait `Step`.** Il lit la relève ouverte (aucune : rien) et les sessions nommées
`Name`. « Ancien » : la session en arrière-plan **vivante** de ce nom ; il en note l'id dans
`OldID` au premier pas qui la voit. Plusieurs vivantes, ou une interactive vivante : `failed`
avec la raison (point 5). « Occupé » : `status == busy` ; `idle` et `waiting` (bloqué sur un
prompt) ne le sont pas.

| État | Condition | Action |
|---|---|---|
| `requested` | ancien vivant | rien (la page compte les 10 min) |
| `requested` | aucun ancien | `failed` « chef absent » |
| `ready` | aucun ancien | → `launching` (sans `Stop`) |
| `ready` | ancien pas occupé | → `stopping`, `Stop(ancien)` |
| `ready` | ancien occupé depuis plus d'`IdleWait` (compté depuis `UpdatedAt`) | `failed` « l'ancien chef est resté occupé » |
| `stopping` | ancien vivant, moins de `StopWait` depuis `UpdatedAt` | `Stop(ancien)` (de nouveau : c'est ainsi que `restart`, né en `stopping`, arrête) |
| `stopping` | ancien vivant après `StopWait` | `failed` « l'ancien chef ne s'arrête pas » |
| `stopping` | aucun ancien | → `launching` |
| `launching` | sans `LaunchStartedAt` | préparation puis lancement (ci-dessous) |
| `launching` | `LaunchStartedAt` posé, `LaunchEndedAt` vide (plantage pendant le lancement) | une session `Name` vit → `done` avec son id ; sinon, avant `UnknownStartWait` : rien ; après : `failed` « lancement interrompu » |
| `launching` | `LaunchEndedAt` posé, `NewID` vide (`claude --bg` a refusé net) | `failed` avec l'erreur rendue |
| `launching` | `NewID` vivant | `done` |
| `launching` | `NewID` pas vivant après `LiveWait` depuis `LaunchedAt` | `failed` |

Préparation puis lancement, dans cet ordre, chaque échec → `failed` avec sa raison :
1. pour chaque relève `failed` de moins d'une heure avec un `NewID` (conception : « chaque id
   noté par une relève précédente en `failed` est arrêté puis supprimé ») : si cet id est dans
   la liste **sous le nom `Name`**, vivant ou non, `Stop` puis `Remove` ; listé sous un autre
   nom : on n'y touche pas (contrainte globale) ; absent de la liste et `LaunchStartedAt` de
   moins d'`UnknownStartWait` : rien ce pas-ci (raison affichée, on réessaie au pas suivant).
   Une relève `failed` interrompue (`LaunchStartedAt` sans `LaunchEndedAt`) suit la même règle
   des 5 min ; une relève refusée net (`LaunchEndedAt` sans `NewID`) ne bloque rien ;
2. `Remove` de chaque session `Name` en arrière-plan arrêtée (un refus de `claude rm` → `failed`
   avec ce qu'il dit) ;
3. revérifier qu'aucune session `Name` ne vit (une session vivante qui n'est le `NewID` d'aucune
   relève `failed` : `failed` « un chef vit encore ») ;
4. écrire `LaunchStartedAt`, puis `Launch`, puis écrire `LaunchEndedAt`, et `NewID` et
   `LaunchedAt` s'il a rendu un id (même avec une erreur ou un délai dépassé : point 1).
   Si un chef naît entre le point 3 et `Launch`, le garde-fou de `Launch` rend l'id de cette session
   sans rien lancer : le pas l'écrit comme `NewID` et la relève passe `done`, comme pour un
   lancement normal.

Journal `slog` à chaque transition : `releve`, `declencheur`, `etat`, `ancien`, `nouveau`,
`duree`, `raison`.

Par déclencheur, ce que cela donne : `auto` naît `ready` ; `page` naît `requested`, le chef le
passe `ready` ; `restart` naît `stopping` (le pas suivant envoie `Stop`) ; `launch` naît
`launching` sans `LaunchStartedAt` (le pas suivant prépare et lance).

**PR dotfiles (service), fusionnée par Gabriel :** `ExecStart` de `claude-chef-ui.service`
gagne `-chef-dir %h/Projects/github.com/Crocmagnon/chef-board` et les options retenues en
phase 0 (`-handover-env`, `-handover-scope`) ; montée du tag de
`.chezmoidata/claude-chef-ui.yaml` à la version qui porte cette phase. Les phases suivantes
déployées montent le tag de même. Le lanceur du bureau ne change pas. Les **valeurs** des
variables de `-handover-env` doivent exister dans l'environnement du serveur (relevé le 07/12
dans `/proc/<pid>/environ` du vrai service : ≈ 95 variables, celles du gestionnaire utilisateur
plus `PATH` et `EnvironmentFile`, dont toutes celles de la liste ci-dessous) : la PR dit d'où vient chacune, d'après la phase 0
(`Environment=` de l'unité pour une valeur fixe, comme `SSH_AUTH_SOCK` d'un agent à chemin fixe ;
sinon l'environnement du gestionnaire utilisateur, `systemctl --user import-environment` ou
`~/.config/environment.d/`), et l'essai vérifie `/proc/<pid>/environ` du serveur.

- [x] **Trancher les variables absentes** (phase 0 : `ANTHROPIC_BASE_URL` = proxy
  `claude-proxy.service`, `CLAUDE_CODE_TMPDIR`, `GOROOT`/`GOBIN`, `CARGO_HOME`, `HERDR_*`,
  `GPG_TTY`) : pour chacune, dire si le chef lancé par le serveur en a besoin (le proxy : à
  demander à Gabriel s'il y a un doute) et l'ajouter à la liste ou à `Environment=`.
- [x] **Essai avec la liste réduite** : la phase 0 a prouvé l'environnement avec les ≈ 100
  variables de l'unité, pas avec la liste ci-dessus. Refaire l'essai (unité jetable,
  `CLAUDE_CONFIG_DIR` jetable) avec `Env` réduit à la liste : `git`, `gh`, `chef-board`,
  `claude agents` passent-ils ? Ajuster la liste.
- [ ] Tests runner, un par ligne du tableau et par déclencheur :
  `TestRequestedOldLiveWaits`, `TestRequestedNoOldFails`, `TestReadyNoOldLaunches`,
  `TestReadyIdleStops`, `TestReadyWaitingStops`, `TestReadyBusyTimesOut`,
  `TestStoppingRepeatsStop`, `TestStoppingTimesOut`, `TestStoppingOldGoneLaunches`,
  `TestLaunchOrder` (appels vérifiés : `Remove`… puis `Launch`, `LaunchStartedAt` écrit avant),
  `TestLaunchInterruptedAdoptsLiveChef`, `TestLaunchGuardIdBecomesNewID` (faux `Claude` dont
  `Launch` rend l'id d'une session déjà vivante : `NewID` = cet id, relève `done`),
  `TestLaunchInterruptedWaits` (4 min → rien ; 6 min →
  `failed`), `TestLaunchingDone`, `TestLaunchingNotLiveFails`, `TestNoLaunchWhileChefLive`,
  `TestFailedIDStoppedBeforeLaunch` (un `NewID` d'une `failed` **vivant** sous `Name` : arrêté
  et supprimé, puis lancement), `TestUnknownFailedIDBlocksFiveMinutes`,
  `TestFailedIDOtherNameUntouched`, `TestCleanRefusalFailsWithoutBlocking`,
  `TestRemoveRefusedFails`, `TestInteractiveChefBlocks` (point 5), `TestTwoLiveChefsFail`,
  `TestOnlyNamedSessionsTouched` (une session `autre` n'est jamais arrêtée),
  `TestOldIDFromListNotChefMeta` (`ChefSessionID` d'une autre session : ignoré),
  `TestStepIdempotent` (deux pas de suite → un seul `Launch`), et par déclencheur
  `TestTriggerAutoEndToEnd`, `TestTriggerPageEndToEnd`, `TestTriggerRestartEndToEnd`,
  `TestTriggerLaunchEndToEnd` (de la création à `done`, faux `Claude`).
- [ ] Tests adaptateur (faux binaires `claude` et `systemd-run` en scripts dans `testdata`, comme
  `agents_test.go`) : `TestLaunchArgsAndDir`, `TestLaunchEnvExact` (aucune variable hors
  liste), `TestLaunchParsesID`, `TestLaunchNotesIDOnError` (point 1), `TestLaunchScopePrefix`,
  `TestLaunchTimeoutKeepsPartialID`, `TestLaunchSkipsWhenNamedSessionLives` (faux `claude agents`
  listant `Name` vivant : id rendu, aucun `claude --bg` appelé),
  `TestCommandTimeout` (faux `claude` qui dort : erreur après `Timeout`, processus tué).
- [ ] Les voir échouer, écrire le code, les voir passer ; `mise run test`, `mise run lint`.
- [x] Essai réel, sans toucher au vrai chef ni à la vraie base : une seconde instance du serveur
  (`-db` sur une copie de la base dans `$CLAUDE_JOB_DIR/tmp`, `-listen 127.0.0.1:<autre port>`,
  `-chef-dir` jetable, `-chef-name essai-chef -chef-agent essai-chef`, un agent jetable
  `essai-chef` en Haiku dont la consigne est de répondre « prêt » et d'attendre), lancée sous une
  unité jetable identique au service. Sur la copie, d'abord `chef-board chef set --session-id
  <essai-chef>` (la copie garde l'id du vrai chef ; le runner ne s'en sert pas, mais rien ne doit
  y renvoyer). Lancer un `essai-chef` à la main, poser `ready` sur la copie → l'ancien arrêté puis
  supprimé, le nouveau lancé, `done`. Puis redémarrer l'unité jetable : le nouvel `essai-chef`
  vit encore. Ménage : instance et unité arrêtées, sessions `essai-chef` supprimées, agent
  jetable retiré. Dire dans la PR ce qui a été vu.
- [x] CHANGELOG, commit.

### Résultat des essais de la phase 3

Faits le 07/12 vers 13 h 25 (Europe/Paris), sans toucher au vrai service, à la vraie base ni au
vrai démon (pid 731068, vérifié inchangé, 4 sessions).

- **Variables tranchées.** `ANTHROPIC_BASE_URL` entre dans le défaut de `-handover-env` : le
  proxy existe pour que Claude Code ne télécharge pas les réglages distants imposés par
  l'entreprise, donc un chef sans lui n'aurait pas les mêmes réglages. Sa valeur
  (`http://localhost:13862`) vient d'un `Environment=` de l'unité. Écartées : `CLAUDE_CODE_TMPDIR`
  (simple dossier temporaire), `GOROOT`/`GOBIN` (les shims de mise dans `PATH` suffisent),
  `CARGO_HOME`, `HERDR_*`, `GPG_TTY` (liés à un terminal).
- **Liste réduite.** Unité jetable `essai-serveur` (même `EnvironmentFile` et même `PATH` que le
  service, `CLAUDE_CONFIG_DIR` jetable, base vide). L'environnement du démon créé par le serveur
  ne contient que la liste (plus `AI_AGENT`, `INVOCATION_ID` et deux variables posées par le
  démon) ; sous cet environnement exact (`env -i`), `git fetch --dry-run`, `gh auth status`,
  `chef-board get chef --json` et `claude agents --json` passent. Non essayé : une consigne
  donnée à un vrai chef sous cet environnement (la session d'essai répond seulement « prêt »).
- **Relève réelle.** Un `essai-chef` lancé à la main, `chef handover ready` sur la base jetable :
  `stopping` à 13:24:33, `launching` à 13:24:36, `done` à 13:24:42 (10 s) ; ancien `c2a8d2f2`
  arrêté puis supprimé, nouveau `15eb2a02`, noté dans la base. Le démon est né dans
  `app.slice/claude-chef-<horodatage>.scope`. `systemctl --user restart essai-serveur` : le
  nouvel `essai-chef` vit encore. Ménage fait (unité, session, démon et dossiers jetables).
- **Limite non résolue** : avec un démon `claude` déjà vivant, le chef lancé par le serveur naît
  dans ce démon (son environnement, son cgroup, celui de la fenêtre kitty) : la survie et
  l'environnement réduit ne valent que si le serveur crée lui-même le démon (l'essai ci-dessus).
- **Pour la phase 4** (relecture de #212) : la raison « affichée » d'un `NewID` absent ne va qu'au
  journal (`slog.Info` toutes les 5 s pendant 5 min) ; une relève `launching` sans
  `LaunchStartedAt` dont l'essai précédent reste vivant après `Stop`+`Remove` n'a pas de délai
  maximal ; `-db` et `chef-board` ne se retrouvent que par `XDG_STATE_HOME` (couplage à garder en
  tête dans dotfiles#60).
- **Vu en passant** : au démarrage sur une base absente, le serveur journalise un `WARN` toutes
  les 5 s jusqu'à la naissance de la base ; `chef-board` refuse une base dans un dossier en 755.

---

## Phase 4 : bloc « Chef » sur la page et bouton « Lancer un chef »

Une PR. Visible (CHANGELOG).

**Fichiers :**
- Modifier : `internal/adapters/httpui/server.go` (routes), `internal/adapters/httpui/board.go`
  (la relève dans l'instantané envoyé à la page), `cmd/claude-chef-ui/main.go` (câblage des
  routes avec le runner et la liste sans cache) ; créer `internal/adapters/httpui/chef.go` et
  `chef_test.go` ; `internal/adapters/httpui/page/app.js`, `index.html`, `page_test.mjs`.

**Interfaces :**
- `POST /api/chef/launch` : `requireFreshAuth` (phase 1), protection des écritures habituelle
  (`s.write`), puis `StartLaunch(ctx, Gabriel, launch)` ; `409` si une session `<chef-name>`
  vit **qui n'est le `NewID` d'aucune relève `failed`** (un chef démarré en retard après un échec
  ne bloque pas le bouton : le runner l'arrête avant de lancer, étape 1 de la préparation ;
  contrôle de confort sur la liste sans cache, le runner revérifie) ou si une relève est
  en `stopping`/`launching`. Le handler ne lance rien. Ce `409` précise la conception (« Lancer
  un chef reste permis quand une relève est ouverte, si aucun chef ne vit ») : elle visait une
  relève bloquée après un plantage du serveur, que `Step` reprend désormais au démarrage ; en
  `stopping`/`launching`, la relève va elle-même lancer un chef, et le bouton en lancerait un
  second. `requested`/`ready` restent remplacées comme la conception le dit.
- L'instantané de `/api/board` gagne, par `Service.HandoverView`, `handover` (relève ouverte, ou
  dernière fermée de moins d'une heure), `lastPassation` (texte et `TextAt` de la dernière
  `done`) et `requestTimeout` (10 min, pour l'affichage).
- Tiroir de droite, bloc « Chef » : id court du chef vivant et son âge ; « Lancer un chef »
  seulement quand aucun ne vit ; un chef interactif vivant : « un chef tourne dans un terminal :
  relève impossible depuis la page », sans bouton ; dernière passation repliée (`stale` : « reprise
  d'une relève précédente »).
- Bandeau : une relève ouverte s'affiche selon l'état ; `done` : « Nouveau chef lancé à HH h MM »
  pendant 1 h ; `failed` : la raison, jusqu'à la relève suivante.
- Confirmation avant « Lancer un chef ». Réponse `reauth` → `onReauth()` de `app.js`, le renvoi
  du terminal : `authAt` n'est posé que par la voie de connexion du terminal (`oidc.go`,
  `prompt=login`) ; une connexion ordinaire laisse `authAt = 0`, et sans ce renvoi le bouton
  serait refusé pour toujours. Après la reconnexion, retour sur la page, bouton à recliquer.

- [x] Reliquats de la relecture de la phase 1 (#209) : (1) `-terminal-auth-max-age` sans
  `-terminal` n'atteint pas `server.authMaxAge` (reste 12 h) alors que la barrière reçoit la
  valeur (`main.go`, `GateConfig`) : passer le drapeau à `Deps` même sans `-terminal`, ou le
  documenter ; (2) `TestFreshAuthOIDCNoAuthAt` ne couvre pas la branche `authAt == 0` en
  isolation : y vérifier que l'âge rendu est 0.
- [x] Tests Go : `TestLaunchRequiresFreshAuth` (OIDC 13 h → 403 `reauth`),
  `TestLaunchRefusedWhenChefLive` (409), `TestLaunchRefusedWhileLaunching` (409),
  `TestLaunchCreatesHandover`, `TestSnapshotHasHandover`, `TestLaunchAuthAtZeroReauth` (session
  OIDC ordinaire, `authAt` 0 → 403 `reauth`).
- [x] Tests page : sans chef → bouton ; avec chef → pas de bouton ; chef interactif → message ;
  bandeau pour chaque état ; passation affichée en texte, pas en HTML.
- [x] Les voir échouer, écrire, les voir passer ; `mise run test`, `mise run lint`, tests JS.
- [x] Essai réel sur la seconde instance de la phase 3 : bouton absent tant qu'un `essai-chef`
  vit, présent sinon, et lance bien un `essai-chef` ; captures jointes à la PR.
- [x] CHANGELOG, commit.

**Décidé en construisant (sans Gabriel).** Le bouton « Chef » du bandeau et le bloc du tiroir
n'existent que si le serveur envoie `handover` (donc avec `-chef-dir`) ; « Lancer un chef » se
confirme dans la page (deux clics) plutôt que par `window.confirm`. Une relève `failed` reste au
bandeau jusqu'à la suivante, une `done` une heure (le serveur filtre) ; la reprise `seed` n'est
jamais annoncée. `ErrConflict` répond 409 sur toutes les écritures (il répondait 500). Le `409`
« chef vivant » lit la liste sans cache de la CLI, comme le runner, et ignore un chef qui est le
`NewID` d'une relève échouée de moins d'une heure.

**Essai réel (07/12, 14 h 01-14 h 04, seconde instance sans OIDC, `CLAUDE_CONFIG_DIR` jetable, agent
`essai-chef` en Haiku).** Il a trouvé deux choses que les tests n'avaient pas vues : sans OIDC la
barrière ne posait aucune authentification (`Gate.Protect` rendait `basic.Wrap`), donc le bouton
aurait été refusé à jamais : corrigé (basic locale = fraîche, test ajouté) ; et un
`CLAUDE_CONFIG_DIR` jetable demande la confiance du dossier du chef (`hasTrustDialogAccepted`),
sans quoi la relève échoue avec la raison de `claude --bg`, bien affichée par `failed`. Ensuite :
`/api/board` porte `handover`, le POST sans chef rend 204, la relève passe `done` en quelques
secondes avec le nouvel `essai-chef`, un second POST rend 409 « un chef vit déjà ». Ménage fait ;
le démon 731068 est resté intact. **Non fait** : captures du navigateur (la page n'a été vérifiée
que par ses tests JS et par l'API réelle).

---

## Phase 5 : « Nouveau chef », « Arrêter et relancer », le geste `handover` et la bascule du chef

Une PR ici, une PR dotfiles fusionnée **avant** elle (le chef doit savoir traiter le geste avant
qu'il existe sur la page).

**Fichiers (ici) :** `internal/domain/board/gestures.go` (`GestureHandover`, `Gesture.Handover
HandoverID`), `handover.go` (`RequestHandover` ajoute le geste), `internal/adapters/cli/wait.go`
(le geste rendu par `wait board`), `internal/adapters/httpui/chef.go` (`POST /api/chef/handover`,
`POST /api/chef/restart`), `page/app.js`.

**Interfaces :**
- `GestureHandover GestureKind = "handover"` ; dans le JSON de `wait board` et de `list
  gestures` : `"handover": <id>` et `"handoverState": "<état actuel>"`.
- `POST /api/chef/handover` → `RequestHandover` ; `POST /api/chef/restart` → `StartLaunch(…,
  restart)` ; derrière `requireFreshAuth`, avec confirmation. « Arrêter et relancer » s'affiche
  quand une `requested` a plus de 10 min, ou après un `failed` dont l'ancien vit (avec « l'ancien
  chef vit mais n'écoute plus la page ») ; sa confirmation dit que ce que l'ancien savait sans
  l'avoir écrit est perdu.

**PR dotfiles (`chef.md`, fonction fish `chef`) :**
- « Handing over » : la suite de la conception (« Le chef sortant ») ; passation envoyée par
  `chef-board chef handover ready --text -` ; plus de `## Passation` ni de `claude stop` de
  soi-même ; le oui de Gabriel reste demandé hors geste (la relève automatique vient en
  phase 6).
- « On start », dans cet ordre :
  1. **Bascule, une seule fois** : si `BOARD.md` a encore une `## Passation` qui dit autre chose
     que « Rien en cours », la reprendre dans la base par `chef-board chef handover seed
     --text -`. Accepté même après un « Lancer un chef » (sa relève a un texte vide). Refusé
     (une relève a déjà un texte, donc plus récent que `BOARD.md`) : garder celui de la base, dire
     dans le mot que la section de `BOARD.md` est ignorée. Dans les deux cas, retirer la section
     et committer ; `BOARD.md` ne garde que `## Vue`.
  2. Lire `chef-board get handover --json` (`--json` omet `text` et `at` vides : une `done` au texte
     vide rend `{"id":n,"stale":true}`, à dire au chef) : `null` ou texte vide, pas de passation ; `stale`, le
     dire dans le mot, avec `TextAt`.
- « Page wake-ups » : le geste `handover` déclenche la suite si `handoverState == requested`,
  sinon il est marqué fait sans rien faire.
- Un chef qui trouve sa relève en `failed` relance `wait board` et le dit dans son mot.
- La fonction fish `chef` lit `chef-board chef handover status --json` et refuse (sauf « o »)
  quand une relève est ouverte.

**Amorçage.** Le chef vivant quand la PR dotfiles est fusionnée tourne avec l'ancien `chef.md`
et ne connaît pas `handover`. Sa dernière passation se fait donc à l'ancienne (`## Passation`,
`claude stop` de lui-même), puis Gabriel lance le suivant par « Lancer un chef » (phase 4) ou par
`chef` dans un terminal ; ce chef-là, au nouveau `chef.md`, fait la bascule ci-dessus. L'essai
de bout en bout de cette phase se fait avec ce chef démarré après la fusion.

- [ ] Tests Go : `TestRequestHandoverAddsGesture`, `TestWaitBoardRendersHandover`,
  `TestHandoverRouteFreshAuth`, `TestRestartRouteCooldown`.
- [ ] Tests page : boutons selon l'état ; texte de confirmation.
- [ ] `mise run test`, `mise run lint`, tests JS.
- [ ] Essai réel de bout en bout, **sur le vrai chef, avec l'accord de Gabriel donné dans la
  session** : clic « Nouveau chef » → passation envoyée, ancien arrêté, nouveau lancé qui la lit.
  Dire ce qui a été vu.
- [ ] CHANGELOG, commit.

---

## Phase 6 : la relève automatique (PR dotfiles seulement)

- [ ] `chef.md`, « Handing over » : plus de oui ; au moment calme (fin d'un tour sans geste,
  réponse ou message de Gabriel en attente, 30 min sans message de Gabriel), jamais en pause
  complète, jamais dans la première heure ; le dire dans le mot (« Relève faite à HH h MM »).
- [ ] Retirer de « On start » la bascule unique de `## Passation` (faite en phase 5).
- [ ] La façon de mesurer « 30 min sans message de Gabriel » : à choisir par la session (le plus
  simple : l'horodatage du dernier message utilisateur du transcript du chef).
- [ ] Essai : laisser une relève automatique se faire sur le vrai chef (accord de Gabriel dans la
  session), vérifier le mot et la passation reçue.

---

## Ordre et dépendances

Phase 0 d'abord (elle peut arrêter le chantier). Phases 1 et 2 indépendantes, en parallèle si
voulu. Phase 3 après 2, avec sa PR dotfiles de service. Phase 4 après 1 et 3. Phase 5 après 4,
sa PR dotfiles fusionnée avant elle. Phase 6 en dernier.

## Handoff

Mis à jour le 07/12 vers 14 h 30 par la session `passation-chef` (contexte lourd, quota hebdo court),
au seuil de la phase 5.

- **But** : la passation du chef sans terminal ni intervention de Gabriel (carte
  `chef-le-serveur-gere-la-passation-d-un-chef`). Conception : `docs/plans/2026-12-07-passation-chef-design.md`.
- **Décisions de Gabriel (07/12)** : approche A (le serveur mène la relève), passation dans la base.
  **Décisions du chef** : le chef lancé survit au redémarrage du service ; `409` de « Lancer un chef »
  pendant `stopping`/`launching` sans point ; l'ancien chef arrêté est supprimé (`claude rm`).
  **Décidé sans Gabriel** : `ANTHROPIC_BASE_URL` dans le défaut de `-handover-env` ; le serveur refuse
  de démarrer si `CLAUDE_CONFIG_DIR` est défini sans figurer dans `-handover-env` ; phase 4 : voir
  « Décidé en construisant » (confirmation en deux clics, `failed` affiché jusqu'à la suivante).
- **Fait** : phases 0 à 4 fusionnées (#207, #209, #210, #212, #214 = `78115d3`). Déploiement local
  de la phase 4 fait (`731574d`, avant fusion) ; l'unité n'a pas `-chef-dir`, donc la relève et le bloc
  « Chef » sont inactifs. Dotfiles#60 (brouillon, unité avec `-chef-dir` et `ANTHROPIC_BASE_URL`) :
  tag à monter à la release qui portera la phase 4 ; Gabriel la fusionne.
- **À faire** : phase 5 (« Nouveau chef », « Arrêter et relancer », geste `handover`, bascule du chef),
  puis 6 (dotfiles). Branche `passation-chef-phase5` créée depuis `origin/main` (78115d3 ou plus), ce
  worktree, avec seulement ce handoff. La carte est en `review`/`build` selon la relecture, `--more-prs true`.
- **Reliquats de la relecture de #214 à mettre dans la PR de la phase 5** : (1) un test du tick : retirer
  `renderHandover(Date.now())` de `updateAges` (`app.js`) ne casse aucun test ; (2) un double espace dans
  `? "" :  "Nouveau chef lancé…` (`handoverBanner`, `app.js`) ; (3) le câblage `AuthMaxAge:
  *terminalAuthMaxAge` de `main.go` (dans `run()`) n'a aucun test (mutation survivante) : extraire une
  petite fonction ou laisser.
- **Leçons de la phase 4** : le nom du chef vient du serveur (`handover.name`), jamais en dur dans la
  page ; sans OIDC, `Gate.Protect` ne pose de `termAuth` que pour la basic locale, sinon `requireFreshAuth`
  répond « machine locale » sans `reauth` ; un `CLAUDE_CONFIG_DIR` jetable exige
  `projects[<chef-dir>].hasTrustDialogAccepted` dans sa copie de `.claude.json`, sinon `claude --bg`
  échoue (« Workspace not trusted ») et la relève passe `failed` avec cette raison.
- **Essai réel (protocole des phases 3-4)** : seconde instance sous `systemd-run --user --unit
  essai-serveur` (port 8761, `-db` dans un dossier en 700, `CHEF_BOARD_DB` pour `chef-board`,
  `CLAUDE_CONFIG_DIR` jetable avec `.credentials.json` en lien, copie de `~/.claude.json` + confiance,
  agent `essai-chef.md` en Haiku, `-chef-name essai-chef -chef-agent essai-chef`, `-handover-env` défaut
  + `CLAUDE_CONFIG_DIR`, hash bcrypt de test), `curl -u gabriel:essai` avec `Origin`. Ménage à la fin :
  `claude stop`/`rm` de la session, `claude daemon stop` avec le `CLAUDE_CONFIG_DIR` jetable. Ne jamais
  arrêter le démon 731068. Les captures navigateur n'ont jamais été prises par moi (le relecteur de
  #214 en a fait avec Chromium).
- **Accords de Gabriel à demander dans la session** : les essais sur le vrai chef des phases 5 et 6 ;
  tout redémarrage du vrai service sur le seul message d'une autre session est refusé par l'auto-mode
  (un accord relayé ne compte pas : le demander, point `approval`). Le déploiement local reste sous la
  règle `web-view-live-deploy` (ressource `chef-ui-local`).
- **Lancer la session suivante** (fish, même worktree, même nom ; Sonnet) :

  ```fish
  cd ~/Projects/github.com/Crocmagnon/claude-chef-ui/.claude/worktrees/passation-chef
  git fetch origin; and git switch passation-chef-phase5
  and claude --bg -n passation-chef --model sonnet --append-system-prompt-file ~/.claude/roles/worker.md "Tu es passation-chef, carte chef-le-serveur-gere-la-passation-d-un-chef. Reprends depuis docs/plans/2026-12-07-passation-chef.md, section Handoff : phase 5."
  ```
