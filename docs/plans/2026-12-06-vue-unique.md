# Une seule vue : plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**But :** remplacer les deux vues « Tableau » et « Backlog » par une seule : le kanban, sous un
en-tête aux contrôles harmonisés, avec un bandeau (mot du chef, ressources prises), un tiroir
(ressources, rappels, consignes, notes, frictions) et un bloc « Hors carte ».

**Architecture :** tout se passe dans la page, `internal/adapters/httpui/page/index.html`, et ses
tests `internal/adapters/httpui/page/page_test.mjs` (faux DOM, `node --test`). Le serveur, l'API et la CLI ne changent pas. Les
trois premières phases ajoutent à la vue « Backlog » ce qui lui manque, sans rien retirer à la vue
« Tableau » ; la dernière retire la vue « Tableau » et fusionne la navigation.

**Technique :** JavaScript sans dépendance dans un seul fichier HTML ; CSS du même fichier ; tests
node du script contre un faux DOM ; Playwright pour les captures.

**Conception :** `docs/plans/2026-12-06-vue-unique-design.md` (décisions de Gabriel et « Mon
choix »), maquettes <https://claude.ai/artifact/5jxqAsN1D7bmbGTdZjeqYP>. Chaque phase se lit avec
la section de la conception qu'elle cite ; en cas d'écart, la conception prime.

Carte : `chef-fusionner-la-vue-tableau-et-backlog`.

## Pourquoi cet ordre

La passation de la conception proposait : en-tête, puis la vue unique, puis bandeau et tiroir,
puis la pastille des plis. Mais retirer la vue « Tableau » avant que le kanban montre tout ce
qu'elle montrait laisserait une page qui ment (un point hors carte que rien n'affiche, une
ressource prise invisible). L'ordre retenu ajoute d'abord, retire en dernier :

| Phase | PR | Ce que Gabriel voit après la fusion | Pourquoi la page ne ment pas |
|---|---|---|---|
| 1. En-tête harmonisé | `vue-unique-entete` | Contrôles de même hauteur, « + » au lieu de « Nouveau projet » | Rien n'est retiré |
| 2. Tous les points dans le kanban | `vue-unique-points` | Bloc « Hors carte », pastille « N points » des plis, lien « N dans d'autres projets » | Le tableau garde « T'attend » ; le backlog montre désormais chaque point ouvert |
| 3. Bandeau et tiroir | `vue-unique-bandeau` | Mot du chef, ressources prises et listes dans le backlog | Le tableau garde tout ; le backlog montre désormais tout ce que le tableau montrait d'utile |
| 4. Une seule vue | `vue-unique-fusion` | Une seule entrée « Tableau », les sections inutiles disparaissent | Les phases 2 et 3 ont déjà mis chaque élément gardé à sa nouvelle place |

Après les phases 2 et 3, les deux vues montrent les mêmes points et le même mot du chef, en double :
c'est voulu et temporaire, la phase 4 l'enlève.

## Global Constraints

- Une branche, une PR en brouillon par phase, partie de `origin/main` après la fusion de la phase
  précédente. Corrections de relecture en commits séparés. Le chef fusionne (squash).
- Tests d'abord : chaque étape de code suit un test vu rouge pour la bonne raison.
- Vérification de chaque phase : `mise run test` (tests JS et Go) et `mise run lint` verts.
- Chaque phase ajoute une entrée à `CHANGELOG.md` (section « Unreleased »), en clair, sans numéro de
  phase.
- Pas de numéro de phase ni de tâche dans ce que Gabriel lit (page, CHANGELOG, titres de PR) :
  `docs/vision.md`.
- Commentaires : seulement ce que le code ne dit pas ; aucun commentaire « temporaire » sauf s'il
  dit quelle phase le retire.
- CSP de la page (`server.go`) : `img-src 'self'`, donc pas d'image `data:` en CSS ; une flèche ou
  un chevron se dessinent en `linear-gradient` ou en bordures.
- Hauteur des contrôles de l'en-tête : `--ctl-h: 36px`, en `min-height` (une erreur de la limite,
  `limit-err`, vit dans le contrôle et doit pouvoir l'agrandir).
- Seuils du bandeau : place minimale du mot du chef `200` px (`STRIP_WORD_MIN`) ; nom d'une
  ressource prise coupé au-delà de `260` px ; largeur du tiroir `380` px ; bloc « Hors carte »
  borné à `40vh`. Écran étroit : `(max-width: 720px)` (`NARROW`, déjà là).
- Textes exacts : « 1 point », « N points » (pastille des plis) ; « 1 dans d'autres projets »,
  « N dans d'autres projets » ; « N ressources prises » ; « Rappels », « Consignes N »,
  « Notes N », « Frictions N » ; « Hors carte » ; « Aucune ressource suivie. », « Aucun rappel. »,
  « Aucune consigne. », « Aucune note. », « Aucune friction. » ; `aria-label` et `title` du « + » :
  « Nouveau projet ».
- Captures avec les vraies données à chaque phase visible (1, 2, 3, 4), à 1440, 900 et 390 px de
  large, jointes à la PR, sans toucher au service :
  1. `sqlite3 ~/.local/state/claude-chef-ui/board.db ".backup <tmp>/board.db"` ;
  2. `go build -o <tmp>/srv ./cmd/claude-chef-ui`, lancé avec `-socket <tmp>/sock/s -db <tmp>/board.db`
     (dossier `sock` en 0700, sans TLS ni mot de passe) ;
  3. `socat TCP-LISTEN:<port>,bind=127.0.0.1,fork UNIX-CONNECT:<tmp>/sock/s` ;
  4. Playwright Python (`uv run --with playwright==1.57.0`), chromium du système
     (`executable_path="/usr/bin/chromium"`), sous `systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0`.
     Pas `chromium --headless --screenshot` : le flux SSE ne rend jamais la main ;
  5. arrêter serveur et socat par leur PID (pas `pkill -f`), nettoyer `<tmp>`.
  Le `<tmp>` est `$CLAUDE_JOB_DIR/tmp` dans une session de fond, jamais `/tmp` partagé.
- Les noms qui restent : la fonction `renderBacklog` dessine le kanban (sélecteur de projet, lien
  « autres projets », « Hors carte », colonnes) ; les ids propres au kanban gardent leur préfixe
  `backlog-` (`backlog-body`, `backlog-project`, `backlog-new-project`, `backlog-elsewhere`), sans
  renommage à la phase 4 ; les nouveaux éléments
  ont des ids sans préfixe (`strip`, `drawer`, `offcard`) ; le reste de la vue unique prend les ids
  `board-…` de la vue « Tableau ».

## Review Focus

1. **Focus pendant l'écriture** : Gabriel écrit une réponse dans un point du bloc « Hors carte »
   et un nouveau tableau arrive ; le focus et le curseur restent dans son champ. Test phase 2.
2. **Bouton qui disparaît sous le focus** : le tiroir est ouvert par « Consignes 3 », la dernière
   consigne est retirée, le bouton disparaît ; à la fermeture, le focus va au titre de la vue, pas
   dans le vide. Test phase 3.
3. **Échap dans un champ** : le tiroir est ouvert, Gabriel modifie une carte et tape Échap ; le
   formulaire se ferme, le tiroir reste. Test phase 3.
4. **Lien `#backlog` ancien** : un favori `/#backlog` ouvre la vue unique et l'adresse devient
   `#tableau`, sans entrée d'historique en plus. Test phase 4.
5. **Point sur une carte écartée** : la carte n'est pas envoyée à la page ; le point s'affiche dans
   « Hors carte » et compte dans le titre, pas dans le lien « autres projets ». Test phase 2.

---

## Phase 1 : en-tête harmonisé et « + »

Conception : § En-tête (contrôles, « + »). Rien ne bouge de place ; les contrôles des deux vues
partagent leurs classes, donc les deux en profitent.

**Fichiers :** `internal/adapters/httpui/page/index.html` (CSS de `.pause-select`, `.pause-opt`,
`.limit-ctl`, `.limit-btn`, `#backlog-project`, `#backlog-new-project`, `.hero-top` ; HTML du
bouton), `internal/adapters/httpui/page/page_test.mjs`, `CHANGELOG.md`.

**Produit :** variable CSS `--ctl-h` sur `:root` ; classe `ctl` portée par les quatre contrôles
(`pause-select`, `limit-ctl`, le `select` de projet, le bouton « + »), qui porte la hauteur, la
bordure, le rayon, la taille et la graisse du texte. La phase 4 la réutilise.

- [x] **Tests (rouges)** dans `internal/adapters/httpui/page/page_test.mjs` :
  - `en-tête : les contrôles partagent la classe ctl` : `byId["backlog-pause-select"]`,
    `byId["backlog-limit"]`, `byId["backlog-project"]`, `byId["backlog-new-project"]` (et les
    `board-…` de la pause et de la limite) portent `ctl` dans le HTML (regex sur `html`, comme les
    tests CSS existants : `id="backlog-project"[^>]*class="[^"]*\bctl\b`).
  - `en-tête : ctl a la hauteur, la bordure et le rayon communs` : `--ctl-h:\s*36px` dans `:root` ;
    la règle `\n\.ctl\s*\{` contient `min-height:\s*var\(--ctl-h\)`, `border:\s*1px solid var\(--line\)`,
    `border-radius:\s*10px`, `box-sizing:\s*border-box`.
  - `en-tête : le sélecteur de projet n'a pas la flèche du système` : la règle de `#backlog-project`
    contient `appearance:\s*none` et aucune `url(`.
  - `en-tête : « Nouveau projet » est un bouton « + »` : le bouton a pour texte `+`,
    `aria-label="Nouveau projet"`, `title="Nouveau projet"` ; un clic ouvre toujours le formulaire
    (`aria-expanded` passe à `true`, le champ `new-project-id` a le focus).
- [x] Lancer `mise run test-js` : les quatre échouent sur l'absence de `ctl`, de `--ctl-h` et sur
  le texte « Nouveau projet ».
- [x] **Implémenter** : `--ctl-h: 36px` ; règle `.ctl` ; les options de pause et les boutons de la
  limite remplissent la hauteur intérieure (`min-height: calc(var(--ctl-h) - 6px)`) ; le `select`
  dessine sa flèche par deux `linear-gradient` en fond (`appearance: none`, marge droite pour la
  flèche) ; le « + » est carré (`width: var(--ctl-h)`), texte `+`, `aria-label` et `title`
  « Nouveau projet ». `.hero-top` passe en `align-items: center`. Même taille de texte (13px) et
  graisse (600) pour tous.
- [x] Adapter les tests existants qui cherchent le texte « Nouveau projet » sur le bouton (ils
  cherchent l'`aria-label`) ; aucun test supprimé.
- [x] `mise run test` et `mise run lint` verts.
- [x] Captures à 1440, 900 et 390 px des deux vues (« Tableau » et « Backlog ») : mêmes hauteurs, le
  « + » carré, l'empilement du téléphone inchangé.
- [x] `CHANGELOG.md` : « Les contrôles de l'en-tête (pause, limite de sessions, projet) ont la même
  hauteur et la même allure ; « Nouveau projet » devient un bouton « + ». »
- [x] Commit, PR en brouillon `vue-unique-entete`, captures dans la description.

## Phase 2 : tous les points dans le kanban

Conception : § Point hors carte, § Point sur une carte cachée. Tout s'ajoute à la vue « Backlog » ;
« T'attend » reste dans la vue « Tableau » jusqu'à la phase 4.

**Fichiers :** `index.html` (`kanbanColumn`, `waitingGroup`, `projectHead`, `renderBacklog`, HTML
du hero du backlog, CSS), `internal/adapters/httpui/page/page_test.mjs`, `CHANGELOG.md`.

**Produit :**
- `asksOn(items) -> number` : points ouverts rattachés à l'une de ces cartes, sans réponse de
  Gabriel (`!(p.replies && p.replies.length)`). Extrait du calcul de `kcol-pts`, qui l'utilise.
- `offCardPoints(b) -> point[]` : points ouverts dont `item` est vide ou absent de `b.items`, triés
  par `sortPoints`.
- `pointsElsewhere(b, project) -> number` : points ouverts dont la carte est dans `b.items` avec un
  `project` différent de `project` ; 0 quand `project` est vide.
- `pointsPill(n) -> Element|null` : pastille `k-pts` (icône `i-ask` puis « 1 point » ou
  « N points »), `null` à 0.
- Éléments : `#offcard` (section, au-dessus du formulaire « Nouveau projet » et du kanban, dans
  `#backlog-body`) ; bouton `#backlog-elsewhere` (dans `.hero-top`, juste après le titre).

### Tâche 2.1 : la pastille des plis

- [x] **Tests (rouges)** :
  - `plis : le groupe « En attente » replié dit ses points sans réponse` : une colonne avec deux
    cartes en attente, l'une portant deux points ouverts sans réponse, l'autre un point répondu ;
    replié, le bouton `k-fold` contient une `k-pts` de texte « 2 points », après la `k-new` si
    elle y est ; déplié (`kanban_waiting_open`), aucune `k-pts`.
  - `plis : un projet replié dit, dans chaque colonne, les points de ses cartes cachées` : sous
    « Tous les projets », le projet `web` replié (`kanban_projects_closed`) a une carte « Prêt »
    avec un point et une carte « En cours » sans point : le `k-pfold` de « Prêt » dit « 1 point »,
    celui d'« En cours » n'a pas de `k-pts`.
  - `plis : un point fermé ou répondu ne compte pas sur le pli` (un fermé, un avec `replies`).
  - `colonnes : la pastille de colonne compte comme avant` : les tests existants de `kcol-pts`
    restent verts sans changement.
- [x] Rouges : `k-pts` introuvable.
- [x] Implémenter `asksOn`, `pointsPill`, leur usage dans `kanbanColumn`, `waitingGroup` (quand
  `!open`, sur `waiting`) et `projectHead` (quand `closed`, sur `mine`). CSS de `k-pts` : celle de
  `kcol-pts` (orange), en ligne comme `k-new`.
- [x] Verts.

### Tâche 2.2 : le bloc « Hors carte » et le lien « autres projets »

- [x] **Tests (rouges)** :
  - `hors carte : un point sans carte ou sur une carte inconnue s'affiche au-dessus du kanban` :
    trois points ouverts (sans `item`, `item: "inconnue"`, `item` d'une carte connue) ; `#offcard`
    contient deux `pt` dans l'ordre de `sortPoints`, sa première ligne dit « Hors carte » ; il
    précède le kanban dans `backlog-body`.
  - `hors carte : absent sans point hors carte` : `#offcard` n'est pas dans `backlog-body`.
  - `hors carte : affiché quel que soit le projet choisi` : `backlog-project` vaut `web`, le bloc
    reste.
  - `hors carte : le formulaire « Nouveau projet » vient après le bloc` : formulaire ouvert, l'ordre
    des enfants de `backlog-body` est `offcard`, formulaire, kanban.
  - `hors carte : une réponse en cours garde le focus et le curseur quand un tableau arrive` :
    focus dans la `textarea` du point, curseur 3-5, nouveau tableau (un autre point ajouté) ; la
    nouvelle `textarea` a le focus et `selectionStart`/`selectionEnd` 3 et 5 (Review Focus 1).
  - `hors carte : le bloc se redessine quand un point change` : la clé du kanban contient tous les
    points ouverts, pas seulement ceux d'une carte (fermer le point hors carte le retire).
  - `autres projets : le lien compte les points des autres projets et remet « Tous les projets »` :
    projet `web` choisi, deux points sur des cartes du projet `chef`, un sur `web`, un hors carte ;
    `backlog-elsewhere` dit « 2 dans d'autres projets », n'est pas `hidden` ; son clic met
    `backlog-project` à `""`, cache le lien et donne le focus au sélecteur `backlog-project` (le lien
    qui avait le focus disparaît) (Review Focus 5 : le hors carte n'y entre pas).
  - `autres projets : un tableau qui cache le lien sous le focus rend le focus au sélecteur` : focus
    sur `backlog-elsewhere`, nouveau tableau où le seul point ailleurs est fermé ; le lien est
    `hidden` et `doc.activeElement === byId["backlog-project"]`. Le lien est dans le hero, hors de
    `backlog-body` : le `refocus` de fin de `renderBacklog` ne le couvre pas, la mise à jour du lien
    le fait elle-même.
  - `autres projets : caché sous « Tous les projets » ou sans point ailleurs`.
  - `hors carte : un point sur une carte écartée y figure` : la carte n'est pas dans `items` (le
    serveur ne l'envoie pas), le point est dans `#offcard` (Review Focus 5).
- [x] Rouges.
- [x] Implémenter `offCardPoints`, `pointsElsewhere` ; dans `renderBacklog` : le lien est mis à
  jour avant la clé (comme les chiffres) ; la clé prend `(board.points || []).filter((p) => p.open)`
  au lieu des seuls points rattachés, et `offCardPoints(board).map((p) => p.id)` ; `#offcard` est
  un `section` de classe `offcard` (`h2` « Hors carte », puis `pointCard(p)` hors carte, rendu
  complet) mis en tête des enfants de `backlog-body`. Le `refocus` de fin de `renderBacklog` couvre
  ses champs (même racine). CSS : pleine largeur, `max-height: 40vh; overflow-y: auto`, mêmes
  marges que le kanban.
- [x] Verts ; `mise run test`, `mise run lint`.
- [x] Captures avec les vraies données (le 06/12 la base n'avait aucun point hors carte : en
  ajouter un dans la copie, `chef-board --db <tmp>/board.db point open …` sans `--item`, et un sur
  une carte d'un projet replié).
- [x] `CHANGELOG.md` : « Le backlog montre chaque point ouvert : un bloc « Hors carte » au-dessus
  des colonnes pour ceux qui n'ont pas de carte affichée, une pastille « N points » sur un groupe
  « En attente » ou un projet replié, et, avec un projet choisi, un lien « N dans d'autres projets ». »
- [x] Commit, PR en brouillon `vue-unique-points`.

**Écarts (phase 2)** : la clé du kanban ne reprend pas `offCardPoints(...).map(id)` en plus des
points ouverts, qui les contiennent déjà ; le défilement du bloc « Hors carte » est gardé au
redessin ; `.ctl:empty { display: none }` (relecture de la phase 1 : un contrôle encore vide
montrait sa bordure avant que le script le remplisse).

## Phase 3 : bandeau et tiroir

Conception : § Bandeau, § Tiroir, § Téléphone. Le bandeau et le tiroir s'ajoutent à la vue
« Backlog », entre son en-tête et le kanban ; la vue « Tableau » garde son mot, ses rappels, ses
ressources et ses plis jusqu'à la phase 4.

**Fichiers :** `index.html` (HTML de la vue backlog : `#strip` après `#backlog-figs` et
`#backlog-pause` ; `#drawer` en dernier enfant de `main`, **hors de toute section `.glass`** : leur
`backdrop-filter` ferait de la section le bloc contenant de `position: fixed`, et le tiroir plein
écran du téléphone suivrait la section au lieu de la fenêtre ; `main` n'a pas de filtre. Titre `h1`
avec `id="backlog-title"` et `tabindex="-1"` ; JS ; CSS), `internal/adapters/httpui/page/page_test.mjs` (faux DOM : voir tâche 3.1),
`CHANGELOG.md`.

**Statique ou construit :** le faux DOM ne lit pas le HTML (`getElementById` crée un nœud vide) ;
ce qui est statique se teste par regex sur `html`, ce qui est construit par le JS se teste dans le
faux DOM, et le JS pose lui-même tout état qui change.

| Élément | Statique dans le HTML | Construit ou posé par le JS |
|---|---|---|
| `#strip` | l'élément, vide | `hidden` à chaque rendu ; le mot, la ressource prise, les boutons (`aria-expanded`, `aria-controls`) |
| `#drawer` | l'élément, `role="dialog"`, `aria-modal="false"`, `aria-labelledby="drawer-title"`, `hidden` | `hidden` à chaque rendu (`!drawer.tab`) |
| `#drawer-title` | l'élément `h2` | son texte (nom de l'onglet) |
| `#drawer-tabs` | le conteneur, `role="group"` | les cinq boutons, créés une fois et mis à jour sur place (`aria-pressed`), comme `pause-select` |
| `#drawer-close` | le bouton ×, `aria-label="Fermer"` | son écouteur |
| `#drawer-body` | le conteneur | son contenu |
| `#backlog-title` | `id`, `tabindex="-1"` | rien |

**Produit :**
- `DRAWER_TABS = [["resources", "Ressources"], ["reminders", "Rappels"], ["rules", "Consignes"], ["notes", "Notes"], ["frictions", "Frictions"]]`.
- `heldLabel(resources) -> string` : `""` sans ressource prise ; une : `<name> · <holder>`
  (`name || id`) ; deux ou plus : « N ressources prises ».
- `stripButtons(b) -> [tab, label][]` : dans l'ordre Rappels (si `chef.reminders.trim()`, sans
  nombre), Consignes N, Notes N, Frictions N, chacun seulement si sa liste n'est pas vide.
- `stripWraps(stripWidth, rightWidth, hasWord) -> boolean` : `hasWord && stripWidth - rightWidth < STRIP_WORD_MIN`.
  `rightWidth` est la largeur **naturelle** de la partie droite : somme des largeurs de ses enfants
  (`flex: none`, indépendantes de `.wrap`) plus les écarts entre eux (nombre d'enfants moins un,
  fois `parseFloat(getComputedStyle(right).columnGap) || 0`, lu sur la feuille et non recopié en
  constante), pas la largeur du conteneur, qui change avec `.wrap` ; `stripWidth` est `#strip.clientWidth`, qui n'en dépend pas non plus. Ainsi poser ou
  ôter `.wrap` ne change pas l'entrée du calcul, et le `ResizeObserver` ne boucle pas. Sans mot
  (`hasWord` faux), jamais de `.wrap` : une partie droite plus large que le bandeau défile de côté
  par son `overflow-x: auto` (tâche 3.1). La mesure ne tourne que dans le navigateur (au rendu et
  par le `ResizeObserver`) ; les tests couvrent la fonction pure.
- `drawerTop(stripBottom, mainTop) -> number` : `Math.max(0, stripBottom - mainTop)` (position
  dans `main`, qui porte le tiroir).
- `drawerKeyOf(b, now) -> string` : JSON de `chef.word`, `chef.wordAt`, `chef.reminders`,
  `resources`, `rules`, `notes`, `frictions` et `parisDay(new Date(now).toISOString())`
  (`parisDay` prend une chaîne ISO).
- État : `drawer = { tab: "", opener: null }` ; `openDrawer(tab, opener)`, `closeDrawer(returnFocus = true)`,
  `renderStrip(now)`, `renderDrawer(now)`.
- `data-field` des boutons du bandeau : `strip:<tab>` (et `strip:word`, `strip:held`), pour
  `refocus`.

### Tâche 3.1 : le bandeau

- [x] Faux DOM : `doc.addEventListener` (garde les écouteurs, exposés par `page()` en
  `docListeners`) ; `doc.body` (un nœud du faux DOM, pour la classe `drawer-open`) ; pas de
  `ResizeObserver` dans le contexte (la page s'en passe).
- [x] **Tests (rouges)** :
  - `bandeau : mot du chef à gauche, coupé, entier au survol` : `chef.word` long ; `#strip` a un
    bouton `strip-word` dont le `title` est le mot entier et le texte se termine par « le chef, »
    suivi de l'heure (`wordWhen`) ; la règle CSS `.strip-word` a `text-overflow:\s*ellipsis` et
    `white-space:\s*nowrap`.
  - `bandeau : une ressource prise donne son nom et son détenteur ; deux se résument` :
    `heldLabel` sur 0, 1 et 3 ressources (« », « Stack reader-hub locale · xteink-build »,
    « 3 ressources prises ») ; dans `#strip`, le bouton `strip-held` est absent sans ressource
    prise.
  - `bandeau : un bouton par liste non vide, Rappels sans nombre` : `stripButtons` sur un tableau
    avec 2 rappels (texte), 0 consigne, 3 notes, 1 friction rend
    `[["reminders","Rappels"],["notes","Notes 3"],["frictions","Frictions 1"]]`.
  - `bandeau : absent sans mot, sans ressource prise et sans liste` : `#strip` est `hidden`.
  - `bandeau : seuil de deux lignes` : `stripWraps(900, 600, true) === false`,
    `stripWraps(780, 600, true) === true`, `stripWraps(500, 600, false) === false`.
  - `bandeau : le focus reste sur son bouton quand un tableau arrive` : focus sur
    `strip:notes`, nouveau tableau avec une note de plus ; le nouveau bouton « Notes 4 » a le focus.
- [x] Rouges.
- [x] Implémenter `heldLabel`, `stripButtons`, `stripWraps`, `renderStrip` (appelé par
  `renderBoard`, à côté de `renderBacklog`, avec sa propre clé ; le bandeau se reconstruit seulement
  si elle change, puis `refocus($("strip"), …)` si un de ses boutons avait le focus). Classe `wrap`
  posée par `stripWraps` sur `#strip`, recalculée au rendu et par un `ResizeObserver` quand il
  existe. CSS : verre comme les cartes ; à droite `flex: none`, nom pris `max-width: 260px` coupé
  par « … » ; `.wrap` et `@media (max-width: 720px)` : le mot sur sa ligne, la ligne de boutons
  `overflow-x: auto`, ressources prises en premier ; sans mot, la partie droite seule défile de côté
  (`overflow-x: auto`) au lieu de passer à la ligne. Couleur des ressources prises : `--hold`.
- [x] Verts.

### Tâche 3.2 : le tiroir

- [x] **Tests (rouges)** :
  - `tiroir : un bouton du bandeau l'ouvre sur son onglet, le reclic le ferme` : clic sur
    « Notes 3 » : `#drawer` n'est plus `hidden`, l'onglet « Notes » est `aria-pressed="true"`, le
    bouton a `aria-expanded="true"` et `aria-controls="drawer"` ; reclic : `hidden`,
    `aria-expanded="false"`.
  - `tiroir : la ressource prise ouvre « Ressources »` : clic sur `strip-held` : onglet
    « Ressources » `aria-pressed="true"`.
  - `tiroir : le mot du chef ouvre « Rappels », mot entier en tête puis les rappels` : le mot,
    linkifié, avec son heure ; sans rappel, « Aucun rappel. » sous le mot.
  - `tiroir : cinq onglets, toujours` : sans consigne, l'onglet « Consignes » existe et dit
    « Aucune consigne. » ; idem notes, frictions, ressources (« Aucune ressource suivie. »).
  - `tiroir : « Ressources » liste aussi les libres` : deux ressources, une prise ; deux `res`,
    pastilles « xteink-build » et « libre » (`resourceRow`).
  - `tiroir : ouvert, il reste sur son onglet quand un tableau arrive ; rien n'est reconstruit si sa
    clé ne change pas` : même nœud de contenu après un tableau qui ne change qu'une carte ; une note
    ajoutée redessine l'onglet et garde le `scrollTop` et un `details` déplié (`remembered`).
  - `tiroir : le jour de Paris entre dans sa clé` : `drawerKeyOf` diffère pour deux `now` de part et
    d'autre de minuit à Paris.
  - `tiroir : à l'ouverture le focus y entre, à la fermeture il revient au bouton` : après le clic,
    `doc.activeElement` est dans `#drawer` ; × : le focus revient au bouton « Notes 3 ».
  - `tiroir : le bouton ouvreur a disparu, le focus va au titre` (Review Focus 2) : ouvert par
    « Consignes 1 », tableau sans consigne, ×, `doc.activeElement === byId["backlog-title"]`.
  - `tiroir : Échap le ferme depuis le tiroir ou le bandeau, pas depuis un champ` (Review Focus 3) :
    `docListeners.keydown({ key: "Escape" })` avec le focus dans le tiroir : fermé ; avec le focus
    dans la `textarea` de Modifier d'une carte : le tiroir reste ouvert (le formulaire, lui, se ferme
    par son propre écouteur).
  - `tiroir : quitter la vue le ferme` : ouvert, `location.hash = "#<id de session>"`, `select()` :
    `hidden` ; retour à `#backlog` : toujours `hidden`.
  - `tiroir : rôle de dialogue non modal` : `role="dialog"`, `aria-modal="false"`,
    `aria-labelledby="drawer-title"`, `drawer-title` porte le nom de l'onglet.
  - `tiroir : sa position suit le bas du bandeau sans passer au-dessus de la vue` :
    `drawerTop(180, 60) === 120`, `drawerTop(20, 60) === 0`.
  - `tiroir : hors de la section en verre` : dans `html`, `id="drawer"` vient après la fermeture de
    la dernière `section` et avant `</main>`.
  - `tiroir : la page derrière ne défile pas sur téléphone` : ouvert,
    `doc.body.classes.has("drawer-open")` ; fermé, plus. La page pose la classe par
    `document.body.classList.toggle("drawer-open", on)` (le faux DOM n'a que `classList.toggle`).
- [x] Rouges.
- [x] Implémenter : HTML de `#drawer` selon le tableau « Statique ou construit » ; `openDrawer` / `closeDrawer` / `renderDrawer`
  (appelé par `renderBoard`, clé `drawerKeyOf` ; rendu des listes par `resourceRow`, `entry`,
  `frictionRow`, comme les plis de la vue « Tableau ») ; un écouteur `keydown` sur `document` pour
  Échap (`within($("drawer"), active) || within($("strip"), active)`) ; `select()` appelle
  `closeDrawer(false)` ; la position grand écran : `--drawer-top` posé par `drawerTop` au rendu et à
  l'événement `scroll` de `#backlog` (la phase 4 le déplace sur `#board`). CSS grand écran : `main` en
  `position: relative`, `#drawer` (classe `glass` sur lui-même : son propre filtre ne gêne pas sa
  position) `position: absolute; right: 0; bottom: 0; top: var(--drawer-top); width: 380px; overflow-y: auto`,
  en verre ; écran étroit : `position: fixed; inset: 0; width: auto`, × en haut, et
  `body.drawer-open { overflow: hidden }`. Le tiroir n'est pas dans la chaîne de défilement de
  `scrolled()` : rien à changer au glisser.
- [x] Verts ; `mise run test`, `mise run lint`.
- [x] Captures : bandeau avec et sans ressource prise à 1440, 900 (deux lignes attendues avec une
  ressource prise et un mot), 390 ; tiroir ouvert sur « Ressources » et « Rappels » à 1440 et 390 ;
  défilement du conteneur avec le tiroir ouvert à 1440 (le tiroir remonte jusqu'au haut de la vue).
  Une carte glissée dans une colonne visible, tiroir ouvert, se range comme sans tiroir (essai à la
  main dans le Playwright, pas de test automatique : le faux DOM n'a pas de mise en page).
- [x] `CHANGELOG.md` : « Le backlog montre sous son en-tête le mot du chef et les ressources prises,
  et des boutons « Rappels », « Consignes », « Notes », « Frictions » qui ouvrent un tiroir à droite,
  avec aussi la liste de toutes les ressources. »
- [x] Commit, PR en brouillon `vue-unique-bandeau`.

**Note pour la phase 4 (relecture de #188)** : le bandeau se cache sans mot, sans ressource prise et
sans liste non vide ; l'onglet « Ressources » n'a alors aucun bouton. La conception le prévoit (§ Bandeau :
« le tiroir n'a alors pas de bouton pour s'ouvrir, et il n'a rien à montrer d'autre que des ressources
libres », *Mon choix*) ; la vue « Tableau » montrait ces ressources libres, la phase 4 les retire :
le dire dans la description de la PR, sans changer la conception.

**Écarts (phase 3)** : l'essai à la main d'un glisser-déposer tiroir ouvert n'a pas été fait (les
captures vérifient la position et le défilement du tiroir) ; le tiroir a un fond opaque
(`--glass-cover`) : en verre, le kanban transparaissait dessous ; sur un mot long, « le chef, <heure> »
est coupé avec lui (le survol et l'onglet « Rappels » le disent en entier). Échap ferme le tiroir partout sauf dans un
champ de saisie (relecture de #188 ; la conception le limitait au tiroir et au bandeau). Le tiroir
couvre les colonnes de droite tant qu'il est ouvert : prévu par la conception (§ Tiroir, dernier
point, « Mon choix »).

## Phase 4 : une seule vue

Conception : § Ce qui disparaît, § Navigation, § En-tête, § Téléphone. La vue « Backlog » devient
la vue « Tableau » ; la vue « Tableau » d'avant disparaît.

**Fichiers :** `index.html` (HTML de la barre et des vues, `viewOf`, `select`, `renderBoard`,
`renderBacklog`, `renderFigs`, `counters`, `renderPause`, `renderLimit`, `openBoard`, `scrolled`,
CSS), `internal/adapters/httpui/page/page_test.mjs`, `CHANGELOG.md`.

**Relecture en deux commits :** 4.1 (fusion et navigation) puis 4.2 (retrait du code mort et des
tests), pour que le relecteur voie à part ce qui change de comportement et ce qui n'est que retiré.

**Produit :** une section `#board-view` qui contient, dans l'ordre : `#board-error`, puis le
conteneur qui défile `#board` (la classe `stale` y reste) avec le hero (`.hero-top` : `h1#board-title`
`tabindex="-1"`, `#backlog-elsewhere`, `#board-pause-select`, `#board-limit`, `#backlog-project`,
`#backlog-new-project`, `#board-checked`), `#board-figs`, `#board-pause`, `#strip`, puis
`#backlog-body` (`#offcard`, formulaire, kanban) ; `#drawer` reste le dernier enfant de `main`, hors
de la section.

**Lectures de `#backlog` à déplacer sur `#board`** (le faux DOM ne verrait pas l'oubli : son
`getElementById` crée le nœud manquant, mais le vrai navigateur rendrait `null` et lèverait une
`TypeError` à chaque rendu) :
- `scrolled` (`index.html:2522`) ;
- `autoScroll` (`index.html:2534`) ;
- `renderBacklog`, le défilement de la vue gardé au redessin (`index.html:3109`, `view.scrollTop`) ;
- l'écoute `scroll` qui pose `--drawer-top` (phase 3) ;
- la règle CSS écran étroit `#board, #backlog { overflow: visible; }` (`index.html:1000`), qui
  devient `#board { … }`.

### Tâche 4.1 : fusion des vues et navigation

- [ ] Faux DOM : `history.replaceState(state, title, url)` (garde les appels, met à jour
  `location.hash`).
- [ ] **Tests (rouges)** :
  - `vue unique : une seule entrée dans la barre` : pas de `nav-backlog` ni de `backlog-badge` dans
    le HTML ; `board-badge` dit le nombre de points ouverts, tous projets confondus, projet `web`
    choisi.
  - `vue unique : #backlog devient #tableau sans entrée d'historique` (Review Focus 4) : page
    chargée sur `#backlog` : `replaceState` appelé une fois avec `#tableau`, `board-view` visible.
  - `vue unique : le titre compte tous les points ouverts, quel que soit le projet` : « 3 points
    t'attendent » avec `web` choisi et un seul point sur `web` ; « Tableau » sans tableau reçu.
  - `vue unique : les chiffres` : avec `web` choisi, `board-figs` dit, dans l'ordre, « à valider »,
    « à tester », « en cours » comptés sur `web`, puis « sessions », « travaillent »,
    « attendent » sur toutes les sessions ; plus de « fait aujourd'hui » ; un projet sans carte
    affiche les trois premiers à 0 ; un tableau sans carte ne les affiche pas ; avant la première
    liste des sessions (`loaded` faux), seuls ceux des cartes s'affichent. Aucun n'est un bouton ni
    un lien.
  - `vue unique : sessions vues il y a …` : `board-checked` dans `.hero-top`, absent quand
    `chef.checkedAt` est illisible.
  - `vue unique : grisé du tableau périmé` : le test existant de `#board.stale` reste vert ;
    `#board` contient `backlog-body`.
  - `vue unique : l'infobulle de « Tableau » garde la pause` : « Tableau — pause complète ».
  - `vue unique : le glisser vise le nouveau conteneur` : `scrolled` lit `$("board").scrollTop`
    (test existant de `autoScroll` adapté).
  - `vue unique : le script ne lit plus #backlog` : `assert.doesNotMatch(script, /(\$|getElementById)\(\s*(["']backlog["']|BACKLOG_VIEW)\s*\)/)`
    (ni `$` ni `getElementById`, en chaîne ou par la constante `BACKLOG_VIEW`, qui reste pour
    reconnaître le fragment `#backlog` ; un id passé par une autre constante n'est pas attrapé, le
    relecteur le cherche)
    et `assert.doesNotMatch(html, /id="backlog"/)`.
  - `vue unique : le tiroir se ferme vers une session et reste fermé au retour` (test de la phase 3
    adapté à `#tableau`).
- [ ] Rouges.
- [ ] Implémenter : HTML ci-dessus ; `viewOf` et `select()` (une seule vue ; `#backlog` →
  `history.replaceState(null, "", "#tableau")` ; plus de `backlogOpen`) ; `renderBoard` garde
  badge, favicon, titre, `board-checked`, chiffres, pause, limite, bandeau, tiroir et appelle
  `renderBacklog` ; `renderBacklog` ne touche plus ni badge ni chiffres ; `renderFigs` produit les
  six chiffres sur le projet choisi (`backlogProject`) pour les cartes ; `counters` perd
  `faitsAujourdhui` et ses paramètres `done`, `now`, `items` ; `renderPause` et `renderLimit` ne
  bouclent plus sur deux vues ; l'écran de reconnexion d'`openBoard` remet `backlog-body` à
  « Chargement du tableau… » et vide `board-checked` ; les lectures de `#backlog` et la règle CSS listées
  plus haut passent sur `#board`. Le repli du focus à la
  fermeture du tiroir vise `board-title` (au lieu de `backlog-title`). CSS écran étroit
  (`max-width: 720px`) : l'en-tête s'empile en titre (et lien « autres projets ») ; pause et
  limite ; sélecteur de projet et « + » sur une même ligne ; chiffres à la ligne.
- [ ] Verts.

### Tâche 4.2 : retrait du code mort et des tests qui le couvrent

- [ ] Retirer `boardBody`, `projectCard`, `doneFacts`, `doneToday`, `doneRow`, `foldList`,
  `byUpdatedDesc`, `#board-word`, la vue `#backlog-view`, et toute fonction ou règle CSS restée sans
  usage (`.board-grid`, `.folds`, `.proj…`, `.done-today`, `#backlog` comme conteneur) : vérifier
  chacune par `grep` dans `index.html` avant de la retirer.
- [ ] Tests : supprimer ceux des sections disparues (« Fait aujourd'hui », « Projets » et la
  carte d'un projet, « Jours précédents », « Détail », le chiffre « faits aujourd'hui ») ; adapter,
  sans les supprimer, ceux des éléments qui changent de place : les points de « T'attend » (réponse,
  focus, priorité, approbation sans formulaire) vers `#offcard` ; « Ressources exclusives » vers
  l'onglet « Ressources » du tiroir ; les plis « Consignes », « Notes », « Frictions » vers leurs
  onglets ; le mot et les rappels vers le bandeau et l'onglet « Rappels » ; le chemin par défaut de
  `backlogPage` devient `""` (vue par défaut). Lister les tests supprimés dans la description de
  la PR.
- [ ] `mise run test`, `mise run lint` verts.
- [ ] Captures : 1440, 900 et 390 px (à 390, l'empilement de l'en-tête décrit en 4.1), avec et sans point hors carte, tiroir fermé et ouvert ; une
  session ouverte puis le retour au tableau.
- [ ] `CHANGELOG.md` : « Une seule vue « Tableau » : le kanban, avec le mot du chef, les ressources
  prises et le tiroir. Disparaissent la vue « Backlog » (un lien `#backlog` mène au tableau),
  « T'attend » (les points sont sur leur carte, ou dans « Hors carte »), « Fait aujourd'hui »,
  « Projets », « Jours précédents », « Détail » et le chiffre « faits aujourd'hui ». »
- [ ] Commit, PR en brouillon `vue-unique-fusion`.

## Après la phase 4

- Le chef passe la carte en « à tester » ; Gabriel essaie la page, servie par le serveur local
  réinstallé (accord permanent du 04/12 pour la vue web).
- La session qui a publié les pages de la conception et des maquettes propose leur suppression,
  une à la fois, sur le oui de Gabriel.

## Handoff

Passation de la session `vue-build` (06/12, soir) vers la session qui construit la phase 4.

- **But** : phase 4 (« Une seule vue »), tâches 4.1 puis 4.2, deux commits séparés, une PR en
  brouillon `vue-unique-fusion`. Les phases 1 à 3 sont fusionnées et déployées (#184, #186, #188).
- **Carte** : `chef-fusionner-la-vue-tableau-et-backlog`, assignée à `vue-build` (le chef te la
  réassigne) ; tenir son dernier état (`chef-board item status … --as vue-build`). Elle est en
  `build`. Points ouverts : aucun.
- **Branche et worktree** : `vue-unique-fusion`, partie de `origin/main` (5105f02), dans le worktree
  `.claude/worktrees/vue-build`. Cette passation y est le premier commit, poussé.
- **Décisions** (toutes dans la conception et ce plan, ne pas les redemander) : voir § Global
  Constraints et la phase 4. Prises en cours de route, avec accord du chef :
  - le tiroir **couvre** les colonnes de droite tant qu'il est ouvert (conception § Tiroir, dernier
    point) ; le chef l'a accepté ;
  - Échap ferme le tiroir partout sauf dans un champ de saisie (relecture de #188) ;
  - le tiroir a un fond opaque (`--glass-cover`) ;
  - ressources libres sans bandeau : le bandeau se cache sans mot, sans ressource prise et sans
    liste ; l'onglet « Ressources » n'a alors aucun bouton. Prévu par la conception (§ Bandeau,
    *Mon choix*) ; **le dire dans la description de la PR de la phase 4**, comme la vue « Tableau » qui
    les montrait disparaît.
- **#187 (terminal)** : il déplace le script de `index.html` vers `internal/adapters/httpui/page/app.js`
  et `page_test.mjs` lira `app.js`. S'il fusionne avant ta PR, rebase et reporte ton JS (il est sans
  script ni gestionnaire en ligne) ; le chef prévient à la fusion. Vérifier d'abord `git log
  origin/main` et `ls internal/adapters/httpui/page/`.
- **Le code des phases précédentes** : `renderBacklog` (kanban, `#offcard`, lien
  `#backlog-elsewhere`), `renderStrip`/`renderDrawer`/`openDrawer`/`closeDrawer`/`drawerTop`/
  `measureStrip` (bloc ajouté juste avant `renderBoard`), `.ctl`. Le faux DOM du test (`page()`)
  a `doc.addEventListener`, `doc.body`, `docListeners`. Lectures de `#backlog` à déplacer sur `#board`
  listées dans la phase 4 ; `$("backlog").addEventListener("scroll", updateDrawerTop)` (phase 3) en
  fait partie.
- **Pièges rencontrés** :
  - le faux DOM ne lit pas le HTML : un nœud statique n'a pas de `parentNode` (relier à la main dans
    le test, voir `wire` dans `page_test.mjs`) ; `scrollTop` posé avant rattachement est ignoré par
    un vrai navigateur (le faux DOM ne le voit pas) ;
  - `heredoc` dans Bash est refusé dans un worktree isolé : écrire les fichiers avec Write puis
    `python3 fichier.py` ;
  - un test dont le jour compte (clé du tiroir) fige l'horloge (`frozenAt(NOON, …)`), sinon un
    `renderBoard()` sans argument (liste des sessions) utilise l'heure réelle.
- **Captures** : méthode du plan (copie de la base dans un dossier 0700, `chmod 600` de la base,
  `chef-board --db`, serveur sur `-socket`, `socat`, Playwright sous `systemd-run`) ; scripts de
  phase 3 disponibles dans `$CLAUDE_JOB_DIR/tmp` seulement tant que ce job vit : les réécrire. Les
  captures des phases 1 à 3 sont dans `~/Pictures/vue-unique/`.
- **À ne pas refaire** : rien des phases 1 à 3. Ne pas relancer de relecture soi-même : le chef la fait.
- **Commande pour la session suivante** (fish), depuis le worktree :
  `cd ~/Projects/github.com/Crocmagnon/claude-chef-ui/.claude/worktrees/vue-build; claude -n vue-build` puis
  « Phase 4 de docs/plans/2026-12-06-vue-unique.md, voir le § Handoff ».
