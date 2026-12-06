# Une seule vue : le kanban, avec ce qui lui manque du tableau — conception

Carte : `chef-fusionner-la-vue-tableau-et-backlog`. Session de conception : `vue-fusion`, 06/12.
Maquettes : <https://claude.ai/artifact/5jxqAsN1D7bmbGTdZjeqYP> (la version retenue est en
haut de la page, section « Mise à jour : la variante 2 tient toujours sur une ligne »).

## Intention

La page a deux vues : « Tableau » (ce qui attend Gabriel, le fait du jour, les projets, les
ressources, les consignes, les notes, les frictions) et « Backlog » (le kanban des cartes). Gabriel
veut une seule vue.

Ses mots (06/12) : « en fait je n'utilise quasi plus le tableau depuis qu'il y a le kanban ».
« Fait aujourd'hui », « Projets » et « Détail » ne lui servent pas ; il ne sait pas ce qu'est
« Détail ». Il manque au kanban le mot du chef, les ressources exclusives, les consignes, les
frictions et les notes.

La vue unique est donc le kanban, avec ces éléments en plus, dans un en-tête qui tient la ligne.

## Objectifs, non-objectifs, anti-objectifs

- **Objectifs**
  - Une seule vue pour le tableau du chef : le kanban en pleine largeur, comme aujourd'hui.
  - Le mot du chef et les ressources prises se voient d'un coup d'œil, sur une seule ligne.
  - Les rappels, consignes, notes, frictions et la liste des ressources sont à un clic, dans un
    tiroir, sans pousser les cartes vers le bas.
  - Un en-tête aux contrôles harmonisés : même hauteur, même bordure ; « Nouveau projet » devient
    un bouton « + ».
- **Non-objectifs**
  - Revoir ce que sont les consignes et les notes, ce qui entre dans le prompt du chef, les lire à
    la volée au lancement du chef : c'est la carte à part `chef-consignes-prompt` (« Revoir
    consignes et notes : ce qui entre dans le prompt du chef », à valider). La vue unique montre
    consignes et notes telles qu'elles sont.
  - Changer le serveur, l'API du tableau ou la CLI `chef-board` : la page affiche moins, les
    données restent (le chef se sert toujours des lignes « fait » et des projets).
  - Changer la vue d'une session (le transcript) ou la barre latérale, à part la fusion de ses deux
    entrées.
  - Changer le kanban lui-même : colonnes, cartes, gestes, glisser-déposer restent tels quels.
- **Anti-objectifs**
  - Une page qui ment : un point ouvert que rien n'affiche, une ressource prise invisible.
  - Un kanban qui perd de la largeur (raison du rejet de la colonne à droite).
  - Une barre latérale encombrée (raison du rejet des ressources sous les sessions).
  - Un bandeau qui passe sur deux lignes sur grand écran.
  - Plus de sollicitations pour Gabriel (`docs/vision.md`).

## Aujourd'hui

- `internal/adapters/httpui/page/index.html` porte deux sections : `#board-view` (vue « Tableau »,
  fragment `#tableau`, par défaut) et `#backlog-view` (fragment `#backlog`). La barre latérale a
  deux entrées, `nav-board` (pastille : nombre de points ouverts) et `nav-backlog` (pastille :
  nombre de cartes « à tester »).
- Les deux vues répètent l'en-tête : sélecteur de pause, limite de sessions, chiffres. Le tableau
  y ajoute « sessions vues il y a … », le mot du chef (`chef.word`, `chef.wordAt`) et les rappels
  (`chef.reminders`) ; le backlog, le sélecteur de projet et le bouton « Nouveau projet ».
- `boardBody` dessine « T'attend » (points ouverts), « Fait aujourd'hui », « Projets »,
  « Ressources exclusives » et les plis « Consignes », « Notes », « Frictions », « Jours
  précédents » et « Détail » (les lignes « fait » qui citent la PR d'une carte, mises à part pour
  le chef).
- Depuis le 06/12, tous les points ouverts sont rattachés à une carte (0 point sans carte sur 32,
  contre 89 sur 89 la veille) et s'affichent sur elle dans le kanban : la liste « T'attend » les
  répète.
- Les contrôles de l'en-tête ont chacun leur hauteur et leur marge (capture de Gabriel, 06/12).

## Approches considérées

Trois placements de ce qui manque au kanban (première série de maquettes) :

| Approche | Ce qu'elle donne | Verdict de Gabriel |
|---|---|---|
| **A. Bandeau sous l'en-tête et tiroir à droite** | Kanban en pleine largeur ; le coup d'œil dans une ligne, le reste dans un tiroir | Retenue ; mais les ressources, toutes affichées, prenaient trop de place |
| B. Colonne à droite du kanban | Tout visible sans clic dans 250 px | Écartée : trop de place en largeur |
| C. Dans la barre latérale | Ressources et listes sous les sessions | Écartée : encombre la barre |

Puis trois façons de montrer les ressources dans le bandeau (deuxième série) :

| Variante | Ce qu'elle donne | Verdict de Gabriel |
|---|---|---|
| 1. Un bouton « Ressources · 3 libres » | Toujours là, ne dit pas laquelle est prise | Non retenue |
| **2. Seulement les prises** | Rien quand tout est libre ; une ressource prise apparaît avec qui la tient | Retenue, une fois garanti qu'elle tient sur une ligne |
| 3. Dans la ligne des chiffres | « 3 ressources libres » cliquable | Écartée : seul élément interactif des chiffres |

Gabriel a validé l'en-tête harmonisé et la variante 2 sur une ligne (06/12, « cette dernière
version me convient bien »).

## La vue unique

```
┌ barre latérale ┐ ┌──────────────────────────────────────────────────────────────────────────┐
│ ▥ Tableau  (1) │ │ 1 point t'attend [Normal|Pause démarrage|Pause complète] [– 1/2 sessions +] │
│ chef           │ │                  [Tous les projets ▾] [+]          sessions vues il y a 2 min │
│ autres sessions│ │ 11 à valider  0 à tester  1 en cours  2 sessions  2 travaillent  0 attendent │
│ vue-fusion     │ │ (bandeau de pause, s'il y a une pause)                                       │
│ …              │ │ « mot du chef, coupé par … »  [● Stack reader-hub xteink-build] │ [Rappels]   │
│                │ │                                       [Consignes 29] [Notes 23] [Frictions 92]│
│                │ │ (Hors carte : seulement s'il y a un point ouvert sans carte)                 │
│ usage          │ │ À valider │ Prêt │ En cours │ À tester │ Fait          ← kanban inchangé      │
└────────────────┘ └──────────────────────────────────────────────────────────────────────────┘
```

Sur grand écran, le bandeau tient sur une ligne : le schéma le coupe en deux faute de largeur.

### Ce qui disparaît

- Les sections « T'attend », « Fait aujourd'hui », « Projets », « Ressources exclusives » (comme
  bloc), et les plis « Jours précédents » et « Détail ».
- La vue `#board-view` comme vue à part, et l'entrée « Backlog » de la barre latérale.
- Le chiffre « faits aujourd'hui » de l'en-tête.

### Navigation

- Une seule entrée dans la barre latérale, « Tableau ». Sa pastille : le nombre de points ouverts,
  comme la pastille actuelle du tableau et le favicon. *(Mon choix : « à tester » reste lisible
  dans les chiffres de l'en-tête ; la pastille « à tester » de l'entrée Backlog disparaît avec
  elle.)*
- Fragment : `#tableau`, par défaut, désigne la vue unique. `#backlog` reste accepté et se
  remplace par `#tableau` (`history.replaceState`), pour que les liens et favoris existants
  marchent. *(Mon choix : la connexion OIDC et l'authentification basique renvoient déjà vers
  `/#tableau`.)*
- La vue d'une session (`#<sessionId>`) ne change pas.

### En-tête

- Première ligne, de gauche à droite : le titre (« Rien ne t'attend », « 1 point t'attend »,
  « N points t'attendent », comme le tableau aujourd'hui), le sélecteur de pause, la limite de
  sessions, le sélecteur de projet, le bouton « + », et à droite « sessions vues il y a … ». Elle
  va à la ligne quand la largeur manque, comme aujourd'hui.
- Tous ces contrôles ont la même hauteur (36 px), la même bordure, le même rayon, la même taille
  et graisse de texte. Le sélecteur de projet a l'allure d'un bouton de la même famille (flèche
  dessinée, pas celle du système). « Nouveau projet » devient un bouton carré « + », avec
  `aria-label` et `title` « Nouveau projet » ; il ouvre le même formulaire qu'aujourd'hui.
- Deuxième ligne, les chiffres : « à valider », « à tester », « en cours » (comptés sur le projet
  choisi, comme dans le backlog aujourd'hui), puis « sessions », « travaillent », « attendent »
  (toutes les sessions, comme dans le tableau aujourd'hui). Aucun n'est cliquable.
- Le bandeau de pause reste sous les chiffres, tel quel.
- L'erreur de flux du tableau (`#board-error`) garde sa place et son comportement.

### Bandeau

Une ligne sous l'en-tête, en verre comme les cartes. Elle ne passe jamais sur deux lignes sur
grand écran :

- à gauche, le mot du chef (`chef.word`) suivi de « le chef, <heure> » (comme aujourd'hui,
  `wordWhen`). Il prend la place qui reste et se coupe par « … » (`text-overflow: ellipsis`). Le
  survol le montre en entier (`title`) ; le clic ouvre le tiroir sur l'onglet « Rappels », où il
  est en entier, en tête ;
- à droite, à taille fixe :
  - les ressources prises (`holder` non vide), en violet (`--hold`) : une seule donne son nom et
    son détenteur (« Stack reader-hub locale · xteink-build ») ; deux ou plus se résument en
    « N ressources prises ». Le clic ouvre le tiroir sur l'onglet « Ressources ». Rien quand toutes
    sont libres ;
  - les boutons « Rappels », « Consignes N », « Notes N », « Frictions N » : N le nombre
    d'entrées. Un bouton dont la liste est vide n'apparaît pas, comme les plis d'aujourd'hui.
    « Rappels » apparaît quand `chef.reminders` n'est pas vide, sans nombre : les rappels sont un
    texte libre, pas une liste. *(Mon choix : la maquette montrait « Rappels 2 ».)*
- Sans mot du chef, sans ressource prise et sans aucune liste, le bandeau n'apparaît pas.
- Le nom long d'une ressource prise se coupe lui aussi par « … » au-delà d'une largeur maximale
  (environ 260 px), pour que la ligne tienne. *(Mon choix.)*

### Tiroir

- Un panneau à droite, par-dessus le kanban, d'environ 380 px. Onglets : « Ressources »,
  « Rappels », « Consignes », « Notes », « Frictions ». Un bouton du bandeau l'ouvre sur son
  onglet ; recliquer sur le bouton de l'onglet affiché, × ou Échap le ferme.
- Contenu, avec les rendus d'aujourd'hui :
  - « Ressources » : toutes les ressources suivies, nom et pastille (détenteur ou « libre »), file
    et note dépliables (`resourceRow`) ; « Aucune ressource suivie. » sinon ;
  - « Rappels » : le mot du chef en entier avec son heure, puis les rappels (`chef.reminders`) ;
  - « Consignes », « Notes », « Frictions » : les entrées des plis d'aujourd'hui (`entry`,
    `frictionRow`).
- Le tiroir reste ouvert, sur son onglet, quand un nouveau tableau arrive ; ses dépliés sont
  gardés comme ceux des plis (`remembered`).
- Accessibilité : panneau non modal (`role="dialog"`, `aria-modal="false"`, titré par l'onglet) ;
  les boutons du bandeau portent `aria-expanded` et `aria-controls` ; à l'ouverture le focus va
  dans le tiroir, à la fermeture il revient au bouton qui l'a ouvert. *(Mon choix.)*
- Le kanban reste utilisable sous le tiroir : ses colonnes de droite sont couvertes tant qu'il est
  ouvert. *(Mon choix : un tiroir non modal ne bloque rien ; le fermer est à un clic.)*

### Point hors carte

Un point ouvert sans carte (`item` vide ou carte inconnue) n'a plus de place dans le kanban. Pour
ne pas le cacher, un bloc « Hors carte » apparaît entre le bandeau et le kanban, en pleine
largeur, seulement s'il y en a : les points par priorité (`sortPoints`), avec le rendu complet
d'aujourd'hui (`pointCard` : contexte, où répondre, réponses, formulaire de réponse). *(Mon choix,
présenté à Gabriel avec les maquettes.)*

### Téléphone et écran étroit (`max-width: 720px`)

- L'en-tête s'empile : titre ; pause et limite ; sélecteur de projet et « + » sur une ligne ; les
  chiffres vont à la ligne.
- Le bandeau devient deux lignes : le mot du chef, coupé par « … » ; puis une ligne de boutons qui
  défile de côté, les ressources prises en premier.
- Le tiroir s'ouvre en plein écran, avec × en haut.
- Le kanban s'empile comme aujourd'hui (« À valider » et « À tester » en premier).

## Laissé à l'implémentation

- Le découpage en PR. Une proposition : d'abord l'en-tête harmonisé et le « + », utiles seuls ;
  puis la vue unique (bandeau, tiroir, hors carte, navigation, suppressions).
- Les noms des éléments et des fonctions, la manière de réutiliser `renderBoard` et
  `renderBacklog` (une seule fonction de rendu, ou l'une qui absorbe l'autre).
- Le retrait du code devenu mort (`projectCard`, `doneFacts` pour la page, `boardBody`, les styles
  de `.board-grid`, `.folds`), et des tests de `page_test.mjs` qui le couvrent ; les tests des
  éléments qui changent de place sont adaptés, pas supprimés.
- L'entrée de `CHANGELOG.md`.
- Après la fusion, le chef met à jour `docs/vision.md` (« tableau ou transcript à droite » reste
  vrai ; une ligne de décision du 06/12 sur la vue unique) : Gabriel décide de ce document, le chef
  le tient.
