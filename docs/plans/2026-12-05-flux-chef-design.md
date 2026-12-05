# Le chef se tait, les cartes parlent (conception)

État : conception du 05/12 (session `flux-chef`, carte
`chef-avec-le-board-la-conversation-avec-le-chef-devient-un-flux-i`), choix de Gabriel reçus dans
la session ; **document approuvé par Gabriel le 05/12**. Pas d'implémentation dans ce document.

## Intention

Gabriel, le 05/12 : « avec le board, la conversation avec le chef devient un flux incessant de
messages inexploitables. Il faudrait plutôt concentrer la conversation autour des cartes et du
board, je ne peux pas tenir la cadence dans la conversation chef. […] Et si je m'absente un
moment, je veux juste le dernier statut sur une carte, pas un historique de 50 messages dont seul
le dernier est pertinent. »

Le chat du chef ne doit plus être l'endroit où arrivent les nouvelles. Ce qu'il faut savoir d'une
carte est sur la carte, à jour ; ce qui attend Gabriel s'y montre aussi, et il y répond.

## Le flux mesuré

Transcript du chef précédent, de 22 h 15 à 23 h 20 le 05/12 (session `d59d5eb4`) :

| Ce qui déclenche un tour du chef | Tours | Mots écrits à Gabriel |
|---|---|---|
| Un message de Gabriel (tapé, ou mis en file pendant que le chef travaille) | 18 | 2 116 |
| Un message d'une session (rapport, relecture, passation) | 50 | 4 365 |
| Une notification de tâche de fond | 4 | 392 |

L'heure d'avant (21 h 07 – 22 h 14, session `5f11a1b3`) : 47 tours venus de Gabriel, 55 des
sessions et des notifications ; 4 028 mots sur 8 063 ne répondent pas à Gabriel.

- **De la moitié aux deux tiers de ce que le chef écrit ne répond pas à Gabriel** : 69 % (4 757
  mots sur 6 873) dans la dernière heure, 50 % dans celle d'avant. Relevé approché : un tour est
  attribué à ce qui l'a déclenché, même quand il répond aussi à autre chose.
- **Les cartes s'y entremêlent** : environ six cartes dans l'heure (#128, #129, #130, #131, memo,
  NVMe), une nouvelle chasse l'autre.
- **Les questions s'y noient** : la question des en-têtes de #129 est arrivée au milieu d'un
  compte rendu ; Gabriel a répondu « en attente : (2) » dans le chat, en devant dire de quoi il
  parlait.
- Le board porte déjà la moitié de la réponse : la `Note` d'une carte (le dernier renvoi de
  Gabriel, le « où essayer » du chef), la phrase `now` de chaque session, les points. Mais ce
  qui se passe sur une carte entre deux changements d'état n'est écrit nulle part, sauf dans le
  chat.

## Objectifs

- **Le dernier état d'une carte contient tout ce que Gabriel doit savoir** sur elle, à l'instant :
  pas l'historique, pas seulement la dernière nouvelle (choix de Gabriel, nuance de l'approche A).
- **Voir ce qui a changé depuis sa dernière visite**, carte par carte, et le marquer lu.
- **Répondre sur la carte, dans la page**, à ce qui l'attend (choix de Gabriel) ; la réponse
  arrive à la session concernée sans qu'il ait à dire de quoi il parle.
- **Silence complet du chef dans le chat** (choix de Gabriel) : il n'écrit plus que pour répondre
  à ce que Gabriel lui a écrit, y compris plus tard (« déploie main » → « déployé »).

## Non-objectifs

- **Une conversation par carte** : vingt fils à suivre au lieu d'un. On répond à un point, pas
  dans un fil de carte.
- **Un « ack » par message** : il obligerait à lire chaque message ; le « lu » est par carte.
- **Un historique des états** (approche B écartée) : ce qui s'est passé se retrouve dans les
  transcripts des sessions.
- **Donner un accord depuis la page** : les règles d'approbation l'interdisent (un accord se
  donne dans la session qui en a besoin). Un point `approval` montre où le donner, sans zone de
  réponse.
- Le reste de « Écrire depuis la page » (carte `chef-ecrire-depuis-page`) : donner une consigne
  à une session, commenter une session, prévenir le chef d'un geste du backlog.

## Anti-objectifs

- **Plus de points pour Gabriel** (anti-objectif de la vision) : rien ici n'ouvre de point de
  plus ; un point qui s'ouvrait déjà s'affiche aussi sur sa carte.
- **Un dernier état qui ment ou qui oublie** : un état qui ne dit que la dernière nouvelle (« la
  relecture est passée ») et perd ce qui compte encore (« décidé sans toi : … », « non vérifié :
  … ») est pire que le chat.
- **Un chat silencieux qui cache une urgence** : ce qui attend Gabriel reste un point, compté
  dans l'onglet de la page.
- **Une réponse perdue** : une réponse envoyée depuis la page qui n'arrive jamais à sa session,
  sans que la page le montre.

## Approches

| | Approche | Pour | Contre |
|---|---|---|---|
| **A** (choisie) | Des champs sur la carte (dernier état, heure du « lu ») et sur le point (sa carte, les réponses de Gabriel) ; le chef attend les réponses par une commande `chef-board` | Peu à construire ; une seule chose à lire ; le « lu » vit dans la base (le même au téléphone et à l'ordinateur) | L'état précédent est perdu : pour l'enchaînement, le transcript |
| B | Un journal par carte, la page n'en montre que la dernière ligne, l'historique se déplie | On retrouve l'enchaînement sans transcript | Une table et un affichage de plus ; l'historique dépliable ramène les 50 messages |
| C | Afficher le `now` des sessions sur la carte, rien de nouveau sur la carte | Le moins à construire | L'état meurt avec la session (passation, fin de relecture) ; à la fusion aucune session ne porte plus la carte : ni « fusionnée » ni « où essayer » |

**Gabriel a choisi A**, avec une nuance : le dernier état doit contenir tout ce qu'il doit savoir.
Il est donc réécrit en entier à chaque fois, pas complété d'une ligne.

## Conception

### 1. Le dernier état d'une carte

Trois champs de plus sur `Item` :

| Champ | Type | Règle |
|---|---|---|
| `Status` | texte de quelques lignes | ce que Gabriel doit savoir de la carte maintenant ; vide tant que personne ne l'a écrit |
| `StatusAt`, `StatusBy` | heure, nom de session | posés par le domaine à chaque écriture de `Status` |
| `ReadAt` | heure, vide | le dernier « lu » de Gabriel : l'heure du `StatusAt` qu'il avait sous les yeux |

**Ce que dit le dernier état.** Il se suffit : Gabriel qui n'a rien lu depuis deux heures sait où
en est la carte, et rien de ce qu'il doit savoir ne manque. Il dit, quand c'est le cas :

- **la première ligne** : où en est la carte, en une phrase de moins de 120 caractères (le
  kanban ne montre qu'elle) ;
- ce qui a été **vérifié pour de vrai** et ce qui **ne l'a pas été** ;
- ce qui a été **décidé sans Gabriel** et pourquoi, tant qu'il peut vouloir y revenir ;
- ce qui **l'attend**, par le titre du point (qui s'affiche sur la carte, § 2) ;
- **où essayer**, une fois la carte à tester ;
- les liens utiles (la PR, l'artefact de conception).

Ce qui ne compte plus disparaît : une relecture dont les défauts sont corrigés ne se raconte plus.
Celui qui écrit relit d'abord l'état en place (`chef-board get items <carte> --json`) et le
réécrit en entier, avec ce qui reste vrai. Plafond : 1 200 caractères *(choix de la session : au-delà,
c'est un compte rendu ; le plan peut le revoir)*.

**Qui l'écrit** *(décidé par le chef à la relecture)* : **la session assignée**, seule, tant
qu'elle vit ; **le chef** seulement pour une carte sans session vivante.

| Moment | Qui | Exemple de première ligne |
|---|---|---|
| Conception, plan, construction, retouches | la session assignée | « PR #131 ouverte en brouillon, la relecture démarre » |
| Verdict d'une relecture | la session assignée : le chef lui transmet le verdict, elle l'intègre à son état (le relecteur n'écrit pas sur la carte) | « Relecture : une retouche, en cours » |
| Fusion et passage à tester (la session est arrêtée), carte rendue à « Prêt », session partie | le chef | « Fusionnée, à tester : … » |

Pas de garde dans le domaine (pas d'`--expect-at`) : la dernière écriture l'emporte, comme pour le
titre et le texte ; la règle d'un seul écrivain à la fois suffit à l'éviter.

**CLI** : `chef-board item status <carte> --as <session> --text <texte|->` (`-` : l'entrée
standard). `--text ""` vide l'état. `UpdatedAt` de la carte bouge, comme pour toute écriture ;
ni `State` ni `StateAt` ne bougent ; `list items --json` et `get items` portent les quatre champs.
Un « lu » sur une carte écartée est refusé (409), comme toute écriture sur elle.

**Le « lu ».** *(« Lu » et non « Vu » : la page a déjà un bouton « Vu », qui passe une carte à tester en « Fait ».)* Une carte est **nouvelle** quand `StatusAt` est plus récent que `ReadAt`. La page
l'affiche ; un bouton « lu » envoie `POST /api/board/items/{id}/read` avec le `StatusAt` que la
page montrait, et le serveur pose `ReadAt` à cette valeur. Un état réécrit entre l'affichage et
le clic reste donc nouveau. Une carte sans état n'est jamais nouvelle. Pas de « tout marquer lu »
pour l'instant *(choix de la session : il effacerait d'un geste ce qu'on veut justement lire ; à
ajouter si l'usage le demande)*.

Écart connu, laissé : `StatusAt` est à la seconde ; un état réécrit dans la même seconde que
celui que Gabriel vient de marquer lu ne repasse pas « nouveau ». Le cas demande deux écritures et
un clic dans la même seconde.

Le `ReadAt` vit dans la base : un seul lecteur, Gabriel ; le même « lu » au téléphone et à
l'ordinateur. Le geste suit les autres écritures de la page (même garde, même journal
« écriture depuis la page »).

La `Note` ne change pas : elle garde le dernier renvoi ou rejet de Gabriel et le « où essayer »
posé avec `item move … --note`. Le dernier état reprend « où essayer » quand la carte passe à
tester ; la fusion des deux champs n'est pas l'objet de ce document.

### 2. Les points sur leur carte, et la réponse depuis la page

**Le point porte sa carte.** Un champ `Item` (id de carte, vide) sur `Point`, posé par
`point open … --item <carte>` et `point edit … --item <carte>` ; le domaine refuse une carte qui
n'existe pas. Une session qui a une carte y rattache tous ses points. Les points sans carte (les
questions du chef, un accord sans lien avec une carte) restent seulement dans « T'attend ».
`point edit … --item ""` détache un point de sa carte. **Une carte qui disparaît** *(décidé par
le chef)* : `item rm` refuse une carte tant qu'un point ouvert la porte ; la purge des cartes
écartées détache leurs points (leur `Item` se vide). Un point sans carte visible ne s'affiche que
dans « T'attend ».

**La page** montre un point ouvert à deux endroits : dans « T'attend », comme aujourd'hui, avec le
titre de sa carte ; sur sa carte, sous le dernier état.

**Répondre.** Sous un point ouvert de genre `question`, `decision`, `pr` ou `trial`, une zone de
texte et un bouton « Envoyer ». Sous un point `approval`, pas de zone : la page montre son `where`
(`claude attach …`), comme aujourd'hui.

Le point garde ses réponses, dans l'ordre :

| Champ | Règle |
|---|---|
| `Replies` | liste de `{At, Text, ForwardedAt}` ; `At` posé par le serveur, `ForwardedAt` vide tant que le chef ne l'a pas transmise |

- `POST /api/board/points/{id}/reply` ajoute une réponse à un point ouvert ; refusé sur un point
  fermé ou de genre `approval`.
- La page montre chaque réponse sous le point : « Toi, 23 h 12 : … », puis « transmise à
  glisser-clair-3, 23 h 13 », ou « en attente de transmission » tant que `ForwardedAt` est vide.
  Une réponse qui reste non transmise plus de 5 minutes passe en alerte *(choix de la session :
  le chef se réveille en quelques secondes ; 5 minutes disent qu'il est arrêté ou bloqué)*.
- Deux réponses de suite sont deux réponses : la seconde précise la première, rien ne s'écrase.
- Le point se ferme comme aujourd'hui, par son auteur, avec son `outcome`, une fois la réponse
  prise en compte.

**Ce que n'est pas une réponse** : un accord. Une réponse transmise est une décision de Gabriel
(« option 2 », « fusionnée »), que le chef transmet comme il transmet aujourd'hui une décision prise
avec lui ; jamais un accord pour une action sensible, que la session demande toujours dans sa
session.

### 3. Le chef se réveille sur une réponse

Le chef ne lit pas la page ; il doit apprendre qu'une réponse attend, même au repos.

- **`chef-board wait replies`** bloque jusqu'à ce qu'au moins une réponse non transmise existe,
  l'imprime en JSON (point, carte, session auteur, `sessionId`, réponses non transmises) et sort
  avec 0. Elle ne marque rien. Elle sonde la base comme le serveur (`PRAGMA data_version`), sans
  le serveur : la CLI marche sans lui.
- Le chef la garde lancée en fond (Bash `run_in_background`) : à son démarrage, puis à la fin de
  chaque tour où elle ne tourne plus. Quand elle sort, Claude Code le réveille.
- Pour chaque réponse : le chef la transmet à la session auteur du point par `SendMessage`
  (« Gabriel a répondu sur la page au point `<id>` : « … » »), mot pour mot, puis
  `chef-board point forwarded <id> --upto <n> --as chef` pose `ForwardedAt` sur les réponses que
  `wait replies` lui a rendues (positions `< n`, que son JSON donne) : une réponse arrivée pendant
  la transmission reste à transmettre et réveille le `wait` suivant. Point du chef lui-même : il la
  traite. Session auteur arrêtée : il reprend le point (cas déjà prévu par `chef.md`) et marque
  quand même la réponse transmise.
- **Ordre** *(décidé par le chef)* : transmettre, marquer, puis relancer `wait replies`. Pendant
  une passation, un seul chef la fait tourner : l'ancien l'arrête avant de s'arrêter, le nouveau
  la lance à son démarrage.
- `wait replies` rend toute réponse non transmise, que le point soit encore ouvert ou non (la page
  refuse une réponse sur un point fermé, mais l'auteur peut fermer le point entre la réponse et sa
  transmission) ; `point forwarded` marche aussi sur un point fermé. Le chef transmet quand même
  la réponse : l'auteur juge si elle change quelque chose *(choix de la session)*. La page, elle,
  ne montre que les points ouverts : une réponse sur un point fermé avant sa transmission n'y
  paraît plus, mais elle n'est pas perdue (`wait replies` la rend, le chef la transmet).
- La commande ne s'arrête pas toute seule *(choix de la session ; le plan vérifie qu'une commande
  de fond qui dure des heures n'est pas tuée par Claude Code, et sinon lui donne un délai, au bout
  duquel elle sort avec un code distinct et le chef la relance sans rien dire)*.

Le même mécanisme pourra porter plus tard les autres réveils souhaités dans `chef-ecrire-depuis-page`
(une carte passée « Prête », un renvoi de « À tester ») : hors de ce document.

### 4. Le chef se tait

Changements proposés à `~/.claude/agents/chef.md` (source chezmoi), dans la dernière tâche, par
une PR dotfiles que Gabriel fusionne :

- **Le chat** : le chef n'écrit à Gabriel que pour répondre à un message de lui, maintenant ou
  plus tard (le résultat d'une chose qu'il a demandée). Un tour déclenché par une session, une
  notification ou un rappel se termine sans texte. Plus de compte rendu de fusion sous règle, de
  relecture rendue, de session lancée ou arrêtée, de passation de worker.
- **À la place**, à chaque nouvelle qui compte pour Gabriel : le dernier état de la carte (§ 1),
  écrit par la session ou, sans session vivante, par lui. Ce qui ne tient à aucune carte (le chef
  repris après un redémarrage, une ressource bloquée, **une passation du chef qu'il propose**
  *(décidé par le chef)*) va dans son mot du haut de la page (`chef set --word`), qu'il tient
  déjà.
- **Ce qui attend Gabriel** reste un point, rattaché à sa carte ; l'onglet de la page en donne le
  compte. Un worker bloqué sur une permission : le point que le chef ouvre déjà, rattaché à la
  carte du worker.
- **Les échéances** : la page montre déjà la pastille ; le chef ne les mentionne plus dans le chat
  (aujourd'hui « une fois par jour, dans la prochaine réponse ») mais dans le dernier état de la
  carte, une fois l'échéance atteinte.
- **Les réponses de la page** : `chef-board wait replies` en fond, la transmission et
  `point forwarded` (§ 3).
- **Le relecteur** rend toujours son rapport au chef ; le chef en transmet le verdict à la session
  assignée, qui l'intègre au dernier état de sa carte.

### 5. Les sessions écrivent l'état de leur carte

Changement proposé à `~/.claude/roles/worker.md`, dans la même PR dotfiles :

- À chaque nouvelle qui compte pour Gabriel (conception publiée, PR ouverte, retouches faites,
  bloqué, prêt pour la fusion), la session réécrit le dernier état de sa carte, selon le § 1.
- Ses points portent `--item <carte>`.
- Une session sans carte n'a pas lieu d'être : tout ce qui se fait est une carte (décision du
  05/12, `chef.md` : « Everything to do is a card »). Le chef crée la carte avant de lancer une
  petite tâche ; un relecteur travaille sur la carte qu'il relit (`--item` de sa ligne de
  session), dont la session assignée tient l'état.
- Le verdict d'une relecture, que le chef lui transmet, entre dans le dernier état de sa carte.
- Le rapport au chef ne change pas de forme ; son « résultat » peut reprendre le dernier état mot
  pour mot plutôt que d'écrire deux textes.

### 6. La page

**Kanban, carte repliée** : la première ligne du dernier état, son heure, la pastille « nouveau »
s'il y a lieu, et un repère s'il a un point ouvert. La phrase `now` de la session assignée, que la carte montre aujourd'hui, n'y paraît
plus quand la carte a un dernier état *(choix de la session : deux phrases d'état qui disent
presque la même chose, et la plus ancienne induit en erreur)*.

```
┌ Contradictions sans recharger ─────── En cours · revue ┐
│ ● nouveau · 23 h 09                                    │
│ Relecture : une retouche, contradictions-sse corrige.  │
│ ? 1 point t'attend                                     │
└────────────────────────────────────────────────────────┘
```

**Carte ouverte** (le détail existant) : le dernier état entier, le bouton « lu », puis ses points
ouverts avec leur zone de réponse, puis le texte de la carte et sa note comme aujourd'hui.

```
┌ Contradictions sans recharger ─────── En cours · revue ┐
│ ● nouveau · 23 h 09 · par chef                    [lu] │
│ Relecture : une retouche, contradictions-sse corrige.  │
│ À corriger : après un redémarrage du serveur, une      │
│ mention périmée reste affichée jusqu'au rechargement.  │
│ Décidé sans toi : le délai de 2 min 30 reste tel quel. │
│ Vérifié : linter et tests verts, mention reçue 115 s   │
│ après la fusion avec un faux GitHub. Non vérifié : sur │
│ ta page.   PR #131                                     │
│ ┄ T'attend ┄                                           │
│ En-têtes de projet : (1) « (0) », (2) « (0 + 2 en      │
│ attente) », (3) tel quel. Ma recommandation : (2).     │
│ [ ta réponse…                          ] [Envoyer]     │
│ Toi, 23 h 12 : (2) · transmise à glisser-clair-3       │
└────────────────────────────────────────────────────────┘
```

**Projets** : chaque projet compte ses cartes nouvelles (« 3 nouvelles ») ; un clic ouvre le kanban
du projet. **Onglet** : le favicon garde le compte des points ouverts, sans les cartes nouvelles
*(choix de la session : le compte de l'onglet dit ce qui t'attend, pas ce qui a bougé)*.

**« T'attend »** : chaque point montre le titre de sa carte, et la même zone de réponse que sur la carte *(choix de la session : un seul rendu du point, aux deux endroits)*.

## Ce qui chevauche d'autres cartes

- **`chef-ecrire-depuis-page`** (à valider) : la réponse à un point, et le réveil du chef par la
  CLI, sont pris ici. Il lui reste : une consigne à une session, un commentaire sur une session,
  les réveils sur les gestes du backlog. Son texte est à réduire d'autant, par le chef.
- **`chef-permettre-aux-sessions-au-chef-de-signaler-quand-une-carte-a`** (à valider) : le point
  rattaché à sa carte y répond en partie (« lier un point à une carte permettrait peut-être de
  résoudre ? ») ; reste la trace d'une carte prête que le chef ne prend pas faute de détails.
- **`chef-mode-pause`** (session `pause-chef`, en construction) : **passe en premier** *(décidé par
  le chef)*. Il prend la migration 10 de la base ; ce travail prend les 11 et 12 et se rebase sur
  lui (tests de migration compris). Sa PR dotfiles fusionne avant celle-ci, qui se rebase. Le réveil
  du § 3 pourrait servir à la sortie de pause.

## Découpage proposé pour le plan

Chaque tâche livrable seule, dans cet ordre (le plan, `docs/plans/2026-12-05-flux-chef.md`, coupe la première en deux : cartes, puis points) ; le chef ne se tait qu'une fois la page prête à
porter les nouvelles.

1. **Domaine, base et CLI** : dernier état et « lu » sur les cartes, carte et réponses sur les
   points, `item status`, `point open|edit --item`, `point forwarded`, `wait replies` ; deux
   migrations de la base, une par tâche du plan (les cartes existantes sans état, les points sans
   carte).
2. **Page** : dernier état et « nouveau » sur le kanban et dans la carte ouverte, bouton « lu »,
   points sur leur carte, zone de réponse, compte des nouvelles par projet, carte dans
   « T'attend ».
3. **`worker.md` et `chef.md`** (PR dans `Crocmagnon/dotfiles`, la source chezmoi
   `~/.local/share/chezmoi` : `dot_claude/agents/chef.md` et `dot_claude/roles/worker.md`,
   fusionnée par Gabriel) : § 4 et § 5. Elle fusionne après celle de `chef-mode-pause` et se
   rebase sur elle. Après la fusion, le chef en cours la lit au prochain démarrage (passation).

**Déploiement** *(d'après la pratique en place)* : le déploiement depuis `main` installe ensemble
le serveur et `chef-board` et redémarre le service. Chacune des deux migrations passe ainsi d'un
coup, à son propre déploiement, et un binaire plus ancien qui refuse la base plus récente ne reste
pas en service. La PR dotfiles ne fusionne qu'une fois les deux premières tâches déployées : `chef.md` appelle
des commandes que la CLI doit déjà connaître.

**Mesure du succès**, une semaine après la PR dotfiles, avec le même relevé que plus haut : la part
des mots du chef qui ne répondent pas à Gabriel, de 50 à 70 % vers presque rien ; le nombre de réponses
de Gabriel données sur la page plutôt que dans le chat.

## Laissé au plan et à la construction

- Les noms exacts des champs, routes et options, la migration de schéma.
- La forme exacte de `wait replies` (intervalle de sonde, sortie JSON, délai éventuel).
- La mise en forme de la page, dans le style existant (verre dépoli, thème du système).
- Le rendu du dernier état : texte brut avec liens cliquables, comme le texte des cartes.
