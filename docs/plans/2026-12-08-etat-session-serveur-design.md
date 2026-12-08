# L'état d'une session calculé une seule fois, par le serveur (conception)

État : conception du 08/12 (session `etat-session`, carte `chef-etat-session-serveur`). Gabriel a
choisi la voie A (point `etat-session-approche`). L'ordre avec la conception des blocages
(`2026-12-08-reveil-blocages-design.md`, PR #222) a été convenu avec la session `reveil-chef` et
confirmé par le chef. Un relecteur l'a lu comme s'il devait en faire le plan ; ses deux questions
sont tranchées par la session et marquées comme telles. La relecture de la PR a demandé des
retouches, marquées elles aussi. **Document approuvé par Gabriel le 08/12** (point
`etat-session-validation`, « Ok »). Ce document ne contient pas d'implémentation : le plan viendra ensuite.

## Intention

La carte, validée par Gabriel : « Aujourd'hui la page calcule l'état d'une session (stateOf,
app.js) ; la conception des blocages en ajoute une copie Go, gardée identique par une table de cas
commune. Que la page lise l'état calculé par le serveur n'en laisserait qu'un. »

Le but est de n'avoir qu'**une seule définition** de l'état d'une session, utilisée par la page,
par les contradictions et par les blocages. Deux copies finissent par diverger, et la page
afficherait alors autre chose que ce sur quoi le chef est réveillé. La vision le refuse : « une
page qui ment ».

## Aujourd'hui

L'état d'une session (arrêtée, finie, bloquée, t'attend, travaille, attend, au repos) se calcule à
trois endroits.

| Où | Ce qu'il fait | Qui s'en sert |
|---|---|---|
| `stateOf` (`app.js`) | l'état complet, à partir d'une session de `claude agents` et de sa ligne du tableau | la puce de chaque session, les compteurs, le rail, l'ordre des cartes, `reviewersOf` (les pastilles), la clé de redessin du kanban |
| `sessionEnded` (`internal/domain/board/contradictions.go`) | une version partielle (« arrêtée ou finie ») | les contradictions « session arrêtée » et « travaillée par » |
| copie Go de `stateOf` (conception des blocages, pas encore construite) | l'état complet, gardé identique à la page par une table de cas commune | les règles 1 et 3 des blocages |

**L'état dépend du rattachement.** `stateOf(session, ligne)` prend une session et la ligne qui lui
est rattachée. Ce rattachement, `joinSessions` (`app.js`), est une association globale. Chaque
session ne sert qu'une fois. Les lignes se rattachent d'abord par id exact, puis par début d'UUID
pour les sessions sans id court, puis par nom, sur une session vivante d'abord. Il désigne aussi la
session du chef et range les cartes en chef, vivantes et terminées. Côté serveur, `findSession`
fait une recherche par id ligne par ligne : sur les cas limites (deux lignes qui visent la même
session, un nom repris par une passation), elle ne donne pas toujours la même association que la
page.

Pour qu'il n'y ait plus qu'un seul calcul, il faut donc déplacer **le rattachement et l'état**. Si
le serveur calculait l'état et que la page gardait son rattachement, les deux pourraient associer
une même ligne à deux sessions différentes.

**Ce que reçoit la page** : `/api/sessions` (relue toutes les 3 s) donne la vue brute de
`claude agents`, et le flux `/api/board/stream` donne le tableau, lignes de session comprises. La
page joint les deux à chaque rendu (`renderList`).

## Objectifs

- **Un seul calcul** du rattachement ligne ↔ session et de l'état d'une session, en Go, dans le
  domaine. La page, les contradictions et les blocages le lisent.
- **Rien ne change à l'écran** : mêmes états, mêmes cartes, même rangement, mêmes pastilles. Une
  ligne réécrite se voit presque aussi vite qu'aujourd'hui : après un appel au serveur, et une
  seconde de plus au pire pendant une rafale d'écritures (§ 4). Les écarts, tous rares, sont
  listés au § 4, « Ce qui change à l'écran ».
- **La construction des blocages part de là** : leur tâche 1 n'a plus de copie Go ni de table de
  cas commune à écrire.

## Non-objectifs

- **Changer la définition de l'état** : les règles de `stateOf` passent telles quelles en Go. Le
  seul écart des blocages (« au repos avec une ligne `run` ») reste dans les blocages, qui lisent
  pour cela le `status` brut du processus.
- **Pousser les sessions dans le flux du tableau** (voie B, écartée) : la relecture toutes les 3 s
  reste.
- **Ce que la page lit directement dans la vue brute pour d'autres usages** : le bouton du
  terminal, les sous-agents, le chef de la relève (`liveChef`, par `-chef-name`), et, dans le
  bandeau de pause, `status` et `waitingFor` de chaque session. Aucun d'eux ne calcule l'état
  d'une session. En revanche, l'équipe du bandeau de pause (`pauseTeam`) et les compteurs
  (`renderFigs`) partent du rattachement : ils lisent désormais les entrées reçues du serveur (§ 4).
- **Les libellés** (« t'attend », « travaille »…) : ils restent dans la page, qui reçoit la clé de
  l'état. C'est de la présentation.

## Anti-objectifs

- **Une page plus lente à refléter le tableau** : une ligne réécrite par une session doit changer
  sa carte sans attendre les 3 s de la relecture.
- **Une page qui perd ses sessions quand `claude agents` échoue** : aujourd'hui, la page garde la
  dernière liste connue et l'affiche avec un message d'erreur. Elle doit continuer à le faire.
- **Deux définitions qui survivent « le temps de la transition »** : la page ne garde ni
  `stateOf` ni `joinSessions` une fois la carte finie.

## Approches

Le choix posé à Gabriel portait sur la voie par laquelle la page reçoit l'état.

| | Approche | Pour | Contre |
|---|---|---|---|
| **A** (choisie) | `/api/sessions` rend les sessions déjà rattachées à leur ligne, avec leur état ; la page relit cette liste à chaque changement du tableau | le plus petit changement de la page ; un seul code ; rien ne change à l'écran | la page fait une lecture de plus à chaque changement du tableau (une exécution de `claude agents` en cache, 35 ms mesurées le 08/12) |
| B | le serveur pousse les sessions rattachées dans le flux du tableau, à la place de la relecture toutes les 3 s | une seule voie pour tout ce que montre la page | plus gros chantier : la liste des sous-agents et le bouton du terminal changent aussi de voie, et une boucle du serveur lit `claude agents` toutes les 3 s tant qu'une page est ouverte |
| C | le serveur ajoute l'état à chaque ligne et à chaque session, la page garde son rattachement | le plus petit chantier | deux rattachements, qui peuvent se contredire : contraire au but de la carte |

**Gabriel a choisi A** le 08/12 (point `etat-session-approche`). B pourra venir plus tard si la
relecture toutes les 3 s gêne.

## Conception

### 1. Le domaine : le rattachement et l'état

Une fonction du paquet `board`, à côté de `Contradictions`, reprend `joinSessions` et `stateOf`
sans rien changer à leurs règles. Elle prend l'instantané du tableau (lignes de session, méta du
chef) et la vue des sessions (`SessionView`, avec `Known`), et rend **la liste des sessions
rattachées** (le nom est laissé au plan ; on l'appelle ici « le rattachement »).

Chaque entrée porte :

| Champ | Contenu |
|---|---|
| la session | la session de `claude agents`, ou rien pour une ligne sans session |
| la ligne | la ligne du tableau, ou rien pour une session sans ligne |
| l'état | `stopped`, `done`, `blocked`, `you`, `run`, `hold` ou `idle`, selon les règles de `stateOf` |
| ce que dit la ligne | l'état de la ligne quand il contredit l'état calculé (`lineSays` d'aujourd'hui), vide sinon ; une ligne `done` sur une session arrêtée n'est pas une contradiction |
| le groupe | chef, vivante ou terminée, selon les règles de `joinSessions` |

Elle rend aussi `Known`, repris de la vue. Avec `Known` faux, l'absence d'une session ne prouve
rien : une ligne dont l'id est absent de la vue n'est pas « arrêtée » (`viewKnown` d'aujourd'hui).

**L'ordre fait partie des règles** *(retouche de la relecture de la PR)* : `joinSessions` est
glouton, chaque ligne prend la première session libre qui lui convient, et la session du chef est
la première qui répond à la règle. Avec deux sessions de même nom, un autre ordre de la vue donne
un autre rattachement. Le domaine trie donc la vue lui-même (`sessions.Sort`, l'ordre que reçoit la
page aujourd'hui) avant de rattacher, quel que soit l'appelant, et rend les entrées dans cet
ordre. Les contradictions, qui ne triaient pas, suivent désormais le même ordre.

**Les règles de `joinSessions` reprises telles quelles**, à couvrir chacune par un test
*(retouche de la relecture de la PR)* :

- les lignes se rattachent d'abord par id exact (id court ou UUID) ; puis, pour celles qui restent
  et dont l'id fait 8 caractères, par début d'UUID parmi les sessions **sans** id court ; puis par
  nom, sur une session vivante d'abord. Une ligne **sans id** se rattache par nom à n'importe
  quelle session, même une qui a un id court. Une ligne **avec un id** qui ne correspond à rien ne
  se rattache par nom qu'à une session sans id court, jamais à une session qui en a un
  *(correction de la revérification de la PR : `byName` dans `app.js`)* ;
- une entrée de session va dans les vivantes si sa session tourne et que son état n'est ni
  « finie » ni « arrêtée », sinon dans les terminées ; une ligne sans session va dans les
  terminées si son état est « finie » ou « arrêtée », sinon dans les vivantes ;
- la session du chef sort des deux groupes.

**La session du chef**, comme dans la page aujourd'hui *(demande du chef : la revérification de la
PR #222 a relevé que le serveur ne prend que `chefSessionId`)* : la session de `chefSessionId` si
elle est vivante, sinon la session vivante nommée `chef`, sinon la session de `chefSessionId` même
arrêtée. Un `chefSessionId` périmé ne l'emporte donc pas sur un chef vivant.

**Deux lectures par carte**, dont les blocages et la page ont besoin :

- **la session assignée** d'une carte : la première entrée, chef compris, qui **porte**
  l'`assigneeId`. Une entrée le porte quand sa ligne a cet id (`sessionId` de la ligne), quand sa
  session a cet id court, ou, pour une session sans id court (interactive), quand son UUID commence
  par cet id *(retouche de la relecture de la PR : `assigneeCard` ne regarde que la ligne et l'id
  court ; le début d'UUID évite qu'une session interactive vivante sans ligne rattachée passe pour
  absente)*. **Pas de repli par le nom de l'assignée** : la page n'en a pas, car une passation
  réutilise le nom *(retouche : la conception des blocages disait « par son id court, sinon par le
  nom de la ligne », elle sera corrigée)*. Le nom joue seulement dans le rattachement d'une ligne à
  sa session, ci-dessus ;
- **les relecteurs** d'une carte, selon la définition des pastilles
  (`2026-12-08-pastilles-sessions-design.md`, `reviewersOf` aujourd'hui) : parmi les entrées
  **vivantes** (le chef et les terminées n'en sont jamais, même avec une ligne `reviewer`), celles
  dont la ligne est de rôle `reviewer`, a pour `item` la carte, n'est pas `done`, et n'est pas
  l'assignée (ni son nom, ni son `assigneeId`). Un relecteur en sous-agent (ligne sans
  `sessionId`) suit sa ligne. Ils sont **triés par nom**.

**Le contrat avec les blocages** (convenu avec `reveil-chef`) : pour chaque ligne et chaque session,
l'état au sens de la page **et** le `status` brut du processus quand il est connu (la règle 1 exige
« travaille » et un processus `busy`) ; l'assignée et les relecteurs d'une carte ; une vue inconnue
qu'on peut reconnaître.

**Les tests** : les cas de `stateOf` et de `joinSessions` dans `page_test.mjs` passent un à un en
tests Go, en table, avant le code qui les fait passer. Ils sont le filet qui garantit que rien ne
change à l'écran.

### 2. Les contradictions

`sessionEnded` et `findSession` disparaissent. Les contradictions lisent le rattachement :

- **« session arrêtée »** : la session assignée de la carte est dans l'état « arrêtée » ou
  « finie », ou bien la carte a un `assigneeId` et aucune entrée du rattachement ne le porte, avec
  une vue connue (comme `sessionEnded` aujourd'hui, qui tient une session absente pour arrêtée) ;
- **« travaillée par »** : une ligne qui cite la carte, non `done`, qui n'est pas l'assignée, dont
  l'état n'est ni « arrêtée » ni « finie », et qui n'est pas un relecteur.

Le comportement est celui d'aujourd'hui, sauf dans les cas limites où `findSession` divergeait de
la page : les contradictions suivent désormais la page. Les tests existants de
`contradictions_test.go` restent verts ; un cas limite qui changerait de résultat est dit dans la
PR. Un changement est déjà connu, et il a son test *(relecture de la PR)* : une ligne sans
`sessionId`, rattachée par son nom à une session arrêtée, ne donne plus « travaillée par »
(aujourd'hui, seules les lignes qui ont un id sont vérifiées). La page montre déjà cette session
comme arrêtée.

### 3. Le serveur : `/api/sessions`

`/api/sessions` lit la vue de `claude agents` et l'instantané du tableau, calcule le rattachement,
et rend :

- **la vue brute**, comme aujourd'hui (`sessionId`, `shortId`, `live`, `terminal`, `subagents`…),
  pour ce que la page en lit ailleurs (terminal, sous-agents, relève, bouton du terminal d'un
  point) ;
- **le rattachement** : le chef, les vivantes, les terminées. Chaque entrée désigne sa session
  dans la vue brute (par `sessionId`) et sa ligne du tableau (par son nom), et porte son état et ce
  que dit sa ligne ;
- **par carte**, son assignée et ses relecteurs, qui désignent des entrées du rattachement : pour
  toutes les cartes du tableau sauf les abandonnées, et pas seulement celles en cours, car la page
  montre aujourd'hui la puce de l'assignée sur toutes ses cartes (une carte « à tester » garde la
  sienne pour un renvoi) *(choix de la session, après la relecture du constructeur)* ;
- **l'état de la vue** : connue ou non (`known`), l'erreur s'il y en a une, et, **seulement quand
  la vue est périmée**, l'heure de la dernière lecture réussie. Une heure présente dans chaque
  réponse changerait le texte de la réponse toutes les 2 s, et la page, qui compare ce texte,
  redessinerait la liste et relancerait `syncTerminal` à chaque fois *(retouche de la relecture
  de la PR)*.

La forme exacte du JSON est laissée au plan. Elle change d'un tableau à un objet : seule la page la
lit (vérifié le 08/12, aucun autre client).

**Quand `claude agents` échoue** *(choix de la session, pour garder le comportement d'aujourd'hui)* :
aujourd'hui, la page garde la dernière liste reçue, la joint aux lignes fraîches du tableau, et
affiche « Liste indisponible ». Le serveur fait désormais la même chose. Il garde en mémoire la
dernière vue réussie, calcule le rattachement avec elle et les lignes du moment, et rend
l'erreur à côté (réponse 200). La page continue d'afficher « Liste indisponible : … ». Avant toute
lecture réussie (serveur redémarré pendant une panne de `claude agents`), la vue est inconnue
(`known` faux) : le rattachement ne contient que les lignes du tableau, avec les états que la page
leur donne aujourd'hui avant sa première liste.

**La dernière vue réussie ne sert qu'à l'affichage** *(choix de la session, après la relecture du
constructeur)* : elle est gardée dans l'adaptateur HTTP, pour `/api/sessions` seulement, et non
dans le lister. Les contradictions, et plus tard les blocages, gardent leur comportement : sur un
échec de `claude agents`, la vue est inconnue et ils ne jugent pas ce qui en dépend. Sinon, ils
jugeraient sans bruit sur des états vieux de plusieurs minutes (un chef réveillé sur un
« travaille » périmé). C'est déjà l'écart d'aujourd'hui entre la page et les contradictions
pendant une panne. La page ne ment pas pour autant : elle dit que la liste est indisponible. Le
domaine n'a donc que deux cas, vue connue ou inconnue, sans cas « périmée ».

**Le tableau illisible** : si la lecture de l'instantané échoue, `/api/sessions` répond en erreur
(502, avec son message) et la page garde la dernière réponse, comme pour un échec de `claude agents`
aujourd'hui.

### 4. La page

- `stateOf`, `joinSessions`, `lineStateOf`, `assigneeCard` et le calcul de `reviewersOf`
  disparaissent. `renderList` lit le rattachement reçu, et la page n'y ajoute que la
  présentation : libellé de l'état, dépôt et worktree, texte « now » (le mot du chef pour la carte
  du chef), lien de PR.
- **`loaded` garde son sens** *(retouche de la relecture de la PR)* : il ne passe à vrai qu'avec
  une réponse dont la vue est connue (`known` vrai, vue périmée comprise), comme aujourd'hui après
  une liste réussie. Il commande toujours « Sessions (N) », le message « aucune session », les
  compteurs du bandeau, le bandeau de pause et `syncTerminal`. **Une réponse `known` faux ne
  remplace pas une réponse connue** déjà reçue : la page garde sa liste et affiche l'erreur. Ainsi,
  un serveur redémarré pendant une panne de `claude agents` ne remplace pas la bonne liste d'un
  onglet ouvert par les seules lignes du tableau. Une réponse `known` faux n'est affichée que si la
  page n'a encore rien de connu, et elle laisse `loaded` à faux.
- **À chaque changement du tableau** (événement `board` dont la clé change), la page relit
  `/api/sessions` sans attendre les 3 s : **tout de suite si la dernière lecture date de plus d'une
  seconde, sinon à la fin de cette seconde** *(retouche de la relecture de la PR, pour le coût)*.
  Une seule lecture à la fois : les changements qui arrivent pendant une lecture, ou moins d'une
  seconde après la précédente, se regroupent en une seule lecture, pas en une deuxième boucle.
  Entre l'événement et la réponse, la page montre le tableau neuf avec le rattachement précédent,
  clé de redessin comprise : la durée d'un appel (quelques dizaines de millisecondes) dans le cas
  courant, une seconde de plus au pire pendant une rafale d'écritures. Aujourd'hui, une ligne
  réécrite change sa carte dès l'événement.
- **Le coût** : un appel à `/api/sessions` lit `claude agents` (36 ms mesurées, en cache 2 s), lit
  l'instantané du tableau, et parcourt les dossiers de sous-agents de chaque session vivante
  (`runningSubagents`). Ce parcours touche environ 3 500 dossiers sur cette machine (251 projets,
  14 sessions), et il prend **15 ms**, mesurées le 08/12 en Python, disque en cache. Avec au plus
  une lecture de plus par seconde, le serveur fait au pire un appel par seconde au lieu d'un toutes
  les 3 s par onglet. Le plan rechronomètre un appel en Go ; s'il dépasse 100 ms, les sous-agents
  sortent de cette réponse.
- **Ce qui change à l'écran** *(relecture et revérification de la PR)* :
  - avant la première réponse (quelques dizaines de millisecondes) et quand `/api/sessions` échoue
    tout entier (tableau illisible) sans réponse antérieure, la colonne des sessions reste vide et
    les cartes du kanban n'ont ni puce d'assignée ni pastille de relecteur. Aujourd'hui, les
    lignes du tableau s'y montrent seules. Un `claude agents` en panne, lui, ne vide rien : le
    serveur répond quand même (ci-dessus) ;
  - le délai d'une ligne réécrite (ci-dessus) vaut pour tout ce qui part du rattachement : cartes
    de session, compteurs, pastilles, et l'équipe du bandeau de pause (« en pause »), qui suit avec
    le même retard ;
  - une carte dont l'assignée est une session interactive sans ligne rattachée, retrouvée par
    début d'UUID, gagne la puce de son assignée (§ 1) ;
  - « travaillée par » disparaît pour une ligne sans id rattachée par nom à une session arrêtée
    (§ 2).
- **Un onglet ouvert pendant le déploiement** reçoit le nouveau JSON avec l'ancien `app.js`. Il
  affiche « Liste indisponible : réponse inattendue » jusqu'à ce qu'on le recharge.
- La clé de redessin du kanban et celle de la liste lisent les mêmes champs qu'aujourd'hui,
  désormais reçus du serveur.

### 5. Ce qui ne change pas

- La relecture toutes les 3 s, et `/api/sessions` comme horloge des âges.
- Le flux du tableau et l'événement `contradictions`.
- Les états, leurs couleurs et leurs libellés.

## Observabilité

- `/api/sessions` journalise, une seule fois tant que la cause dure, qu'il sert une vue périmée
  (dernière vue réussie et son âge) ; l'échec de `claude agents` est déjà journalisé par le lister.
- Une réponse sur une vue périmée porte l'heure de cette vue : la page peut dire depuis quand la
  liste est périmée, comme elle le dit déjà par son message d'erreur.
- Pour comprendre l'état affiché d'une session, il suffit de lire une seule réponse :
  `curl /api/sessions` donne la session, sa ligne, son état et son groupe, au lieu de rejouer le
  calcul de la page à la main.

## Découpage proposé pour le plan

Chaque tâche est livrable seule, dans cet ordre :

1. **Domaine** : le rattachement et l'état en Go (session du chef, assignée, relecteurs, `status`
   brut, vue inconnue), les tests portés de `page_test.mjs`, les contradictions qui le lisent à la
   place de `sessionEnded` et `findSession`. Rien ne change à l'écran. **La construction des
   blocages peut partir de cette PR** sans attendre la suivante.
2. **Serveur et page** : `/api/sessions` qui rend le rattachement (dernière vue réussie en cas
   d'échec), la page qui le lit et relit la liste à chaque changement du tableau, le retrait de
   `stateOf` et de `joinSessions`. **La plus lourde des deux** *(relecture de la PR)* :
   `page_test.mjs` appelle `joinSessions` et `stateOf` à plus de 40 endroits, et toutes les
   fixtures du kanban (assignée, pastilles) doivent passer à une réponse de serveur toute faite.
   Le plan peut la couper en deux s'il le juge utile. Entrée de `CHANGELOG.md` : la page ne
   calcule plus l'état des sessions, sans changement visible.

## Mesure du succès

- `grep stateOf app.js` ne trouve plus rien, et `sessionEnded` n'existe plus.
- Les blocages, une fois construits, appellent la fonction du domaine sans copie ni table de cas
  commune.
- Sur la page, aucun état ne change par rapport à `main` avant la PR : vérifié à l'œil sur le
  serveur local, avec les sessions du moment, avant et après.

## Laissé au plan et à la construction

- Les noms des types et des fonctions, et la forme exacte du JSON de `/api/sessions`.
- Points relevés par la revérification de la PR, à trancher par le plan :
  - **une ligne `reviewer` rattachée à la session du chef** donnerait « travaillée par chef »,
    alors qu'elle est ignorée aujourd'hui (`contradictions.go`, une ligne de rôle `reviewer` n'est
    jamais une contradiction) : la garder ignorée, avec un test, ou assumer l'écart ;
  - **« un relecteur n'est pas l'assignée »** : préciser si l'exclusion compare le nom et
    l'`assigneeId` de la ligne (comme `reviewersOf` aujourd'hui) ou suit la règle « porter » du
    § 1 (début d'UUID compris) ;
  - **les chiffres** : 35 ms et 36 ms désignent la même mesure de `claude agents` ; les
    3 500 dossiers sont une borne haute (seules les sessions vivantes sont parcourues, environ 750
    dossiers aujourd'hui avec 3 sessions vivantes) ; le plafond d'une lecture par seconde vaut
    par onglet, et le plan dit si la relecture toutes les 3 s passe sous ce même plafond ; une
    heure dans chaque réponse changerait à chaque requête, et non toutes les 2 s ;
  - **entre l'événement et la réponse**, une ligne supprimée ou renommée reste désignée par une
    entrée, et une ligne neuve n'en a pas encore : la page doit tolérer les deux.
- Comment la page désigne une ligne (par son nom, unique dans le tableau, ou autrement).
- La façon de ne garder qu'une seule lecture de `/api/sessions` à la fois.

## Hors périmètre, vu en passant

- **Deux règles pour reconnaître le chef dans la page** : `joinSessions` cherche le nom `chef` en
  dur, alors que la relève (`liveChef`) lit `-chef-name`. Le rattachement garde `chef` en dur, comme
  aujourd'hui. Les aligner sur `-chef-name` est une autre carte (à valider).

## Décisions et choix

- **Décisions de Gabriel (08/12)** : la voie A (point `etat-session-approche`, « A ») ; le
  document, avec les choix de la session ci-dessous (point `etat-session-validation`, « Ok »).
- **Convenu entre sessions, confirmé par le chef (08/12)** : la construction de cette carte pose
  d'abord le rattachement et l'état en Go. Les blocages en dépendent et laissent tomber leur copie
  Go et leur table de cas commune. Leur besoin (état, `status` brut, assignée, relecteurs, vue
  inconnue) fait partie du contrat (§ 1).
- **Choix de la session, à corriger si besoin** :
  - le rattachement passe au serveur avec l'état, condition d'un seul calcul ;
  - les relecteurs d'une carte et sa session assignée sont calculés dans le domaine et lus par la
    page : une seule définition des pastilles ;
  - ce que dit la ligne (`lineSays`) est calculé par le serveur, car il dépend de l'état ;
  - les libellés des états restent dans la page ;
  - en cas d'échec de `claude agents`, le serveur sert la dernière vue réussie avec l'erreur, comme
    la page le fait aujourd'hui ; cette vue gardée ne sert qu'à `/api/sessions`, les contradictions
    et les blocages restent sur une vue inconnue (relecture du constructeur) ;
  - l'assignée et les relecteurs rendus pour toutes les cartes non abandonnées, comme la page les
    montre aujourd'hui (relecture du constructeur) ;
  - la page relit la liste à chaque changement du tableau, une lecture à la fois, au plus une par
    seconde (relecture de la PR, pour le coût : 15 ms de parcours des sous-agents mesurées) ;
  - le domaine trie la vue avant de rattacher, pour que l'ordre ne change pas le résultat, et
    l'assignée se retrouve par id, jamais par nom (relecture de la PR) ;
  - une réponse sur une vue inconnue ne remplace pas une liste connue, et `loaded` garde son sens
    (relecture de la PR) ;
  - avant la première réponse, et quand `/api/sessions` échoue tout entier, les lignes du tableau
    ne s'affichent plus seules, et les cartes n'ont plus de puce d'assignée ni de pastille ;
  - la session du chef reconnue par la règle de la page (demande du chef) ;
  - le bandeau de pause, le terminal, les sous-agents et la relève restent sur la vue brute.
