# Les blocages réveillent le chef (conception)

État : conception du 08/12 (session `reveil-chef`, carte `chef-reveil-du-chef-par-changements-session`).
Gabriel a fait ses choix sur la page (points `reveil-chef-declencheur`, `reveil-chef-blocages`,
`reveil-chef-approche`). Un relecteur l'a lu comme s'il devait en faire le plan ; ses quatre
questions sont tranchées par la session, marquées comme telles. **Document approuvé par Gabriel
le 08/12** (point `reveil-chef-approbation`, « ok »). Trois tours de relecture de la PR ont suivi : leurs
retouches sont marquées dans le texte et ne changent pas ce que Gabriel a approuvé. Ce document ne
contient pas d'implémentation : le plan viendra ensuite.

## Intention

Gabriel, le 08/12 : « la création d'un point par une session, le changement de statut d'une carte
par une session, la détection d'un état incohérent (carte en cours mais session arrêtée), etc
devraient déclencher un réveil du chef pour vérification et continuité d'activité. Pour éviter par
exemple les deadlocks : la session écrit sur sa carte qu'elle attend une review, le chef n'est pas
prévenu, la session s'arrête, rien ne progresse plus. »

**Aujourd'hui**, le chef apprend ce que font les sessions de trois façons :

- le message de la session (`SendMessage` à `chef`), que `worker.md` demande quand elle a fini ou
  qu'elle est bloquée ;
- `chef-board wait board`, qui ne le réveille que sur les gestes de Gabriel sur la page (conception
  du 06/12, `2026-12-06-reveil-gestes-design.md`, qui écartait exprès les écritures des sessions
  pour éviter les réveils en rafale) ;
- sa passe de 30 minutes (h13 et h43), qui lit `claude agents` mais pas l'état des cartes.

Une session qui oublie son message, ou qui s'arrête avant de l'envoyer (limite d'usage, plantage,
fin de tour), laisse donc sa carte en plan sans que personne le sache. Le serveur calcule déjà,
pour la page, ce qui contredit l'état d'une carte (`internal/domain/board/contradictions.go` :
session arrêtée, PR fusionnée, PR fermée), mais ne le signale pas au chef, et seulement quand une
page est ouverte. Une session vivante en `hold` (« attend la relecture ») n'y est pas une
contradiction : l'exemple de Gabriel passe à travers même si la session reste en vie.

## Objectifs

- **Rien ne reste bloqué sans que le chef le sache** : quand l'une des règles ci-dessous reste
  fausse, le chef est réveillé **au plus une minute** après le début du blocage (décision de
  Gabriel : « 1min max »), s'il écoute.
- **Indépendant des sessions** : le mécanisme ne compte pas sur ce qu'une session écrit ou envoie ;
  il lit l'état. Une session morte sans rien écrire est rattrapée.
- **La page dit où en est chaque blocage** : détecté, chef prévenu, vu par le chef (et pourquoi
  c'est normal), fini.

## Non-objectifs

- **Réveiller le chef à chaque événement d'une session** (point ouvert, carte déplacée, dernier état
  réécrit) : écarté par Gabriel (approche A du point `reveil-chef-declencheur`). Un événement ne
  réveille que s'il laisse un état bloqué.
- **Un chef lui-même arrêté** : personne d'autre à réveiller ; la page le signale déjà (« le chef
  n'écoute pas »).
- **Supprimer la passe de 30 minutes** : elle reste en filet.
- **Changer ce que font les sessions** : `worker.md` ne change pas ; le message au chef reste la voie
  normale, le blocage est le filet.
- **Une liste de règles complète** : Gabriel, le 08/12 : « je ne sais pas s'il en manque on verra à
  l'usage ». Une règle de plus doit pouvoir s'ajouter sans revoir le mécanisme.

## Anti-objectifs

- **Un chef réveillé en rafale** : plusieurs blocages et gestes dus en même temps font un seul
  réveil.
- **Un chef réveillé deux fois pour le même blocage** : une fois qu'il l'a traité, rien ne le
  rappelle tant que la situation ne change pas.
- **Un chef réveillé pour ce qu'il vient de régler** : un blocage résolu pendant son tour (il lance
  le relecteur sur le message de la session) ne le réveille pas ensuite.
- **Plus de points pour Gabriel** (vision) : le mécanisme n'ouvre aucun point. La règle 3 pousse le
  chef à ouvrir un point qui aurait déjà dû exister (une session attend Gabriel sans qu'il le
  sache) : c'est justifié.

## Les règles

**Décidées par Gabriel le 08/12** (point `reveil-chef-blocages`, « ok pour ces règles »). Le chef
est réveillé quand l'une d'elles est fausse.

| | Règle | Elle est fausse quand… | Ce que fait le chef |
|---|---|---|---|
| 1 | **Une carte en cours a quelqu'un qui agit** | une carte en conception, construction ou relecture n'a ni sa session assignée au travail, ni un relecteur en cours, ni un point ouvert rattaché à la carte ou ouvert par sa session assignée (définitions ci-dessous). Cas typiques : session arrêtée, session au repos après un tour fini sans message, session en `hold` sans relecteur ni point, carte sans session assignée | selon le cas : lancer la relecture qu'attend la session, relancer ou réassigner la session, rendre la carte à « Prête », ouvrir pour la session le point qui manque, ou juger que c'est normal (une session qui attend une ressource) |
| 2 | **Une carte en cours n'a pas toutes ses PR closes** | toutes ses PR non abandonnées sont fusionnées (carte en conception ou construction sans « d'autres PR à venir », ou en relecture), ou toutes sont fermées sans fusion (carte en relecture) : les contradictions `pr-merged`, `all-merged` et `all-closed` d'aujourd'hui | passer la carte « À tester », demander à la session s'il reste une PR, ou voir pourquoi la PR a été fermée |
| 3 | **Une session bloquée a un point pour Gabriel** | une session qui a une ligne au tableau (pas le chef) est « bloquée » ou « t'attend » au sens de la page (permission demandée, saisie attendue, ligne en `you`) et aucun point ouvert ne la nomme (`session` ou `sessionId`) | ouvrir le point pour elle (cas déjà décrit dans `chef.md`, « Your cases ») |
| 4 | **Un point ouvert a une priorité** | un point ouvert n'a pas de priorité : le chef ne l'a pas encore vu | vérifier sa forme, lui donner une priorité |

**L'état d'une session** est celui que montre la page (`stateOf`, `app.js`) : arrêtée, finie,
bloquée, t'attend, travaille, attend, au repos. Il combine `claude agents` (processus vivant,
`state`, `status`, `waitingFor`) et la ligne du tableau *(retouche de la relecture de la PR : la
première version reprenait `sessionEnded` des contradictions et le seul `status` `waiting`, qui
divergent de la page : un worker au travail dont la ligne dit encore `hold` aurait été pris pour
bloqué, et une session `blocked` sans `waitingFor` n'aurait pas compté)*.

- **Au travail** (règle 1) : l'état « travaille », **et**, quand la vue connaît le processus, ce
  processus est `busy`. Les états « bloquée » et « t'attend » relèvent de la règle 3, pas de la
  règle 1 : un seul épisode par cause.
- **Écart assumé avec la page** : une session vivante au repos (`state` `working`, `status`
  `idle`, mesuré le 08/12 sur une session de fond entre deux tours) dont la ligne dit `run`, la
  page la montre « travaille », car elle suit la ligne ; la règle 1 la tient pour **au repos, ligne
  en `run`** : c'est la session qui a fini son tour sans message ni mise à jour de sa ligne.
- **Relecteur en cours** : la définition des pastilles de session (`2026-12-08-pastilles-sessions-design.md`) :
  ligne de rôle `reviewer` dont l'`item` est la carte, qui n'est pas l'assignée, ligne non `done`,
  état ni « finie » ni « arrêtée » ; un relecteur en sous-agent (ligne sans `sessionId`) suit sa
  ligne, en cours tant qu'elle n'est pas `done`. Une ligne `done` n'est plus un relecteur.
- **Session assignée** : retrouvée par la règle que fixe le domaine de `chef-etat-session-serveur`
  (PR #223), la même que la page : **par son id seulement** (`assigneeId`), jamais par le nom de
  la ligne, qu'une passation réutilise ; les blocages n'en ont pas d'autre. Une carte en cours dont
  l'assignée n'a pas d'id, ou un id qu'aucune session ne porte, n'a donc pas de session au
  travail. Une carte en cours **sans session assignée** est un blocage (« sans session assignée ») :
  un seul épisode, que le chef traite ou note, et non un réveil continu.

**Un seul calcul de l'état d'une session** *(demandé par la relecture de la PR ; ordre confirmé
par le chef le 08/12)* : la conception des pastilles refuse un second calcul en Go, qui finirait
par diverger de la page ; or les règles se jugent dans le serveur. **Les blocages dépendent donc
de la carte `chef-etat-session-serveur`**, construite avant eux : elle pose dans le domaine le
rattachement des lignes aux sessions et l'état de chaque session (qui remplace `sessionEnded` dans
les contradictions), et la page lit cet état au lieu de le calculer. Les blocages appellent cette
fonction ; ils n'en ont pas de copie. Ce qu'ils en attendent :

- par ligne et par session, l'état au sens de la page, et le `status` du processus quand il est
  connu (la règle 1 exige « travaille » et un processus `busy`) ;
- la session assignée d'une carte, retrouvée par sa règle, la même que la page ;
- les relecteurs en cours d'une carte, selon la définition des pastilles ci-dessus ;
- une vue inconnue (`claude agents` en échec), distinguable d'une session absente : les blocages
  ne jugent pas sur la dernière vue réussie, que seule la liste des sessions de la page garde.

Ce contrat est repris au § 1 de sa conception (PR #223,
`2026-12-08-etat-session-serveur-design.md`) ; elle rend l'assignée et les relecteurs pour toutes
les cartes non abandonnées, et les règles ne retiennent que les cartes en cours.

Le test « processus `busy` » de la règle 1, et donc l'écart « au repos avec une ligne `run` »,
restent propres aux blocages : ils se lisent sur cet état et ce `status`, sans entrer dans le
calcul partagé. Quels états comptent comme « session arrêtée » dans les contradictions, une fois
`sessionEnded` remplacé, relève de la conception de `chef-etat-session-serveur` ; la règle 1 ne
s'en sert pas, elle ne regarde que « au travail ».

**Précisions de la session après la relecture du constructeur** (à corriger si besoin) :

- **Un point de la session assignée suffit**, même sans `--item` (facultatif pour un worker) :
  sinon une session en `you` qui a bien ouvert son point serait prise pour bloquée.
- **Pause complète** : la règle 1 n'est pas jugée pendant une pause complète. Chaque worker y met sa
  ligne en `hold` « en pause » et s'arrête : la règle serait fausse pour toutes les cartes en cours,
  alors que c'est voulu et que la passation tient déjà la liste des sessions à reprendre. Ses
  épisodes ouverts se ferment à l'entrée en pause complète ; après la reprise, une session restée
  « en pause » rouvre un épisode comme tout blocage. La pause démarrage ne change rien : les
  sessions y travaillent.
- **Une carte en cours avec une attente** (`--waiting`) n'est pas exemptée : l'exemple de Gabriel est
  justement une session qui écrit qu'elle attend, puis s'arrête. Le chef juge et note
  (`blocker note`) ; rien ne le rappelle tant que la situation ne change pas.

**L'exemple de Gabriel** : la session passe sa carte en relecture, met sa ligne en `hold` « attend
la relecture », n'envoie rien au chef. Aucun relecteur, aucun point : la règle 1 est fausse, le
chef est réveillé moins d'une minute après. Que la session s'arrête ensuite n'y change rien.

**Faux blocages connus** *(choix de la session)* : une session qui attend une tâche de fond
(`run_in_background`) peut apparaître au repos avec une ligne en `run`, et une session en `hold` peut
attendre légitimement une ressource ou une autre session. Les ressources du tableau n'ont pas de
file d'attente (une note libre), rien ne permet donc de reconnaître une session qui attend une
ressource *(réponse à la relecture de la PR, qui proposait de l'exempter)*.

**Faux négatif connu** *(signalé par la deuxième relecture de la PR)* : un relecteur en sous-agent
suit sa ligne ; si le chef meurt en laissant cette ligne en `run`, la carte semble relue alors que
personne ne la relit, et la règle 1 se tait. Le chef suivant le voit à sa reprise (il réconcilie
les lignes avec `claude agents`, et la ligne d'un sous-agent de l'ancien chef n'a plus de
processus derrière elle). Le chef le juge et le note (« vu,
normal ») ; rien ne le rappelle tant que la situation ne change pas (§ Épisodes). Si l'usage montre
qu'un faux blocage revient souvent, la règle s'affine.

**Une seule fonction du domaine** calcule les blocages, à côté de `Contradictions` et en
partageant ses briques (l'état des sessions de `chef-etat-session-serveur`, `prContradictions`) : elle prend l'instantané
du tableau, la vue des sessions et l'état des PR, et rend la liste des règles fausses. Ajouter une
règle, c'est ajouter un cas à cette fonction et ses tests.

## Approches

| | Approche | Pour | Contre |
|---|---|---|---|
| **A** (choisie) | **Le serveur de la page vérifie** les règles toutes les quelques secondes, même sans page ouverte, et note chaque blocage dans la base ; `wait board` les rend au chef | une seule lecture des sessions et de GitHub (le serveur le fait déjà pour les contradictions, avec son cache de la forge) ; la page montre chaque blocage et ce qu'en a fait le chef | sans serveur lancé, pas de réveil (reste la passe) ; une PR fusionnée par Gabriel sur GitHub n'est vue qu'en 2 min 30 au plus (cache de la forge ; ramené depuis à 45 s, § 1) |
| B | **`wait board` vérifie elle-même** (`claude agents` et `gh` toutes les quelques secondes) | marche serveur arrêté ; ne tourne que quand le chef écoute | deux lectures des sessions et de GitHub en parallèle ; pour que la page montre les blocages, il faut quand même les écrire dans la base |
| C | **Sans code** : une tâche du chef toutes les minutes | rien à construire | un tour du chef par minute avec tout son contexte ; rien sur la page (forme déjà écartée pour les gestes) |

**Gabriel a choisi A** le 08/12 (point `reveil-chef-approche`).

## Conception

### 1. Le serveur vérifie

Une boucle du serveur, à part de celle des contradictions *(choix de la session)* :

- **toutes les 10 s**, et dès que le tableau change (le serveur le voit déjà), **qu'une page soit
  ouverte ou non** (la boucle des contradictions, elle, ne tourne qu'avec un abonné) ;
- elle lit le tableau, `claude agents --json --all` (35 ms mesurées le 08/12) et l'état des PR des
  cartes en cours (par la forge et son cache, partagé avec les contradictions, **ramené de 2 min à
  45 s** pour tenir la minute de la règle 2 ; quelques PR en cours, soit une dizaine d'appels `gh`
  par minute) ;
- elle suit **l'état du chef par son transcript**, et non par `claude agents` *(retouche après la
  mesure demandée par la deuxième relecture de la PR)*, selon la règle ci-dessous ; elle écrit dans
  la ligne `chef` l'heure à laquelle il est **passé au repos** (vide tant qu'il travaille),
  dès que l'heure lue diffère de celle écrite : au plus deux écritures par tour du chef (§ 3), une
  seule pour un tour tombé entre deux vérifications, qui ne l'a jamais montré au travail
  *(retouche du troisième tour de relecture : n'écrire qu'au changement d'état laissait ce tour
  sans date)*.

  **La fin d'un tour dans le transcript** *(retouche du troisième tour de relecture de la PR ;
  mesurée le 08/12 sur les 60 transcripts les plus récents et les 28 qui portent une
  interruption)* :

  - **Les entrées qui comptent** : `user`, `assistant`, et `system` de sous-type `turn_duration`.
    Toutes les autres sont ignorées : Claude Code en écrit après la fin d'un tour, souvent sans
    heure (`last-prompt`, `custom-title`, `agent-name`, `mode`, `permission-mode`,
    `api-request-route`, `queue-operation`, `attachment`, `api-request`…), et la dernière ligne du
    fichier n'est presque jamais un message.
  - **Au repos** quand la dernière entrée qui compte est :
    - un `system/turn_duration`, que Claude Code écrit environ 1,8 s après chaque tour fini ;
    - un message `assistant` dont le `stop_reason` n'est pas `tool_use` : `end_turn`, ou
      `stop_sequence` d'un tour fini en erreur (limite d'usage, `authentication_failed`,
      `server_error`, `isApiErrorMessage`), avant que son `turn_duration` soit écrit ;
    - un `user` « [Request interrupted by user] » ou « [Request interrupted by user for tool use] » :
      Gabriel a interrompu le chef (Esc), qui attend sa saisie. Sur 32 interruptions mesurées, une
      seule est suivie d'un `turn_duration` : sans ce cas, un chef interrompu resterait « au
      travail » pour toujours.
  - **Au travail** sinon : la dernière entrée qui compte est un `user` (un message reçu, un
    résultat d'outil) ou un `assistant` en `tool_use`.
  - **Les `user` qui n'ouvrent pas de tour** *(retouche de la revérification du chef, mesurée
    le 08/12 sur 150 transcripts)* : après un `turn_duration`, Claude Code écrit aussi des `user`
    auxquels aucun assistant ne répond, et « au travail sinon » laisserait le chef au travail pour
    toujours. Deux cas :
    - **la sortie d'une commande locale** (`/context`, `/usage`, `/model` tapé dans la session du
      chef) : un `user` qui contient `<local-command-stdout>`, `<local-command-caveat>` ou
      `<command-name>` est ignoré, comme les entrées hors message ;
    - **les autres** (`isMeta`, `<task-notification>`, message ordinaire) ouvrent presque toujours
      un tour (un `isMeta` seul après un `turn_duration` : 980 fois suivi d'un assistant, 2 fois de
      rien) ; ignorer `isMeta` rendrait donc le chef au repos au début de vrais tours. Un tel `user`,
      quand il suit la dernière fin de tour sans assistant après lui, tient le chef au travail
      **30 s au plus** ; au-delà, la fin de tour prime, mais le repos ne compte que depuis la fin
      de ces 30 s (`userAt` + 30 s) *(choix de la session ; retouché : décision de Gabriel, option A du point
      `reveil-build-restpending`)*. Un vrai tour écrit son premier `assistant` en quelques secondes ;
      un `user` resté seul ne retarde le réveil que de 30 s.
  - **L'heure du passage au repos** est celle du dernier `user` ou `assistant` du tour (le
    `turn_duration` qui suit ne la change pas).
  - **Un chef interrompu ou arrêté par une erreur est réveillable** *(choix de la session, sur la
    recommandation de la relecture)* : il ne fait rien, comme à la fin d'un tour, et un blocage
    tu tant que Gabriel ne revient pas serait celui que la carte veut éviter. Un chef arrêté par
    une limite d'usage ne tourne pas en boucle : `wait board` sort une fois, et le tour qu'elle
    ouvre échoue sans la relancer ; la page dit alors que le chef n'écoute pas les blocages (§ 5).
  - **Une permission en attente** (dernière entrée : un `assistant` en `tool_use`) laisse le chef
    au travail *(choix de la session)* : un réveil ne l'atteindrait pas, la notification de
    `wait board` attend la fin de son tour ; c'est Gabriel qu'il attend, et la page montre déjà la
    session du chef « bloquée » (`waitingFor`, `stateOf`).
  - **Transcript introuvable ou illisible** *(choix de la session, question ouverte du troisième
    tour de relecture)* : pas de fichier (`ErrNoTranscript`, par exemple un nouveau chef qui n'a
    encore rien écrit), une erreur de lecture, ou aucune entrée qui compte reconnue dans la queue
    (le format a changé) : le chef est tenu pour **au repos depuis la dernière modification du
    fichier**, ou depuis le début de sa session (`StartedAt` de `claude agents`) sans fichier ; le
    délai de 45 s s'applique ensuite (§ 3). Le tenir « au travail » tairait tous les blocages tant
    que le transcript manque, contre l'objectif « rien ne reste bloqué sans que le chef le sache » ;
    le prix est un réveil possible pendant un long tour, que le chef relit et marque traité. Le
    serveur journalise une fois l'entrée dans ce repli et une fois la sortie.
  - **Où est le transcript** *(retouche du troisième tour de relecture)* : l'adaptateur des
    transcripts le cherche sous `projectsDir/*/<uuid>.jsonl` avec l'UUID complet de la session du
    chef (`findTranscript`, `internal/adapters/transcripts/find.go`), jamais à partir de son cwd.
    Rien ne rend aujourd'hui la dernière entrée qui compte : le plan ajoute à cet adaptateur une
    lecture qui la trouve, derrière un port du domaine qui ne rend que des valeurs simples (au repos
    ou non, l'heure, une erreur).
  - **Ce que coûte la lecture** *(retouche du troisième tour de relecture)* : toutes les 10 s, sans
    relire le fichier entier. `findTranscript` fait un `stat` par dossier de projet (252 le 08/12) :
    le chemin se garde en cache par session, et ne se cherche de nouveau que si le fichier
    disparaît. Une lecture est sautée quand la taille et l'heure de modification du fichier n'ont
    pas changé (le résultat précédent tient). Sinon, seule la queue se lit, par blocs depuis la fin,
    jusqu'à la dernière entrée qui compte complète : le transcript du chef faisait 3,2 Mo le 08/12,
    et une seule ligne allait jusqu'à 1,3 Mo sur les 60 transcripts mesurés, d'où une lecture sans
    taille de ligne bornée à 64 Kio (`bufio.Scanner` par défaut) et un plafond (quelques Mo), au-delà
    duquel le transcript est tenu pour illisible. Une dernière ligne incomplète, en cours
    d'écriture, est ignorée.

  **La mesure** (08/12, 9 h 18 à 9 h 35, Paris) : `claude agents --json --all` a montré le chef
  `busy` sur les 120 relevés (toutes les 6 puis 10 s, pendant 17 minutes, dont des moments où il
  ne répondait à personne). Pour départager un long tour et une session tenue `busy` par sa tâche
  de fond, la session `reveil-chef` s'est mesurée elle-même, tour fini, une tâche de fond en
  cours : `busy` pendant toute la minute (12 relevés, 9 h 35). Claude Code tient donc pour `busy`
  une session dont une tâche de fond tourne, et le chef garde `wait board` en fond en
  permanence : avec `claude agents`, il ne serait jamais au repos et rien ne serait jamais dû.
  Le `status` reste bon pour les workers, qui n'ont pas d'attente de fond permanente.

  L'heure de repos et le battement (ci-dessous) ne posent pas `PageWriteAt` : ce ne sont pas des
  écritures de la page ;
- **quel chef** *(retouche de la deuxième relecture de la PR)* : la règle de la page
  (`joinSessions`), que le domaine de `chef-etat-session-serveur` porte (PR #223), et non
  `chefSessionId` seul : la session de `chefSessionId` si elle est
  vivante, sinon la session vivante nommée `chef`, sinon `chefSessionId`. Après une relève, le
  serveur suit donc le nouveau chef dès qu'il tourne, au lieu de l'ancienne session arrêtée. Quand
  la session suivie change, l'heure de repos de l'ancien chef est effacée, le chemin de son
  transcript oublié, et l'état du nouveau chef se lit dans son propre transcript, ou selon le repli
  ci-dessus s'il n'en a pas encore. Aucun chef vivant : le délai se compte depuis `StartedAt`
  seul (§ 3) ;
- elle calcule les blocages (fonction du domaine) et les **synchronise** avec la base (§ 2) ;
- **vue inconnue** (`claude agents` en échec) : les règles 1 et 3 ne sont pas jugées ; aucun de
  leurs épisodes ne s'ouvre ni ne se ferme, mais ceux qui sont ouverts reçoivent `UnseenAt` s'il
  est vide, ce qui les retire des épisodes dus (§ 3) : le chef n'est pas réveillé sur un état que
  personne n'a pu vérifier *(retouche du troisième tour de relecture : laissés « vus », ils
  devenaient dus sur une vue périmée)*. Le délai de fermeture ne court pas tant que la vue est
  inconnue : à la première vérification qui la retrouve, un épisode revu efface son `UnseenAt`,
  et un épisode qui n'est pas revu reçoit l'heure de cette vérification, d'où ses 30 s repartent
  (§ 2). De même pour la règle 2 sur une PR d'état inconnu. Un échec répété est journalisé une
  fois, comme les contradictions.

Le serveur n'écrit que les blocages : il ne déplace aucune carte, n'ouvre aucun point (choix 1A du
plan backlog : la forge ne déplace jamais une carte, et la même règle vaut ici).

**Un battement de la vérification** *(retouche de la relecture de la PR)* : une boucle arrêtée ou
un `claude agents` en échec répété ne doit pas se taire. La boucle écrit dans la ligne `chef`
l'heure de sa dernière vérification réussie, dans un champ à elle (par exemple
`BlockersCheckedAt`) et non dans `CheckedAt`, qui dans `ChefMeta` date la dernière passe du chef
*(retouche du troisième tour de relecture)*, au plus une fois par minute (pour ne pas réveiller la
page et `wait board` toutes les 10 s). Au-delà de 3 minutes sans battement, la page dit « la
vérification des blocages ne tourne plus depuis 9 h 31 », et ses lignes de blocage le disent
périmées ; le chef le lit à chaque passe (`get chef --json`) et le dit dans son mot. Les épisodes
d'un serveur arrêté restent ouverts tels quels ; la vérification suivante les ferme ou les garde.

### 2. Les épisodes de blocage

Une nouvelle collection du tableau, `Blocker` *(choix de la session : à part du journal des gestes,
qui est le journal de Gabriel ; le plan peut les fondre s'il le juge plus simple, sans changer ce
que voit le chef ni la page)*.

| Champ | Règle |
|---|---|
| `ID` | entier croissant, posé par la base |
| `Rule` | `unattended` (1), `prs-closed` (2), `session-waiting` (3), `point-untriaged` (4) |
| `Subject` | la carte (1, 2), la session (3) ou le point (4) |
| `Item` | la carte concernée quand il y en a une (3 : la carte de la session ; 4 : la carte du point) ; vide sinon |
| `Situation` | ce qui rend la règle fausse, en mots courts, montré au chef et sur la page : « session arrêtée », « session en hold sans relecteur ni point », « toutes les PR fusionnées »… |
| `StartedAt` | la première vérification qui l'a vu |
| `UnseenAt` | posé par la première vérification qui ne voit plus le blocage, ou qui ne peut pas le juger (vue inconnue, § 1), effacé s'il revient ; vide tant qu'il est vu |
| `EndedAt` | posé quand le blocage n'a plus été vu pendant 30 s (trois vérifications) ; vide tant qu'il dure |
| `NotifiedAt` | posé par `wait board` quand elle le rend au chef ; vide tant qu'il n'a jamais été rendu |
| `HandledAt` | vide tant que le chef ne l'a pas traité |
| `Note` | ce que le chef en dit quand il le juge normal ; vide sinon |

**Un épisode** est identifié par sa règle, son sujet et sa situation. La synchronisation, dans une
transaction :

- un blocage calculé sans épisode ouvert de même règle, sujet et situation : un épisode s'ouvre ;
- un épisode ouvert que le calcul ne rend plus **depuis 30 s** : il se ferme (`EndedAt`). Revu
  dans ces 30 s, il continue *(retouche de la relecture de la PR : sinon un blocage traité qui
  disparaît le temps d'une vérification, une ligne réécrite, un `claude agents` qui hésite, se
  rouvrirait et réveillerait le chef une seconde fois)* ;
- **la situation change** (la session passe de `hold` à arrêtée) : l'épisode se ferme et un autre
  s'ouvre, même si le chef avait traité le premier. C'est ce que veut dire « rien ne le rappelle
  tant que la situation ne change pas » *(précision de la session)*. **Tant que le premier n'est
  pas traité, le nouveau reprend son `StartedAt`** *(retouche de la relecture de la PR : sinon une
  session en `hold` à 0 s, puis arrêtée à 40 s, aurait repoussé le réveil à 85 s, contre « l'arrêt
  n'y change rien » et la minute)* ; le premier, fermé sans avoir été rendu, ne l'est jamais.

Un épisode fermé avant que le chef l'ait traité n'est jamais rendu (le blocage s'est résolu seul,
par exemple la session a envoyé son message et le chef a lancé le relecteur).

**Écritures** : la synchronisation n'écrit dans la base que ce qui change (un épisode ouvert, plus
vu, revu ou fermé), et ne pose pas `PageWriteAt` : ce n'est pas une écriture de la page, elle ne
repousse pas le calme des gestes.

**Pas de « vu pour la dernière fois »** *(retouche de la deuxième relecture de la PR)* : une heure
de dernière vue changerait à chaque vérification, et l'écrire toutes les 10 s réveillerait la
page et `wait board` pour rien ; la garder en mémoire la perdrait au redémarrage. `UnseenAt` dit la
même chose en n'écrivant qu'au changement, et survit à un redémarrage : la première vérification
d'un serveur relancé (dès son démarrage) le pose ou le laisse vide.

**Purge** : les épisodes fermés depuis plus de 30 jours disparaissent avec la purge existante.

### 3. Le réveil : `wait board`

- **Un épisode est dû** quand il est ouvert, non traité, **vu à la dernière vérification**
  (`UnseenAt` vide), que **le chef est au repos**, et que **45 s** ont passé depuis le plus tardif
  de son `StartedAt` et du passage du chef au repos (§ 1). *(Retouche de la deuxième relecture
  de la PR : sans « vu à la dernière vérification », un blocage résolu pendant les 30 s avant
  fermeture réveillait quand même le chef, par exemple une session en `hold` à 0 s, le relecteur
  lancé à 40 s, l'épisode dû à 45 s et fermé à 70 s.)*
  Pour la règle 2, le délai est nul : une PR fusionnée n'est pas un état de transition.
  *(Retouche de la relecture de la PR : la première version comptait le délai depuis le
  redémarrage de `wait board`, or `wait board` tourne en fond pendant les tours du chef et ne
  repart qu'à la fin d'un tour où elle s'est arrêtée. Le chef qui lance un relecteur sur le
  message de la session y passe souvent plus de 45 s : il aurait été réveillé, à chaque PR, pour
  ce qu'il était en train de régler.)*
- **Pourquoi le repos du chef** : pendant son tour, le chef règle ce que les sessions lui envoient,
  souvent sans écrire au tableau (il relaie un verdict par `SendMessage`, et la session ne remet sa
  ligne en `run` que quelques secondes plus tard). Tant qu'il travaille, rien n'est dû ; une fois
  au repos, les 45 s laissent aux effets de son tour le temps de se voir. Un blocage encore là
  après est un vrai blocage. Un chef qui travaille sans relâche repousse les blocages : il est
  occupé de toute façon, et le premier repos les rend.
- **Un tour très court** *(signalé par la deuxième relecture de la PR)* : un tour du chef de moins
  de 10 s peut tomber entre deux vérifications : la vérification suivante voit le chef encore au
  repos, mais à une heure plus tardive, et l'écrit (§ 1). L'heure est celle du transcript, et non
  celle de la vérification qui l'a vue ; un tour court qui a réglé un blocage repousse donc quand
  même le délai.
- **Ce que garantit la minute** *(retouches des relectures de la PR)* : un chef au repos qui écoute
  est réveillé **environ une minute** après que le blocage est devenu vrai. Pour les règles 1 et 3 :
  12 s de détection (vérification toutes les 10 s, vue de `claude agents` en cache 2 s), 45 s de
  délai, 2 s de sonde de la base de `wait board`, soit 59 s ; pour la règle 4, 57 s. Pour la
  règle 2, une fusion faite hors du chef (Gabriel sur GitHub) se voit au plus 45 s après (cache de
  la forge), plus 10 s de vérification et 2 s de sonde, sans délai : 57 s. Un blocage né pendant un
  tour du chef est rendu au plus une minute après la fin de ce tour. Le délai de 45 s est
  réglable (option du serveur), pour les essais.
- **Le calme de la page ne retient pas un blocage** *(choix de la session)* : les gestes attendent
  15 s de calme après la dernière écriture de Gabriel, sans borne haute ; un blocage, lui, doit
  sortir en une minute. Quand un épisode est dû, `wait board` sort et rend les épisodes dus, les
  réponses et les gestes **dont le calme est passé** ; ceux qui sont encore dans leur calme
  attendent le réveil suivant.
- **Regroupement** : tout ce qui est dû au même moment sort en un seul réveil.
- **Le chef au travail n'est pas réveillé par un blocage** : rien n'est dû tant qu'il travaille.
  Un blocage qu'il règle pendant son tour se ferme dans les 45 s qui suivent son passage au repos ;
  un blocage encore ouvert après ce délai fait sortir `wait board`. Chef arrêté ou absent de la
  vue : le délai se compte depuis `StartedAt` seul, et un nouveau chef reçoit les épisodes dus dès
  qu'il lance `wait board`.
- **Un battement à elle** : avec `--blockers`, `wait board` écrit aussi son propre battement (comme
  `GesturesListeningAt`), qui dit à la page que le chef écoute les blocages, et non seulement les
  gestes.
- JSON : à côté des réponses et des gestes, `blockers` (`id`, `rule`, `subject`, `item` et son titre,
  `situation`, `startedAt`). `wait board` pose `NotifiedAt` sur chaque épisode qu'elle rend ; un
  épisode rendu mais non traité (un chef arrêté en plein tour) est rendu de nouveau tant qu'il est
  dû.
- **Le traitement en cours** (`HandlingAt` et ses repères) compte aussi les épisodes rendus
  (`NotifiedAt` posé, `HandledAt` vide) : la
  page dit « le chef s'en occupe », et il s'efface quand plus aucun épisode rendu n'est à traiter,
  comme pour les gestes.
- **Transition** *(choix de la session)* : `wait board` ne rend les blocages qu'avec une option
  (`--blockers`), que le nouveau `chef.md` passe. Sans elle, un chef sur l'ancien `chef.md` ne
  marquerait jamais les épisodes traités, et serait réveillé en boucle. L'option disparaît (les
  blocages rendus par défaut) une fois `chef.md` passé.

**Marquer** : `chef-board blocker done <id>… --as chef` pose `HandledAt` sur les épisodes nommés,
ceux que `wait board` a rendus *(retouche du troisième tour de relecture : un `--upto <id>`
marquait aussi les épisodes d'`ID` plus petit jamais rendus, un épisode pas encore dû ou un
épisode revenu après un `UnseenAt`, que le chef n'aurait jamais vus)* ; un `ID` déjà traité ou
fermé est ignoré ; `chef-board blocker note <id> --text … --as chef` dit pourquoi un épisode
est normal (et le marque traité). Réservés au chef. `chef-board list blockers [--open] [--json]`
liste les épisodes, pour la passe, le débogage et un nouveau chef. *(Formes de commande à fixer au
plan.)*

### 4. Ce que fait le chef au réveil (`chef.md`, changement proposé)

Changement de `~/.claude/agents/chef.md` (source chezmoi), dans une PR dotfiles que Gabriel
fusionne. Dans la section « Page wake-ups », qui devient « Wake-ups » :

- `wait board --blockers` partout où le chef lance `wait board`.
- Au réveil, après les réponses et les gestes (eux d'abord : la pause décide du reste), les
  épisodes, chacun relu dans l'état en cours (`get items`, `list sessions`, `claude agents --json
  --all`) :
  - **règle 1** : la session attend une relecture, la lancer ; elle est arrêtée ou finie sans
    rapport, la relancer ou réassigner la carte comme `chef.md` le décrit déjà (« A session stopped
    with its work handed back… ») ; elle attend Gabriel sans point, ouvrir le point pour elle ; elle
    attend légitimement, `blocker note` ;
  - **règle 2** : comme les contradictions aujourd'hui (passer « À tester », ou demander à la
    session) ;
  - **règle 3** : ouvrir le point pour la session (« Your cases ») ;
  - **règle 4** : vérifier la forme du point, lui donner sa priorité ;
  - en **pause complète**, ne lancer ni relancer aucune session : noter le blocage dans la liste de
    `## Passation` des choses retenues, comme les renvois, et le marquer traité ;
  - puis `blocker done <les id rendus> --as chef`.
- Le tour se termine sans texte dans le chat (règle du flux du chef).
- **La passe de 30 minutes** lit aussi `list blockers --open` : les épisodes non traités sont traités
  comme au réveil ; les épisodes traités **sans note** mais encore ouverts depuis plus d'une passe
  sont revus (une relance qui a échoué). Un épisode noté normal n'est pas revu à chaque passe : il
  l'a été, et un changement de situation en rouvre un autre.

### 5. La page

Sur une carte qui porte un épisode ouvert (règle 1 ou 2, ou 3 et 4 quand le sujet a une carte), une
ligne, au premier cas qui s'applique :

| Cas | Texte |
|---|---|
| traité avec une note | « vu par le chef à 9 h 33 : <note> » |
| traité | « chef prévenu à 9 h 32 : <situation> » |
| la vérification des blocages ne tourne plus (battement de plus de 3 minutes) | « <situation>, vu à 9 h 31 : la vérification ne tourne plus » |
| aucun chef ne tourne (alerte « le chef n'écoute pas ») | « <situation> : aucun chef pour le voir » |
| le chef tourne mais n'écoute pas les blocages (pas de battement de `wait board --blockers`, ni de traitement en cours) | « <situation> : le chef le verra à sa passe (h13, h43) » |
| rendu (`NotifiedAt`), non traité | « <situation> : le chef s'en occupe » |
| pas encore dû ou pas encore rendu | « <situation> depuis 9 h 31 : le chef sera prévenu » |

Elle remplace, sur la carte, la contradiction de même sens (« session arrêtée », « PR fusionnée »,
« fusionnée, à passer À tester », « PR fermée sans fusion ») pour ne pas la dire deux fois ;
« travaillée par » reste. « Relue par » n'existe plus : les pastilles de session (#220, #221) la
remplacent.

Un épisode sans carte (règle 3 d'une session sans carte, règle 4 d'un point hors carte) se montre
sur la ligne de la session ou dans le bloc « Hors carte », avec le même texte.

**Un épisode en retard** : dû (délai compté comme au § 3), pas rendu, alors que le chef écoute,
passe en alerte au bout de 5 minutes, comme un geste (§ 4 de la conception des gestes).

Le JSON du tableau porte les épisodes ouverts et ceux fermés depuis moins d'une heure.

## Observabilité

- Le serveur journalise chaque épisode ouvert et fermé (règle, sujet, situation, durée), le passage
  du chef au travail et au repos, et une seule fois un échec répété de sa vérification ; son
  battement dit à la page que la vérification tourne.
- `wait board` journalise sa sortie avec le nombre d'épisodes et l'âge du plus ancien.
- `chef-board list blockers --json` montre l'historique : quand chaque blocage a commencé, quand le
  chef l'a pris, ce qu'il en a dit, quand il a fini.
- La page montre chaque blocage ouvert, son âge et ce qu'en a fait le chef.

## Découpage proposé pour le plan

Chaque tâche est livrable seule, dans cet ordre :

1. **Domaine, base et CLI** : la fonction des blocages (sur l'état des sessions de
   `chef-etat-session-serveur`) et ses tests, la collection `Blocker` et sa migration, la synchronisation
   des épisodes (30 s avant fermeture, `StartedAt` repris), `wait board --blockers` (épisodes dus,
   `NotifiedAt`, calme propre aux gestes, traitement en cours), `blocker done`, `blocker note`, `list blockers`, la purge.
2. **Serveur** : la boucle de vérification, toutes les 10 s et sur changement du tableau, même
   sans page ouverte ; le suivi du chef au travail ou au repos (lecture de la queue de son
   transcript dans l'adaptateur des transcripts, et son repli) ; le battement ; le cache de la
   forge à 45 s.
3. **Page** : la ligne de blocage sur les cartes, la ligne de session et « Hors carte », l'alerte des
   5 minutes.
4. **`chef.md`** (PR dotfiles fusionnée par Gabriel) : `wait board --blockers`, le traitement des
   épisodes au réveil et à la passe. Elle ne fusionne qu'une fois les tâches 1 et 2 déployées.
5. **Retrait de l'option `--blockers`**, une fois le chef passé.

La page (tâche 3) se déploie avec `chef.md` ou après : avant, aucun épisode n'est jamais marqué
traité et la page dirait « le chef sera prévenu » pour rien.

**Les pastilles de session et l'état des sessions d'abord** : la construction part de `main` après
la fusion de la PR des pastilles (#221), qui retire `ReviewedBy` de `contradictions.go`, et après
la construction du domaine de `chef-etat-session-serveur`, dont la tâche 1 appelle l'état des
sessions.

## Mesure du succès

Une semaine après la PR dotfiles :

- aucune carte en cours restée plus de 5 minutes sans personne qui agit sans que le chef ait été
  prévenu, alors qu'il écoutait (`list blockers --json` : `HandledAt` moins `StartedAt`) ;
- le nombre d'épisodes par jour et la part de ceux que le chef juge normaux (`Note`) : beaucoup de
  « normal » sur une même règle dit qu'elle est à affiner.

## Laissé au plan et à la construction

- Les noms exacts des champs, commandes, options et types, la migration de schéma.
- La forme exacte du JSON de `wait board` et du tableau.
- Les textes exacts des situations.
- Fondre ou non les épisodes dans le journal des gestes (§ 2).
- Qui, dans le domaine, a le droit d'écrire les épisodes (un acteur « serveur », ou une méthode
  propre au serveur).
- Si l'export et l'import du tableau emportent les épisodes (recommandation : oui).
- La mise en forme de la page, dans le style existant.

## Décisions et choix

- **Décisions de Gabriel (08/12)** : le chef est réveillé quand un état reste bloqué, pas à chaque
  événement des sessions (« réveil sur blocage: B ») ; les 4 règles (« ok pour ces règles, je ne
  sais pas s'il en manque on verra à l'usage ») ; au plus une minute (« 5min ça parait long. 1min
  max ») ; le serveur vérifie et note les blocages dans la base (« A ») ; le document, avec les choix
  de la session ci-dessous (« ok »).
- **Choix de la session, à corriger si besoin** :
  - 45 s de blocage avant le réveil, vérification toutes les 10 s, pour tenir la minute ;
  - rien n'est dû pendant que le chef travaille, et le délai se compte aussi depuis son passage au
    repos, contre le réveil sur ce qu'il vient de régler (relecture de la PR, à la place du délai
    qui repartait au démarrage de `wait board`) ;
  - pas de délai pour la règle 2, et le cache de la forge ramené à 45 s (relecture de la PR) ;
  - un point ouvert par la session assignée vaut un point rattaché à la carte (relecture du
    constructeur) ;
  - l'état d'une session pris de la page, calculé une seule fois par le domaine de
    `chef-etat-session-serveur`, construit avant les blocages (relecture de la PR, ordre confirmé
    par le chef) ; seul écart : au repos avec une ligne `run`, c'est un blocage ;
  - le relecteur en cours défini comme les pastilles ; une carte en cours sans session assignée
    est un blocage (relecture de la PR) ;
  - pas d'exemption pour une session qui attend une ressource : le tableau ne le sait pas
    (relecture de la PR) ;
  - un épisode fermé seulement après 30 s sans être vu ; un nouvel épisode du même blocage reprend
    le `StartedAt` du précédent non traité (relecture de la PR) ;
  - un battement de la vérification, au plus une fois par minute, et un battement propre à
    `wait board --blockers` (relecture de la PR) ;
  - un épisode noté normal n'est pas revu à chaque passe (relecture de la PR) ;
  - les épisodes marqués traités par leurs `ID`, ceux que `wait board` a rendus (`NotifiedAt`), et
    non par plage (troisième relecture de la PR) ;
  - un épisode n'est dû que s'il a été vu à la dernière vérification (`UnseenAt`) (deuxième
    relecture de la PR) ; en vue inconnue, ses épisodes reçoivent `UnseenAt` et ne sont donc pas
    dus (troisième relecture de la PR) ;
  - le repos du chef lu dans son transcript, et non dans `claude agents`, qui le montre toujours
    `busy` à cause de `wait board` en fond (mesure du 08/12) ; la fin d'un tour reconnue aux
    seules entrées `user`, `assistant` et `system/turn_duration`, une interruption comptant comme
    une fin de tour (troisième relecture de la PR) ;
  - un chef interrompu ou arrêté par une erreur (limite d'usage) est réveillable ; un chef qui
    attend une permission reste au travail (troisième relecture de la PR) ;
  - la sortie d'une commande locale ignorée ; un autre `user` resté sans réponse après une fin de
    tour ne tient le chef au travail que 30 s (revérification du chef) ;
  - le chef suivi selon la règle de la page, et l'heure de repos effacée quand il change
    (deuxième relecture de la PR) ;
  - un transcript du chef introuvable ou illisible le tient au repos depuis la dernière
    modification du fichier, ou depuis le début de sa session (troisième relecture de la PR) ;
  - le chemin du transcript gardé en cache, la queue seule relue, et rien quand le fichier n'a pas
    changé (troisième relecture de la PR) ;
  - la règle 1 suspendue pendant la pause complète (relecture du constructeur) ;
  - une carte en cours avec une attente reste soumise à la règle 1 (relecture du constructeur) ;
  - un épisode par règle, sujet et situation ; une situation qui change rouvre un épisode ;
  - le calme de la page ne retient pas un blocage ; seuls les gestes dans leur calme attendent ;
  - une collection à part du journal des gestes ;
  - une boucle du serveur à part de celle des contradictions, qui tourne sans page ouverte ;
  - l'option `--blockers` pendant la transition ;
  - en pause complète, un blocage est noté et retenu, pas traité ;
  - la ligne de blocage remplace sur la carte la contradiction de même sens ;
  - les faux blocages connus (tâche de fond, attente légitime) laissés au jugement du chef.
