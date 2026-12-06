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

La vue unique est donc le kanban, avec ces éléments en plus, sous un en-tête aux contrôles harmonisés.

## Objectifs, non-objectifs, anti-objectifs

- **Objectifs**
  - Une seule vue pour le tableau du chef : le kanban en pleine largeur, comme aujourd'hui.
  - Le mot du chef et les ressources prises se voient d'un coup d'œil, sur une seule ligne.
  - Les rappels, consignes, notes, frictions et la liste des ressources sont à un clic, dans un
    tiroir, sans pousser les cartes vers le bas. Seul un point ouvert hors du kanban les pousse
    (bloc « Hors carte », plus bas) : il doit se voir.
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
  - Un bandeau qui passe sur deux lignes alors que la place suffit (voir « Bandeau »).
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
- Depuis le 06/12, les points sont rattachés à une carte et s'affichent sur elle dans le kanban :
  la liste « T'attend » les répète. Compte fait sur une copie de la base du 06/12 à 21 h 42, par
  jour de création, points ouverts et fermés : 32 points créés le 06/12, aucun sans carte ; 89 le
  05/12, tous sans carte.
- Le serveur n'envoie pas à la page les cartes écartées (`internal/adapters/httpui/board.go`) :
  un point ouvert sur une carte écartée a, pour la page, une carte inconnue. Écarter une carte ne
  ferme pas ses points ; seul le retrait par le chef l'exige.
- Les plis du kanban cachent des cartes : le groupe « En attente » de chaque colonne (replié par
  défaut), un projet replié sous « Tous les projets », une colonne repliée (« Fait » sur grand
  écran ; toutes sauf « À valider » et « À tester » sur téléphone). Un pli replié montre déjà la
  pastille « N nouvelles » des cartes qu'il cache.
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
┌───────────────────────────────────────────────────────────────────┐
│ 1 point t'attend  [Normal|Pause démarrage|Pause complète]         │
│ [– 1/2 sessions +]  [Tous les projets ▾]  [+]   vues il y a 2 min │
│ 11 à valider  0 à tester  1 en cours                              │
│ 2 sessions  2 travaillent  0 attendent                            │
│ (bandeau de pause, s'il y a une pause)                            │
│ « mot du chef, coupé par … »  [● Stack reader-hub xteink-build]   │
│      [Rappels] [Consignes 29] [Notes 23] [Frictions 92]           │
│ (Hors carte : seulement s'il y a un point ouvert hors du kanban)  │
│ À valider │ Prêt │ En cours │ À tester │ Fait  (kanban inchangé)  │
└───────────────────────────────────────────────────────────────────┘
```

Le schéma montre la zone principale, à droite de la barre latérale ; la barre ne change que par
la fusion de ses deux entrées. Le schéma coupe des lignes faute de largeur : la règle de chacune
est dans sa section (la première ligne d'en-tête va à la ligne quand la largeur manque ; le
bandeau suit son seuil, plus bas).

### Ce qui disparaît

- Les sections « T'attend », « Fait aujourd'hui », « Projets », « Ressources exclusives » (comme
  bloc), et les plis « Jours précédents » et « Détail ».
- Les lignes « fait » qui ne sont pas d'une carte (ménage, diagnostics : `doneFacts`) ne
  s'affichent plus nulle part dans la page ; elles restent dans la base, pour le chef. Pour les
  cartes, la colonne « Fait » du kanban remplace « Fait aujourd'hui ».
- Ce que montrait la carte d'un projet (`projectCard`) : sa phase, son dépôt, son avancement
  (barre et « 65/75 »), « Ensuite : » (première carte de « Prêt ») et « En cours : ». Le projet ne
  reste que par son nom, dans le sélecteur et les groupes du kanban.
- La vue `#board-view` comme vue à part, et l'entrée « Backlog » de la barre latérale avec sa
  pastille « à tester ».
- Le chiffre « faits aujourd'hui » de l'en-tête.

### Navigation

- Une seule entrée dans la barre latérale, « Tableau ». Sa pastille : le nombre de points ouverts,
  tous projets confondus, comme la pastille actuelle du tableau et le favicon. Son infobulle garde
  l'état de pause (« Tableau — pause complète »), comme aujourd'hui (`renderPause`). *(Mon choix :
  la pastille « à tester » de l'entrée Backlog disparaît avec elle ; depuis la vue d'une session,
  les cartes à tester ne se signalent plus dans la barre, seulement dans les chiffres de
  l'en-tête, une fois revenu au tableau.)*
- Fragment : `#tableau`, par défaut, désigne la vue unique. `#backlog` reste accepté et se
  remplace par `#tableau` (`history.replaceState`), pour que les liens et favoris existants
  marchent. *(Mon choix : la connexion OIDC et l'authentification basique renvoient déjà vers
  `/#tableau`.)*
- La vue d'une session (`#<sessionId>`) ne change pas.

### En-tête

- Première ligne, de gauche à droite : le titre (« Rien ne t'attend », « 1 point t'attend »,
  « N points t'attendent », comme le tableau aujourd'hui), le sélecteur de pause, la limite de
  sessions, le sélecteur de projet, le bouton « + », et à droite « sessions vues il y a … »
  (seulement quand `chef.checkedAt` est une date lisible, `validDate`, comme aujourd'hui). Elle va
  à la ligne quand la largeur manque, comme aujourd'hui : aucune garantie d'une ligne pour elle.
- Le titre compte tous les points ouverts, quel que soit le projet choisi, comme la pastille.
  Sans tableau reçu (écran de reconnexion), il dit « Tableau », comme aujourd'hui.
- Tous ces contrôles ont la même hauteur (36 px), la même bordure, le même rayon, la même taille
  et graisse de texte. Le sélecteur de projet a l'allure d'un bouton de la même famille (flèche
  dessinée, pas celle du système). « Nouveau projet » devient un bouton carré « + », avec
  `aria-label` et `title` « Nouveau projet » ; il ouvre le même formulaire qu'aujourd'hui, à la
  même place : en tête du kanban, au-dessus des colonnes (`projectForm`).
- Deuxième ligne, les chiffres : « à valider », « à tester », « en cours » (comptés sur le projet
  choisi, comme dans le backlog aujourd'hui), puis « sessions », « travaillent », « attendent »
  (toutes les sessions, comme dans le tableau aujourd'hui). Aucun n'est cliquable. Ils
  s'affichent aux mêmes conditions qu'aujourd'hui : ceux des cartes quand le tableau en a, ceux
  des sessions une fois la première liste des sessions reçue (`renderFigs`, `loaded`). Pour un
  projet choisi qui n'a aucune carte, ceux des cartes s'affichent à 0 ; ils ne disparaissent que
  quand le tableau n'a aucune carte. *(Mon choix.)*
- L'en-tête et le bandeau défilent avec le kanban, dans un seul conteneur qui défile (le rôle de
  `#backlog` aujourd'hui : `overflow-y: auto` sur grand écran, la page elle-même sur écran
  étroit) ; `scrolled` et `autoScroll` visent ce conteneur. *(Mon choix : c'est le comportement
  du backlog aujourd'hui.)*
- Le grisé du tableau périmé (`#board.stale`, quand le flux a un problème et qu'un tableau ancien
  reste affiché) est gardé, sur ce conteneur.
- Le bandeau de pause reste sous les chiffres, tel quel.
- L'erreur de flux du tableau (`#board-error`) garde sa place et son comportement.

### Bandeau

Une ligne sous l'en-tête, en verre comme les cartes. Elle ne passe jamais sur deux lignes tant
que la place suffit, selon le seuil défini plus bas :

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
- Sans mot du chef, sans ressource prise et sans aucune liste, le bandeau n'apparaît pas ; le
  tiroir n'a alors pas de bouton pour s'ouvrir, et il n'a rien à montrer d'autre que des ressources
  libres. *(Mon choix : une ressource libre ne t'apprend rien, c'est la variante retenue.)*
- Toutes libres, les ressources n'ont pas de bouton dans le bandeau : leur liste s'atteint par
  l'onglet « Ressources » du tiroir ouvert par un autre bouton.
- Le nom long d'une ressource prise se coupe lui aussi par « … » au-delà d'une largeur maximale
  (environ 260 px), pour que la ligne tienne. *(Mon choix.)*
- Seuil : quand la largeur se réduit, seul le mot du chef rétrécit ; la partie droite garde sa
  taille (environ 600 px avec une ressource prise). Quand la largeur du bandeau ne laisse plus
  environ 200 px au mot du chef, le bandeau passe sur deux lignes : le mot sur sa ligne, puis la
  ligne de boutons qui défile de côté. Le seuil se juge sur la largeur réelle du bandeau (requête
  de conteneur ou mesure), pas sur celle de la fenêtre : il peut jouer au-dessus de 720 px (par
  exemple une fenêtre de 900 px), ce qui est assumé. Sans mot du chef, pas de seuil : la ligne de
  boutons reste seule et défile de côté si elle ne tient pas. Sur écran étroit (≤ 720 px), le
  bandeau est toujours sur deux lignes. *(Mon choix.)*

### Tiroir

- Un panneau à droite, par-dessus le kanban, d'environ 380 px. Onglets : « Ressources »,
  « Rappels », « Consignes », « Notes », « Frictions », toujours les cinq, même vides. Un bouton
  du bandeau (ou le mot du chef) l'ouvre sur son onglet ; recliquer sur le bouton de l'onglet
  affiché, × ou Échap le ferme.
- Contenu, avec les rendus d'aujourd'hui :
  - « Ressources » : toutes les ressources suivies, libres comprises, nom et pastille (détenteur ou
    « libre »), file et note dépliables (`resourceRow`) ; « Aucune ressource suivie. » sinon ;
  - « Rappels » : le mot du chef en entier avec son heure, puis les rappels (`chef.reminders`) ;
    « Aucun rappel. » quand il n'y en a pas, si bien que le clic sur le mot du chef a toujours un
    onglet où aller ;
  - « Consignes », « Notes », « Frictions » : les entrées des plis d'aujourd'hui (`entry`,
    `frictionRow`) ; « Aucune consigne. », « Aucune note. », « Aucune friction. » quand la liste
    est vide.
  *(Mon choix : des onglets fixes, plutôt que masqués quand ils sont vides ; un onglet ouvert qui se
  vide montre son message vide au lieu de disparaître sous les yeux.)*
- Le tiroir reste ouvert, sur son onglet, quand un nouveau tableau arrive. Il a sa propre clé de
  rendu, faite de ce qu'il montre (`chef.word`, `chef.wordAt`, `chef.reminders`, `resources`,
  `rules`, `notes`, `frictions`) et du jour de Paris (`parisDay`, pour que « hier 21:58 » de
  `wordWhen` se mette à jour après minuit) : la clé du kanban (`backlogKey`) ne les contient pas. Clé
  inchangée, rien n'est reconstruit ; clé changée, l'onglet est redessiné en gardant son défilement
  et ses dépliés (`remembered`). *(Mon choix.)*
- Accessibilité : panneau non modal (`role="dialog"`, `aria-modal="false"`, titré par l'onglet) ;
  les boutons du bandeau portent `aria-expanded` et `aria-controls` ; à l'ouverture le focus va
  dans le tiroir, à la fermeture il revient au bouton qui l'a ouvert ; si ce bouton a disparu
  entre-temps (liste vidée, ressource libérée), au titre de la vue (rendu focalisable,
  `tabindex="-1"`). *(Mon choix.)*
- Échap ferme le tiroir seulement quand le focus est dans le tiroir ou sur un bouton du bandeau.
  Depuis un champ (modifier une carte, nouvelle idée, nouveau projet, réponse à un point), Échap
  garde son rôle d'aujourd'hui (fermer le formulaire) et ne ferme pas le tiroir. *(Mon choix.)*
- Le tiroir appartient à la vue du tableau : il se ferme quand on ouvre la vue d'une session et
  ne recouvre jamais un transcript. Revenu au tableau, il est fermé. *(Mon choix.)*
- Position sur grand écran : à droite de la vue, sous le bandeau, jusqu'en bas de la vue. Son haut
  suit le bas du bandeau ; quand le conteneur défile et que le bandeau sort de l'écran, le tiroir
  remonte jusqu'au haut de la vue, sans dépasser. Les boutons du bandeau ne sont donc jamais
  couverts par le tiroir : le reclic pour fermer et `aria-expanded` visent des boutons visibles,
  sauf si le bandeau est sorti par défilement, auquel cas × et Échap ferment, et le retour du
  focus ramène le bouton à l'écran. Il ne défile pas avec le conteneur. *(Mon choix.)*
- Position sur écran étroit : `position: fixed` sur toute la fenêtre, par-dessus la page, avec son
  propre défilement ; la page derrière ne défile pas tant qu'il est ouvert. *(Mon choix.)*
- Le kanban reste utilisable sous le tiroir : ses colonnes de droite sont couvertes tant qu'il est
  ouvert. Le glisser-déposer range une carte dans sa propre colonne, à la verticale
  (`dropIndex`, `showDrop`) : une carte d'une colonne couverte ne peut pas être saisie, une carte
  d'une colonne visible se range comme aujourd'hui. Le tiroir ne défile pas avec la page et
  n'entre pas dans le calcul du défilement pendant un glisser (`scrolled`, `autoScroll`). *(Mon
  choix : un tiroir non modal ne bloque rien ; le fermer est à un clic.)*

### Point hors carte

Un point ouvert dont la carte n'est pas dans le kanban n'a pas d'autre place : sans carte (`item`
vide), carte inconnue de la page, ce qui comprend une carte écartée (le serveur ne l'envoie pas).
Pour ne pas le cacher, un bloc « Hors carte » apparaît entre le bandeau et le kanban, en pleine
largeur, seulement s'il y en a. Il pousse le kanban vers le bas, exprès : c'est rare et ça doit
se voir. Quand le formulaire « Nouveau projet » est ouvert, il vient après ce bloc, juste
au-dessus des colonnes *(mon choix)*. Il montre les points par priorité (`sortPoints`), avec le rendu complet d'aujourd'hui
(`pointCard` : contexte, où répondre, réponses, formulaire de réponse). *(Mon choix, présenté à
Gabriel avec les maquettes.)*

- Le bloc n'est pas filtré par le projet choisi : un point sans carte n'a pas de projet.
- Combien : le 06/12 à 22 h 29, la base n'avait aucun point ouvert, donc aucun sans carte. Pour
  qu'une rafale ne repousse pas le kanban hors de l'écran, le bloc est borné à environ 40 % de la
  hauteur de la fenêtre (`40vh`, sur grand écran comme sur téléphone) et défile au-delà. *(Mon choix.)*
- Le focus et la position du curseur d'un formulaire de réponse sont gardés quand un nouveau
  tableau arrive, comme aujourd'hui dans « T'attend » (`renderBoard`, `refocus`).

### Point sur une carte cachée

Un point ouvert sur une carte du kanban se voit sur sa carte. Mais la carte peut être cachée : dans
un pli replié (groupe « En attente », projet replié sous « Tous les projets », colonne repliée,
voir « Aujourd'hui »), ou derrière un autre projet choisi dans le sélecteur. Le titre et la
pastille comptent pourtant ce point.

> [!IMPORTANT]
> Décision de Gabriel (06/12, sur maquettes, section « Nouveau : un point sur une carte cachée »
> de la page des maquettes) : un pli replié qui cache une carte portant un point le dit par une
> pastille ; avec un projet choisi, un lien à côté du titre dit combien de points sont ailleurs.
> Ses replis restent comme il les a laissés. Écartés : ouvrir d'office le pli qui contient un
> point, ou ne rien ajouter.

- L'en-tête de colonne le fait déjà, replié ou non, sur téléphone aussi : la pastille orange
  (icône `i-ask` et nombre, `kcol-pts`) compte les points ouverts sans réponse de Gabriel de la
  colonne. Rien ne change là.
- La même pastille, avec le texte « 1 point », « N points », s'ajoute aux deux plis qui ne l'ont
  pas, à côté de la pastille « N nouvelles » quand elle y est :
  - le bouton du groupe « En attente (N) ▸ » replié (`waitingGroup`), pour les cartes du groupe ;
  - le bouton d'un projet replié « Chef (N) ▸ » sous « Tous les projets » (`projectHead`), dans
    chaque colonne où ce projet cache une carte portant un point.
- Ce qu'elle compte : comme la pastille de colonne, les points ouverts sans réponse de Gabriel.
  Un point auquel il a répondu reste sur sa carte, sans pastille sur le pli : il attend la
  session, plus Gabriel. Le titre, la pastille de la barre et le lien ci-dessous comptent, eux,
  tous les points ouverts, comme aujourd'hui. Un point répondu mais pas fermé, sur une carte
  repliée, compte donc dans le titre sans être signalé sur le pli : c'est assumé. Gabriel a
  validé ces deux comptes sur la maquette (encadré « Ce qui est compté »).
- Avec un projet choisi dans le sélecteur : quand des points ouverts sont sur des cartes d'autres
  projets, un lien « 1 dans d'autres projets », « N dans d'autres projets » suit le titre. Il
  compte tous les points ouverts hors du projet choisi, comme le titre ; son clic remet « Tous les
  projets ». Les points du bloc « Hors carte » n'y entrent pas : le bloc reste affiché quel que
  soit le projet.

### Téléphone et écran étroit (`max-width: 720px`)

- L'en-tête s'empile : titre ; pause et limite ; sélecteur de projet et « + » sur une ligne ; les
  chiffres vont à la ligne.
- Le bandeau devient deux lignes : le mot du chef, coupé par « … » ; puis une ligne de boutons qui
  défile de côté, les ressources prises en premier. Sans mot du chef, seule la ligne de boutons
  reste.
- Le tiroir s'ouvre en plein écran (`position: fixed`, voir « Tiroir »), avec × en haut.
- Le kanban s'empile comme aujourd'hui (« À valider » et « À tester » en premier).

## Laissé à l'implémentation

- Le découpage en PR. Une proposition : d'abord l'en-tête harmonisé et le « + », utiles seuls ;
  puis la vue unique (bandeau, tiroir, hors carte, navigation, suppressions).
- Les noms des éléments et des fonctions, la manière de réutiliser `renderBoard` et
  `renderBacklog` (une seule fonction de rendu, ou l'une qui absorbe l'autre).
- Le retrait du code devenu mort (`projectCard`, `doneFacts` pour la page, `boardBody`, les styles
  de `.board-grid`, `.folds`), et des tests de `page_test.mjs` qui le couvrent ; les tests des
  éléments qui changent de place sont adaptés, pas supprimés. `renderPause` et l'écran de
  reconnexion visent aujourd'hui les deux vues (`board-…`, `backlog-…`) : ils n'en visent plus
  qu'une.
- L'entrée de `CHANGELOG.md`.
- Après la fusion, le chef met à jour `docs/vision.md` (« tableau ou transcript à droite » reste
  vrai ; une ligne de décision du 06/12 sur la vue unique) : Gabriel décide de ce document, le chef
  le tient.

## Handoff

Passation de la session de conception `vue-fusion` (06/12, soir) vers la session qui écrit le plan
d'implémentation.

- **But suivant** : écrire `docs/plans/2026-12-06-vue-unique.md`, le plan d'implémentation de ce
  document, en phases relisables chacune, une PR par phase ; et mettre à jour `docs/vision.md`
  (ligne de décision du 06/12 : une seule vue, le kanban avec mot du chef, ressources prises,
  tiroir ; la disposition « tableau ou transcript à droite » reste vraie). Les deux dans une PR de
  doc, que le chef fait relire puis fusionne. Demande du chef, 06/12.
- **Carte** : `chef-fusionner-la-vue-tableau-et-backlog`, assignée à la session `vue-fusion`. Elle
  reste en `design` jusqu'à la fusion du plan ; tenir son dernier état
  (`chef-board item status … --as vue-fusion`). PR de la conception, fusionnée : #181.
- **Branche et worktree** : `vue-unique-plan`, partie de `origin/main` (0de788b), dans le worktree
  `.claude/worktrees/vue-fusion`. Cette passation y est le premier commit.
- **Points** : aucun ouvert. Les six points de la conception sont fermés.
- **Décisions de Gabriel** : toutes dans ce document (approches, variante 2 sur une ligne, en-tête
  harmonisé, pastille « 1 point » sur les plis et lien « N dans d'autres projets »). Ne pas les lui
  redemander. Les « Mon choix » ont passé trois tours de relecture du chef ; ne pas les rouvrir
  sans raison nouvelle.
- **Pages** (artifacts, privés) : document
  <https://claude.ai/artifact/My2NNpJzbpZ4orsJk1EmQj>, maquettes
  <https://claude.ai/artifact/5jxqAsN1D7bmbGTdZjeqYP>. Une fois le plan fusionné, proposer à
  Gabriel de les supprimer (une à la fois, sur son oui). Le plan aura sa propre page
  (`claude-chef-ui: docs/plans/2026-12-06-vue-unique.md`, skill `md2page`).
- **Pistes pour le plan** :
  - découpage proposé : d'abord l'en-tête harmonisé et le « + » (seul, petit, visible tout de
    suite) ; puis la vue unique (navigation, fusion des deux sections, suppressions) ; puis le
    bandeau et le tiroir ; enfin la pastille des plis et le lien « dans d'autres projets ». À
    juger : chaque phase doit laisser une page qui ne ment pas (ne pas retirer « T'attend » avant
    que « Hors carte » et la pastille des plis existent, ou les livrer ensemble) ;
  - tout le code touché est dans `internal/adapters/httpui/page/index.html` (environ 4 300 lignes)
    et ses tests `page_test.mjs` (environ 4 500 lignes) ; le serveur et l'API ne changent pas ;
  - les fonctions citées dans ce document (`renderBoard`, `renderBacklog`, `boardBody`,
    `renderFigs`, `renderPause`, `waitingGroup`, `projectHead`, `kanbanColumn`, `pointCard`,
    `refocus`) sont celles de `main` au 06/12.
- **Voir la page avec les vraies données, sans toucher au service** : copier la base
  (`sqlite3 ~/.local/state/claude-chef-ui/board.db ".backup <tmp>/board.db"`), construire
  `./cmd/claude-chef-ui`, le lancer avec `-socket <tmp>/sock/s -db <tmp>/board.db` (dossier en
  0700, sans TLS ni mot de passe), relayer en TCP par
  `socat TCP-LISTEN:<port>,bind=127.0.0.1,fork UNIX-CONNECT:<tmp>/sock/s`, puis capturer avec
  Playwright (Python, `uv run --with playwright==1.57.0`) en lançant le chromium du système
  (`executable_path="/usr/bin/chromium"`). `chromium --headless --screenshot` ne rend jamais la
  main : le flux SSE garde le temps virtuel ouvert. Arrêter le serveur et socat par leur PID, pas
  par `pkill -f` sur un motif présent dans la commande (il tue le shell qui l'exécute).
