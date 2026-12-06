# Renvoi d'une carte « à tester » par le chef ou la session — conception

Carte : `chef-autoriser-le-chef-a-renvoyer-une-carte-en-implementation`. Session de conception :
`renvoi-chef`, 06/12.

## Intention

Gabriel donne parfois ses retours d'essai dans le chat, avec des captures d'écran : c'est plus
simple pour lui que la note du bouton « Renvoyer » de la page. Le chef transmet ces retours à la
session, mais la carte reste « à tester » : le tableau ment, et rien ne dit qu'elle a été renvoyée.

Sa demande (06/12) : « autoriser le chef ou une session à renvoyer une carte en implémentation ».
Le chef, ou la session assignée à la carte, la fait passer de « à tester » (`trial`) à « en
construction » (`build`), avec une note, quand Gabriel a donné ce retour, sans qu'il clique.

## Objectifs, non-objectifs, anti-objectifs

- **Objectifs**
  - Le chef et la session assignée peuvent faire `trial → build`, note obligatoire.
  - La page dit que la note est le retour de Gabriel et qui l'a relayé, et quand la carte a été
    renvoyée.
  - Au passage, la note d'un renvoi fait depuis la page reste « Ta note » au-delà d'une heure (le
    défaut décrit plus bas).
- **Non-objectifs**
  - Sortir une carte de « à valider » : cela reste à Gabriel seul.
  - `trial → done` (« Vu ») par le chef sur un « c'est bon » du chat : non demandé. Si Gabriel le
    veut, ce sera une autre carte.
  - Joindre les captures à la carte : la note est une ligne, les captures passent à la session par
    message, comme aujourd'hui.
- **Anti-objectifs**
  - Un renvoi sans retour de Gabriel : une session qui juge son propre travail insuffisant le dit
    dans son état ou ouvre un point, elle ne renvoie pas sa carte.
  - Une page qui fait passer les mots du chef pour ceux de Gabriel, ou l'inverse.
  - Un renvoi transmis deux fois à la session.
  - Plus de sollicitations pour Gabriel (`docs/vision.md`).

## Aujourd'hui

- `transitions` (`internal/domain/board/items.go`) : `{ItemTrial, ItemBuild}: byGabriel` seulement.
  `MoveItem` exige une note non vide pour ce passage, et `journal` écrit un geste `sendback` avec la
  note, au nom de la page seulement (`as == Gabriel`).
- La CLI refuse déjà `--as gabriel` sur les cartes (`internal/adapters/cli/run.go`) : personne ne
  peut écrire en son nom.
- Le geste `sendback` non traité réveille le chef (`wait board`). Il est le seul repère de la note à
  transmettre (`docs/plans/2026-12-06-reveil-gestes-design.md`) : le chef ne transmet une note de
  renvoi que depuis ce geste, jamais en la lisant sur la carte.
- La page (`internal/adapters/httpui/page/index.html`) :
  - `sentBack(it)` vaut vrai pour une carte en construction qui a un geste `sendback` dans le
    tableau ;
  - `noteLabel` affiche « À tester » en `trial`, « Ta note » si `sentBack`, « Note du chef » sinon ;
  - `noteOnFace` garde la note d'un renvoi sur la face, et efface les autres notes dès qu'un état
    est écrit après le dernier changement d'état ;
  - `sendbackLine` dit où en est le renvoi : en attente du chef, retenu, pris par le chef à 9 h 32.
- **Défaut existant** (lu dans le code, pas observé sur la page) : le tableau ne garde les gestes
  traités qu'une heure (`gestureWindow`, `internal/adapters/httpui/board.go`). Une heure après la
  prise en charge d'un renvoi de Gabriel, `sentBack` devient faux : sa note s'affiche « Note du
  chef », puis quitte la face dès que la session écrit un nouvel état.

## Approches considérées

| | Ce qui change | Ce que montre la page | Pour / contre |
|---|---|---|---|
| A | Seul le passage `trial → build` est ouvert au chef et à la session | « Note du chef » | Minime, mais les mots de Gabriel passent pour ceux du chef |
| **B (choisie)** | Le passage est ouvert, et la carte retient qui a posé sa note et si c'est un renvoi ; rien n'est ajouté au journal des gestes | « Ton retour (chat, relayé par le chef) : … » et « renvoyée par le chef à 10 h 12 » | Fidèle et durable ; le journal reste celui des gestes de la page ; corrige le défaut d'une heure ; une colonne de plus dans la base |
| C | Un geste `sendback` est écrit au nom du chef, déjà marqué traité | « renvoi pris par le chef à … » | Réutilise la ligne existante, mais elle disparaît au bout d'une heure, et le journal mêle les gestes de Gabriel et ceux du chef |

**Décision de Gabriel (06/12, sur la page) : « ok B, la session peut le faire ».** Le passage est
donc ouvert au chef et à la session assignée.

## Conception

### Domaine (`internal/domain/board`)

- `transitions` : `{ItemTrial, ItemBuild}: byGabriel | byChef | byAssignee`. « La session » est la
  session assignée à la carte (`actorBits`), aucune autre ; la règle d'aujourd'hui sur la note
  obligatoire vaut pour tous.
- `Item` gagne trois champs, posés ensemble par chaque `MoveItem` qui reçoit une note :
  - `NoteBy string` : qui a posé la note (`gabriel`, `chef` ou le nom de la session) ;
  - `NoteAt time.Time` : quand, le même instant que le `StateAt` posé par ce déplacement ;
  - `NoteSendback bool` : la note vient d'un passage `trial → build`, c'est donc le retour de
    Gabriel, écrit par lui depuis la page (`NoteBy == gabriel`) ou relayé par `NoteBy`.

  Une note posée par un autre déplacement les réécrit tous trois (`NoteSendback` faux). Un
  déplacement sans note ne les touche pas, pas plus que la note : ils décrivent toujours la note
  en place, qui reste le retour de Gabriel après `build → review → build`. Une carte sans note les
  a vides : une note vide posée par un déplacement (`--note ""`, hors renvoi) les efface tous
  trois.
- **Renvoi en cours** : la carte est en construction, `NoteSendback` est vrai et `NoteAt` est égal
  à `StateAt`. Le renvoi est donc le dernier passage en construction. Après `build → review →
  build` ou `build → ready → build` sans note, `StateAt` avance et le renvoi n'est plus en cours :
  la note garde son libellé (c'est toujours le retour de Gabriel), mais elle n'est plus traitée
  comme un renvoi sur la face (voir la page). La page calcule ce prédicat ; aucun champ de plus.
  Limite connue, acceptée : la page compare les deux dates à la seconde, si bien qu'un aller-retour
  `build → review → build` dans la même seconde que le renvoi la laisse le croire encore en cours.
- Une note faite seulement d'espaces vaut une note vide : refusée pour un renvoi, et elle efface la
  note et ses trois champs pour un autre déplacement.
- **Aucun geste** pour un renvoi du chef ou de la session : `journal` n'écrit déjà qu'au nom de
  Gabriel, rien à changer. Le chef n'est pas réveillé, et il ne retransmet pas un retour qu'il a
  lui-même relayé, ou que la session tient de Gabriel.
- Une carte en `trial` sans assigné (carte migrée) : le chef la renvoie avec `--assignee`, déjà
  permis vers `build`. La session ne peut pas, n'étant pas assignée.
- Le renvoi ne démarre pas de carte : ni la limite de sessions ni la pause démarrage ne s'y
  appliquent, comme pour le renvoi de la page. La pause complète ne bloque rien dans le domaine
  (voir les consignes plus bas).
- Le texte de refus de `checkMove` découle de `who.String()` : « à faire par Gabriel, depuis la
  page ou le chef ou la session assignée ». Rien à écrire à la main.

### Base (`internal/adapters/sqlitestore`)

- Migration : `ALTER TABLE items ADD COLUMN note_by TEXT NOT NULL DEFAULT ''`, `note_at` (même
  forme), `note_sendback INTEGER NOT NULL DEFAULT 0`.
- **Rattrapage, dans la même migration** : pour chaque carte dont la note non vide est celle de son
  dernier geste `sendback`, poser `note_by = 'gabriel'`, `note_sendback = 1` et `note_at` à la date
  de ce geste. Les renvois faits depuis la page avant la migration gardent ainsi « Ta note ». Les
  autres notes restent sans auteur, et la page les traite comme aujourd'hui.
- Limite du rattrapage : la table `gestures` est purgée après 30 jours. Une carte renvoyée il y a
  plus longtemps n'a plus son geste, n'est pas rattrapée et garde « Note du chef », comme
  aujourd'hui.
- `note_at` se compare à `state_at` : tous deux viennent du même instant, écrits au même format.

### Export, import, JSON

- Les trois champs suivent les autres champs de la carte dans l'export et l'import du tableau
  (`Import`, `checkImportedItem`), et dans le JSON de la page (`noteBy`, `noteAt`, `noteSendback`,
  omis quand ils sont vides).
- Ce que `checkImportedItem` refuse : l'un des trois champs posé sans que la note soit non vide et
  que `NoteBy` et `NoteAt` soient posés tous deux. Cela couvre une note vide avec un champ posé,
  `NoteSendback` sans `NoteBy`, et un `NoteAt` seul. Il refuse aussi un `NoteBy` qui ne passe pas
  `checkID`, et un `NoteAt` futur au-delà de la tolérance (`checkNotFuture`, comme les autres
  dates). Une note sans aucun des trois champs reste acceptée : c'est une carte d'avant ce
  changement.
- `importItems` ramène `NoteAt` à maintenant quand il est légèrement futur, comme `StateAt` : sans
  cela, un renvoi importé aurait `NoteAt` différent de `StateAt` et ne serait plus en cours.

### Page

Sketch d'une carte relayée, en construction :

```
┌──────────────────────────────────────────────┐
│ [frise d'étapes]                             │
│ Boutons d'action plus fins                   │   (titre de la carte)
│ renvoyée par le chef à 10 h 12               │   (ligne « k-why »)
│ Ton retour (chat, relayé par le chef) :      │
│   le bouton déborde sur mobile, voir capture │
│ boutons-fins  run  depuis 10 h 12  #173      │
└──────────────────────────────────────────────┘
```

- **Libellé de la note** (`noteLabel`), au premier cas qui s'applique :

  | Cas | Libellé |
  |---|---|
  | carte en `trial` | « À tester » (inchangé) |
  | `noteSendback` et `noteBy == gabriel` | « Ta note » (inchangé) |
  | `noteSendback` et `noteBy == chef` | « Ton retour (chat, relayé par le chef) » |
  | `noteSendback` et `noteBy` une session | « Ton retour (relayé par ‹session›) » |
  | `noteBy == gabriel` (note d'Écarter) | « Ta note » |
  | `noteBy` une session | « Note de ‹session› » |
  | sinon (`chef`, ou note d'avant la migration) | « Note du chef » (inchangé) |

  Le libellé ne dépend que des champs de la note, pas de l'état : il dit de qui sont les mots.
  `sentBack(it)` devient le prédicat du renvoi en cours :
  `it.state === "build" && it.noteSendback && it.noteAt === it.stateAt`. Il ne dépend plus du
  geste, ce qui corrige le défaut d'une heure. Le titre « Ta note » / « Note du chef » du Détail
  suit le même libellé.
- **Sur la face** (`noteOnFace`) : la note d'un renvoi en cours, relayé ou non, reste sur la face
  comme aujourd'hui. Hors renvoi en cours, elle suit la règle des autres notes : elle s'efface
  devant un état écrit après le dernier changement d'état.
- **Ligne du renvoi** (`sendbackLine`), seulement pendant un renvoi en cours :
  - un renvoi de la page garde ses lignes d'aujourd'hui, tirées du geste ;
  - un renvoi relayé (`noteBy` autre que `gabriel`) affiche « renvoyée par le chef à 10 h 12 » (ou
    « par ‹session› »), l'heure tirée de `noteAt`, jusqu'au prochain état écrit sur la carte après
    `noteAt` : la même règle que « renvoi pris par le chef à … ». Pas d'alerte de retard : il n'y
    a rien à prendre ;
  - en pause complète, un renvoi relayé par le chef affiche « renvoyée par le chef à 10 h 12,
    retenue pendant la pause complète », comme « renvoi retenu » pour un renvoi de la page. Un
    renvoi relayé par une session n'est pas retenu : Gabriel lui a parlé directement, elle
    travaille.
  - Limite assumée : sans geste, la page ne sait pas quand le chef a transmis un renvoi retenu.
    Après la reprise, la ligne redevient « renvoyée par le chef à … » ; la transmission repose
    sur la consigne de reprise du chef.
- Le point « nouveau » ne change pas : un renvoi relayé n'apprend rien à Gabriel, qui a donné le
  retour.

### CLI

- `item move` ne change pas. Son usage ajoute une phrase : `trial → build` (renvoi) demande
  `--note`, et se fait par le chef ou la session assignée sur un retour de Gabriel, jamais à leur
  initiative.

### Consignes (dotfiles, source chezmoi)

> [!WARNING]
> Rien n'empêche une session de se renvoyer sa propre carte sans retour de Gabriel. Le code ne
> peut pas savoir si Gabriel a vraiment donné un retour : le garde-fou est une consigne, et la
> page montre qui a renvoyé.

- **`dot_claude/agents/chef.md`**
  - Le passage « Only the user takes a card out of `validate` and out of `trial` » devient : seul
    Gabriel sort une carte de « à valider », et de « à tester » vers « fait ». Le chef renvoie une
    carte de « à tester » en construction quand Gabriel a donné son retour dans le chat (texte ou
    captures), jamais de lui-même :
    `item move <id> build --as chef --note "<le retour de Gabriel, en une ligne, ses mots autant que possible>"`.
    Puis il transmet le retour complet à la session assignée (captures comprises, par leur
    chemin), ou la réassigne si elle est arrêtée, comme pour un renvoi de la page.
  - Un renvoi relayé n'écrit pas de geste : il n'y a rien à marquer traité.
  - En pause complète : le chef renvoie quand même la carte (le tableau dit vrai), mais ne transmet
    rien. Il inscrit le retour dans la liste de `## Passation` des renvois retenus, et le transmet
    à la reprise. Une session à qui Gabriel parle directement travaille : c'est son geste.
- **`dot_claude/roles/worker.md`** (la phrase « seul Gabriel la sort de `validate` ou de `trial` »)
  - Seul Gabriel sort une carte de « à valider », et de « à tester » vers « fait ».
  - Quand Gabriel te donne dans ta session son retour sur ta carte en « à tester », renvoie-la
    toi-même :
    `chef-board item move <carte> build --as <nom> --note "<son retour en une ligne>"`, puis
    réécris le dernier état de la carte.
  - Jamais sans retour de Gabriel.
  - Un retour que le chef te transmet a déjà renvoyé la carte : ne la déplace pas.

## Découpage

Deux PR, dans cet ordre :

1. **Code** (ce dépôt) : domaine, migration avec rattrapage, export et import, JSON, page, usage de
   la CLI, entrée de `CHANGELOG.md`.
   - Tests d'abord, dont deux qui reproduisent un défaut et échouent avant la correction :
     - le défaut d'une heure : page avec un renvoi de Gabriel dont le geste est sorti du tableau,
       libellé attendu « Ta note » ;
     - le renvoi collant : un renvoi de Gabriel, puis `build → review → build` sans note, en moins
       d'une heure. Aujourd'hui le geste est encore dans le tableau, et la note reste sur la face
       comme un renvoi. Attendu : aucune ligne de renvoi, et la note suit la règle des autres notes.
   - Tests du domaine :
     - le chef et la session assignée renvoient ; une autre session est refusée ;
     - la note reste obligatoire pour tous ;
     - aucun geste au nom du chef ou de la session ; le renvoi de la page écrit toujours son
       geste ;
     - les trois champs sont posés avec `NoteAt == StateAt`, gardés par un déplacement sans note,
       réécrits par la note suivante ;
     - les refus de l'import.
   - Tests de la base : la migration et le rattrapage.
   - Tests de la page :
     - le tableau des libellés ;
     - la ligne « renvoyée par », sa forme « retenue » en pause complète ;
     - le renvoi qui n'est plus en cours (`noteAt` différent de `stateAt`).
2. **Consignes** (dépôt dotfiles) : `chef.md` et `roles/worker.md`. À fusionner par Gabriel, après
   le déploiement de la première : sinon le chef essaierait une commande que le serveur refuse.

Essai, une fois les deux en place : sur une carte réelle en « à tester », Gabriel donne un retour
en chat ; le chef la renvoie ; la page montre la ligne et le libellé ; la session reçoit le retour
une seule fois.

## Laissé au constructeur

- Le nom exact des colonnes et des champs JSON, et la place du rattrapage dans `schema.go`, en
  suivant les migrations existantes.
- La formulation de l'usage de la CLI.
- Mes choix, que Gabriel peut reprendre :
  - « Note de ‹session› » pour une note posée par une session, au lieu de « Note du chef » qui
    serait faux ;
  - « Ton retour (relayé par ‹session›) », sans « chat », quand la session relaie ;
  - le rattrapage des renvois d'avant la migration ;
  - la conduite en pause complète, et la ligne « retenue » qui ne sait pas quand le chef a transmis ;
  - un renvoi n'est plus en cours dès que la carte repasse en construction par un autre chemin,
    alors que la note garde son libellé.
