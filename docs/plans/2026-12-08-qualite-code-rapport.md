# Qualité du code : rapport final

Carte `chef-refactor-code`, du 08/12 au 09/12/2026. Plan :
`docs/plans/2026-12-08-qualite-code.md` ; étude (mesures et constats de départ) :
`docs/plans/2026-12-08-qualite-code-etude.md`. Ce rapport couvre les phases 1 à 9 et les
correctifs hors plan (#249, #266, #268, #270). Chaque PR a été relue par un relecteur
indépendant avant sa fusion.

## En bref

| | Avant (étude) | Après (`main` du 09/12, après #279) |
|---|---|---|
| `go test -race ./...` (`-count=1`, même machine, sous plafond mémoire) | 166 s | 9,3 s |
| Couverture entre paquets (`-coverpkg=./...`) | 88,8 % | 90,3 % |
| Fonctions de production au-dessus de `gocognit` 40 | 8 (`cli.Parse` à 143) | 2, avec `//nolint` motivé |
| Bugs de production corrigés | — | 5 (terminal, kwrited, `serve`, réveils de `Lazy.Watch`, identifiant d'idée) |

Mesures de la colonne « Après » prises après #279 et avant #280. Sur `main` après #280, le
relecteur de ce rapport mesure 12,5 s en temps réel et 90,4 % de couverture.

Comportement inchangé, sauf les bugs corrigés, deux retraits voulus (l'option `-socket` et
l'import de l'ancien artifact) et un champ ajouté : `listeningAt` dans `chef-board list chef`
(§ 3).

## Par domaine

### 1. Bugs de production

| PR | Quoi | Pourquoi | Comment | Vérifié |
|---|---|---|---|---|
| #244 (phase 1) | Fermer un terminal de la page raccroche `claude attach` au lieu de le tuer au bout de 2 s. | La fermeture du pty n'envoie pas SIGHUP quand une lecture est en cours, ce qui est toujours le cas avec la page. | `Close` envoie SIGHUP au groupe avant de fermer le pty ; un `Warn` signale le SIGKILL encore nécessaire. | Reproducteur rouge (5,02 s), puis vert ; tests terminal de httpui 2,6 s → 0,6 s chacun. |
| #252 (trouvé en phase 4) | `claude attach` s'ouvrait parfois sur `/dev/pts/0`, celui de kwrited : notifications KDE, et page muette. | `creack/pty` convertit un pointeur en `uintptr` hors de l'appel système ; un déplacement de pile laisse l'index à 0. | `ptyterm` ouvre l'esclave par `TIOCGPTPEER` avec `golang.org/x/sys/unix` ; `creack/pty` est retiré. | Reproducteur : 30 fausses paires sur 2000 avant, 0 après ; 0 fd sur `/dev/pts/0` en 5 suites (142 sur 340 avant). |
| #266 (hors plan) | `serve` pouvait rendre la main avec une écoute encore ouverte. | Un `ServeTLS` en retard n'était pas attendu après `Shutdown`. | `serve` attend chaque écoute. | 20/20 échecs avec un délai injecté avant, 0 sur 40 000 passages après. Impact en production négligeable. |
| #270 (hors plan, trouvé à la relecture de #269) | Les abonnés d'un même `Lazy.Watch` (page, relève, blocages) se volaient les réveils. | La sonde de `data_version` était partagée : le premier abonné consommait le changement. | `Lazy` compte les changements ; chaque abonné compare au sien. | Test rouge 3/3 avant, vert après. |
| #274 (phase 8) | Une idée d'un projet long avait un identifiant de plus de 128 octets, refusé ensuite. | La page fabriquait l'identifiant sans borne. | `board.Service.AddIdea` borne l'identifiant ; un projet de plus de 121 octets est refusé avec un message. | Reproduit d'abord (161 octets) ; borne figée par un test. |

Plus un défaut mineur, trouvé à la relecture de #279 et corrigé dans #280 : une requête de la
page annulée pendant l'ouverture de la base faisait journaliser un faux « base illisible ».

### 2. Vitesse et fiabilité des tests (phases 2 et 3, #249, #268)

- **Quoi** : la suite passe de 166 s à 9,3 s.
- **Pourquoi** : une suite lente se lance moins, et chaque phase suivante se testait plus vite.
- **Comment** :
  - bcrypt au coût minimal dans les tests httpui, le minimum de production (10) restant hors
    de portée de `cmd/` (#245 : 166 s → 43 s) ;
  - `t.Parallel` partout où le logger global ne l'interdit pas, linter `tparallel` ;
  - une base de test migrée une fois par processus, et l'horloge des sauvegardes injectée
    (#246 : 43 s → 9,5 s) ;
  - les `time.Sleep` qui synchronisaient remplacés par des signaux, dont deux tests faussement
    verts de `wait board`.
- **Tests instables corrigés** :
  - #249 : course entre le journal d'accès et la lecture du test (2 échecs sur 300 sous charge
    avant, 0 sur 800 après) ;
  - #268 : `SQLITE_BUSY` en CI. Les transactions d'un `Store` passent en file (95 échecs sur
    96 sous charge avant, 0 sur 96 après). Le serveur n'y était pas exposé : `Lazy` sérialisait
    déjà.
  - En chemin : ETXTBSY sur le faux `claude` de claudecli, et le compte des terminaux de
    `TestTerminalCapAndFreedByMissedPing` (10/10 échecs avec le reproducteur, 0 après).
- **Mesuré** : les temps ci-dessus, et `-count=20` sur chaque paquet passé en parallèle (0
  échec).
- **Non résolu** : `TestWaitBoardWakesOnPauseFlipDuringHandling` a échoué une fois en CI. 0 échec
  sur 100 passes en local ; cause non trouvée (hypothèse : saut d'horloge de la VM de CI).

### 3. Trous de test (phase 4)

- **Quoi** : des tests de bout en bout de `chef-board <collection> rm`, de la boucle
  `handover.Runner.Run`, de `Lazy.Purge` et des bornes de `terminal.NewSize`. Une suite de
  contrat `board.Tx` (paquet `boardtest`) tourne sur le faux du domaine et sur SQLite. Des tests
  de garde vérifient que chaque champ d'`Item`, de `Point` et de `ChefMeta` sort de la page et
  de la CLI.
- **Pourquoi** : ces chemins tournent en production sans test (0 % pour certains dans l'étude).
- **Mesuré** : la couverture passe de 88,8 % à 90,3 %. Des mutations ont été attrapées : trois
  de `Run`, onze de la suite de contrat. La garde des champs a trouvé `ListeningAt`, absent de
  `chef-board list chef` (ajouté, avec une entrée de CHANGELOG).

### 4. Lint (phase 5, fin de phase 6)

- **Quoi** : neuf linters de plus, chaque constat corrigé, et `gocognit` au seuil 40 :
  - `errorlint` ;
  - `exhaustive`, avec `default` qui compte ;
  - `forcetypeassert`, `bodyclose` et `unparam`, hors des `_test.go` ;
  - `unconvert`, `usestdlibvars` et `tparallel`.
- **Pas activés, avec raison** :
  - `contextcheck` : 6 constats voulus sur 7 ; le septième (le contexte d'`Open`) est corrigé
    en phase 8, par #279 ;
  - `gosec` : 25 faux positifs connus ;
  - `wrapcheck`, `paralleltest`, `mnd`, `misspell` et `revive`/exported : du bruit dans ce
    projet.
- **Petits nettoyages** : options mortes de `board.New` retirées, helpers dédupliqués, fuseau de
  Paris chargé une fois. Les messages des commandes retirées auparavant (`later`, `project step`…)
  seront supprimés le **09/01/2027**.

### 5. Fonctions trop complexes découpées (phase 6, #258 à #265)

| Fonction | gocognit avant | Découpage |
|---|---|---|
| `cli.Parse` | 143 | `resolveKey`, `scanOptions`, `bindOptions`, `bindArgs`, `crossChecks` |
| `board.Service.MoveItem` | 70 | `checkStart`, `applyAssignee`, `applyMoveNote`, `moveGesture` |
| `handover.Runner.prepareAndLaunch` | 61 | `cleanupFailedTrials`, `removeDeadChefs`, `ensureNoLiveChef`, `launch` |
| `cli.list` et `cli.write` | 50 et 44 | Filtre sur les types du domaine avant conversion ; sorties texte figées en golden d'abord |
| `main.run` | 38 | Configuration lue et contrôlée par une fonction testée ; l'échec d'une écoute passe par l'arrêt normal |

- **Comment** : un test de caractérisation vert sur l'ancien code (messages exacts, ordre des
  contrôles, golden), puis le découpage, puis une ou deux mutations pour montrer que le test les
  attrape.
- **Restent au-dessus de 40, avec `//nolint` motivé** : `board.Service.SyncBlockers` (50) et
  `transcripts.Store.Follow` (44).

### 6. Types forts (phase 7, #267, option B choisie par Gabriel)

- **Quoi** : `Point.Author`, `Point.Session`, `Resource.Holder` et `Resource.Queue` deviennent
  des `board.ID`, validés par le `Service`. `sessions.Session` reçoit des constantes typées pour
  `Kind` et `Status` (`Background()`, `Busy()`), à la place de dix comparaisons de chaînes.
- **Pourquoi** : une faute de frappe compilait.
- **Non fait** : l'option C (entités à champs non exportés, constructeurs, type `Actor`, nom du
  chef configurable partout). Elle attend la décision de Gabriel (voir « Ce qui reste »).

### 7. Le métier revient dans le domaine (phase 8, #269 à #280)

Ce que les adaptateurs décidaient, et qui est maintenant une règle du domaine que httpui et la
CLI ne font plus que sérialiser :

| PR | Règle | Où elle vit |
|---|---|---|
| #269 | La boucle des blocages | `blockers.Runner`, attendu par `main` |
| #271 | Les tâches de fond de la page | `httpui.Handler.Run`, attendu par `main` (arrêt mesuré en 0,05 s) |
| #272 | « Aucun chef vivant » | `handover.LiveChef`, partagé par la page et le runner |
| #273 | Le protocole de `wait board` | `board.Service.WaitWake` (JSON identique octet pour octet à `main`, essai du relecteur) |
| #274 | L'identifiant d'une idée | `board.Service.AddIdea` |
| #277 | La relève à montrer | `board.CurrentHandover` (`chef handover status` identique octet pour octet) |
| #278 | La visibilité de la page, l'échéance atteinte | `Gesture.ShownAt`, `Blocker.ShownAt`, `Item.DueReached` |
| #279 | La rétention (30 jours) | `board.Service.Purge` ; `Purge` au port `Store` ; contexte passé à `Open` |
| #280 | La relève hors du tableau | `board.Snapshot` ne porte plus que ce que la base lit ; `Wake.HandoverStates` ; une vue de httpui |

**Comment** : un déplacement par PR, les tests de l'adaptateur gardés verts sans changement
quand c'était possible, et des mutations pour montrer que les nouveaux tests du domaine
attrapent l'ancienne erreur.

### 8. Retraits (phases 5 b et 9, décidés par Gabriel)

- **`-socket`** (#255) : l'option dépréciée est retirée, avec son chemin de service et la
  section historique de `docs/install.md`. L'unité systemd ne la passait pas.
- **Import de l'ancien artifact** (#247) : `import`, `friction import` et `chef handover seed`
  sont retirés, avec leurs ports morts. Les commandes retirées renvoient à v0.15.0. Une ligne
  `seed` déjà en base se relit telle quelle (testé).

## Ce qui n'a pas été vérifié pour de vrai

Tout est vérifié par les tests, par la relecture et, pour #271, #273 et #277, par un essai réel
du serveur ou de la CLI sur une copie de la base. N'ont pas été essayés :

- un vrai terminal ouvert puis fermé depuis la page déployée (#244, #252) ;
- une relève lancée depuis la page (#272, #277, #280) ;
- une réponse et un blocage dû sur la vraie base (#273) ;
- un ajout d'idée depuis la page (#274) ;
- une purge sur la vraie base (#279 : même SQL qu'avant).

## Ce qui reste

- **Option C de la phase 7** : point `refactor-option-c`, qui attend Gabriel. Recommandation : ne
  pas la faire. Le `Service` revalide déjà toute écriture, et le coût touche presque tous les
  tests du domaine. Le type `Actor` et le nom du chef configurable ne servent que si le chef
  est lancé sous un autre nom que « chef ».
- **Cartes à valider** :
  - `chef-types-sessions` : `Item.Assignee`, `NoteBy`, `CreatedBy` et `StatusBy` en `board.ID` ;
  - `chef-lint-gofmt` : gofmt absent de `mise run lint`.
- **Retrait des anciens messages de commandes** le 09/01/2027.
- **Test instable non résolu** : `TestWaitBoardWakesOnPauseFlipDuringHandling`.
- **Écarts théoriques laissés à la relecture de #277** :
  - une ligne `seed` échouée serait exclue par la CLI ;
  - une relève terminée datée dans le futur ne s'affiche pas avec une fenêtre nulle.
- **Décisions prises sans Gabriel, révisables** :
  - une PR par groupe de la phase 6 ;
  - `XDG_STATE_HOME` relatif ignoré partout ;
  - le logger reste global ;
  - `gosec` et `contextcheck` non activés ;
  - `bodyclose`, `forcetypeassert` et `unparam` hors des tests ;
  - `creack/pty` remplacé ;
  - le paquet `boardtest`.
