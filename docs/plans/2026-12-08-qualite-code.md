# Qualité du code : plan

> **Pour les sessions qui construisent :** une PR en brouillon par phase, les tests d'abord, les
> corrections de relecture en commits séparés (`CLAUDE.md`). Cases `- [ ]` pour suivre.

**But :** répondre à la carte `chef-refactor-code`. On corrige le bug de fermeture du terminal, on
ramène `go test -race ./...` de ~165 s à moins de 30 s, et on comble les trous de test qui
comptent. On fait aussi attraper par le lint les défauts réels, on découpe les fonctions trop
complexes, on renforce les types choisis par Gabriel et on ramène dans le domaine le métier qui
vit dans les adaptateurs. Rien de tout cela ne change le comportement, sauf le bug.

**Étude :** `docs/plans/2026-12-08-qualite-code-etude.md`, à lire avant toute phase. Ce plan ne
répète pas ses mesures ni ses constats. Les renvois « étude § n » pointent vers elle.

## Contraintes globales

- Chaque phase garde le comportement, sauf trois : la phase 1 corrige un bug, la phase 5 b
  retire `-socket` et la phase 9 retire l'import. Chacune ajoute une entrée à `CHANGELOG.md`.
- Chaque phase qui touche à la vitesse des tests donne dans sa PR le temps avant et après
  (`time go test -race ./…`, même machine, aucune autre session au travail).
- Les tests lourds tournent sous
  `systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 …`.
- Un défaut trouvé en chemin se corrige dans un commit séparé, après son test de reproduction vu
  en échec.
- `CHANGELOG.md` n'a pas de section « Unreleased » : il commence à v0.15.0. La première PR qui y
  écrit la crée en tête.
- Ordre : **1 → 2 → 3 → 9**, puis 4 à 8. Les phases 1 à 3 passent d'abord (le bug, puis la
  vitesse : chaque phase suivante se teste plus vite). La phase 9 vient juste après la 3 (décision
  du chef). Elle supprime du code que les phases suivantes toucheraient sinon :
  - phase 5 : le fuseau de Paris de `import.go:32`, et le lint d'`import.go` ;
  - phase 7 : `Author`, `Session` et `Holder`, analysés dans `import.go` ;
  - phase 8 : `SeedHandover`, à côté des relèves que `CurrentHandover` regroupe.

  `TriggerSeed` reste (voir la phase 9). Les phases 4 à 8 sont ensuite indépendantes entre elles,
  sauf la 5 b, qui précède `refactor/main-run` (phase 6).

## Décisions

- **Gabriel, le 08/12** (point `refactor-types-tableau`) : option B pour l'instant. On remplace
  les chaînes nues qui désignent un identifiant, sans passer toutes les entités en champs non
  exportés. L'étude (§ 2, « Vers l'option C ») garde ce qu'il faudrait pour aller plus tard vers
  C.
- **Gabriel, le 08/12** (point `refactor-import-artifact`) : retirer l'import de l'ancien
  artifact (`import`, `friction import`, `chef handover seed`). C'est la phase 9 ;
  `cli.ReadExport` ne se découpe donc pas.
- **Gabriel, le 08/12** (carte `chef-retrait-socket`) : retirer l'option `-socket` dépréciée.
  C'est la phase 5 b.
- **Prises dans ce plan**, révisables :
  - Le minimum de coût bcrypt (10) reste en production. Seuls les tests construisent un `Auth`
    avec un coût plus bas, par un champ non exporté que `cmd/` ne peut pas toucher.
  - Le logger reste global (`slog.Default`). Les tests qui le remplacent restent en série, les
    autres passent en `t.Parallel`. Injecter un logger partout coûterait plus que ce qu'on y
    gagne.
  - Le lint n'active pas `wrapcheck`, `paralleltest`, `mnd`, `misspell` ni `revive`/exported :
    du bruit dans ce projet (étude § 3). Pour `revive`/exported, la règle de Gabriel est qu'un
    commentaire ne dit que ce que le code ne dit pas.
  - Pas de paquet `testutil` : les petits helpers de test dupliqués restent locaux (étude § 3,
    « Duplication »).
  - Les sorties JSON de httpui et de la CLI restent séparées (lecteurs différents). Un test de
    garde empêche qu'un champ y soit oublié.

## Phase 1 : le terminal raccroche vraiment (bug de production)

Branche `fix/terminal-sighup`.

La session ui-bugs touche aussi `ptyterm.go` (la variable `allowedEnv`, en tête) et
`ptyterm_test.go`, dans une autre zone. Si sa PR passe avant, se rebaser dessus.

- [x] Test de reproduction dans `internal/adapters/ptyterm/ptyterm_test.go` :
  - `Start` un faux `claude` (`echo ready; exec sleep 600`), avec `killAfter` à 5 s ;
  - une goroutine lit en boucle jusqu'à EOF, comme `pumpOut`. Pas `readUntil` : sa goroutine
    s'arrête, si bien qu'aucun `Read` n'est en cours pendant `Close`, et c'est ce qui a caché le
    bug ;
  - avant `Close`, s'assurer que la goroutine est bloquée dans `Read`. Elle a lu `ready`, et le
    faux `claude` n'écrit plus rien ensuite. Elle le signale sur un canal juste avant son `Read`
    suivant, puis le test laisse un court délai pour qu'elle y entre. Sans cette
    synchronisation, le test peut passer à tort ;
  - on attend que `Close` rende la main en moins d'1 s. Le montrer en échec (~5 s) pour la bonne
    raison.
- [x] Correction dans `process.Close` (`ptyterm.go:108`, `pty.Close()` à la ligne 110) :
  - envoyer SIGHUP au groupe de processus (`syscall.Kill(-pid, SIGHUP)`) avant de fermer le pty,
    puis garder l'attente de `killAfter` et le SIGKILL ;
  - ne l'envoyer que si le processus n'est pas déjà fini : `select` sur `p.done` avant l'envoi.
    Un processus déjà attendu peut avoir libéré son numéro de groupe, que le noyau pourrait
    recycler. Le `select` réduit cette fenêtre sans l'éliminer : le processus peut finir entre
    le test et l'envoi. Le reste de `Close` vise déjà ce même groupe pour le SIGKILL ;
  - corriger le commentaire, qui promet aujourd'hui un SIGHUP que la fermeture du fd n'envoie pas
    quand une lecture est en cours.
- [x] Observabilité : journaliser à `Warn` quand le SIGKILL est nécessaire (`claude attach` tué
  après le délai, avec pid et délai). C'est le seul signal fiable : `sortie=-1` dans
  `terminal fermé` est aussi le code normal d'un processus raccroché par SIGHUP.
- [x] Vérifier que les tests terminal de httpui passent de ~2 s à quelques dixièmes chacun, et que
  `TestCloseKillsWhatIgnoresHangup` couvre toujours le SIGKILL.
- [x] `CHANGELOG.md` : « Fermer le terminal depuis la page raccroche `claude attach` au lieu de le
  tuer au bout de 2 s. »
- [x] Essai réel, à proposer à Gabriel : ouvrir puis fermer un terminal depuis la page. Le journal
  du serveur doit montrer une fermeture immédiate, sans le `Warn` du SIGKILL. Cela touche la
  production : le déploiement attend son accord.

## Phase 2 : bcrypt rapide dans les tests httpui

Branche `test/httpui-bcrypt-rapide`.

- [x] `AuthConfig` gagne un champ non exporté `minCost int` : zéro veut dire `minHashCost` (10).
  `checkHash` prend ce minimum en paramètre. `cmd/` ne peut pas le toucher.
- [x] Le hash d'essai est déjà calculé une fois par processus (`testHash`, `auth_test.go:18-19`,
  `sync.OnceValues`). Il passe à `bcrypt.MinCost`, et les fixtures (`newAuthFixture`,
  `newGateFixture`, `newOIDCFixture`, `newTermFixture`) passent `minCost: bcrypt.MinCost`. Ainsi
  la comparaison de `checkHash`, une par `NewAuth`, et celles des connexions essayées
  (`Auth.compare`, `auth.go:43`) se font au coût 4. Le second hash de `gate_test.go:315` passe
  aussi à `MinCost`.
- [x] Garder un test qui prouve qu'avec la configuration de production, un hash de coût < 10 est
  refusé (`auth_test.go:218`, adapté).
- [x] Mesurer avant et après. Mesure du relecteur du plan, httpui sous `-race` : `MinCost` seul
  donne ~40 s, `MinCost` plus la phase 1 donne 8 s. Les ~160 s ne descendent sous 10 s qu'avec
  les deux phases.

## Phase 3 : tests en parallèle, et une base de test migrée une seule fois

Branche `test/parallele`.

- [x] Lever ce qui bloque `t.Parallel` hors slog (étude § 4) : `waitContext` de
  `cmd/chef-board` devient un paramètre de `run`, `maxStdout` (claudecli) et `maxLine`
  (transcripts) des champs.
- [x] sqlitestore : un modèle de base migré une fois par processus (`sync.OnceValues`, dans un
  dossier temporaire propre au processus), copié pour chaque test qui ne teste pas la migration
  elle-même. Les tests de migration (`schema*`, `TestConcurrentOpenMigratesOnce`,
  `TestRefusedMigration…`) continuent de partir d'une base vide ou ancienne. Nettoyage : un
  `TestMain` dans sqlitestore crée le dossier du modèle (`os.MkdirTemp`), lance les tests
  (`m.Run()`), puis le supprime. `t.TempDir` ne convient pas, car il disparaît avec le premier
  test qui le crée. Le modèle se fait paresseusement, au premier test qui le demande. Seul
  sqlitestore en a besoin : `cmd/chef-board` ouvre ses bases par la CLI et garde ses migrations
  par test, et 14 s y restent acceptables une fois parallélisées.
- [x] sqlitestore : injecter l'horloge qui nomme les sauvegardes, pour retirer les 3 × 1,1 s de
  `backup_test.go:158`.
- [x] `t.Parallel()` dans les tests de httpui, sqlitestore, `cmd/chef-board`, transcripts,
  claudecli et du domaine, sauf ceux qui font `slog.SetDefault` ou `t.Setenv`, et
  `cmd/claude-chef-ui/config_test.go:114` (port sondé puis réutilisé). Activer le linter
  `tparallel`, pas `paralleltest`.
- [x] Remplacer les `time.Sleep` qui synchronisent par `eventually` ou par un signal du faux.
  D'abord les deux tests faussement verts de `cli/wait_board_test.go:328,383`. Garder, en les
  nommant, ceux qui vérifient qu'une chose n'arrive pas pendant un délai.
- [x] Recherche de tests instables : `go test -race -count=20` sur les paquets passés en
  parallèle, sous le plafond mémoire. Zéro échec avant de demander la relecture.
- [x] Mesurer : `time go test -race ./...` total et par paquet. Objectif : moins de 30 s au
  total.

## Phase 4 : les trous de test qui comptent

Branche `test/trous`.

- [x] Un test en table de `chef-board <collection> rm` dans `cmd/chef-board`, qui couvre de bout
  en bout `RemoveSession`, `RemoveResource`, `RemoveNote`, `RemoveRule` et les `Delete*` de
  sqlitestore : élément présent, absent, et bonne table touchée. (`rm_test.go` ; il échoue bien si
  `rule rm` appelle `RemoveNote`.)
- [x] `handover.Runner.Run` : la boucle (réveil, enchaînement des étapes, arrêt sur annulation du
  contexte) avec le harnais de `runner_test.go`. (`run_test.go` ; trois mutations de `Run` attrapées.)
- [x] `sqlitestore.Lazy.Purge` (`lazy.go:51`, 0 %) : purge réelle par la base paresseuse, et
  base absente ou occupée. La boucle `purgeEvery` est déjà testée
  (`cmd/claude-chef-ui/main_test.go:97-115`). (`lazy_test.go` : purge réelle, base absente non créée, base occupée puis rétablie.)
- [x] `domain/terminal.NewSize` : un test de table des bornes (zéro, maximum, au-delà). Il est
  exercé aujourd'hui par httpui et ptyterm, mais ses bornes n'y sont pas toutes essayées. (`terminal_test.go`.)
- [x] Test de garde de la sérialisation : par réflexion, chaque champ de `board.Item`, `Point` et
  `ChefMeta` est servi par `itemJSON` (httpui) et par `entries` (CLI), sauf une liste d'exclusions
  motivées. (`fields_guard_test.go` dans httpui et cli. Elle a trouvé `ListeningAt` absent de `chef-board list chef` : ajouté, entrée de CHANGELOG.)
- [x] Unifier la sérialisation d'un geste entre `list gestures` et `wait board` (`cli/wait.go:47`
  dit qu'elles ont la même forme, ce qui n'est pas vrai). (`gestureFields` sert les deux ; les octets ne changent pas pour un geste en attente, seul cas que rend `wait board`.)
- [x] `TestTerminalCapAndFreedByMissedPing` (`httpui/terminal_test.go:457`, signalé par le chef le
  08/12) : un échec sur ~11 suites complètes (« size: jamais vu … use of closed network
  connection », la 3e connexion refusée en 4008 « trop de terminaux ouverts, ouverts=1 »).
  `srvOpen()` compte les « terminal ouvert/fermé » dans le slog global : la fermeture d'un test
  voisin le fait tomber trop tôt. Compter par fixture et non dans le slog global. Reproducteur
  d'abord si possible (le test en parallèle avec un autre test de terminal, `-count=N`). (Cause : le serveur rend sa place (`release`) après la ligne « terminal fermé » ; reproducteur jetable, un handler slog qui s'attarde après cette ligne : 10/10 échecs. Correctif : `dialWhenFree` réessaie tant que 4008, et les comptes viennent du spawner de la fixture, plus du journal global.)
- [x] Le `TestMain` de sqlitestore ne nettoie pas son dossier modèle si un test panique (nit du
  chef, 08/12). (`TestMain` retiré : le modèle vit en mémoire, son dossier disparaît à sa création. Reproducteur jetable : 1 dossier laissé avant, 0 après.)
- [x] Sortir `memStore` de `board/service_test.go` dans `memstore_test.go`, et lancer sur
  `memStore` et sur sqlitestore une suite de contrat `board.Tx` pour les requêtes que les faux
  réimplémentent (ordre, `HandoversFailedSince`). (`handover_mem_test.go` fondu dans
  `memstore_test.go`. La suite vit dans un paquet non-test, `internal/domain/board/boardtest`
  (`RunTxContract`), seul moyen de la partager entre les deux paquets : écart assumé à « pas de
  `testutil` », qui visait les petits helpers. Onze mutations des requêtes, du faux ou de
  sqlitestore, attrapées.)
- [x] `TestSecureHijackThroughAuthAndLog` : le `time.Sleep(100 ms)` devient `eventually` (demandé par
  le chef le 08/12, même motif que #249).
- [x] **Sortie du faux `claude` chez kwrited** (signalé par le chef le 08/12) : Gabriel reçoit des
  notifications KDE « Local System Message Service » avec la sortie de `fakeAttach`
  (`httpui/terminal_test.go`). (Bug de production, corrigé à part dans #252 : `creack/pty` v1.1.24
  lisait l'index de l'esclave par un pointeur converti en `uintptr` avant l'appel système ; une
  copie de pile entre les deux laissait l'index à 0, et l'esclave ouvert était `/dev/pts/0`, celui
  de kwrited. `ptyterm` ouvre désormais l'esclave par `TIOCGPTPEER`, `creack/pty` est retiré.)

## Phase 5 : un lint qui attrape les défauts réels, et les petits nettoyages

Branche `chore/lint`.

- [x] Activer dans `.golangci.yml` : `errorlint`, `exhaustive` (avec
  `default-signifies-exhaustive: true`), `forcetypeassert`, `bodyclose`, `unconvert`, `unparam`,
  `usestdlibvars` et `tparallel` (s'il n'est pas déjà activé en phase 3). (Décision prise ici,
  révisable : `bodyclose`, `forcetypeassert` et `unparam` ne lisent pas les `_test.go`, comme
  `gocognit`. Leurs 47 constats dans les tests (17 `bodyclose`, 22 `forcetypeassert`, 8
  `unparam`) sont du bruit : les 17 `bodyclose` sont des helpers qui ferment par `t.Cleanup` et
  des `websocket.Dial`, dont la doc dit de ne pas fermer le corps. Les 15 `usestdlibvars` des
  tests sont corrigés.)
- [x] Corriger chaque constat (étude § 3) : `%w` à `auth.go:105` et `items.go:68`, un `default`
  explicite ou les cas manquants sur les `switch` d'énumération, des assertions vérifiées dans
  `transcripts/tools.go`. Celles de `cli/run.go` partent avec le découpage de `cli.list`
  (phase 6) : en attendant, un `//nolint` avec renvoi.
- [x] `contextcheck` : **pas activé.** Sur ses 7 constats, 6 sont voulus :
  - `httpui/oidc.go:171,243` : la découverte d'Authelia est mise en cache et partagée entre les
    requêtes ; une requête annulée ne doit pas faire échouer la découverte des autres ;
  - `httpui/terminal.go:132,299,309,395` : le terminal survit à la requête HTTP détournée par le
    WebSocket, d'où `context.WithoutCancel`.

  Le septième, `sqlitestore/lazy.go:184`, se corrige en phase 8 avec le contexte passé à `Open`.
  Six `//nolint` pour un seul vrai constat : le linter coûte plus qu'il ne rapporte.
- [x] `gosec` : pas activé. Ses 25 constats sont des faux positifs connus.
- [x] Petits nettoyages (étude § 3 et § 4) : retirer `board.Option`, `WithHandoverCooldown` et le
  variadique de `board.New`, ainsi que `fakeScript`. Ajouter `checkNotDropped` (3 copies),
  `itemTitles` (4 copies), un seul chargement du fuseau de Paris dans `cli`, une seule constante
  `failedLookback`. (`itemTitles` est venu avec #248, phase 4. `failedLookback` devient
  `board.FailedHandoverLookback`, partagé par le runner et httpui ; `tokens` lit le fuseau par
  `paris()`, qui panique au lieu de replier sur UTC, sans risque : seul `chef-board` l'appelle, et
  il embarque `time/tzdata`.)
- [x] Les messages des commandes retirées de `cli/parse.go` : fixer leur date de retrait dans ce
  plan (proposé : un mois après la fusion de cette phase) et la noter en `TODO` à côté.
  (**Retrait le 09/01/2027** : `byItems`, `stepsRemoved`, `waitRepliesRemoved`, `laterRemoved`
  et les options `removed` des specs. `importRemoved` reste : il dit comment importer.)

### Phase 5 b : retirer `-socket` (carte `chef-retrait-socket`, confiée par Gabriel le 08/12)

Branche `chore/retrait-socket`. C'est une PR à part, car le changement est visible
(`CHANGELOG.md`). Elle passe avant `refactor/main-run` (phase 6), puisqu'elle retire l'une des
deux façons de servir de `run`. L'unité systemd de Gabriel (source chezmoi et unité active) ne
passe pas `-socket` : rien à changer côté déploiement.

Le lanceur du serveur du travail (`dot_local/bin/executable_claude-chef-ui-serve` dans la source
chezmoi) passe lui aussi `-listen`, pas `-socket`.

- [x] Test d'abord : `-socket` est refusé comme un drapeau inconnu. `run` (`main.go:46`) lit
  `flag.CommandLine` en `ExitOnError` sur `os.Args`, et aucun test ne l'appelle. Le test relance
  donc le binaire de test en sous-processus : un `TestMain` qui, si une variable d'environnement
  le demande, appelle `main()` au lieu des tests. On vérifie le code de sortie 2 et le message
  `flag provided but not defined: -socket`. C'est le seul test de ce genre : le découpage de
  `run` (phase 6) permettra de tester la configuration sans sous-processus.
- [x] `cmd/claude-chef-ui/main.go` : retirer
  - le drapeau ;
  - la branche `if *socket != ""` de `run` ;
  - `listen`, qui crée le socket Unix ;
  - `withoutWrites`, et son test `TestWithoutWritesCutsCardsAndPointReplies` (`deps_test.go`) ;
  - le paramètre `socket` de `resolveListen`, `checkTerminal` et `parseOIDC`, avec leurs cas de
    test ;
  - les mentions de `-socket` dans l'aide de `-terminal` (`main.go:66`) et dans les commentaires
    `main.go:242,307,323`.
- [x] httpui : `Protect` nil reste, car une cinquantaine d'appels de test s'en servent (par exemple
  `chef_test.go:198`). Le commentaire de `Deps.Protect` (`server.go:116`) devient « nil : tests
  seulement ».
- [x] `docs/install.md` : retirer les mentions de `-socket` (l. 434, 444, 526) et la section
  historique « Forme Caddy v0.5.2 » (l. 407-419), qui part avec lui. `README.md` : l. 24, 33,
  69.
- [x] `CHANGELOG.md` : « Retiré : l'option `-socket`, dépréciée (utiliser `-listen`). »
- [x] Fin : `grep -n socket cmd/claude-chef-ui/main.go` ne trouve plus que `websocket`.

## Phase 6 : découper les fonctions trop complexes

Une PR par groupe, chacune se relit seule : `refactor/cli-parse`, `refactor/cli-list`,
`refactor/domaine-moveitem`, `refactor/handover`, `refactor/main-run`. Principe commun : les tests
existants ne changent pas et passent avant comme après, et la couverture des fonctions touchées
ne baisse pas. Découpages détaillés dans l'étude, § 3.

- [x] `cli.Parse` : `resolveKey`, `scanOptions`, `bindOptions`, `bindArgs`, `crossChecks`.
- [x] `cli.list` et `cli.write` : figer d'abord quelques sorties texte en golden (le chef les
  lit). Filtrer ensuite sur les types du domaine avant de convertir, ce qui retire les
  assertions `lookup(...).(time.Time)`.
- [x] `board.Service.MoveItem` : `checkStart`, `applyAssignee`, `applyMoveNote`,
  `moveGesture`. Figer d'abord l'ordre des contrôles dans `items_test.go`.
- [x] `handover.Runner.prepareAndLaunch` : `cleanupFailedTrials`, `removeDeadChefs`,
  `ensureNoLiveChef`, `launch`. Vérifier par un test que le premier `List` sous `if acted` est
  redondant avant de le retirer.
- [x] `cmd/claude-chef-ui/main.go:run` : séparer la lecture et le contrôle de la configuration
  (une fonction testée, qui rend une struct) du câblage et du service. Faire passer l'échec d'un
  listener (`main.go:214`) par le chemin d'arrêt normal. Une seule résolution du dossier XDG, qui
  prend `getenv`. Après la phase 5 b, `run` n'a plus qu'une façon de servir.
- [x] Activer `gocognit` avec un seuil de 40 une fois ces découpages faits, en excluant les
  fichiers `_test.go` (`linters.exclusions.rules`, `path: _test\.go`). Un test en table qui
  essaie chaque transition pour chaque acteur est long par nature
  (`TestMoveItemEveryTransitionForEveryActor` à 62, `TestMoveItemAssignee` à 43,
  `items_test.go:101,268`). Restent au-dessus dans le code de production, avec un
  `//nolint:gocognit` motivé ou un découpage de plus si la relecture le demande :
  - `board.Service.SyncBlockers` (50) : son découpage suit le passage de la boucle des blocages
    dans le domaine (phase 8, `refactor/blockers-runner`), qui en change la forme ;
  - `transcripts.Store.Follow` (44) : une boucle de suivi de fichier (rotation, troncature,
    attente) dont les cas sont liés entre eux. À rouvrir si elle évolue.

## Phase 7 : types forts des entités du tableau (option B, choisie par Gabriel)

Branche `refactor/types-tableau`.

- [x] Remplacer les chaînes nues qui désignent un identifiant par le type du domaine :
  `Point.Author`, `Point.Session`, `Resource.Holder`, `Resource.Queue` en `board.ID`.
  - CLI et HTTP les analysent avec `ParseID`, et refusent une valeur invalide.
  - sqlitestore les convertit sans valider (`board.ID(s)`). Sinon, une ligne ancienne qui ne
    passerait plus la validation (plus de 128 octets, par exemple) rendrait le tableau illisible
    (étude § 2, « Vers l'option C », point 2).
  - Fait autrement : la CLI convertit (`board.ID(...)`) et le `Service` valide (`OpenPoint`,
    `SetResource`), comme pour `--item`, ce qui protège aussi tout autre appelant. HTTP n'écrit
    aucun de ces champs : il ne fait que les sérialiser.
- [x] Les valeurs magiques de `sessions.Session` : des constantes typées pour `Kind`
  (`"background"`) et `Status` (`"busy"`), et des méthodes `Background()` et `Busy()` à côté de
  `Live()`, à la place des dix comparaisons à la main.
  - Fait : `sessions.SessionKind` (`BackgroundSession`) et `sessions.Status` (`StatusBusy`,
    `StatusWaiting`, `StatusIdle`). Le nom `Kind*` était déjà pris par les types d'événements.
- [ ] L'option C (champs non exportés, constructeurs, type `Actor`, nom du chef configurable
  partout) n'est pas faite. Ce qu'elle demanderait est noté dans l'étude, § 2.

## Phase 8 : ramener le métier dans le domaine

Une PR par constat (étude § 2, « Du métier dans les adaptateurs »). D'abord les trois de gravité
forte :

- [x] `refactor/blockers-runner` : la boucle des blocages quitte httpui pour un `Runner` du
  domaine, sur le modèle de `handover.Runner` (horloge et ports injectés, `Run(ctx)`), câblé et
  attendu par `cmd`. httpui ne garde que le réveil. `httpui.New` ne lance plus de goroutine
  qu'on ne peut pas attendre : il rend un `Run(ctx)` que `main` lance dans son `WaitGroup`.
  - Fait (#269) : `internal/domain/blockers.Runner` (`Check`, `Run(ctx, changes)`, ports `Board`,
    `sessions.Lister`, `board.Forge`, `sessions.RestReader`, horloge). `cmd` le réveille par
    `boardDB.Watch` (`followBase`, partagé avec la relève) et l'attend dans son `WaitGroup` :
    httpui n'en garde rien, pas même le réveil. `SyncBlockers` garde sa forme et son `nolint`.
    `TestBlockersWakeOnBaseWrite` vérifie ce réveil sur une vraie base suivie aussi par un
    second abonné, comme la relève ; il a demandé #270 (les abonnés d'un `Lazy.Watch` se
    volaient les réveils).
  - Fait (`refactor/httpui-run`) : `httpui.New(d)` rend un `*Handler` (`ServeHTTP`, `Run(ctx)`) ;
    `Run` lance `verdict.refresh`, `boards.run` et `watchContradictions` et rend la main quand
    elles ont fini. `main` le lance dans le `WaitGroup` des tâches de fond (renommé `background`,
    il ne tenait plus seulement la purge) et l'attend avant de fermer la base. Les tests passent
    par `running(t, d)`, qui lance `Run` sur `t.Context()` et vérifie à la fin du test qu'il rend
    la main en 5 s : une goroutine de fond qui ne suivrait pas son contexte ferait échouer le
    test qui l'a lancée.
- [x] `refactor/chef-vivant` : la règle « aucun chef vivant » devient une seule fonction du
  domaine, appelée par le refus 409 de la page et par le runner.
  - Fait : `handover.LiveChef(list, name, skip)` rend la première session vivante du nom du chef,
    hors `skip`, et `handover.TerminalChef` porte le message commun. La page passe en `skip` les
    chefs lancés en retard par une relève échouée récente, que le runner arrête avant de lancer.
    Le runner passe nil et garde son attente sur les essais qu'il vient d'arrêter (`pending`),
    plus étroite que l'ensemble de la page : un lancement échoué ancien qui n'apparaît qu'à la
    relecture de la liste doit faire échouer la relève, pas lancer un second chef.
    `board.FailedHandoverLookback` était déjà unique. Mutations vérifiées (retirer `skip`, ou le
    test de vie) : les tests du domaine et de la page échouent.
- [x] `refactor/attente-chef` : le protocole de `wait board` (`cli/wait.go:123-220`) passe dans le
  domaine (`board.Waiter`). La CLI ne garde que la sérialisation.
  - Fait : une méthode, `board.Service.WaitWake(ctx, watch, beat, quiet)`, plutôt qu'un type
    `Waiter` : le protocole n'a pas d'état entre deux attentes. Elle rend le `Wake` noté et le
    tableau lu, avec l'état des relèves des gestes rendus. La CLI garde `WaitBoard` (appel puis
    rendu) et `wakeOutput`, un rendu pur. Le déplacement s'est fait en deux commits : d'abord le
    code, tests de la CLI inchangés et verts ; puis ces 19 tests sont passés dans le domaine
    (`board/wait_test.go`, sur le `Wake` rendu), et la CLI teste son rendu sans base
    (`TestWakeOutput` : listes toujours présentes, titres des cartes, heure en RFC 3339 UTC).
Les constats moyens, une PR chacun :

- [x] `refactor/idee` : `Service.AddIdea`, qui borne l'identifiant entier. D'abord un test de
  reproduction : un projet long donne un identifiant de plus de 128 octets (plausible à la
  lecture, pas encore reproduit). S'il ne se reproduit pas, le dire, et ne déplacer que la règle.
  - Reproduit : un projet de 100 octets et un titre de 60 lettres donnaient un identifiant de
    161 octets, refusé par `ParseID` (test jetable de httpui, retiré : httpui ne fabrique plus
    l'identifiant). `board.Service.AddIdea(ctx, as, project, title, text)` rend l'identifiant ;
    le titre est raccourci pour laisser la place du projet et du suffixe -9. Un projet de plus
    de 121 octets est refusé avec un message qui le dit. `slug` et ses tests passent dans le
    domaine.
- [x] `refactor/releve-courante` : `Service.CurrentHandover(now)` remplace les deux versions de
  « quelle relève montrer » (`cli/handover.go:33-35`, `httpui/chef.go:103-106`), en gardant leur
  différence voulue (le bandeau d'une heure de la page). Elle garde aussi l'exclusion des lignes
  `seed`, qui ne sont pas des relèves à annoncer (test `httpui/chef_test.go:178`, à garder vert).
  - Fait : la règle est une fonction pure, `board.CurrentHandover(open, last, now, recentDone)`,
    et `Service.CurrentHandover(ctx, recentDone)` l'applique à la vue, à l'horloge du Service.
    La CLI passe 0 (`chef handover status` : l'ouverte ou la dernière échouée), la page
    `doneBannerFor` (une heure). La page choisit à la lecture du tableau (port `HandoverControl`,
    `HandoverView` y devient `CurrentHandover`), non plus au rendu : les deux se suivent sans
    attente. Le faux de httpui appelle la vraie règle : `TestSnapshotHandoverClosedRules` reste
    vert sans changement et vérifie la fenêtre d'une heure. Mutations vérifiées (retirer
    l'exclusion `seed`, ou le maintien d'une relève échouée) : les tests du domaine et de la page
    échouent.
- [x] `refactor/visibilite` : les prédicats de visibilité de la page (`ShownAt(now)`) et
  `Item.DueReached(today)` passent dans le domaine. httpui et la CLI ne font plus que sérialiser.
  - Fait : `Gesture.ShownAt(now)` et `Blocker.ShownAt(now)`, avec leurs fenêtres
    (`GestureShownFor`, une heure ; `BlockerShownFor`, deux minutes), et `Item.DueReached(today)`.
    Les points ouverts et les cartes écartées restent filtrés par httpui sur `p.Open` et
    `ItemDropped` : un prédicat ne ferait que renommer un champ du domaine. Tests du domaine
    aux bornes des fenêtres ; les tests JSON de la page et `list --due` restent verts sans
    changement.
- [x] `refactor/retention` : `board.Service.Purge(ctx)` décide, `Purge(before)` sur le port
  `Store` rend un type du domaine. On y passe aussi le contexte à `Open`/`OpenExisting` de
  sqlitestore (`store.go:101,105,182`, `lazy.go:184`).
  - Fait : `board.Retention` (30 jours) et `board.PurgeCounts` passent dans le domaine ;
    `Service.Purge(ctx)` purge avant `now - Retention`, à l'horloge du Service ; `cmd` ne garde
    que la boucle horaire et le journal, sur le Service. Ce qui est purgé reste en SQL, testé
    sur SQLite ; les faux `Store` des tests du domaine, de la CLI et du runner ont un `Purge`
    vide. `Open` et `OpenExisting` prennent le contexte, que la sauvegarde, la migration, la
    lecture de version et l'attente d'une base occupée suivent : `TestOpenFollowsContext`
    (contexte annulé) échoue sur l'ancien code.
  - Relecture de #279 : une requête de la page annulée pendant `OpenExisting` faisait
    journaliser « base illisible … context canceled ». Corrigé avec `refactor/snapshot` :
    `Lazy` ne journalise plus une ouverture que son contexte a interrompue
    (`TestLazyOpenCancelledIsNotLogged`, rouge avant le correctif).
- [x] `refactor/snapshot` : les champs de présentation (`HandoverOn`, `HandoverChef`, `Handover`,
  `LastDone`, `HandoverStates`) quittent `board.Snapshot` pour une vue propre à chaque
  adaptateur.
  - Fait : `board.Snapshot` n'a plus que ce que la base lit. `HandoverStates` passe dans
    `board.Wake` (posé par `WaitWake`), et la CLI le passe à `entries` et `gesturesOut` (`list
    gestures` le lit par `HandoverStatesOf`). Côté page, le décorateur `withHandover` devient
    `handoverSource.read`, qui rend une `handoverView` propre à httpui (chef, relève à montrer,
    dernière passation, verdict de relève due et ses seuils) ; `toBoardJSON` la prend à côté
    du tableau. `HandoverDue` et `HandoverDueConfig` partent aussi : même nature. Effet de
    bord voulu : les contradictions et la liste des sessions, qui lisent le tableau sans servir
    la relève, ne la lisent plus. Tests ajoutés : `TestWakeOutputHandoverState` et
    `TestBoardStreamHasHandover` (le flux SSE n'avait aucun test de la relève : le décorateur
    la portait par construction) ; chacun échoue si on retire ce qu'il garde.

## Phase 9 : retirer l'import de l'ancien artifact (décidé par Gabriel)

Branche `chore/retrait-import`. Elle passe juste après la phase 3 (voir l'ordre global).

- [x] Retirer, avec leurs tests :
  - CLI : `cli/import.go` en entier ; dans `parse.go`, les specs `import` (l. 280),
    `friction import` (l. 201) et `chef handover seed` (l. 260), le champ `File` (l. 30) et le cas
    `"import"` (l. 310) ; dans `run.go`, les branches des l. 37 et 50, `importExport`,
    `printReport` et `ImportReport` (l. 703) ;
  - domaine : `board.Service.Import` (`service.go:562`), `ImportFrictions` (`service.go:443`),
    `checkImportedItem` et `checkImportedNote` (`items.go:689-726`), `SeedHandover`
    (`handover.go:218`).
  - Fait aussi : `ImportReport` était dans `import.go` ; `frictions.go` (`ReadFrictions`) part en
    entier ; `paris`, `parseDate` et `parseAt` passent dans `cli/dates.go`. Les ports morts
    `Tx.Empty` et `Tx.AnyFriction` partent avec leurs implémentations, `tableNames` (sqlitestore)
    et `checkReplies` (domaine), qui ne servaient qu'à eux ou à l'import. Les tests qui posaient
    des cartes par l'import les écrivent dans la base (`putItems` dans `cmd/chef-board`).
  - Ajouté, comme pour `later` et `project step` : les trois commandes retirées répondent par un
    message qui renvoie à la v0.15.0 (`importRemoved`, `cli/parse.go`) ; la phase 5 en fixe la
    date de retrait avec les autres.
- [x] Les lignes `trigger='seed'` déjà en base restent. Une base qui a servi à la bascule en a
  une : une relève `done`, écrite une fois par `SeedHandover`. Le déclencheur n'est pas validé à
  la lecture (`HandoverTrigger` est une chaîne, `board/handover.go:30-38`). La ligne se relit donc
  telle quelle, et son texte reste la dernière passation tant qu'aucune relève ne l'a remplacée.
  - `TriggerSeed` reste une constante, avec un commentaire : plus écrite, mais présente dans les
    bases d'avant cette version.
  - Le filtre de la page (`h.Trigger != board.TriggerSeed`, `httpui/chef.go:106`) reste : cette
    reprise n'est pas une relève à annoncer.
  - Pas de migration qui supprimerait ces lignes : ce serait effacer une donnée de Gabriel pour
    rien.
  - Test : une base qui contient une ligne `seed` (`done`) s'ouvre. La page n'annonce aucune
    relève courante. `chef handover status` dit « aucune relève ouverte » : il ne rend que la
    relève ouverte ou la dernière échouée. `get handover` rend la ligne `seed` comme dernière
    passation reprise (`getHandover`, `LastDoneHandover`). Une nouvelle relève se demande
    normalement.
- [x] `docs/install.md` : le cas B (page artifact, base vide), la sauvegarde
  `frictions.md.avant-import` et l'étape d'import des frictions du cas 2 sont remplacés par un
  renvoi. Pour migrer depuis l'ancien artifact ou un `frictions.md`, on installe d'abord la
  dernière version qui sait importer (v0.15.0, à vérifier au moment du retrait et à citer avec
  sa commande `go install …@v0.15.0`), on importe, puis on met à jour. L'étape 6 du cas 1 ne
  renvoie plus à l'import. `README.md` : retirer `import` (l. 108-110, 151) et `friction import`
  (l. 127). Il ne mentionne pas `chef handover seed`.
- [x] `CHANGELOG.md` : « Retiré : `chef-board import`, `friction import` et
  `chef handover seed`, qui ne servaient qu'à la bascule depuis l'ancien artifact (dernière
  version qui les a : v0.15.0). »

## Handoff

État au 09/12/2026, 8 h 55, tenu par la session `refactor` (id 8543a840, relève de 5a18b26e,
contexte plein : passation). Worktree : `.claude/worktrees/refactor`.

- **Fusionné** : le plan (#240), phases 1 (#244), 2 (#245), 3 (#246), 9 (#247), 4 (#248), 5 (#254),
  5 b (#255), #249, #252 (kwrited), passations #256 et #264 ; phase 6 : #258, #260, #261, #262,
  #263, #265 (finie) ; phase 7 : #267 (finie). Hors plan : #266 (`serve` rendait la main avant
  qu'un `ServeTLS` en retard ait fermé son écoute ; test instable de #263), #268 (transactions
  d'un `Store` en file : `SQLITE_BUSY` instable en CI), #270 (les abonnés d'un même
  `Lazy.Watch` se volaient les réveils, trouvé à la relecture de #269 : `Lazy` compte les
  changements, chaque abonné compare au sien ; une sonde par abonné, accepté par le chef).
  Phase 8 : #269 (`Runner` des blocages dans le domaine ; son test du réveil par la base
  attrape l'ancien `Lazy` 8 fois sur 10), #271 (`httpui.New` rend un `Handler` dont `main`
  attend les tâches de fond ; essai réel : arrêt en 0,05 s), #272 (`handover.LiveChef` ; non
  vérifié : un essai réel de relève depuis la page). #270 à #272 relues sans défaut ; la
  relecture de #269 a trouvé le défaut que #270 corrige, puis l'a passée sans défaut.
- **Version** : v0.17.0 publiée (#275 fusionnée, tag posé). La suivante (`chef-release-6`, au
  chef) attend la fin du refactor.
- **Aussi fusionnées** : #273 (`board.Service.WaitWake` ; la CLI ne garde que le rendu
  `wakeOutput` ; méthode plutôt que le type `Waiter` du plan, faute d'état entre deux attentes ;
  essai réel du relecteur sur une copie de la base : JSON identique à `main` octet pour octet ;
  non vérifié : une réponse et un blocage dû sur la vraie base) et #274 (`board.Service.AddIdea`,
  reproduit d'abord : identifiant de 161 octets ; borne 121/122 octets figée par un test ; non
  vérifié : un essai depuis la page). Relues sans défaut.
- **En relecture** : rien. Le chef lance la relecture et fusionne chaque PR.
  Après chaque relecture : corrections en commits séparés, rebase sur `main`, `ready` (titre sans
  « wip: » et `draft=false`, par `gh pr ready`), nouveau SHA au chef. À chaque fusion, mettre à
  jour cette puce et cocher les cases du plan.
- **Cartes** : `chef-refactor-code` en `build`, `--more-prs true` (à remettre après chaque
  `item pr add`, qui le lève). #259 y est rattachée par erreur (c'est la PR de la relève du chef) :
  le chef le sait, `chef-board` n'a pas d'`item pr rm`. Cartes à valider qui attendent Gabriel,
  à ne pas faire avant : `chef-types-sessions` (`Item.Assignee`, `NoteBy`, `CreatedBy`,
  `StatusBy` en `board.ID`) ; `chef-lint-gofmt` (gofmt absent de `mise run lint` : #269 est
  partie mal alignée, corrigée par un commit à part).
- **Points** : aucun ouvert.
- **Ensuite**, dans l'ordre :
  1. Le reste de la phase 8, une PR par constat, dans l'ordre du plan : `refactor/releve-courante`,
     `refactor/visibilite`, `refactor/retention`, `refactor/snapshot`. Chacune part de `main`
     (empiler oblige à rebaser après chaque squash).
  2. L'option C de la phase 7 (champs non exportés, constructeurs, type `Actor`, nom du chef
     configurable partout) reste ouverte : la proposer au chef avec ce qu'elle demanderait
     (étude § 2, « Vers l'option C »), ne pas la faire sans décision de Gabriel.
  3. Le rapport final demandé par Gabriel : tout le plan (phases 1 à 9) et les correctifs hors
     plan (#249, #266, #268, #270). Court, par domaine : ce qui a changé, pourquoi, comment ; ce
     qui a été mesuré et ce qui ne l'a pas été ; ce qui reste. Dans
     `docs/plans/2026-12-08-qualite-code-rapport.md`, par une PR de doc, publié avec le skill
     `md2page` (titre `claude-chef-ui: docs/plans/2026-12-08-qualite-code-rapport.md`), lien au
     chef. Il dit aussi ce qui reste : l'option C, les cartes à valider ci-dessus.
  Ne rien déployer sans le dire au chef. Le correctif kwrited (#252) attend toujours un essai
  dans un vrai terminal de la page, après un déploiement.
- **Essai réel du serveur** sans toucher à l'installation : `go build` des deux binaires dans un
  sous-dossier `bin/` d'un dossier en 0700 (un binaire `claude-chef-ui` posé à la racine de
  `XDG_STATE_HOME` empêche la création de `claude-chef-ui/tls`), une base jetable
  (`chef-board -db`), `XDG_STATE_HOME` vers ce dossier,
  `CLAUDE_CHEF_UI_HASH` (un hash bcrypt de coût 10), `-listen 127.0.0.1:<port libre>`. Lancer
  avec `& echo $! > pid` et arrêter par `kill $(cat pid)` : jamais `pkill -f`, dont le motif
  attrape le shell de l'outil lui-même.
- **Décisions prises sans Gabriel, révisables** (dites dans l'état de la carte) : une PR par groupe
  de la phase 6, comme le plan ; `XDG_STATE_HOME` relatif ignoré partout ; logger global gardé ;
  `gosec` et `contextcheck` non activés ; `bodyclose`, `forcetypeassert`, `unparam` ne lisent pas
  les `_test.go` ; `creack/pty` remplacé par `golang.org/x/sys/unix` ; paquet `boardtest` ;
  messages des anciennes commandes à retirer le 09/01/2027.
- **Façon de faire qui a marché** : un test de caractérisation vert sur l'ancien code d'abord
  (messages exacts, ordre des contrôles, golden), puis le découpage, puis une ou deux mutations
  (inverser deux contrôles) pour montrer que le test les attrape. Pour comparer à l'ancien code,
  copier le fichier de `main` en place, tester, puis restaurer depuis une copie (jamais
  `git checkout` d'un fichier non committé).
- **Test instable connu** : `TestWaitBoardWakesOnPauseFlipDuringHandling` (une fois en CI, cause non
  trouvée, hypothèse : saut d'horloge murale de la VM de CI).
- **Heures** : l'horloge de la machine est à l'heure de Paris (`date`), la précédente passation
  datait à tort « 12 h 45 » et « 14 h 15 » : relire `date` avant d'écrire une heure.
- **Ne pas refaire** : les mesures et audits de l'étude ; les découpages fusionnés. Suite complète :
  ~7 à 15 s sous `systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0`.
- **Outils** : pour trouver un faux `claude` hors de son pty, relever toutes les 10 ms
  `readlink /proc/<pid>/fd/1` des `pgrep -f '^/bin/bash /.*/claude attach 11111111$'` pendant
  les suites. Mesure des tests : `go test -race -json` puis tri des `Elapsed`, `-cpuprofile`,
  `-coverpkg=./...`. Au rebase sur une PR qui touche les mêmes tests, repartir de la version de
  main du fichier et rejouer ses propres suppressions coûte moins que résoudre les conflits.
