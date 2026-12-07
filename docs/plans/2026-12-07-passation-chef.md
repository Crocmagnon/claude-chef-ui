# La passation du chef par le serveur : plan d'implémentation

> **Pour les sessions qui construisent :** une PR en brouillon par phase, les tests d'abord,
> les corrections de relecture en commits séparés (`CLAUDE.md`). Cases `- [ ]` pour suivre.

**But :** le serveur mène la relève du chef (arrêt de l'ancien, lancement du nouveau, jamais deux
vivants), déclenchée par le chef lui-même, par le bouton « Nouveau chef », ou par « Lancer un
chef » quand aucun ne vit ; la passation vit dans la base.

**Architecture :** une relève est une ligne `handovers` de la base, menée par une machine à états
du domaine (`internal/domain/handover`) qui tourne dans le serveur. Elle lit les sessions par le
port `sessions.Lister` existant et agit sur `claude` par un nouveau port `handover.Claude`,
implémenté dans `claudecli`. La page et la CLI n'écrivent que des demandes ; seul le serveur
arrête et lance.

**Pile :** Go (bibliothèque standard, `modernc.org/sqlite`), page en JS sans framework
(`internal/adapters/httpui/page/app.js`).

**Conception :** `docs/plans/2026-12-07-passation-chef-design.md` (décisions de Gabriel du
07/12 : approche A, passation dans la base). À lire avant toute phase : ce plan ne répète pas ses
raisons.

## Contraintes globales

- Commande de lancement fixe, sans rien venir de la page : `claude --bg --agent chef -n chef
  "Reprends depuis la dernière passation (chef-board get handover)."`, dans le dossier du board.
- Délais par défaut, en configuration du serveur : inactivité de l'ancien 2 min ; vie du nouvel
  id 2 min ; id inconnu tenu pour « peut démarrer » 5 min après son lancement ; garde anti-boucle
  5 min ; `requested` sans réponse 10 min ; pas de relève automatique avant 1 h de vie ; moment
  calme 30 min sans message de Gabriel.
- Boutons qui lancent ou arrêtent : session OIDC de moins de 12 h (`AuthMaxAge` du terminal), ou
  auth basic depuis la machine ; confirmation à chaque clic.
- Pas de numéro de phase dans ce que lit Gabriel (page, CHANGELOG, points).
- Chaque PR visible ajoute une entrée à `CHANGELOG.md`.
- Les changements de `~/.claude/agents/chef.md` et de la fonction fish `chef` passent par une PR
  dotfiles (source chezmoi), que Gabriel relit et fusionne.

## Points de relecture

Cas que la conception implique sans qu'un test de tâche les couvre d'office ; chacun a son test
dans la phase indiquée.

1. Un `claude --bg` qui rend une erreur après avoir créé la session (id affiché puis code ≠ 0) :
   l'id est noté quand même, sinon la garde du doublon ne le voit pas (phase 3,
   `TestLaunchNotesIDOnError`).
2. Serveur redémarré pendant `stopping` alors que l'ancien chef est déjà arrêté : la reprise ne
   doit pas rester bloquée à attendre un chef inactif qui n'existe plus (phase 3,
   `TestReconcileStoppingOldGone`).
3. Deux clics « Lancer un chef » simultanés (deux onglets) : une seule relève, un seul lancement
   (phase 2, `TestStartLaunchTwiceOneHandover`).
4. Passation de plusieurs Ko avec retours à la ligne et caractères non ASCII : rendue telle quelle
   par `get handover` et par la page (phase 2, `TestReadyKeepsTextVerbatim`).
5. Une session interactive (pas en arrière-plan) nommée `chef` : elle compte comme « chef
   vivant » (pas de lancement) mais le serveur ne tente ni `stop` ni `rm` dessus ; la relève
   échoue avec la raison (phase 3, `TestInteractiveChefBlocks`).

---

## Phase 0 : essai à la main du lancement depuis le service

Aucun code. Résultat écrit dans ce plan (section « Résultat de l'essai »), par une PR doc.

- [ ] Lire l'unité `claude-chef-ui.service` (`systemctl --user cat claude-chef-ui`) et
  l'environnement réel du service (`systemctl --user show claude-chef-ui -p Environment`,
  `/proc/<pid>/environ` du serveur).
- [ ] Lancer, avec exactement cet environnement réduit à la liste blanche de
  `internal/adapters/ptyterm/ptyterm.go` (`allowedEnv`), depuis le dossier du board :
  `systemd-run --user --pipe --wait -p WorkingDirectory=<board> -E HOME=… -E PATH=<PATH du
  service> … claude --bg -n essai-releve --model haiku "<consigne>"` où la consigne demande :
  `git -C <un clone de code> fetch --dry-run`, `gh auth status`, `chef-board get chef --json`,
  `claude agents --json`, puis de s'arrêter. **Pas** `--agent chef` : un chef jetable agirait sur
  le vrai tableau.
- [ ] Lire son transcript (`claude logs essai-releve`) : chaque commande a-t-elle marché ? quel
  mode de permission (prompt bloqué ?) ; le dossier a-t-il demandé une confiance ?
- [ ] Ajouter à la liste les variables manquantes, une par une, jusqu'à ce que tout passe
  (`SSH_AUTH_SOCK` attendu pour git, peut-être `GH_*`/`DBUS_SESSION_BUS_ADDRESS`) ; noter pour
  chacune pourquoi.
- [ ] `claude stop essai-releve` puis `claude rm essai-releve`.
- [ ] Écrire le résultat ici : liste des variables, mode de permission, ce qui a échoué. Si un
  chef lancé ainsi ne peut pas travailler (permissions, `SSH_AUTH_SOCK` introuvable depuis le
  service), **arrêter** et ouvrir un point à Gabriel : l'approche A ne tient pas en l'état.

### Résultat de l'essai

(à remplir)

---

## Phase 1 : contrôle d'authentification commun au terminal et aux écritures sensibles

Une PR. Aucun changement visible : refactor qui prépare les routes `POST` de la phase 4.

**Fichiers :**
- Modifier : `internal/adapters/httpui/terminal.go` (le bloc `if auth.method == "oidc"` de
  `termRun.run`), `internal/adapters/httpui/gate.go` (le type `termAuth`).
- Créer : `internal/adapters/httpui/freshauth.go`, `internal/adapters/httpui/freshauth_test.go`.

**Interfaces :**
- Produit : `func freshAuth(ctx context.Context, maxAge time.Duration) (termAuth, time.Duration,
  bool)` : rend l'auth, son âge, et `ok` vrai pour `method == "basic"` (seulement posée par la
  barrière pour une requête locale) ou pour `method == "oidc"` avec `authAt != 0` et âge ≤
  `maxAge`.
- Produit : `func (s *server) requireFreshAuth(w http.ResponseWriter, r *http.Request) (termAuth,
  bool)` : répond `403` avec le JSON `{"error":"reconnexion Authelia requise","reauth":true}` et
  journalise comme le terminal quand `freshAuth` refuse.

- [ ] Tests (`freshauth_test.go`) : `TestFreshAuthBasicLocal` (basic → ok),
  `TestFreshAuthOIDCYoung` (âge 11 h, max 12 h → ok), `TestFreshAuthOIDCOld` (13 h → refus, âge
  13 h rendu), `TestFreshAuthOIDCNoAuthAt` (authAt 0 → refus), `TestFreshAuthMissing` (contexte
  sans auth → refus).
- [ ] Les voir échouer (`go test ./internal/adapters/httpui -run FreshAuth`).
- [ ] Écrire `freshAuth`, `requireFreshAuth` ; `termRun.run` appelle `freshAuth` (même code de
  fermeture `CloseReauthRequired` qu'aujourd'hui).
- [ ] `mise run test` et `mise run lint` verts (les tests du terminal existants passent sans
  changement).
- [ ] Commit.

---

## Phase 2 : la relève dans le domaine, la base et la CLI

Une PR. Visible dans la CLI seulement (entrée CHANGELOG : « `chef-board chef handover` et
`chef-board get handover` »).

**Fichiers :**
- Créer : `internal/domain/board/handover.go`, `internal/domain/board/handover_test.go`.
- Modifier : `internal/domain/board/ports.go` (méthodes de `Tx`), `internal/domain/board/types.go`
  (`Snapshot.Handovers`), `internal/adapters/sqlitestore/schema.go` (migration),
  `internal/adapters/sqlitestore/store.go` (lecture et écriture),
  `internal/adapters/cli/run.go` et `parse.go` (sous-commandes), `cmd/chef-board/main.go` si le
  câblage l'exige.
- Tests : `internal/adapters/sqlitestore/handover_test.go`,
  `internal/adapters/cli/handover_test.go`.

**Interfaces (domaine, package `board`) :**
- `type HandoverID int64` (posé par la base, croissant).
- `type HandoverState string` : `requested`, `ready`, `stopping`, `launching`, `done`, `failed`.
  `func (s HandoverState) Open() bool` : ni `done` ni `failed`.
- `type HandoverTrigger string` : `auto` (le chef), `page` (« Nouveau chef »), `launch`
  (« Lancer un chef »), `restart` (« Arrêter et relancer »).
- `type Handover struct { ID HandoverID; Trigger HandoverTrigger; State HandoverState;
  Text string; Stale bool; OldID, NewID sessions.ShortID; LaunchedAt, CreatedAt, UpdatedAt
  time.Time; Reason string }`. `Stale` : passation reprise d'une relève précédente (après
  `restart` ou `launch`).
- `Tx` : `AddHandover(Handover) (HandoverID, error)`, `Handover(HandoverID) (Handover, bool,
  error)`, `PutHandover(Handover) error`, `OpenHandover() (Handover, bool, error)` (au plus une),
  `LastHandover(state HandoverState) (Handover, bool, error)` (la plus récente dans cet état).
- `Service` :
  - `RequestHandover(ctx, as string) (HandoverID, error)` : `as == Gabriel` ; refuse
    (`ErrConflict`) si une relève est ouverte ou si la dernière `NewID` a été lancée il y a moins
    de 5 min ; crée `requested` (trigger `page`), avec `OldID = Chef().ChefSessionID`. Le geste
    `handover` vient en phase 5 : ici, pas de geste.
  - `ReadyHandover(ctx, as string, text string) (HandoverID, error)` : `as == "chef"` ; texte
    vide ou blanc → `ErrInvalid` ; passe la relève `requested` ouverte en `ready` avec le texte,
    ou, sans relève ouverte, en crée une `ready` (trigger `auto`) ; même garde des 5 min pour
    `auto` ; refuse si la relève ouverte est déjà au-delà de `requested`.
  - `StartLaunch(ctx, as string, trigger HandoverTrigger) (HandoverID, error)` : pour `launch` et
    `restart` (Gabriel) ; `launch` ferme une relève ouverte en `failed` (« remplacée par un
    lancement direct ») ; `restart` aussi, mais garde des 5 min ; crée la relève en `stopping`
    (`restart`) ou `launching` (`launch`), avec `Text` = celui de la dernière `done` et
    `Stale = true`.
  - `AdvanceHandover(ctx, id HandoverID, to HandoverState, patch HandoverPatch) error` : réservé
    au serveur (`as` interne `"serveur"`) ; transitions permises seulement : `ready→stopping`,
    `stopping→launching`, `launching→done`, et tout état ouvert → `failed` (raison obligatoire).
    `HandoverPatch{NewID *sessions.ShortID; LaunchedAt *time.Time; Reason *string}`.
  - Les durées 5 min viennent d'une option de `Service` (`WithHandoverCooldown`), défaut 5 min.

**Base :** migration qui ajoute la table `handovers(id INTEGER PRIMARY KEY AUTOINCREMENT,
trigger TEXT, state TEXT, text TEXT, stale INTEGER, old_id TEXT, new_id TEXT, launched_at TEXT,
created_at TEXT, updated_at TEXT, reason TEXT)` et un index unique partiel qui garantit au plus
une relève ouverte : `CREATE UNIQUE INDEX handovers_one_open ON handovers((1)) WHERE state NOT IN
('done','failed')`.

**CLI :**
- `chef-board chef handover ready --text - --as chef` (texte sur l'entrée standard) → affiche
  `relève <id> : prête`.
- `chef-board chef handover status [--json]` → la relève ouverte ou `aucune relève ouverte` ;
  code de sortie 0 dans les deux cas (la fonction fish lit le JSON).
- `chef-board get handover [--json]` → la dernière relève `done` : `id`, `text`, `stale`,
  `oldId`, `newId`, `at`.

- [ ] Tests domaine (`handover_test.go`) : `TestRequestHandoverCreatesRequested`,
  `TestRequestHandoverRefusesWhenOpen`, `TestRequestHandoverCooldown` (lancement il y a 4 min →
  `ErrConflict` ; 6 min → ok), `TestReadyEmptyTextRefused`, `TestReadyFromRequested`,
  `TestReadyAutoCreates`, `TestReadyAfterStoppingRefused`, `TestStartLaunchReplacesOpen` (relève
  `requested` → `failed` « remplacée par un lancement direct », nouvelle en `launching`, `Stale`),
  `TestAdvanceOnlyAllowedTransitions` (table de toutes les paires), `TestFailedNeedsReason`.
- [ ] Tests base : `TestHandoverRoundTrip`, `TestOneOpenHandoverEnforced` (deux insertions
  ouvertes → la seconde échoue), `TestStartLaunchTwiceOneHandover` (point 3 : deux
  `StartLaunch` concurrents → un seul succès), `TestReadyKeepsTextVerbatim` (point 4 : 8 Ko,
  `\n`, « é », emoji), `TestMigrationKeepsExistingRows`.
- [ ] Tests CLI : `TestHandoverReadyStdin`, `TestHandoverStatusNone`, `TestGetHandoverJSON`.
- [ ] Les voir échouer, écrire le code, les voir passer ; `mise run test`, `mise run lint`.
- [ ] CHANGELOG, commit.

---

## Phase 3 : le serveur mène la relève

Une PR. Visible : le journal du serveur et la relève qui avance (entrée CHANGELOG).

**Fichiers :**
- Créer : `internal/domain/handover/runner.go`, `runner_test.go` (machine à états, avec des faux
  pour les ports), `internal/adapters/claudecli/launch.go`, `launch_test.go`.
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
- `type Config struct { IdleWait, LiveWait, UnknownStartWait, RequestTimeout time.Duration }`
  (défauts 2 min, 2 min, 5 min, 10 min).
- `func NewRunner(b *board.Service, l sessions.Lister, c Claude, cfg Config, now func()
  time.Time) *Runner`.
- `func (r *Runner) Reconcile(ctx context.Context) error` : au démarrage.
- `func (r *Runner) Step(ctx context.Context) error` : un pas, appelé toutes les 5 s et à chaque
  changement de la base ; idempotent.
- `func (r *Runner) Run(ctx context.Context, changes <-chan struct{})`.
- Adaptateur `claudecli.Launcher{Bin, Dir string; Env []string}` qui implémente `Claude` :
  `claude stop <id>`, `claude rm <id>`, `claude --bg --agent chef -n chef "<consigne fixe>"` dans
  `Dir`, avec `Env` exactement (liste de la phase 0), sans shell ; l'id lu dans la sortie de
  `claude --bg`.
- Configuration du serveur : `-chef-dir` (dossier du board ; sans lui, pas de relève ni de
  boutons), `-handover-env` (noms de variables à passer, défaut : la liste de la phase 0),
  `-chef-name` et `-chef-agent` (défaut `chef` tous deux ; le nom des sessions que le runner
  arrête, supprime et lance, et l'agent lancé). Ces deux derniers servent aux essais ; la page
  n'y touche jamais. La consigne de lancement reste fixe.

**Ce que fait `Step`** (conception, « Ce que fait le serveur ») :
- `requested` plus vieille que `RequestTimeout` : rien à faire côté serveur, la page l'affiche
  (phase 4) ; si l'ancien ne vit plus → `failed` (« chef absent »).
- `ready` : ancien `idle` → `stopping` + `Stop` ; toujours occupé après `IdleWait` → `failed`
  (« l'ancien chef est resté occupé »).
- `stopping` : ancien plus vivant → `claude rm` de tous les `chef` en arrière-plan arrêtés, puis
  des `NewID` des relèves `failed` (avec la règle des 5 min pour un id inconnu) → `launching` +
  `Launch`, `NewID` et `LaunchedAt` notés ; `rm` refusé → `failed` avec sa raison.
- `launching` : `NewID` vivant → `done` ; après `LiveWait` → `failed`.
- Avant tout `Launch` : aucun `chef` vivant, sinon `failed` (« un chef vit encore ») ; un `chef`
  interactif vivant bloque, sans `stop` ni `rm` (point 5).
- Journal `slog` à chaque transition : `releve`, `etat`, `ancien`, `nouveau`, `duree`, `raison`.

- [ ] Tests runner (faux `Lister` et `Claude`, horloge réglable) : `TestReadyIdleStops`,
  `TestReadyBusyTimesOut`, `TestStoppingRemovesThenLaunches` (ordre des appels vérifié :
  `Stop`, `Remove`…, `Launch`), `TestLaunchingDone`, `TestLaunchingNotLiveFails`,
  `TestNoLaunchWhileChefLive`, `TestFailedIDStoppedBeforeLaunch`,
  `TestUnknownFailedIDBlocksFiveMinutes` (4 min → pas de lancement, raison ; 6 min → lancement),
  `TestRemoveRefusedFails`, `TestInteractiveChefBlocks` (point 5),
  `TestReconcileRequestedOldGone`, `TestReconcileStoppingOldGone` (point 2 : reprend à
  `launching`), `TestReconcileLaunchingLive`, `TestStepIdempotent` (deux `Step` de suite → un
  seul `Launch`).
- [ ] Tests adaptateur (faux binaire `claude` en script dans `testdata`, comme
  `agents_test.go`) : `TestLaunchArgsAndDir`, `TestLaunchEnvExact` (aucune variable hors liste),
  `TestLaunchParsesID`, `TestLaunchNotesIDOnError` (point 1).
- [ ] Les voir échouer, écrire le code, les voir passer ; `mise run test`, `mise run lint`.
- [ ] Essai réel, sans toucher au vrai chef ni à la vraie base : une seconde instance du serveur
  (`-db` sur une copie de la base dans `$CLAUDE_JOB_DIR/tmp`, `-listen 127.0.0.1:<autre port>`,
  `-chef-dir` jetable, `-chef-name essai-chef -chef-agent essai-chef`, avec un agent jetable
  `essai-chef` en Haiku dont la consigne est de répondre « prêt » et d'attendre) ; lancer un
  `essai-chef` à la main, poser `ready` sur la copie (`chef-board` avec la même `-db`) → l'ancien
  arrêté puis supprimé, le nouveau lancé, `done`. Ménage : instance arrêtée, sessions
  `essai-chef` supprimées, agent jetable retiré. Dire dans la PR ce qui a été vu.
- [ ] CHANGELOG, commit.

---

## Phase 4 : bloc « Chef » sur la page et bouton « Lancer un chef »

Une PR. Visible (CHANGELOG).

**Fichiers :**
- Modifier : `internal/adapters/httpui/server.go` (routes), `internal/adapters/httpui/board.go`
  (la relève dans l'instantané envoyé à la page), créer `internal/adapters/httpui/chef.go` et
  `chef_test.go` ; `internal/adapters/httpui/page/app.js`, `index.html`, `page_test.mjs`.

**Interfaces :**
- `POST /api/chef/launch` : `requireFreshAuth` (phase 1), protection des écritures habituelle
  (`s.write`), puis `StartLaunch(ctx, Gabriel, launch)` ; `409` si un chef vit (le domaine ne
  le sait pas : le handler vérifie la liste des sessions d'abord, le runner revérifie).
- L'instantané de `/api/board` gagne `handover` (relève ouverte ou dernière fermée de moins
  d'une heure) et `lastPassation` (texte de la dernière `done`).
- Page, tiroir de droite, bloc « Chef » : id court du chef vivant et son âge ; « Lancer un
  chef » seulement quand aucun ne vit ; dernière passation repliée.
- Bandeau : une relève ouverte s'affiche (« Relève · passation reçue · arrêt de l'ancien
  chef… », selon l'état) ; `done` : « Nouveau chef lancé à HH h MM » pendant 1 h ; `failed` :
  la raison, jusqu'à la relève suivante.
- Confirmation avant « Lancer un chef » ; réponse `reauth` → même renvoi vers Authelia que le
  terminal.

- [ ] Tests Go : `TestLaunchRequiresFreshAuth` (OIDC 13 h → 403 `reauth`),
  `TestLaunchRefusedWhenChefLive` (409), `TestLaunchCreatesHandover`, `TestSnapshotHasHandover`.
- [ ] Tests page (`page_test.mjs`) : bloc « Chef » sans chef → bouton présent ; avec chef →
  absent ; bandeau pour chaque état ; passation affichée telle quelle (texte, pas HTML).
- [ ] Les voir échouer, écrire, les voir passer ; `mise run test`, `mise run lint`, tests JS.
- [ ] Essai réel sur la seconde instance de la phase 3 : « Lancer un chef » absent tant qu'un
  `essai-chef` vit, présent sinon, et lance bien un `essai-chef` ; l'âge et la passation
  s'affichent ; captures jointes à la PR.
- [ ] CHANGELOG, commit.

---

## Phase 5 : « Nouveau chef », « Arrêter et relancer » et le geste `handover`

Une PR ici, et une PR dotfiles qui la suit (le chef doit savoir traiter le geste avant qu'il
existe sur la page : la PR dotfiles est fusionnée par Gabriel d'abord, puis celle-ci).

**Fichiers (ici) :** `internal/domain/board/gestures.go` (`GestureHandover`, `Gesture.Handover
HandoverID`), `handover.go` (`RequestHandover` ajoute le geste),
`internal/adapters/cli/wait.go` (le geste rendu par `wait board` avec `handover`),
`internal/adapters/httpui/chef.go` (`POST /api/chef/handover`, `POST /api/chef/restart`),
`page/app.js`.

**Interfaces :**
- `GestureHandover GestureKind = "handover"` ; dans la sortie JSON de `wait board` et de `list
  gestures` : `"handover": <id>` et `"handoverState": "<état actuel>"`.
- `POST /api/chef/handover` → `RequestHandover` ; `POST /api/chef/restart` → `StartLaunch(…,
  restart)` ; les deux derrière `requireFreshAuth`, avec confirmation. « Arrêter et relancer »
  s'affiche quand une `requested` a plus de 10 min, ou après un `failed` dont l'ancien vit (avec
  « l'ancien chef vit mais n'écoute plus la page »). Sa confirmation dit que ce que l'ancien
  savait sans l'avoir écrit est perdu.

**PR dotfiles (`chef.md`, fonction fish `chef`) :**
- « Handing over » : la suite de la conception (« Le chef sortant ») ; passation envoyée par
  `chef-board chef handover ready --text -` ; plus de `## Passation` dans `BOARD.md` ni de
  `claude stop` de soi-même ; le oui de Gabriel reste demandé pour la relève qu'il ne déclenche
  pas (la relève automatique vient en phase 6).
- « On start » : lire `chef-board get handover --json` au lieu de `## Passation` ; une passation
  `stale` se dit dans le mot.
- « Page wake-ups » : le geste `handover` déclenche la suite si `handoverState == requested`,
  sinon il est marqué fait sans rien faire.
- Un chef qui trouve sa relève en `failed` relance `wait board` et le dit dans son mot.
- La fonction fish `chef` lit `chef-board chef handover status --json` et refuse (sauf « o »)
  quand une relève est ouverte.
- La bascule : « On start » lit encore une fois `## Passation` de `BOARD.md` si elle existe et
  dit autre chose que « Rien en cours », comme aujourd'hui, puis retire la section et committe ;
  `BOARD.md` ne garde que `## Vue`. Ce paragraphe de `chef.md` part dans la PR dotfiles de la
  phase 6.

- [ ] Tests Go : `TestRequestHandoverAddsGesture`, `TestWaitBoardRendersHandover`,
  `TestHandoverRouteFreshAuth`, `TestRestartRouteCooldown`.
- [ ] Tests page : boutons selon l'état ; texte de confirmation.
- [ ] `mise run test`, `mise run lint`, tests JS.
- [ ] Essai réel de bout en bout, **sur le vrai chef, avec l'accord de Gabriel donné dans la
  session** : clic « Nouveau chef » → passation écrite, ancien arrêté, nouveau lancé qui lit la
  passation. Dire ce qui a été vu.
- [ ] CHANGELOG, commit.

---

## Phase 6 : la relève automatique (PR dotfiles seulement)

- [ ] `chef.md`, « Handing over » : plus de oui ; au moment calme (fin d'un tour sans geste,
  réponse ou message de Gabriel en attente, 30 min sans message de Gabriel), jamais en pause
  complète, jamais dans la première heure ; le dire dans le mot (« Relève faite à HH h MM »).
- [ ] Retirer de « On start » la lecture unique de `## Passation` (bascule faite en phase 5).
- [ ] La façon de mesurer « 30 min sans message de Gabriel » : à choisir par la session (le plus
  simple : l'horodatage du dernier message utilisateur du transcript du chef).
- [ ] Essai : laisser une relève automatique se faire sur le vrai chef (accord de Gabriel dans la
  session), vérifier le mot et la passation reçue.

---

## Ordre et dépendances

Phase 0 d'abord (elle peut arrêter le chantier). Phases 1 et 2 indépendantes, en parallèle si
voulu. Phase 3 après 2. Phase 4 après 1 et 3. Phase 5 après 4, sa PR dotfiles fusionnée avant
elle. Phase 6 en dernier.
