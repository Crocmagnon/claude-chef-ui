# Les gestes de la page réveillent le chef (conception)

État : conception du 06/12 (session `reveil-gestes`, carte `chef-reveil-gestes-page`). Gabriel a
fait ses choix dans la session et sur la page (points `reveil-gestes-conception` et
`reveil-gestes-approche`). Les questions de la relecture du constructeur ont été
tranchées (point `reveil-gestes-combien`), puis les retouches de la relecture du chef intégrées.
**Document approuvé par Gabriel le 06/12** (point `reveil-gestes-approbation`, « ok ») ; sa
dernière décision, prise ensuite, est intégrée : les réponses aux points deviennent des gestes
(point `reveil-gestes-reponse-calme`). Ce document ne contient pas d'implémentation : le plan
viendra dans une autre session.

## Intention

Gabriel, le 06/12 : « il faut qu'on réfléchisse à quels gestes te notifient ».

Aujourd'hui, une seule chose réveille le chef : une réponse de Gabriel à un point
(`chef-board wait replies`). La pause passe par un `Monitor` qui sonde la base toutes les 30 s.
Tout le reste attend la passe du chef, toutes les 30 minutes (h13 et h43). Exemple du 06/12 : une
carte passée « Prête » vers 9 h 30 n'a démarré qu'à 9 h 43.

**Deux choses gênent Gabriel** (sa réponse du 06/12, « les deux me gênent ») :

- **le délai** : le quart d'heure perdu entre son geste et le démarrage ;
- **ne pas savoir quand le chef agira** : la page ne dit pas si le chef a vu son geste, ni pourquoi
  une carte prête ne part pas.

## Objectifs

- **Le chef se réveille vite sur un geste qui lui donne du travail** : au plus une minute environ
  après le dernier geste d'une série, quand il écoute.
- **La page dit où en est chaque geste** : en attente du chef, pris par le chef, ou pourquoi rien ne
  se passe (pause, chef sourd, ordre de la file).
- **Une seule attente** pour le chef : elle remplace `wait replies` et le `Monitor` de pause, et
  l'alerte « le chef n'écoute pas » (#151) la couvre.

## Non-objectifs

- **Réveiller le chef sur les gestes qui ne lui donnent rien à faire** (liste ci-dessous) : la passe
  de 30 minutes suffit.
- **Supprimer la passe de 30 minutes** : elle reste en filet (échéances, état des sessions, gestes
  manqués).
- **Écrire depuis la page à une session** (consigne, commentaire) : carte `chef-ecrire-depuis-page`.
- **Ajouter une friction depuis la page** : aucune route ne le permet aujourd'hui, ce n'est donc pas
  un geste de ce document.

## Anti-objectifs

- **Un geste perdu sans que la page le montre** : un geste que le chef n'a pas pris reste visible
  comme « en attente du chef » et passe en alerte s'il traîne.
- **Un chef réveillé en rafale** : valider trois cartes puis les ranger ne doit pas coûter trois ou
  quatre tours du chef, chacun avec tout son contexte.
- **Un chef réveillé par ses propres écritures ou celles des sessions** (dernier état, ligne de
  session) : seuls les gestes de Gabriel sur la page le réveillent.
- **Plus de points pour Gabriel** (vision) : rien ici n'ouvre de point.

## Quels gestes réveillent le chef

Proposé par la session, **accepté par Gabriel le 06/12** (« ok pour ta proposition ») : un geste
réveille le chef s'il lui donne du travail.

| Geste sur la page | Ce que le chef doit faire | Réveil |
|---|---|---|
| Valider une carte sans attente (à valider → prête) | la démarrer | **oui** |
| Renvoyer (à tester → construction) | transmettre la note de renvoi à la session assignée, ou relancer une session | **oui** |
| Changer la pause (normal, pause démarrage, pause complète) | prévenir les sessions, ou reprendre les démarrages | **oui** (le `Monitor` de 30 s disparaît) |
| Répondre à un point | transmettre la réponse | **oui**, regroupée comme les autres gestes (décision de Gabriel, ci-dessous) |
| Vu (à tester → fait), Reprendre (prête → à valider), Écarter (depuis « à valider » seulement sur la page), ranger, ajouter une carte (née « à valider »), changer le titre ou le texte, Lu, ajouter un projet | rien tout de suite | **non** : la passe suffit |

Une carte validée qui garde une attente ne réveille pas le chef : il n'a rien à démarrer.

**Lever une attente** *(correction de la session après la relecture)* : la proposition acceptée
le comptait parmi les gestes de la page, mais la page n'écrit ni l'attente ni l'échéance : c'est
un non-objectif décidé le 05/12 (`2026-12-05-cartes-attente.md`). Gabriel dit au chef, dans le chat,
qu'une attente est levée ; son message réveille déjà le chef, qui démarre la carte dans le même
tour. Il n'y a donc pas de geste « attente levée » à journaliser. Si un jour la page écrit
l'attente, ce geste rejoindra la liste.

**Regroupement** *(accepté avec la proposition)* : le chef se réveille environ une minute après le
**dernier** geste d'une série. Si Gabriel valide trois cartes puis les range, le chef ne se réveille
qu'une fois, et il démarre la bonne carte en premier. Pour cela, **toute écriture de la page
repousse le réveil**, même celle d'un geste qui ne réveille pas (ranger, reprendre, modifier) :
le chef se réveille 60 s après la dernière écriture de la page, pourvu qu'un geste réveillant
attende *(choix de la session, après la relecture : sinon un rangement de plus d'une minute
réveillerait le chef au milieu)*.

**Les réponses aux points deviennent des gestes** (**décision de Gabriel, 06/12** : « tout sort
ensemble mais après 1 min de calme. les réponses aux points deviennent des gestes ») : une réponse
ne réveille plus le chef tout de suite. Elle attend la minute de calme comme les autres gestes, et
tout ce qui attend sort ensemble, en un seul réveil. Une réponse transmise arrive donc à sa
session environ une minute plus tard qu'aujourd'hui.

*Choix de la session sur la forme* : la réponse garde son propre repère (`ForwardedAt`, posé par
`point forwarded`) et n'écrit pas de ligne dans le journal des gestes. Elle compte comme un geste
pour le réveil (elle est en attente, elle est rendue après le calme, avec le reste), mais une
seconde marque sur la même réponse ferait deux repères à tenir d'accord, ce que la relecture du
chef a justement écarté pour les renvois.

## Approches

| | Approche | Pour | Contre |
|---|---|---|---|
| A | **Déduire les gestes de l'état** : le chef retient une heure « vu jusqu'à », et une attente sort quand un geste réveillant est plus récent | aucune table de plus | il faut ajouter plusieurs heures dans la base (qui a déplacé la carte, quand l'attente a été levée, quand la pause a changé) ; le chef se réveille sur ses propres déplacements ; « en attente du chef » se calcule de façon fragile |
| **B** (choisie) | **Un journal des gestes** : chaque geste réveillant écrit une ligne ; une attente `wait board` rend les lignes non traitées, et le chef les marque traitées | explicite ; même mécanisme que les réponses ; la page peut dire « en attente du chef » puis « pris » ; un geste raté se voit | une table et une migration de plus |
| C | **Sans code** : un `Monitor` shell qui compare la base toutes les 30 s | rien à construire | réveil sur tout changement (chaque session qui écrit son état) ; aucun regroupement fiable ; la page ne peut pas dire si le chef a pris le geste ; deux attentes à garder vivantes |

**Gabriel a choisi B** le 06/12, sur la page.

## Conception

### 1. Le journal des gestes

Une nouvelle collection du tableau : `Gesture`.

| Champ | Règle |
|---|---|
| `ID` | entier croissant, posé par la base |
| `At` | heure du geste, posée par le domaine |
| `Kind` | `validate` (carte prête sans attente), `sendback` (renvoi d'« à tester » en construction), `pause` (niveau de pause changé) |
| `Item` | la carte concernée ; vide pour `pause` |
| `Note` | la note de renvoi pour `sendback` ; vide sinon |
| `Pause` | pour `pause`, le niveau d'avant et le niveau d'après (`""`, `start`, `full`) |
| `HandledAt` | vide tant que le chef ne l'a pas traité |
| `Held` | vrai pour un renvoi que le chef a retenu pendant une pause complète (§ 3) ; faux sinon |

**Qui écrit une ligne** : le domaine, dans la même transaction que le geste, et seulement quand
l'acteur est Gabriel (`board.Gabriel`, c'est-à-dire la page) :

- `MoveItem` `validate → ready` d'une carte sans `Waiting` : `validate` ;
- `MoveItem` `trial → build` : `sendback`, avec la note ;
- l'écriture de la pause depuis la page (`POST /api/board/pause`), quand le niveau change : `pause`.
  La pause posée par le chef avec `chef set --pause` (sur demande de Gabriel dans le chat) n'écrit
  rien : le chef sait ce qu'il vient de faire.

Une écriture de la CLI n'écrit jamais de ligne : le chef et les sessions ne se réveillent pas eux-mêmes.

**La dernière écriture de la page** : un champ de la ligne `chef` (par exemple `PageWriteAt`),
posé par le domaine à chaque écriture dont l'acteur est Gabriel, qu'elle écrive une ligne du
journal ou non (valider, reprendre, ranger, modifier, écarter, ajouter, Vu, renvoyer, pause,
répondre, Lu). C'est lui qui fait courir le délai de calme (§ 2).

**Les ports d'écriture de la page n'ont pas tous un acteur aujourd'hui** (`MarkItemRead`,
`ReplyPoint`, `AddProject`, `SetPause`) : ils doivent en gagner un, ou passer par une méthode
propre à la page, pour que le domaine pose `PageWriteAt` et journalise la pause. La forme revient
au plan.

**Le journal dit seulement où regarder ; c'est l'état qui dit quoi faire.** Au réveil, le chef relit
l'état en cours de chaque carte citée et agit selon lui. Si Gabriel valide puis reprend une carte
dans la même minute, la ligne `validate` reste, le chef se réveille, voit que la carte est
redevenue « à valider », ne fait rien et marque la ligne traitée. Le journal n'a donc pas à
s'annuler lui-même.

C'est vrai pour `validate` et `pause`, qui se relisent dans l'état sans risque de faire deux fois
la même chose. **Ce n'est pas vrai pour `sendback`** : transmettre deux fois la note de renvoi
dérange la session. **Le journal est donc le seul repère d'un renvoi** *(retouche de la
relecture)* : le chef ne transmet une note de renvoi que depuis un geste `sendback` non traité,
jamais en la lisant sur la carte, et il marque le geste traité aussitôt après. **Une seule
exception, le renvoi retenu** pendant une pause complète (§ 3) : le geste est marqué traité avec
la mention « retenu » au moment où il est retenu, et c'est la liste de `## Passation` qui le porte
jusqu'à la reprise, où le chef le transmet depuis cette liste. La passe de
30 minutes traite les gestes en attente de la même façon (§ 3), et le chef relit
`list gestures --pending` avant d'agir sur ce que `wait board` lui a rendu : un geste déjà traité
par la passe entre-temps est sauté.

**Purge** *(choix de la session)* : les lignes traitées depuis plus de 30 jours disparaissent avec
la purge qui retire déjà les points fermés et les lignes `done` (sa signature change : au plan).

### 2. L'attente du chef : `chef-board wait board`

Elle remplace `wait replies` et le `Monitor` de pause.

- Elle bloque jusqu'à ce qu'**au moins une réponse non transmise ou un geste non traité existe,
  et que la dernière écriture de la page ait au moins 60 s**. Il n'y a plus de sortie immédiate
  sur une réponse (décision de Gabriel, ci-dessus).

  Elle rend alors en JSON **tout** ce qui attend, réponses et gestes, et sort avec 0. Elle ne marque aucun geste traité ; elle note
  seulement qu'elle a rendu des gestes au chef (voir « Le chef s'en occupe » ci-dessous).
- **Pas de borne haute au calme** *(choix de la session)* : tant que Gabriel écrit sur la page à
  moins de 60 s d'intervalle, le chef ne se réveille pas. C'est voulu : Gabriel est là, en train
  de ranger ; le chef se réveille une minute après qu'il s'est arrêté.
- Le calme demande à `wait board` un minuteur à elle, en plus de la sonde de la base : un geste
  devient dû 60 s après la dernière écriture, même si rien ne s'écrit plus (au plan).
- JSON : les réponses dans la forme actuelle de `wait replies` (point, carte, session, `sessionId`,
  `upto`, réponses), et les gestes (`id`, `at`, `kind`, carte et son titre, note, niveaux de pause),
  avec `gesturesUpto`, l'`ID` du dernier geste rendu.
- Elle sonde la base comme `wait replies` (`PRAGMA data_version`, toutes les 2 s, sans le serveur),
  et garde son battement `chef.listening_at` (toutes les 30 s ; effacé à l'arrêt) : l'alerte « le
  chef n'écoute pas » de la page la couvre telle quelle.
- **Un battement à elle pour les gestes** *(retouche de la relecture)* : elle écrit aussi
  `GesturesListeningAt` (même rythme, même effacement), que `wait replies` n'écrit pas. Si un
  chef tourne encore avec `wait replies` (un chef lancé avant la bascule, qui n'a pas relu
  `chef.md`), la page sait donc qu'il écoute les réponses mais pas les gestes, et ne promet pas
  « le chef la démarre bientôt » (§ 4).
- **Base indisponible ou en migration** : elle attend, comme `wait replies`. **Base plus récente
  que le binaire** : elle s'arrête en erreur.
- **Le délai de calme** : 60 s par défaut, réglable par une option (`--quiet <durée>`), pour les
  essais et si l'usage le demande *(choix de la session)*.

**Le chef s'en occupe** *(choix de la session, après la relecture)* : entre la sortie de
`wait board` et `gesture done`, le chef travaille (lancer une session, écrire le brief, déplacer la
carte) et cela dure souvent plus de 90 s. Or le battement s'arrête à la sortie : la page croirait
le chef sourd et n'aurait rien à dire entre « en attente » et « pris ». À sa sortie, `wait board`
écrit donc dans la ligne `chef` l'heure de sa sortie, le `gesturesUpto` rendu et un repère des
réponses rendues (par exemple `HandlingAt`, `HandlingUpto`, `HandlingRepliesUpto`). Le repère des
réponses dit exactement lesquelles ont été rendues : une réponse arrivée pendant le traitement
n'est pas rendue et ne doit pas tenir le traitement ouvert *(retouche de la deuxième relecture ;
sa forme, identifiant ou horodatage pris dans la transaction de lecture, revient au plan)*.
**Ils s'effacent dès que plus rien de rendu n'est en cours** *(retouche de la relecture)* :
`gesture done` et `point forwarded` les effacent quand plus aucun geste rendu n'est non traité et
plus aucune réponse rendue n'attend sa transmission, **même s'ils n'ont rien marqué** (un réveil
dont tous les gestes avaient déjà été traités par la passe) ; `wait board` les efface aussi à son
démarrage. Un chef qui oublie de relancer `wait board` après
son traitement redevient donc sourd pour la page au bout de 90 s, comme avec #151, et non au
bout de 15 minutes. Un échec d'écriture de ces champs est journalisé et n'arrête ni `wait board`
ni la commande qui marque.

La page en tire :

- un geste rendu non traité : « le chef s'en occupe » ;
- le chef n'est pas sourd tant que `HandlingAt` est posé et a moins de 15 minutes, même sans
  battement : au-delà, la règle de #151 reprend (le chef est bloqué ou arrêté en plein
  traitement) ;
- **le chef écoute les gestes** quand `GesturesListeningAt` a moins de 90 s, **ou** quand
  `HandlingAt` est posé et a moins de 15 minutes *(retouche de la deuxième relecture : pendant le
  traitement, le battement des gestes est arrêté)*. C'est cette règle que suivent toutes les
  lignes de la page qui parlent du journal (§ 4).

À son démarrage, `wait board` écrit aussi l'heure à laquelle elle a repris l'écoute (par exemple
`GesturesListeningSince`) : l'alerte d'un geste dû se mesure aussi depuis elle (§ 4).

`chef-board gesture done --upto <id> --as chef` pose `HandledAt` sur les gestes non traités
d'`ID ≤ upto`. Seul le chef peut le faire (`ErrForbidden` sinon). Un geste arrivé pendant le
traitement garde un `ID` plus grand : il reste à traiter et réveille l'attente suivante. C'est la
même garde que `point forwarded --upto`.

`chef-board list gestures [--pending] [--json]` liste le journal, pour le débogage et pour la
reprise d'un nouveau chef.

**`wait replies` pendant la transition** *(choix de la session)* : elle reste jusqu'à ce que
`chef.md` passe à `wait board`, puis le plan la retire, pour qu'un chef qui tourne encore avec
l'ancien `chef.md` ne casse pas au déploiement.

### 3. Ce que fait le chef au réveil (`chef.md`, changement proposé)

Changement de `~/.claude/agents/chef.md` (source chezmoi), dans une PR dotfiles que Gabriel
fusionne :

- **`wait board`** prend la place de `wait replies` partout : lancée en fond au démarrage, relancée
  à la fin de tout tour où elle ne tourne plus, arrêtée par l'ancien chef à la passation. Quand
  elle sort, dans cet ordre :
  1. les réponses, comme aujourd'hui (transmettre, puis `point forwarded`) ;
  2. les gestes : relire l'état en cours (`get chef --json`, les cartes citées), puis agir, dans
     cet ordre *(retouche de la deuxième relecture)* : les gestes `pause` d'abord (l'état de la
     pause décide du reste), puis les `sendback`, puis les `validate` :
     - en premier, sauter les gestes déjà traités entre-temps (par la passe) : relire
       `list gestures --pending` ;
     - `pause` : relayer la pause ou la reprise aux sessions, comme le décrit la conception du mode
       pause (`2026-12-05-mode-pause-design.md`). Plusieurs gestes `pause` dans un même lot
       (Gabriel a changé d'avis dans la minute) : c'est l'état relu qui décide, pas la suite des
       gestes ; seul compte le passage du niveau que le chef connaissait au niveau en cours. Un passage vers normal (depuis la pause démarrage
       ou complète) démarre aussi **toutes** les cartes prêtes sans attente, dans le même tour. Une
       reprise depuis la pause complète transmet les renvois retenus de la liste de
       `## Passation`, puis efface leur mention « retenu » *(décision du chef à la relecture : elle
       disparaît une fois le renvoi transmis)* ;
     - `sendback` : transmettre la note à la session assignée si elle vit, sinon la réassigner et
       relancer une session (comme aujourd'hui, mais tout de suite). En pause démarrage, reprendre
       une carte commencée reste permis (conception du mode pause). **En pause complète**, rien ne
       se relance et rien ne se transmet : le renvoi va dans la liste de `## Passation` de
       `BOARD.md` (les rapports retenus de la pause), le geste est marqué traité avec la mention
       « retenu » (`Held`), et la reprise le transmet avec le reste. `Held` fait foi pour la page ;
       pour le chef, c'est la liste de `## Passation` ;
     - `validate` : démarrer **toutes** les cartes prêtes sans attente, dans l'ordre de la page,
       l'une après l'autre, hors pause. La règle de `chef.md` sur la course avec la pause compte
       d'autant plus avec « toutes » : relire la pause (`get chef --json`) juste avant **chaque**
       lancement ; si l'`item move` est refusé pour pause, arrêter la session qu'on vient de lancer,
       supprimer sa ligne, et laisser la carte « Prête » ;
  3. marquer d'abord les renvois retenus (traités avec la mention « retenu »), **puis**
     `gesture done --upto <gesturesUpto> --as chef`, qui marque toute la plage sans mention :
     dans l'autre ordre, la mention n'aurait plus de geste non traité où se poser ;
  4. relancer `wait board`.

  **Accepté** *(décision du chef à la troisième relecture)* : un chef qui s'arrête entre une
  transmission et `gesture done` (ou l'effacement de « retenu ») transmettra le renvoi une seconde
  fois au réveil suivant. Un renvoi transmis deux fois vaut mieux qu'un renvoi perdu.

  Le tour se termine sans texte dans le chat (règle du flux du chef).
- **Toutes les cartes prêtes, pas seulement la première** (**décision de Gabriel, 06/12** : « toutes ») :
  la règle « Starting work » de `chef.md` (« take the first card ») devient « démarre toutes les
  cartes prêtes sans attente, dans l'ordre de la page », à chaque réveil comme à chaque passe.
  Valider trois cartes lance trois sessions en quelques minutes ; c'est cohérent avec « pas de
  limite d'en-cours » (vision) et « une carte prête vaut feu vert ». Le frein, quand le quota se
  resserre, reste la pause démarrage.
- **Le `Monitor` de pause disparaît**, avec son exception à « Never wait unbounded or poll in a
  loop » : `wait board` devient la seule attente sans limite permise. Le rattrapage de l'état de
  pause à chaque tour et à chaque reprise de passation reste tel quel.
- **La passe de 30 minutes reste**, en filet : un geste que le chef aurait manqué (chef arrêté, puis
  repris) est rendu par `wait board` dès qu'elle redémarre, et la passe démarre les cartes prêtes
  de toute façon. **La passe traite aussi les gestes en attente** (`list gestures --pending`),
  par la même procédure que le réveil, et les marque traités, **y compris ceux dont le calme n'est
  pas fini** : un renvoi n'a qu'un repère, et une passe qui tombe pendant que Gabriel range démarre
  déjà les cartes prêtes.
- **Sections de `chef.md` à modifier** : « Page replies » (devient l'attente `wait board`),
  « Starting work » (toutes les cartes prêtes), « Pause » (le `Monitor` disparaît ; un passage
  vers normal démarre toutes les cartes prêtes ; un renvoi pendant la pause complète est retenu),
  « Waiting » (l'exception à « Never wait unbounded » passe du `Monitor` à `wait board`).
- **Un chef qui démarre** (passation, redémarrage) lance `wait board`, qui rend les réponses et les
  gestes restés en attente dès que la dernière écriture de la page a 60 s : rien ne se perd entre
  deux chefs.

### 4. La page

**Une carte prête sans attente** dit pourquoi elle ne part pas encore, sur une ligne, au premier
cas qui s'applique :

| Cas | Texte |
|---|---|
| pause démarrage ou complète | « en pause » |
| le chef n'écoute pas (règle de #151, sauf pendant qu'il s'occupe des gestes, § 2) | « le chef n'écoute pas : dis-le-lui dans le chat » |
| le chef n'écoute pas les gestes (règle « écoute les gestes » du § 2 : ni battement des gestes récent, ni traitement en cours) | « le chef la démarre à sa passe (h13, h43) » |
| un geste `validate` non traité porte la carte, rendu au chef | « le chef la démarre », ou « le chef la démarre, après « <titre de la carte prête qui la précède> » » quand une autre la précède |
| un geste `validate` non traité porte la carte, pas encore rendu | « le chef la démarre bientôt (ton geste de 9 h 31) » |
| sinon (une carte rendue à « Prête » par le chef, par exemple) | « le chef la démarre à son prochain réveil ou à sa passe (h13, h43) » |

Une fois la carte démarrée, elle passe « En cours », comme aujourd'hui.

**Une carte renvoyée** (en construction, avec un geste `sendback`), au premier cas qui s'applique
*(ordre fixé à la troisième relecture)* :

| Cas | Texte |
|---|---|
| geste `Held`, ou pause complète et geste non traité | « renvoi retenu pendant la pause complète » |
| geste non traité, le chef n'écoute pas les gestes (§ 2) | « le chef prendra le renvoi à sa passe (h13, h43) » |
| geste rendu, non traité | « le chef s'en occupe » |
| geste non rendu | « renvoi en attente du chef depuis 9 h 31 » |
| geste traité | « renvoi pris par le chef à 9 h 32 », jusqu'au prochain dernier état écrit sur la carte |

**Le bandeau de pause**, tant que le geste `pause` n'est pas traité, ajoute au premier cas qui
s'applique :

| Cas | Texte |
|---|---|
| le chef n'écoute pas les gestes (§ 2) | « le chef prendra la pause à sa passe (h13, h43) » |
| geste rendu | « le chef prend la pause en compte » |
| geste non rendu | « le chef n'a pas encore pris la pause (depuis 23 h 10) » |

**Un geste en retard** *(retouche de la relecture)* : l'alerte ne se mesure pas depuis l'heure du
geste, que le calme peut repousser longtemps si Gabriel continue d'écrire. Les réponses suivent la
même règle : l'alerte « non transmise depuis plus de 5 minutes » de la page, aujourd'hui mesurée
depuis l'heure de la réponse, se mesure désormais comme pour les gestes :

- pendant un traitement (`HandlingAt` posé), seule compte l'alerte des 15 minutes de `HandlingAt` :
  le chef est bloqué en plein traitement. Un geste ou une réponse arrivés pendant le traitement
  attendent sa fin sans alerte propre ;
- hors traitement, un geste ou une réponse dus (calme passé) mais pas encore rendus, alors que le
  chef écoute les gestes (§ 2), passent en alerte 5 minutes après le plus tardif de la fin de leur
  calme et de la reprise d'écoute de `wait board` (`GesturesListeningSince`) : `wait board`
  aurait dû sortir ;
- tant que le chef n'écoute pas les gestes, la page ne lève pas l'alerte des gestes : ses lignes
  disent déjà « à sa passe ». Les réponses gardent alors l'ancienne mesure : alerte 5 minutes
  après l'heure de la réponse (un chef sur `wait replies` les transmet sans calme), à côté de
  l'alerte « le chef n'écoute pas » (#151).

Le JSON du tableau porte les gestes non traités, et les traités depuis moins d'une heure (pour
« pris à »). La page les relie aux cartes par `Item`.

## Observabilité

- `wait board` journalise sa sortie (nombre de réponses et de gestes, âge du plus ancien geste) et
  ses attentes de base indisponible, comme `wait replies`.
- `list gestures --json` montre le journal : ce que Gabriel a fait, quand le chef l'a pris.
- La page montre tout geste en attente et son âge, avec une alerte au-delà de 5 minutes.

## Découpage proposé pour le plan

Chaque tâche est livrable seule, dans cet ordre :

1. **Domaine, base et CLI** : la collection `Gesture` et sa migration, les champs de la ligne `chef`
   (dernière écriture de la page, traitement en cours), les écritures du journal dans `MoveItem` et
   la pause écrite depuis la page, `wait board`, `gesture done`,
   `list gestures`, la purge ; `wait replies` reste.
2. **Page** : la ligne « pourquoi elle ne part pas » des cartes prêtes, le renvoi en attente ou pris,
   le bandeau de pause, l'alerte des 5 minutes.
3. **`chef.md`** (PR dotfiles fusionnée par Gabriel) : `wait board` à la place de `wait replies` et
   du `Monitor` de pause (§ 3). Elle ne fusionne qu'une fois la tâche 1 déployée. **L'arriéré** :
   le journal se remplit dès le déploiement de la tâche 1, alors que le chef traite encore les
   renvois par la passe. Le premier chef qui passe à `wait board`, une seule fois et dans cet ordre
   *(décision du chef aux deuxième et troisième relectures)* : (1) lit le dernier `ID` du journal
   (`list gestures --json`) ; (2) fait une dernière passe à l'ancienne (renvois lus sur les
   cartes, état de la pause), pour qu'un renvoi fait juste avant la bascule ne se perde pas ;
   (3) marque traité l'arriéré jusqu'à l'`ID` lu en (1) (`gesture done --upto <cet ID> --as
   chef`), pour que les renvois déjà transmis ne le soient pas une seconde fois ; (4) lance
   `wait board`. Un renvoi fait entre (1) et (2) est transmis par la passe, puis rendu par
   `wait board` : il l'est deux fois. C'est accepté : un renvoi transmis deux fois vaut mieux
   qu'un renvoi perdu.
4. **Retrait de `wait replies`**, une fois la PR dotfiles fusionnée et le chef passé à `wait board`.

**La page (tâche 2) se déploie avec la PR dotfiles (tâche 3) ou après elle** *(décision du chef
à la troisième relecture)*. Avant, un chef sur l'ancien `chef.md` ne marque jamais
`gesture done` : les lignes du renvoi et de la pause resteraient « en attente » ou « à sa passe »
alors qu'il les a traités par la passe. La règle « écoute les gestes » (§ 2) reste utile après
la bascule (chef arrêté, `wait board` pas relancée).

## Mesure du succès

Une semaine après la PR dotfiles :

- le délai entre une validation sur la page et le démarrage de la carte (`StateAt` de « prête »,
  puis de `design` ou `build`), quand le chef écoute et hors pause : de 0 à 30 minutes aujourd'hui,
  vers une à deux minutes ;
- aucun geste resté plus de 5 minutes sans être traité alors que le chef écoutait.

## Laissé au plan et à la construction

- Les noms exacts des champs, routes, options et types, la migration de schéma.
- La forme exacte du JSON de `wait board`.
- Comment les ports d'écriture de la page portent l'acteur (§ 1).
- Le minuteur du calme dans `wait board`, la nouvelle signature de la purge.
- La forme CLI de la mention « retenu » et de son effacement à la reprise (`gesture done --held <id>`,
  une commande à part…).
- La forme du repère des réponses rendues (§ 2).
- Si l'export et l'import du tableau emportent le journal (recommandation : oui, comme les autres
  collections).
- La mise en forme de la page, dans le style existant.

## Décisions et choix

- **Décisions de Gabriel (06/12)** : les gestes qui réveillent et le regroupement d'environ une
  minute (« ok pour ta proposition ») ; le journal des gestes, approche B (« B ») ; toutes les
  cartes prêtes démarrées à chaque réveil (« toutes ») ; le document (« ok ») ; les réponses aux
  points deviennent des gestes, tout sort ensemble après une minute de calme.
- **Retouches de la relecture du chef (#153)** : le journal, seul repère d'un renvoi, et la passe
  qui traite aussi les gestes en attente ; le renvoi retenu en pause complète ; un battement propre
  aux gestes ; l'arriéré marqué traité au passage à `wait board` ; l'alerte des gestes mesurée
  depuis la fin du calme ou la sortie de `wait board`.
- **Retouches de la deuxième relecture du chef (#153)** : la mention « retenu » posée avant
  `gesture done --upto` et effacée une fois le renvoi transmis à la reprise ; une dernière passe à
  l'ancienne avant de marquer l'arriéré ; toutes les lignes du journal suivent la règle « écoute les
  gestes », qui compte le traitement en cours ; un repère exact des réponses rendues ; la passe
  traite aussi les gestes dans leur calme ; l'ordre pause, renvois, validations au réveil.
- **Précisions de la troisième relecture du chef (#153)** : la page se déploie avec ou après
  `chef.md` ; l'ordre des cas du renvoi et du bandeau de pause ; le dernier `ID` lu avant la
  dernière passe à l'ancienne ; l'ancienne alerte des réponses tant que le chef n'écoute pas les
  gestes ; une double transmission acceptée après un arrêt du chef en plein traitement ;
  `gesture done` qui efface le traitement même sans rien marquer ; l'état relu qui décide entre
  plusieurs gestes `pause` ; `Held` qui fait foi pour la page.
- **Choix de la session, à corriger si besoin** :
  - « lever une attente » retiré des gestes : la page n'écrit pas l'attente (décision du 05/12) ;
  - toute écriture de la page repousse le réveil de 60 s ;
  - l'état « le chef s'en occupe » (`HandlingAt`, `HandlingUpto`), effacé dès que plus rien de
    rendu n'est en cours, et le chef tenu pour à l'écoute pendant au plus 15 minutes de traitement ;
  - pas de borne haute au calme ;
  - une réponse garde son repère `ForwardedAt` et n'écrit pas de ligne dans le journal ;
  - le délai de calme réglable (`--quiet`) ;
  - purge des gestes traités après 30 jours ;
  - `wait replies` gardée jusqu'au passage de `chef.md` à `wait board`.
