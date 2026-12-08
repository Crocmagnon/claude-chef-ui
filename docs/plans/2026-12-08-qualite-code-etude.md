# Qualité du code : étude

Demande de Gabriel (carte `chef-refactor-code`) : « assure-toi que le code est qualitatif,
respecte les normes (les nôtres et celles de l'industrie), testable, testé. Si tout est déjà
parfait, rien à faire. `ok …/internal/adapters/httpui 190.584s` : pourquoi si long ? Tests go à
lancer en parallèle ? »

Plan qui en découle : `docs/plans/2026-12-08-qualite-code.md`.

Mesures prises le 08/12/2026 sur `a0e2c26` (v0.15.0), machine de 16 cœurs, Go 1.27, aucune autre
session au travail.

## En bref

- **httpui est lent pour deux raisons mesurées, ni l'une ni l'autre n'est le manque de
  parallélisme.** ~75 % du temps part dans bcrypt, que le détecteur de courses rend 12 fois plus
  lent. Presque tout le reste vient des tests du terminal, qui attendent chacun 2 s à cause d'un
  **vrai bug de production** : fermer le terminal ne lui envoie pas SIGHUP, et `claude attach` est
  tué par SIGKILL au bout de 2 s.
- **Paralléliser** : Go lance déjà les paquets en parallèle. Le temps total est celui du paquet le
  plus lent (httpui : 161 s sur 164 s au total). Dans un paquet, les tests passent l'un après
  l'autre, car aucun n'appelle `t.Parallel`. Une fois les deux causes corrigées, `t.Parallel` divise
  encore ce qui reste.
- **La structure respecte les règles, la répartition du métier moins** : le domaine n'importe
  aucun adaptateur, les adaptateurs ne s'importent pas entre eux, les ports ne prennent que des
  types du domaine, et le domaine ne lit ni l'horloge ni l'environnement. Mais plusieurs règles
  métier vivent dans les adaptateurs : la boucle des blocages dans httpui, le protocole d'attente
  du chef dans la CLI, la règle « aucun chef vivant » écrite deux fois.
- **Couverture bonne** (88,8 % entre paquets), avec quelques trous nets : le câblage du serveur
  (`run`, 0 %), les suppressions du tableau (`Remove*`, 0 %), `handover.Runner.Run`.
- **Ce qui s'écarte des normes** : quelques fonctions très complexes (`cli.Parse` à 143 de
  complexité cognitive), des entités du tableau à champs exportés et à chaînes nues, et une
  configuration de lint minimale qui laisse passer des défauts réels.

## 1. Pourquoi httpui prend 160 à 190 s

### Mesure

| Exécution | Réel | CPU (user) |
|---|---|---|
| `go test -race ./internal/adapters/httpui/` | 159 s | 121 s |
| `go test ./internal/adapters/httpui/` (sans `-race`) | 47,6 s | 12,8 s |

Avec `-race`, le temps CPU égale presque le temps réel : le paquet calcule, sur un seul cœur. Sans
`-race`, 35 s du temps réel se passent à attendre.

### Cause 1 : bcrypt sous le détecteur de courses (~110 s)

Profil CPU (`-cpuprofile`) sous `-race` : bcrypt (`blowfish.ExpandKey`, `encryptBlock`) et les
appels du détecteur qu'il déclenche (`racecall`, `__tsan_read`) font l'essentiel des 120 s. Le
plus gros vient de `NewAuth → checkHash`, appelé par chaque fixture (`newGateFixture`,
`newOIDCFixture`, `newAuthFixture`, `newTermFixture`).

Banc d'essai d'une comparaison bcrypt (`CompareHashAndPassword`) :

| Coût | Sans `-race` | Avec `-race` |
|---|---|---|
| 10 (minimum exigé par `checkHash`) | 41 ms | **513 ms** |
| 4 (`bcrypt.MinCost`) | 0,7 ms | 8 ms |

Le hash d'essai n'est généré qu'une fois par processus (`testHash`, `auth_test.go:18-19`, déjà
un `sync.OnceValues`). Le coût vient des comparaisons :

- celle de `checkHash` (`auth.go:105`), une par `NewAuth`, donc une par fixture ;
- une par connexion essayée (`Auth.compare`, `auth.go:43`) ;
- le second hash de `gate_test.go:315`.

Environ 200 opérations à 0,5 s font les ~110 s.

Le minimum de coût 10 (`minHashCost`, `auth.go:89`) protège la production : il doit rester. Ce
sont les tests qui doivent pouvoir construire un `Auth` avec un hash de coût 4 (voir le plan,
phase 2).

### Cause 2 : 2 s d'attente par terminal fermé, un bug de production (~32 s)

Chaque test qui ouvre un terminal dure 2,05 s ou plus, même sans `-race`, et 16 tests ou
sous-tests en ouvrent un. Instrumentation de `termRun.serve` (`terminal.go:276`) : toute l'attente
est dans `t.proc.Close()`, qui rend la main au bout de 2,000 s, soit exactement `killAfter`
(`ptyterm.go:21`).

Cause, reproduite dans `ptyterm` par un test jetable : `process.Close` ferme le maître du
pseudo-terminal pendant que la goroutine `pumpOut` est bloquée dans `Read` sur ce même fichier.
Le descripteur n'est alors pas fermé pour de vrai : Go attend la fin des opérations en cours sur
un `*os.File`. Le noyau n'envoie donc pas SIGHUP, le processus continue, et `Close` le tue par
SIGKILL après `killAfter`. Code de sortie : -1.

```
ptyterm : Start, lecture en boucle dans une goroutine, puis Close
→ close took 2.008s, code -1          (attendu : quelques ms, sortie par SIGHUP)
```

Le test existant `TestCloseTerminatesAndReaps` ne le voit pas, car rien n'y lit pendant le
`Close`. En production, c'est la situation normale : `pumpOut` lit toujours.

Effets en production : chaque fermeture de terminal depuis la page prend 2 s, et `claude attach`
meurt toujours par SIGKILL au lieu de raccrocher proprement. Le commentaire de `Close` (« le
pseudo-terminal fermé envoie SIGHUP au groupe de processus ») décrit ce qui était voulu, pas ce
qui se passe. Le journal `terminal fermé … sortie=-1` ne pouvait pas le signaler : -1 est aussi
le code d'un processus raccroché par SIGHUP, puisque Go rend -1 pour toute fin par signal. Le
plan propose de journaliser le seul signal qui distingue les deux cas : un `Warn` quand le
SIGKILL est nécessaire.

Le relecteur du plan a reproduit le diagnostic indépendamment : `Close` passe de 5,02 s à
137 µs quand on envoie SIGHUP avant de fermer le pty.

### Le reste

Sans les deux causes, le paquet ne demanderait qu'une douzaine de secondes de calcul sous
`-race`, en série. Les autres attentes réelles sont des `time.Sleep` de 5 à 200 ms dans
`blockers_test.go`, `contradictions_test.go`, `auth_test.go` et `secure_test.go`. Elles sont
faibles en temps, mais ce sont des sources possibles de tests instables (§ 4).

### Les autres paquets lents

| Paquet | Réel sous `-race` | Cause mesurée |
|---|---|---|
| `adapters/sqlitestore` | 40 s | Profil : ~60 % du CPU dans `Open → migrate`. Chacun des 89 tests rejoue toutes les migrations, et le détecteur de courses alourdit le pilote SQLite pur Go (`checkptr`). `TestConcurrentOpenMigratesOnce` (8,5 s) et `TestLazyReadBusyIsUnavailable` (5,3 s, délai d'occupation de la base) pèsent le plus. |
| `cmd/chef-board` | 14 s | 40 tests de 0,3 à 1 s : ouverture d'une base et migrations à chaque fois. Rien d'anormal. |
| Tous les autres | ≤ 4 s | — |

### Paralléliser ?

- **Entre paquets** : déjà fait. `go test` lance les paquets en parallèle, autant que de cœurs
  (`-p`). Le total suit donc le paquet le plus lent.
- **Dans un paquet** : aucun test n'appelle `t.Parallel`. Une fois les causes 1 et 2 corrigées, le
  marquer gagne encore, surtout dans httpui et sqlitestore. Mais sans les corriger, paralléliser
  ne ferait que répartir 120 s de bcrypt sur 16 cœurs, et cacherait le bug du terminal.
- **Ce qui l'empêche** : le code de production journalise par le `slog.Default()` global, et
  8 fichiers de test le remplacent (`slog.SetDefault`) pour lire les journaux : httpui (4
  fichiers), sqlitestore, claudecli, transcripts, `cmd/claude-chef-ui`. Ces tests doivent rester
  en série. Cela suffit : Go ne lance les tests marqués `t.Parallel` qu'après la fin de tous les
  tests en série du paquet.

## 2. Conformité aux règles d'architecture

Vérifié mécaniquement (`go list -f '{{.Imports}}'`) et en lisant les ports.

| Règle | État |
|---|---|
| Le domaine n'importe aucun adaptateur | ✅ `board` → `sessions` ; `handover` → `board`, `sessions` ; `terminal` → `sessions` |
| Les adaptateurs ne s'importent pas entre eux | ✅ aucun import entre eux |
| Les ports ne prennent et ne rendent que des types du domaine ou des valeurs simples | ✅ `board.Store`/`Tx`, `board.Forge`, `sessions.Lister`/`Transcripts`/`RestReader`/`Subagents`, `terminal.Spawner`/`Process`, `tokens.Source`, `usage.Reader`, `handover.Claude` |
| Pas d'état caché dans le domaine | ✅ aucun `time.Now()`, aucun `os.Getenv` dans `internal/domain` (horloges injectées) ; `os.Getenv` seulement dans `cmd/` |
| `cmd/` ne fait que configurer et câbler | ⚠️ `cmd/claude-chef-ui/main.go:run` fait 200 lignes : drapeaux, contrôles de cohérence, câblage et deux façons de servir (socket ou TLS). Les fonctions qu'elle appelle sont testées (`config_test.go`), pas `run` elle-même (0 %). La politique de rétention y est aussi (voir ci-dessous). |
| Le métier vit dans le domaine | ⚠️ plusieurs règles vivent dans les adaptateurs, voir ci-dessous |
| Types forts | ⚠️ voir ci-dessous |

### Du métier dans les adaptateurs

Vérifié dans le code pour les deux premiers. Les autres viennent d'une lecture fichier par
fichier.

| Gravité | Constat | Correction proposée |
|---|---|---|
| Forte | **La boucle des blocages vit dans httpui** (`httpui/blockers.go:52-158`, lancée par `server.go:186`). Elle lit le tableau, rattache les sessions (`Join`), interroge la forge, déduit le repos du chef (`chefRest`), appelle `SyncBlockers` et lit l'horloge directement (`time.Now()`, l. 99). On ne la teste qu'à travers le handler HTTP, et elle n'existe que si la page est construite avec un tableau. | Un `Runner` du domaine sur le modèle de `handover.Runner` (horloge et ports injectés, `Run(ctx)`), câblé par `cmd`. httpui ne garde que le réveil (`kickBlockers`). |
| Forte | **La règle « aucun chef vivant » est écrite deux fois** : `httpui/chef.go:166-190` (refus 409 de la page) et `handover/runner.go:105-120,229`. La constante `failedLookback = time.Hour` est copiée (`chef.go:37`, `runner.go:45`), avec un commentaire qui demande de les garder égales à la main. | Une fonction du domaine appelée par les deux, et une seule constante. |
| Forte | **Le protocole d'attente du chef vit dans la CLI** (`cli/wait.go:123-220`, `WaitBoard`, `deliver`) : relance du départ, battements, minuteur de calme, réveil dû, `MarkHandling`. Il prend un `*board.Service` concret et n'est testé qu'à travers `cmd/chef-board`. | Le déplacer dans le domaine (par exemple `board.Waiter`), la CLI ne gardant que la sérialisation. |
| Moyenne | **L'identifiant d'une idée se fabrique dans httpui** (`httpui/items.go:126-153`, `slug`) : `<projet>-<slug>`, suffixes -2 à -9. `slug` borne le titre à 60 caractères, mais rien ne borne l'ensemble. Un projet long donne un identifiant de plus de 128 octets, et Gabriel reçoit une erreur sans rapport avec son titre (plausible à la lecture, à confirmer par un test). | `Service.AddIdea(...)` dans le domaine, qui borne l'ensemble. |
| Moyenne | **« Une relève échouée reste visible jusqu'à la suivante »** est écrite deux fois (`cli/handover.go:33-35`, `httpui/chef.go:103-104`). | `Service.CurrentHandover(now)`. |
| Moyenne | **Les règles de visibilité de la page** (points ouverts, cartes écartées masquées, gestes et blocages traités depuis moins d'une heure) sont dans `httpui/board.go:340-372`, testées par le JSON. | Des prédicats du domaine (`ShownAt(now)`), httpui sérialise. |
| Moyenne | **La rétention est coupée en deux** : la durée et l'horloge dans `cmd/claude-chef-ui/main.go:385,397`, ce qui est purgé en SQL dans `sqlitestore/store.go:272-310`. Le port `Store` ne connaît pas `Purge` : `cmd` passe par une interface locale qui rend un type de sqlitestore. | `board.Service.Purge(ctx)` qui décide, et `Purge(before)` sur le port `Store`, qui rend un type du domaine. |
| Moyenne | **`board.Snapshot` sert aussi de sac de présentation** (`types.go:430-442`) : `HandoverOn`, `HandoverChef`, `Handover`, `LastDone`, `HandoverStates` sont remplis par les adaptateurs (`httpui/chef.go:47-69`, `cli/wait.go:236`), jamais par la base. | Une vue propre à chaque adaptateur, ou une méthode du `Service`. |
| Moyenne | **`httpui.New` lance trois goroutines qu'on ne peut pas attendre** (`server.go:186-189`). `main` ne peut pas attendre leur fin avant de fermer la base. Ce n'est pas dangereux aujourd'hui, mais les tests laissent fuir des goroutines. | `New` rend le handler plus un `Run(ctx)` que `main` lance dans son `WaitGroup`. Cela rejoint la boucle des blocages. |
| Faible | Échéance atteinte calculée dans la CLI (`cli/run.go:435-439`). | `Item.DueReached(today)`. |
| Faible | Dossier XDG résolu de trois façons (`sqlitestore/path.go:15` ignore un `XDG_STATE_HOME` relatif, `main.go:362,415` non). `usagePath` lit `os.Getenv` directement. | Une seule fonction dans `cmd`, qui prend `getenv`. |
| Faible | `Open`/`OpenExisting` de sqlitestore migrent sous `context.Background()` (`store.go:101,105,182`) alors que `Lazy.tryOpen` a un contexte. | Un paramètre `ctx`. |
| Faible | Si un listener échoue, `main.go:214` sort sans `Shutdown` ni attente des terminaux. | Le même chemin d'arrêt que le cas normal. |

Zones propres : les erreurs sont enveloppées avec `%w` là où un appelant teste `errors.Is`, sauf
les deux cas du § 3. Les ressources de `ptyterm` et de `Lazy` sont fermées correctement.
`handover.Runner` (horloge et ports injectés) est le modèle à suivre. Les goroutines de `forge`,
`claudecli` et `WaitBoard` ont un moyen d'arrêt.

### Types forts

Les identifiants sont des types nommés, analysés aux frontières (`board.ID` par `ParseID`,
`sessions.SessionID`, `sessions.ShortID`, `board.Title`, `board.Priority`, `board.Due`, etc.).
`terminal.Size` est une struct à champs non exportés, construite seulement par son constructeur
qui valide : c'est le modèle voulu.

En revanche, les entités du tableau (`board.Point`, `SessionLine`, `Resource`, `Note`, `Rule`,
`Project`, `types.go:161` et suivantes) ont tous leurs champs exportés. Plusieurs champs qui
désignent un identifiant restent des chaînes nues :

- `Point.Author`, `Point.Session` (noms de session, donc des `board.ID`) ;
- `Resource.Holder`, `Resource.Queue []string` (noms de session) ;
- `SessionLine.PR`, `SessionLine.Repo`, `Project.Repo`.

Tout le code peut donc construire une entité invalide en la remplissant à la main. Les `Parse*`
existent, mais rien n'oblige à passer par eux. C'est l'écart le plus net à la règle « des structs
à champs non exportés que seul un constructeur qui valide peut construire ». En pratique, c'est
compensé : le `Service` revalide tout à l'entrée (une trentaine d'appels `check*`,
`service.go:702-780`), donc aucune écriture invalide n'atteint la base.

Autres chaînes typées seulement par convention :

- `sessions.Session.Kind` et `.Status` (`session.go:48-50`) : `"background"` et `"busy"` sont
  comparés à la main en dix endroits (`handover/runner.go:113,171,207,259,278,292`,
  `board/blockers.go:97`, `board/join.go:230`, `httpui/chef.go:183`, `httpui/sessions.go:126`,
  `httpui/terminal.go:202`). Une faute de frappe compile.
- L'acteur des ~30 méthodes du `Service` est une `string` (`as == Chef`, `as == Gabriel`). La
  garde « Gabriel n'agit que depuis la page » est dans la CLI (`cli/run.go:143`), et seulement
  pour les cartes.
- Le nom « chef » est défini à cinq endroits (`board/types.go:41`, `board/join.go:60`,
  `handover/runner.go:31`, `tokens/tokens.go:65,87`, drapeau `-chef-name`). Avec
  `-chef-name X`, `Join` reconnaît X comme chef, mais l'autorisation reste liée à la constante
  `"chef"`, et `tokens.SessionRole` ne connaît que « chef ».

**Décision de Gabriel (08/12) : option B pour l'instant.** On remplace les chaînes nues qui
désignent un identifiant, et on garde de quoi aller plus tard vers C.

#### Vers l'option C (non faite, gardée pour plus tard)

Ce que demanderait « des entités impossibles à construire invalides » :

1. Pour chaque entité (`Point`, `SessionLine`, `Resource`, `Note`, `Rule`, `Project`, `Item`,
   `DoneItem`) : des champs non exportés, un constructeur `NewX(...) (X, error)` qui reprend les
   `check*` du `Service`, et des accesseurs. Les modifications passent par des méthodes qui
   revalident (`p.Close(outcome, at)`, `p.Edit(PointEdit)`).
2. sqlitestore reconstruit les entités par une fonction de réhydratation du domaine
   (`board.RestorePoint(...)`), qui fait confiance à la base. Sans elle, une donnée ancienne qui
   ne passerait plus la validation rendrait le tableau illisible.
3. httpui et la CLI sérialisent par les accesseurs. Les structs JSON existent déjà, dans
   `httpui/board.go` (`toBoardJSON`) et `cli/run.go`.
4. Un type `Actor` (`ActorSession(ID)`, `ActorChef`, `ActorGabriel`) à la place de la `string`
   `as`, avec la garde « page seulement » dans le domaine.
5. Le nom de session du chef passé en configuration partout, distinct de l'acteur Chef.

Coût estimé : plusieurs PR qui touchent domaine, sqlitestore, httpui et CLI, et la plupart des
tests du domaine. Gain : des bugs que la revalidation du `Service` évite déjà aujourd'hui. Ce
serait à reconsidérer si une écriture contournait un jour le `Service`.

### Journalisation globale

94 appels `slog.Info/Warn/Error` passent par le logger global, dont un dans le domaine
(`handover/runner.go`). Ce n'est pas contraire aux règles, mais c'est un état global : il empêche
de paralléliser les tests qui lisent les journaux (§ 1). L'injecter partout coûterait plus que ce
que cela rapporte : ces tests peuvent simplement rester en série. Je ne le propose pas.

## 3. Normes de l'industrie : ce que le lint laisse passer

`.golangci.yml` ne contient que `version: "2"`, donc seulement les linters par défaut (`errcheck`,
`govet`, `ineffassign`, `staticcheck`, `unused`) : 0 problème. Lancé avec un jeu plus large
(fichier jetable), voici ce qui compte, hors tests et hors faux positifs :

| Linter | Constats (hors tests) | Ce qui compte vraiment |
|---|---|---|
| `gocognit` (> 30) | 16 | `cli.Parse` **143** (`cli/parse.go:299`), `board.Service.MoveItem` 70, `handover.Runner.prepareAndLaunch` 61, `cli.ReadExport` 54, `cli.list` 50, `board.Service.SyncBlockers` 50, `cli.write` 44, `transcripts.Store.Follow` 44, `main.run` 38, `board.Join` 38 |
| `errorlint` | 2 | `fmt.Errorf("… %v", err)` qui casse `errors.Is` : `httpui/auth.go:105`, `httpui/items.go:68` |
| `exhaustive` | 8 | `switch` sans `default` sur des énumérations du domaine (`board/blockers.go:93`, `board/contradictions.go:104`, `handover/runner.go:162`, `transcripts/rest.go:44`…). Une valeur ajoutée plus tard tomberait dans le vide sans bruit. |
| `forcetypeassert` | 5 | Assertions de type non vérifiées : `cli/run.go:471,475,495,499`, `transcripts/tools.go:245`. Une donnée inattendue fait paniquer au lieu de rendre une erreur. |
| `contextcheck` | 7 | 6 cas voulus : la découverte OIDC, mise en cache et partagée entre requêtes (`httpui/oidc.go:171,243`), et le terminal, qui survit à la requête détournée (`httpui/terminal.go:132,299,309,395`). Un seul vrai : `sqlitestore/lazy.go:184` (contexte non passé à `Open`). |
| `revive` (exported) | ~60 | Exports sans commentaire de doc, surtout dans `board/types.go` et `board/service.go` |
| `unparam`, `unconvert`, `prealloc`, `perfsprint` | ~20 | Mineurs |
| `gosec` | 25 | Faux positifs pour la plupart (chemins de fichiers venant de la configuration, `exec` du binaire `claude`). À activer avec des exclusions motivées, ou pas du tout. |
| `wrapcheck`, `paralleltest`, `mnd`, `misspell` | ~1 400 | Du bruit pour ce projet (le français fait réagir `misspell`). À ne pas activer. |

### Les fonctions les plus complexes, une par une

| Fonction | Complexité | Nature | Découpage proposé | Risque |
|---|---|---|---|---|
| `cli.Parse` (`cli/parse.go:299`) | 143 | Accidentelle. Les specs sont en table, mais le reste est câblé à la main : le switch des 8 booléens (`:358-375`), 6 conversions typées qui retirent l'entrée de `Values` (`:424-468`, une option vit tantôt dans `Values`, tantôt dans un champ), les clés à trois mots (`item pr`, `chef handover`, `:322-333`), les commandes retirées (`:303,316-321`), 4 contrôles « --x ne vaut que pour list y » (`:519-537`). | `resolveKey` (tables des clés à trois mots et des commandes retirées), `scanOptions`, `bindOptions` (`map[string]*bool`, `map[string]func(*Command,string) error`), `bindArgs`, `crossChecks` (table `{option, collection}`). | Faible : fonction pure, 6 fichiers `parse*_test.go`. Seul l'ordre des messages d'erreur peut changer. |
| `board.Service.MoveItem` (`items.go:443`) | 70 | Règles essentielles, structure accidentelle : la condition « démarrage » (`Ready` → `Design`/`Build`) est réécrite 3 fois (`:460,463,491`). | `starting := …`, `checkStart` (attente, pause, limite), `applyAssignee`, `applyMoveNote`, `moveGesture`. | Moyen : l'ordre des contrôles décide du message rendu. `items_test.go` doit le figer. |
| `handover.Runner.prepareAndLaunch` (`runner.go:227`) | 61 | Essentielle (« jamais deux chefs vivants »), mais trois phases à plat. Deux messages copiés (`:220` et `:116`). Le premier `List` sous `if acted` semble redondant, à confirmer par un test. | `cleanupFailedTrials`, `removeDeadChefs`, `ensureNoLiveChef`, `launch`. | Enjeu fort, mais le harnais de `runner_test.go` (faux monde, appels tracés) protège bien. |
| `cli.ReadExport` (`import.go:45`) | 54 | Accidentelle. | Aucun : Gabriel a décidé de retirer l'import (§ 4, « Code mort »). | — |
| `cli.list` (`run.go:457`) | 50 | Accidentelle : le modèle `fields` est typé par chaînes (`lookup` par nom, puis assertion). `fs.lookup("at").(time.Time)` (`:470`) et `fs.lookup("handledAt").(time.Time)` (`:475`) paniqueraient sur une autre collection. Ils ne tiennent que parce que `Parse` limite `--today` et `--pending` : un couplage invisible entre deux fichiers. | Filtrer sur les types du domaine avant de convertir, puis une table de formateurs par champ pour le texte. | La sortie texte est lue par le chef : figer quelques sorties en golden d'abord. |

### Duplication

| Gravité | Constat | Suite |
|---|---|---|
| Forte | **Les champs de chaque type du tableau sont sérialisés à la main en 3 ou 4 endroits, sans garde** : `httpui/board.go:21-210,256-385` (`toBoardJSON`), `cli/run.go:320-420` (`entries`), `cli/wait.go:47-110` (`gestureOut`, `blockerOut`), `cli/import.go`. Un champ ajouté et oublié disparaît sans bruit. | Garder séparées les sorties de httpui et de la CLI : leurs lecteurs diffèrent et elles divergent déjà volontairement (`blockersDelayMs` contre secondes, filtrages côté page). Dans la CLI, `list gestures` et `wait board` sérialisent un geste de deux façons, alors que `wait.go:47` dit que c'est la même forme : à unifier. Ajouter un test de garde qui parcourt par réflexion les champs de `board.Item`, `Point` et `ChefMeta`, et vérifie que `itemJSON` et `entries` les servent tous. |
| Moyenne | **Deux `Store` en mémoire sans test de contrat** : `memStore` (`board/service_test.go:20-273`, plus `handover_mem_test.go`) et le `store` de `handover/runner_test.go:18-86`. Les tests du domaine valident la sémantique du faux (ordre, AUTOINCREMENT, filtre `HandoversFailedSince` sur `UpdatedAt`), pas celle de SQLite. | Une suite de contrat `board.Tx` lancée sur `memStore` et sur sqlitestore. Au minimum, sortir `memStore` dans `memstore_test.go`. |
| Faible | Le contrôle « carte écartée » est copié 3 fois (`items.go:403,428,564`). Le dictionnaire des titres de cartes est construit 4 fois (`run.go:388,399`, `wait.go:83,96`). Le fuseau de Paris est chargé deux fois dans `cli`, avec deux politiques d'échec (`import.go:32` panique, `tokens.go:26` replie sur UTC). | Des helpers locaux. |
| À garder | `captureLogs` ×4, `eventually` ×3 et `fakeClaude` ×2 : des helpers de test de 6 à 10 lignes, locaux à leur paquet. La règle « quelle relève montrer » (`cli/handover.go:35`, `httpui/chef.go:106`) diverge volontairement : la page garde le bandeau une heure. | Un paquet `testutil` couplerait les tests des adaptateurs pour un gain nul. |

## 4. Tests

### Couverture

Couverture entre paquets (`-coverpkg=./...`) : **88,8 %**. Par paquet, sans compter ce que les
autres paquets exercent : de 82 à 100 %, sauf `cmd/claude-chef-ui` (38 %, à cause de `run`),
`adapters/cli` (55 %, mais exercé par les tests de `cmd/chef-board`, à 86 %) et `domain/terminal`
(aucun test).

Fonctions sous 60 % entre paquets, et ce qu'elles valent :

| Fonction | Couverture | Enjeu |
|---|---|---|
| `board.Service.RemoveSession`, `RemoveResource`, `RemoveNote`, `RemoveRule`, et `sqlitestore.DeleteSession`, `DeleteResource`, `DeleteRule` | 0 % | Moyen : des suppressions visibles par Gabriel. Ce ne sont que des enveloppes d'une ligne sur `s.remove` et sur le `del` générique de sqlitestore, déjà couverts par `RemoveNote` et `RemoveFriction`. Seul le choix de la table n'est pas testé : un test en table de `chef-board <x> rm` les couvre toutes de bout en bout. |
| `handover.Runner.Run` (la boucle de la relève) | 0 % | **Fort** : ses étapes sont testées, pas la boucle qui les enchaîne |
| `cmd/claude-chef-ui.run`, `startHandover` | 0 % | Moyen : du câblage, mais la cohérence des drapeaux s'y décide |
| `sqlitestore.Lazy.Purge` (`lazy.go:51`) | 0 % | Moyen : appelée toutes les N minutes en production. La boucle `purgeEvery` qui l'appelle est testée (`cmd/claude-chef-ui/main_test.go:97-115`) avec un faux, pas `Lazy.Purge` elle-même. |
| `cli/import.go` `list`, `lines`, `replies` | 17–55 % | Faible : l'import d'une migration passée |
| `httpui/tlscert.go` `Run`, `session.go` `syncDir` | 0–57 % | Faible : une boucle de renouvellement et un fsync de dossier |
| `board.WithHandoverCooldown`, `transcripts.warnUnknown`, `main.version`, `usagePath` | 0 % | Faible |
| `domain/terminal` (`NewSize`, bornes) | pas de test propre | Faible : exercé par httpui, mais les bornes méritent un test de table |

### Qualité

- 13 `time.Sleep` dans les tests de httpui, dont plusieurs servent à attendre qu'une chose
  n'arrive pas (« rien n'est envoyé dans les 200 ms ») : `blockers_test.go:319`,
  `contradictions_test.go:275,288,309,311`, `secure_test.go:168`. Ce sont les tests les plus
  susceptibles d'échouer sur une machine chargée, et donc une fois parallélisés. Le helper
  `eventually` (attente active bornée) existe déjà pour les cas positifs.
- Les fixtures d'authentification refont le même travail coûteux à chaque test (hash bcrypt,
  serveur OIDC factice) : c'est la cause 1.
- `sqlitestore/backup_test.go:158` dort 3 × 1,1 s, parce que le nom de la copie de sauvegarde a
  une résolution d'une seconde. Injecter l'horloge du nommage fait gagner 3,3 s.
- Des sleeps rendent deux tests faussement verts : `cli/wait_board_test.go:328`
  (`TestWaitBoardRetriesStartWhenBaseWasDown`, 30 ms) et `:383` (`TestWaitBoardStopsOnCancel`,
  20 ms). Sous `-race` chargé, si le premier essai n'a pas eu lieu dans le délai, le test passe
  sans exercer la reprise. Le faux `boardStore` doit signaler l'échec sur un canal, et le test
  attendre ce signal.
- Une trentaine d'attentes négatives (`case <-time.After(...)`) dans `transcripts/follow_test.go`,
  `cli/wait_board_test.go`, `cmd/chef-board/wait_test.go`, etc. Elles conviennent pour
  « rien ne se passe ». Là où un faux `watch` ou une horloge injectée existe déjà, mieux vaut se
  synchroniser dessus.
- Bon modèle à suivre : le fixture de `cmd/chef-board` (`main_test.go:24-90`) injecte tout
  (environnement, horloge, entrée standard, base temporaire), et le harnais de `runner_test.go`
  teste le comportement (appels faits, état atteint).

### Ce qui bloque `t.Parallel`, en dehors de slog

- Des variables de paquet modifiées par les tests : `waitContext` (`cmd/chef-board/main.go:74`,
  échangée dans cinq tests), `maxStdout` (`claudecli/agents.go:26`), `maxLine`
  (`transcripts/tokens.go:28`). Il faut en faire des paramètres ou des champs.
- `claudecli/launch_test.go:60` (`t.Setenv`) et `cmd/claude-chef-ui/config_test.go:114` (sonde
  un port libre puis le réutilise) restent en série.
- Aucun port fixe. httpui, sqlitestore et le domaine n'ont aucune variable de paquet modifiée :
  ils sont prêts, hors slog.

### Code mort

- **L'import de l'ancien artifact** : `cli/import.go` (519 lignes, plus 242 de tests),
  `importExport` (`run.go:640`), `friction import` (`cli/frictions.go`), `chef handover seed`
  avec `SeedHandover`/`TriggerSeed` (`board/handover.go:218`, `httpui/chef.go:106`). Ils ne
  servent que dans une base vide, et la bascule a eu lieu le 04/12. Pourtant chaque nouveau champ
  doit encore y être ajouté (le commit `2492265` touche `import.go` pour `noteSendback`).
  `docs/install.md` les décrit toujours pour une nouvelle installation. Les retirer enlève environ
  1 000 lignes et l'une des copies des noms de champs. **Décision de Gabriel (08/12) : les
  retirer.**
- `board.Option`, `WithHandoverCooldown` et le variadique `opts` de `board.New`
  (`board/handover.go:69-72`, `service.go:21-25`) ne servent nulle part, ni en production ni en
  test : une abstraction spéculative.
- `fakeScript` (`claudecli/launch_test.go:18`) n'est qu'un alias de `fakeClaude`.
- Les messages des commandes retirées (`laterRemoved`, `stepsRemoved`, `waitRepliesRemoved`,
  `byItems`, `removed{"blockers"}`, `parse.go:70-90,303,316`) ont aidé les prompts des agents
  pendant un temps. Il leur faut une date de retrait.

## 5. Verdict

Le code n'est pas « déjà parfait », mais il est sain. L'architecture respecte les règles, les
ports sont propres et la couverture est élevée. Ce qui mérite un travail, par ordre de valeur :

1. le bug de fermeture du terminal (production) ;
2. la lenteur des tests, dont la cause est mesurée et la correction petite ;
3. des trous de test sur des comportements visibles (suppressions, boucle de relève) ;
4. un lint qui attrape les défauts réels vus au § 3 ;
5. du métier à ramener dans le domaine (boucle des blocages, attente du chef, règles écrites deux
   fois) ;
6. quelques fonctions trop complexes, dans la CLI surtout ;
7. des identifiants en chaînes nues dans les entités du tableau (option B choisie par Gabriel).
