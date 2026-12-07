# La passation du chef par le serveur : conception

Carte : `chef-le-serveur-gere-la-passation-d-un-chef`. Session de conception : `passation-chef`,
07/12. Statut : **approche A choisie par Gabriel** (07/12, « l'approche A me convient sur le
principe »), passation dans la base (07/12, « dans la base »). Prochaine étape : le plan
d'implémentation.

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
  verrou : connexion Authelia de moins de 12 h (le second facteur y est encore à trancher,
  `docs/plans/2026-12-06-terminal-design.md`).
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
  - Changer ce que contient la passation (où elle vit est en revanche une question : voir « Où vit
    la passation »).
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

```mermaid
flowchart TD
  H["Relève due (hook d'âge), au moment calme"] --> R
  B["Bouton « Nouveau chef » (geste handover)"] --> R
  R["Chef sortant : enregistre la passation,<br>chef-board chef handover ready"] --> S
  S["Serveur : attend que l'ancien soit inactif,<br>claude stop &lt;ancien&gt;"] --> M
  L["Bouton « Lancer un chef » (aucun chef vivant)"] --> M
  M["Serveur : claude rm des chefs arrêtés avant lui"] --> N
  N["Serveur, dossier du board :<br>claude --bg --agent chef -n chef « Reprends depuis la passation… »"]
```

- **Relève automatique** : quand la relève est due, le chef n'attend plus le oui ; il attend un
  moment calme (fin d'un tour, aucun geste ni réponse en attente, pas de message de Gabriel depuis
  30 min), enregistre la passation et marque la relève prête. Il le dit dans son mot :
  « Relève faite à 14 h 32 ».
- **Bouton « Nouveau chef »** : un geste `handover` de plus, reçu par `wait board` comme les
  autres ; le chef fait la même chose que pour une relève automatique, sans attendre de moment
  calme.
- **Bouton « Lancer un chef »**, affiché seulement quand aucun `chef` ne vit : le serveur lance
  directement un chef, qui démarre comme sur tout démarrage (avec la dernière passation).
- **Le serveur seul arrête l'ancien et lance le nouveau**, dans cet ordre : jamais deux chefs
  vivants. Le chef n'a plus à s'arrêter lui-même.

Pour : une seule mécanique, ordonnée et observable (états en base, journal) ; marche aussi quand
le chef est mort, qui est le cas où Gabriel a le plus besoin d'un bouton. Contre : le serveur lance
des sessions, donc une nouvelle surface de sécurité (voir « Sécurité des boutons »), et le
contrôle d'authentification du terminal à sortir pour des routes `POST` ; un lancement depuis le
service à éprouver d'abord (voir « Environnement du lancement ») ; trois morceaux à changer
(serveur, CLI, `chef.md` et la fonction fish).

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

> [!IMPORTANT]
> Décision de Gabriel (07/12) : « l'approche A me convient sur le principe ».

> [!TIP]
> A est la seule approche qui tienne les deux moitiés de la demande (sans intervention, et des
> boutons) et qui sauve le cas du chef mort. B est moins de travail mais garde un terminal pour ce
> cas et ouvre une fenêtre à deux chefs. C est A sans la partie « automatique » : on peut l'avoir en
> premier en livrant A dans l'ordre ci-dessous, et s'arrêter là si Gabriel le préfère.

## Conception de A

### États d'une relève

Une relève est une ligne en base (table `handovers`), visible sur la page et dans
`chef-board get` :

| État | Qui l'écrit | Sens |
|---|---|---|
| `requested` | la page (bouton « Nouveau chef ») | Gabriel demande une relève ; le chef est réveillé par `wait board`. |
| `ready` | le chef sortant (`chef-board chef handover ready`) | passation enregistrée, `wait board` arrêté ; relève automatique : cet état est le premier. |
| `stopping` | le serveur | il a attendu que l'ancien chef soit inactif et l'arrête. |
| `launching` | le serveur | l'ancien est arrêté ; il lance le nouveau et note l'id que `claude --bg` affiche. |
| `done` | le serveur | ce `chef`-là vit ; son id est noté. |
| `failed` | le serveur | avec la raison (l'ancien reste occupé, ne s'arrête pas, le lancement échoue, l'id lancé n'est pas vivant après 2 min). |

Une seule relève ouverte (ni `done` ni `failed`) à la fois. Le lancement direct (« Lancer un
chef ») passe par les mêmes états à partir de `launching`.

### Le chef sortant

Dans cet ordre, dans un même tour :

1. Finir le traitement des gestes et réponses en cours, jusqu'à `chef-board gesture done`.
2. Enregistrer la passation (voir « Où vit la passation »), avec la liste de pause si une pause
   est en cours (obligatoire avant `ready`).
3. Arrêter `chef-board wait board` (comme aujourd'hui, `chef.md` l. 282).
4. Dernière action du tour : `chef-board chef handover ready`. Le chef ne s'arrête plus lui-même.

Un geste arrivé après l'étape 1 n'est pas marqué fait : le nouveau chef le reçoit de
`chef-board wait board`, qu'il lance à son démarrage, 15 s après la dernière écriture de la page.
Un geste à moitié traité par l'ancien (transmis, pas encore marqué) est transmis deux fois : déjà
accepté par `chef.md` (« mieux deux fois que perdu »).

Si la relève échoue (`failed`) alors que l'ancien chef vit encore, il n'écoute plus la page :
`wait board` est arrêté. La page le dit (« l'ancien chef vit mais n'écoute plus la page ») et
propose « Arrêter et relancer » ; de son côté, un chef qui trouve sa relève en `failed` à son tour
suivant relance `wait board` et le dit dans son mot.

### Où vit la passation

Question de Gabriel (07/12) : « aujourd'hui les passations passent par un fichier committé. ce ne
serait pas pertinent de les faire passer par le serveur plutôt ? le contenu de la passation serait
stocké dans le serveur plutôt qu'un fichier committé ».

Aujourd'hui, `BOARD.md` (276 octets) ne tient plus que `## Vue` (l'adresse de la page) et
`## Passation`, souvent « Rien en cours » : tout le reste du tableau est déjà dans la base
(`~/.local/state/claude-chef-ui/board.db`).

- **Dans la base (recommandé)** : le texte de la passation est une colonne de la relève.
  - Le chef sortant l'envoie avec `chef-board chef handover ready --text -` (sur l'entrée
    standard) ; un texte vide est refusé : la relève ne peut pas partir sans passation.
  - Le nouveau chef la lit avec `chef-board get handover --json` (la dernière relève `done`, son
    texte, l'id de l'ancien chef, et si elle est ancienne, après un « Arrêter et relancer »). La
    consigne fixe du lancement devient « Reprends depuis la dernière passation (chef-board get
    handover). ».
  - La page la montre dans le bloc « Chef » (dernière passation, repliée) : Gabriel voit ce que le
    nouveau chef a reçu.
  - L'historique des relèves, texte compris, reste dans la table : il remplace l'historique git de
    `BOARD.md`. Taille : quelques Ko par relève, négligeable.
  - Plus de commit au milieu d'une relève (le dépôt du board n'a pas de remote : la passation
    n'est que committée, jamais poussée).
  - `BOARD.md` ne garde que `## Vue`. La passation qui s'y trouve à la bascule est reprise une fois
    dans la base (ou abandonnée si c'est « Rien en cours »), et `chef.md` cesse de lire et
    d'écrire `## Passation`.
  - Contre : la base n'a pas de sauvegarde régulière (seulement les copies faites avant une
    migration, `docs/install.md`). Mais elle tient déjà les points, cartes, consignes et notes :
    une base perdue coûte bien plus qu'une passation, et cela relève d'une sauvegarde de la base,
    hors de cette conception.
- **Dans `BOARD.md`, comme aujourd'hui** : rien à migrer ; l'historique est dans git. Mais le
  serveur ne peut pas vérifier qu'une passation a été écrite avant `ready`, la page ne la montre
  pas, et le chef lancé par le service doit pouvoir committer.

> [!IMPORTANT]
> Décision de Gabriel (07/12, point `passation-chef-stockage`) : « dans la base ». Livrée avec la
> relève menée par le serveur (premier temps de l'ordre de livraison) : elle rend la relève
> vérifiable et visible, et retire le commit de la procédure.

### Ce que fait le serveur

- Sur `ready` : attendre que l'ancien chef soit inactif (`status` de `claude agents --json`),
  2 min au plus. Encore occupé après 2 min : `failed` (« l'ancien chef est resté occupé »), pas
  d'arrêt forcé ; la page propose « Arrêter et relancer ». Inactif : `claude stop <ancien>`, puis
  attendre qu'il ne vive plus.
- Avant de lancer : supprimer (`claude rm`) les `chef` en arrière-plan arrêtés, tous, comme la
  fonction fish aujourd'hui. Un chef arrêté ne se garde pas « pour le relire » : `claude attach` le
  reprendrait, et deux chefs vivraient. Sa conversation reste après `claude rm` (`claude --resume`
  la liste) pour retrouver ce qu'une passation aurait oublié. Si `claude rm` refuse (« if it's
  safe »), la relève passe en `failed` avec la raison qu'il donne, sans lancer.
- Avant de lancer aussi : chaque id noté par une relève précédente en `failed` est arrêté puis
  supprimé (`claude stop`, `claude rm`). Si `claude` ne le connaît pas (lancement qui n'a pas
  abouti), il est tenu pour encore capable de démarrer jusqu'à 5 min après son lancement : avant,
  le serveur refuse de lancer et dit pourquoi.
- Lancer, dans le dossier du board (configuration du serveur, comme le chemin de la base) :
  `claude --bg --agent chef -n chef "<consigne fixe : reprendre depuis la passation>"`. La commande
  est fixe : rien de ce que la page envoie n'y entre. Noter l'id affiché.
- Vérifier que **cet id** vit dans les 2 min, passer à `done`. Sinon `failed`, et l'id reste noté
  pour le point précédent.
- Au démarrage du serveur (après un arrêt ou un plantage en pleine relève), réconcilier les
  relèves ouvertes d'après `claude agents --json --all` :
  - `requested` : gardée si l'ancien chef vit, sinon `failed` (« chef absent ») ;
  - `ready` ou `stopping` : la procédure reprend là où elle en était ;
  - `launching` : `done` si l'id noté vit, sinon `failed`.
- Journaliser chaque étape (id ancien, id nouveau, durées, erreurs).

### Environnement du lancement

La fonction fish lance le chef depuis le shell de Gabriel ; le serveur est un service, avec un
`PATH` de service, et `ptyterm` ne passe au processus qu'une liste blanche de variables (`HOME`,
`USER`, `PATH`, `LANG`, `XDG_*`… : ni `SSH_AUTH_SOCK`, ni `DBUS_SESSION_BUS_ADDRESS`, ni variables
de `gh`). Un chef lancé ainsi doit pouvoir faire ce qu'il fait aujourd'hui : committer
dans le board (si la passation reste dans `BOARD.md`), tirer et pousser dans les dépôts de code
(tags de version, clones), appeler `gh` (dont `gh pr merge`) et `chef-board`, lancer des workers,
avec le même mode de permission et un dossier du board déjà approuvé (confiance du dossier).

> [!WARNING]
> Avant tout code : un essai à la main de `claude --bg --agent chef -n chef` lancé depuis le
> service (même unité, même environnement), sur une session jetable, pour établir la liste des
> variables à passer et vérifier le mode de permission et la confiance du dossier. Si un chef
> lancé ainsi ne peut pas travailler comme celui lancé depuis le shell, l'approche A ne tient pas :
> on le saurait là.

### Garde-fous

- **Un seul chef vivant** :
  - le serveur ne lance que si aucun `chef` ne vit **et** après avoir arrêté et supprimé les id
    lancés par une relève précédente en `failed` (voir « Ce que fait le serveur ») ;
  - c'est lui qui arrête l'ancien ;
  - « Lancer un chef » reste permis quand une relève est ouverte, si aucun chef ne vit : la
    relève ouverte passe en `failed` (« remplacée par un lancement direct ») ; c'est le secours
    après un plantage du serveur ;
  - la fonction fish `chef` refuse (sauf « o ») quand une relève est ouverte, comme quand un chef
    vit (`chef-board chef handover status`, petite retouche dotfiles).
- **Pas de boucle** : un chef de moins d'une heure ne déclenche pas de relève automatique ; le
  serveur refuse une relève (automatique, « Nouveau chef » ou « Arrêter et relancer ») moins de
  5 min après le lancement précédent ; une relève en échec n'est pas relancée seule. « Lancer un
  chef » n'a pas cette garde des 5 min (sinon un chef mort à son démarrage bloquerait le secours) :
  seulement celle du chef unique.
- **Moment calme** : la relève automatique attend la fin d'un tour sans geste, réponse ou message
  de Gabriel en attente, et 30 min sans message de Gabriel dans la session du chef. Le bouton passe
  outre (c'est Gabriel qui le demande).
- **Pause** : pas de relève automatique en pause complète (`full`) : la pause se met quand le quota
  manque, et un démarrage de chef en coûte. En pause démarrage (`start`), permise. Le bouton
  « Nouveau chef » marche dans les deux, « Lancer un chef » aussi (un geste de Gabriel ; le chef
  lancé en pause complète ne lance rien). La liste de pause est dans la passation avant `ready`.
- **Le chef ne répond pas** à un `requested` (bloqué, mort entre deux) : après 10 min, la page le
  dit et propose « Arrêter et relancer », qui arrête l'ancien et lance le nouveau sans passation
  neuve. Le nouveau démarre sur l'état de la base (dont la pause et les lignes `en pause`) et sur
  la dernière passation enregistrée, que le serveur marque alors comme ancienne ; ce que l'ancien savait sans l'avoir écrit est
  perdu, et la confirmation le dit.

### Sécurité des boutons

- Les trois boutons qui lancent ou arrêtent le chef (« Nouveau chef », « Lancer un chef »,
  « Arrêter et relancer ») passent par la même exigence que le terminal : une session OIDC
  (Authelia) de moins de 12 h, ou l'auth basic depuis la machine elle-même (`isLocal` ne laisse
  passer que l'auth basic, `gate.go` ; les 12 h ne valent que pour la session OIDC,
  `terminal.go`). Le second facteur reste ce que tranchera le plan du terminal (« à trancher » dans
  `docs/plans/2026-12-06-terminal-design.md`) : ce document ne le suppose pas acquis.
- Ce contrôle vit aujourd'hui dans `terminal.go`, à l'ouverture du websocket ; une route `POST` ne
  l'hérite pas. Il faut le sortir en un contrôle commun aux deux, avec la protection des écritures
  de la page : du travail en plus, compté dans le « Contre » de A.
- Chaque bouton demande une confirmation.
- Risques qui restent, à qui vole une page ouverte depuis moins de 12 h : arrêter et relancer le
  chef (déni de service, borné par la garde des 5 min). Il ne choisit ni la commande ni la
  consigne, et n'écrit pas la passation : le nouveau chef ne lit que ce que l'ancien a écrit.
  Le terminal, derrière le même verrou, donne déjà bien plus (la session entière).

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

### Ce qui change dans `chef.md` et la fonction fish (PR dotfiles, relue et fusionnée par Gabriel)

- « Handing over » : plus de oui à attendre ; relève au moment calme, jamais en pause complète ;
  la suite de « Le chef sortant » ci-dessus ; plus de `claude stop` de soi-même.
- « Page wake-ups » : le geste `handover` déclenche la même suite, sans attendre de moment calme.
  Un geste `handover` dont la relève n'est plus `requested` (faite, en échec, ou remplacée par
  « Arrêter et relancer ») est marqué fait sans rien faire : sinon le nouveau chef, qui le reçoit
  de `wait board`, relancerait une relève.
- Un chef qui trouve sa relève en `failed` relance `wait board` et le dit dans son mot.
- Au démarrage : pas de relève automatique dans la première heure.
- La passation passe dans la base : le chef l'envoie avec `handover ready --text -` et la lit au
  démarrage avec `chef-board get handover --json` ; il ne lit ni n'écrit plus `## Passation`.
- La fonction fish `chef` reste pour le terminal ; elle refuse aussi quand une relève est ouverte.

### Ordre de livraison

0. L'essai à la main du lancement depuis le service (« Environnement du lancement »).
1. Serveur et CLI : table `handovers` (avec le texte de la passation),
   `chef-board chef handover ready|status`, la relève menée par le serveur, le contrôle
   d'authentification commun au terminal et aux routes `POST`, le bouton « Lancer un chef » (utile
   seul : le chef mort).
2. Le bouton « Nouveau chef » et le geste `handover`, avec la PR dotfiles qui apprend au chef à le
   traiter et à marquer la relève prête, et la retouche de la fonction fish (c'est l'approche C).
3. La relève automatique dans `chef.md` (PR dotfiles).

## Laissé au constructeur

- Le nom exact des routes, de la table et des sous-commandes.
- La liste des variables d'environnement à passer au chef lancé, d'après l'essai à la main.
- Les délais (2 min, 10 min, 5 min, 1 h, 30 min) en configuration du serveur, avec ces valeurs par
  défaut.
- La façon de détecter « 30 min sans message de Gabriel » côté chef (transcript, horodatage du
  dernier message utilisateur).

## Questions pour Gabriel

- Point `passation-chef-approche` : A, B ou C. Tranché : A (07/12).
- Point `passation-chef-stockage` : la passation dans la base ou dans `BOARD.md` comme
  aujourd'hui (« Où vit la passation »). Tranché : dans la base (07/12).
