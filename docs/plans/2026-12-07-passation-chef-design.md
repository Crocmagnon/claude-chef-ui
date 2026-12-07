# La passation du chef par le serveur : conception

Carte : `chef-le-serveur-gere-la-passation-d-un-chef`. Session de conception : `passation-chef`,
07/12. Statut : **en attente de la décision de Gabriel** (point `passation-chef-approche`). Pas de
code avant.

## Intention

Gabriel (carte, 06/12) : « idéalement la passation d'un chef se fait complètement automatiquement
sans mon intervention, ou bien a minima avoir des boutons qui permettent de le faire depuis la ui
sans avoir besoin d'un terminal ».

Aujourd'hui, une passation coûte à Gabriel deux gestes, dont un dans un terminal : dire oui à la
proposition du chef, puis relancer `chef` depuis le dossier du board. Le but est de n'en laisser
aucun (relève automatique), et au pire un clic sur la page.

## Comment ça marche aujourd'hui

Section « Handing over » de `~/.claude/agents/chef.md` (source dans les dotfiles) :

1. Le chef propose la passation dans son mot (un jour de travail, ou un contexte long : le hook
   d'âge de session le lui dit) et **attend le oui de Gabriel**.
2. Il écrit `## Passation` dans `BOARD.md` (`~/Projects/github.com/Crocmagnon/chef-board`) : ce
   que la base ne tient pas (consignes données dans la session, dernier mot à chaque worker). Il
   committe.
3. Il arrête `chef-board wait board`, puis s'arrête lui-même (`claude stop <id>`).
4. **Gabriel, dans un terminal**, lance la fonction fish `chef` depuis le dossier du board : elle
   refuse (sauf « o ») si un chef vit encore, supprime (`claude rm`) les chefs en arrière-plan
   arrêtés, puis lance `claude --agent chef -n chef "Reprends depuis BOARD.md, section Passation."`.
5. Le nouveau chef garde le nom `chef` : les workers n'ont rien à savoir. S'il voit plusieurs
   `chef`, il vérifie être le seul vivant et met son id à jour (`chef-board chef set --session-id`).

Faits utiles du serveur (v0.12.0) :

- Il lit déjà `claude agents --json --all` (adaptateur `claudecli`) : il sait quel `chef` vit, son
  id, s'il est occupé (`status`).
- Il lance déjà `claude attach <id>` dans un pseudo-terminal (adaptateur `ptyterm`), derrière un
  verrou : connexion Authelia de moins de 12 h avec second facteur
  (`docs/plans/2026-12-06-terminal-design.md`).
- La page écrit déjà des gestes (valider, renvoyer, pause, limite) que le chef reçoit par
  `chef-board wait board`, regroupés, 15 s après le dernier.
- Le chef vivant tourne en arrière-plan (`kind: background`), donc `claude attach` l'ouvre, y
  compris depuis le terminal de la page.

## Objectifs, non-objectifs, anti-objectifs

- **Objectifs**
  - Une relève sans Gabriel : le chef la déclenche lui-même quand elle est due, à un moment calme.
  - Un bouton sur la page pour demander une relève tout de suite, sans terminal.
  - Un bouton pour lancer un chef quand il n'y en a plus (mort, arrêté, quota), sans terminal.
  - Voir sur la page où en est une relève, et pourquoi elle a échoué si elle échoue.
- **Non-objectifs**
  - Changer ce que contient la passation (`## Passation` de `BOARD.md`) ou le démarrage d'un chef.
  - Lancer d'autres sessions que le chef depuis la page (workers, relecteurs).
  - Le bureau : la relève ne vaut que là où tournent le board et son serveur.
- **Anti-objectifs**
  - Deux chefs vivants en même temps, même quelques secondes : les workers écrivent à `chef` par
    son nom.
  - Une relève qui coupe Gabriel au milieu d'un échange avec le chef.
  - Une boucle de relèves (un chef neuf qui se croit déjà trop vieux).
  - Une page qui permette à qui la vole de lancer autre chose qu'un chef, avec autre chose que la
    consigne fixe.
  - Plus de sollicitations pour Gabriel (`docs/vision.md`).

## Approches

### A. Le serveur mène la relève ; le chef ou un bouton la déclenche (recommandée)

Une seule mécanique de relève, dans le serveur, que trois déclencheurs démarrent :

```
déclencheur                chef sortant                    serveur
───────────                ────────────                    ───────
relève due (hook) ──┐
bouton « Nouveau     ├──▶  écrit ## Passation, committe,
chef » (geste)  ────┘      chef-board chef handover ready ─▶ attend qu'il soit inactif
                           (fin de son tour)                 claude stop <ancien>
                                                             claude rm <chefs arrêtés avant lui>
                                                             claude --bg --agent chef -n chef
                                                               "Reprends depuis BOARD.md…"
                                                             (dossier du board)
bouton « Lancer un chef »  (aucun chef vivant) ────────────▶ claude --bg --agent chef -n chef …
```

- **Relève automatique** : quand la relève est due, le chef n'attend plus le oui ; il attend un
  moment calme (fin d'un tour, aucun geste ni réponse en attente, pas de message de Gabriel depuis
  30 min), écrit la passation, la committe et marque la relève prête. Il le dit dans son mot :
  « Relève faite à 14 h 32 ».
- **Bouton « Nouveau chef »** : un geste `handover` de plus, reçu par `wait board` comme les
  autres ; le chef fait la même chose que pour une relève automatique, sans attendre de moment
  calme.
- **Bouton « Lancer un chef »**, affiché seulement quand aucun `chef` ne vit : le serveur lance
  directement un chef, qui démarre comme sur tout démarrage (avec la passation si elle reste dans
  `BOARD.md`).
- **Le serveur seul arrête l'ancien et lance le nouveau**, dans cet ordre : jamais deux chefs
  vivants. Le chef n'a plus à s'arrêter lui-même.

Pour : une seule mécanique, ordonnée et observable (états en base, journal) ; marche aussi quand
le chef est mort, qui est le cas où Gabriel a le plus besoin d'un bouton. Contre : le serveur lance
des sessions, donc une nouvelle surface de sécurité (voir « Garde-fous ») ; trois morceaux à
changer (serveur, CLI, `chef.md`).

### B. Le chef lance lui-même son successeur ; le bouton n'est qu'un geste

Le chef, une fois la passation écrite, lance `claude --bg --agent chef -n chef "…"` puis s'arrête.
Le bouton « Nouveau chef » est un geste ; le serveur ne lance rien.

Pour : presque rien côté serveur, seul `chef.md` change vraiment. Contre : deux chefs vivants
quelques secondes (le successeur démarre avant l'arrêt de l'ancien : il faudrait qu'il attende) ;
**aucun recours sans terminal quand le chef est mort ou bloqué**, alors que c'est le premier besoin
d'un bouton ; la relève se passe dans une session, moins visible.

### C. Des boutons seulement, le oui de Gabriel reste

Comme A, sans relève automatique : le chef propose toujours la relève, Gabriel clique « Nouveau
chef ». Pour : rien ne change sans lui. Contre : ne répond qu'au « a minima » de la demande ; un
geste de Gabriel par relève.

### Écartée : le serveur décide seul du moment

Le serveur déclencherait la relève sur un seuil (âge, taille du contexte). Il ne sait pas juger un
moment calme dans la conversation du chef, et le hook d'âge de session le dit déjà au chef.

## Recommandation : A

A est la seule approche qui tienne les deux moitiés de la demande (sans intervention, et des
boutons) et qui sauve le cas du chef mort. B est moins de travail mais garde un terminal pour ce
cas et ouvre une fenêtre à deux chefs. C est A sans la partie « automatique » : on peut l'avoir en
premier en livrant A dans l'ordre ci-dessous, et s'arrêter là si Gabriel le préfère.

## Conception de A

### États d'une relève

Une relève est une ligne en base (table `handovers`), visible sur la page et dans
`chef-board get` :

| État | Qui l'écrit | Sens |
|---|---|---|
| `requested` | la page (bouton « Nouveau chef ») | Gabriel demande une relève ; le chef est réveillé par `wait board`. |
| `ready` | le chef sortant (`chef-board chef handover ready`) | passation écrite et committée ; relève automatique : cet état est le premier. |
| `stopping` | le serveur | il a attendu que l'ancien chef soit inactif et l'arrête. |
| `launching` | le serveur | l'ancien est arrêté ; il lance le nouveau. |
| `done` | le serveur | le nouveau `chef` vit ; son id est noté. |
| `failed` | le serveur | avec la raison (l'ancien ne s'arrête pas, le lancement échoue, aucun nouveau `chef` après 2 min). |

Une seule relève ouverte à la fois. Le lancement direct (« Lancer un chef ») passe par les mêmes
états à partir de `launching`.

### Ce que fait le serveur

- Sur `ready` : attendre que l'ancien chef soit inactif (`status` de `claude agents --json`),
  2 min au plus ; puis `claude stop <ancien>`, et attendre qu'il ne vive plus.
- Avant de lancer : supprimer (`claude rm`) les `chef` en arrière-plan arrêtés **sauf le plus
  récent**, pour garder l'ancien chef lisible (`claude attach`) jusqu'à la relève suivante. La
  fonction fish actuelle les supprime tous ; garder le dernier aide à retrouver ce qu'une passation
  aurait oublié. (Mon choix, à vérifier : qu'un `chef` arrêté ne gêne pas l'envoi par nom aux
  `chef` vivant. Sinon, tout supprimer comme aujourd'hui.)
- Lancer, dans le dossier du board (configuration du serveur, comme le chemin de la base) :
  `claude --bg --agent chef -n chef "Reprends depuis BOARD.md, section Passation."`. La commande
  est fixe : rien de ce que la page envoie n'y entre.
- Vérifier qu'un `chef` vit dans les 2 min, noter son id, passer à `done`.
- Journaliser chaque étape (id ancien, id nouveau, durées, erreurs).

### Garde-fous

- **Un seul chef vivant** : le serveur ne lance que si aucun `chef` ne vit (vérifié juste avant le
  lancement), et c'est lui qui arrête l'ancien.
- **Pas de boucle** : un chef de moins d'une heure ne déclenche pas de relève automatique ; le
  serveur refuse un lancement moins de 5 min après le précédent ; une relève en échec n'est pas
  relancée seule.
- **Moment calme** : la relève automatique attend la fin d'un tour sans geste, réponse ou message
  de Gabriel en attente, et 30 min sans message de Gabriel dans la session du chef. Le bouton passe
  outre (c'est Gabriel qui le demande).
- **Le chef ne répond pas** à un `requested` (bloqué, mort entre deux) : après 10 min, la page le
  dit et propose « Arrêter et relancer », qui fait la relève sans passation neuve.
- **Sécurité des boutons** : les deux boutons qui lancent une session passent par le même verrou
  que le terminal (connexion Authelia de moins de 12 h avec second facteur, ou la machine
  elle-même) et la même protection des écritures de la page. « Lancer un chef » et « Arrêter et
  relancer » demandent une confirmation ; « Nouveau chef » aussi. Le risque reste plus faible que
  celui du terminal, qui donne déjà toute la session : ici la commande et la consigne sont fixes.

### Sur la page

- Dans le tiroir de droite, bloc « Chef » : id du chef vivant et son âge, bouton « Nouveau chef »
  (ou « Lancer un chef » s'il n'y en a pas).
- Une relève en cours se voit dans le bandeau : « Relève : passation écrite, arrêt de l'ancien
  chef… », puis « Nouveau chef lancé à 14 h 32 » pendant une heure ; un échec reste affiché avec
  sa raison et le bouton qui convient.

```
┌ Chef ─────────────────────────────┐
│ chef 5bb29648 · vivant depuis 6 h │
│ [ Nouveau chef ]                  │
└───────────────────────────────────┘
bandeau : ⟳ Relève · passation écrite · arrêt de l'ancien chef…
```

### Ce qui change dans `chef.md` (PR dotfiles, relue et fusionnée par Gabriel)

- « Handing over » : plus de oui à attendre ; relève au moment calme ; dernier geste du tour :
  `chef-board chef handover ready` ; plus de `claude stop` de soi-même.
- « Page wake-ups » : le geste `handover` déclenche la même suite, sans attendre de moment calme.
- Au démarrage : pas de relève automatique dans la première heure.
- La fonction fish `chef` reste pour le terminal, inchangée.

### Ordre de livraison

1. Serveur et CLI : table `handovers`, `chef-board chef handover ready`, la relève menée par le
   serveur, le bouton « Lancer un chef » (utile seul : le chef mort).
2. Le bouton « Nouveau chef » et le geste `handover`, avec la PR dotfiles qui apprend au chef à le
   traiter et à marquer la relève prête (c'est l'approche C).
3. La relève automatique dans `chef.md` (PR dotfiles).

## Laissé au constructeur

- Le nom exact des routes, de la table et des sous-commandes.
- Les délais (2 min, 10 min, 5 min, 1 h, 30 min) en configuration du serveur, avec ces valeurs par
  défaut.
- La façon de détecter « 30 min sans message de Gabriel » côté chef (transcript, horodatage du
  dernier message utilisateur).

## Questions pour Gabriel

Point `passation-chef-approche` : A, B ou C (recommandation : A, livrée dans l'ordre ci-dessus).
