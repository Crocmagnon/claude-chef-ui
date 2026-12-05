# Cartes en attente et échéances, fin de « Plus tard »

État : plan du 05/12 (session `cartes-attente`, carte `chef-cartes-attente-echeance`), relu
(relecture indépendante intégrée). Part du backlog par projet (`docs/plans/2026-12-05-backlog.md` :
modèle des cartes, migration précédente).

**Avancement** : tâche 1 fusionnée (#113) et déployée le 05/12 à 20 h 15 ; tâche 2 fusionnée
(#116) et déployée à 20 h 47 ; tâche 3 (#117) : bascule de la vraie base faite à 20 h 55 sur
l'accord de Gabriel (sauvegarde `board.db.avant-bascule-later-20261205-205505`) ; tâche 4a en
relecture, #118 (branche `cartes-attente-retrait`).

## Décision de Gabriel (05/12, relayée par le chef comme décidée)

Tout devient carte. Les cartes prennent un champ « en attente de … » (la condition qui les
déclenche) et une échéance facultative, visibles dans la page : les cartes datées triées en tête,
une carte en attente ne passe pas pour du travail à lancer, ni dans la page ni pour le chef qui
démarre les cartes prêtes. Les entrées « Plus tard » restantes deviennent des cartes, puis la
collection `later` disparaît : CLI, base, page.

Cette décision remplace, pour « Plus tard », la décision 2 et le choix 6A du backlog : les
engagements datés ou à déclencheur extérieur, le ménage et les tâches de poste maison, srv-1 et
YNAB, qui y restaient, deviennent eux aussi des cartes. L'avancement des projets concernés compte
ces cartes (liseuses 0/1 → 0/3, dotfiles 0/3 → 0/5, poste-maison 0/2 → 0/3, srv-1 0/1 → 0/2 au
relevé du 05/12).

## Le modèle

Deux champs de plus sur `Item`, sans changer les états ni les transitions :

| Champ | Type | Règle |
|---|---|---|
| `Waiting` | texte d'une ligne, vide | la condition attendue, un groupe nominal que la page affiche après « En attente : » (« réception de la X4 Pro ») |
| `Due` | `Due` (`AAAA-MM-JJ`), vide | l'échéance : une date limite, qui ne bloque rien ; le type de `later` repris tel quel |

- Écrits par `item add` et `item set` (`--waiting …`, `--due AAAA-MM-JJ` ; une valeur vide les
  vide), par le chef ou une session, comme le titre et le texte ; ni l'un ni l'autre ne change
  `StateAt`. Une carte `done` ou `dropped` les garde, sans effet.
- **Garde** : le domaine refuse de sortir de `ready` vers `design` ou `build` une carte en attente,
  avec un message qui dit de lever l'attente d'abord (`item set <id> --waiting "" --as …`). Comme
  les autres règles des cartes, c'est une garde contre l'oubli.
- L'échéance seule ne bloque rien : une carte datée sans attente se lance normalement. Une carte
  qui ne doit pas partir avant une date le dit par son attente (« lundi 7/12 »), en plus de son
  échéance.
- **Un seul ordre** dans une colonne, pour la page et pour le chef (`board.CompareItemsInColumn`) :
  les cartes à lancer avant celles en attente ; dans chaque groupe, les datées d'abord, par
  échéance, puis les autres par rang. `list items` (texte et JSON) suit cet ordre : la première
  carte de `list items --state ready` est la première à lancer, comme sur la page. L'ordre
  s'écrit deux fois, en Go et dans le JS de la page (`inColumn`, qui trie aussi la vue d'un seul
  projet) : un jeu d'essai commun, `internal/adapters/httpui/page/testdata/column-order.json`,
  est lu par un test Go du paquet `httpui` (`internal/adapters/httpui/column_order_test.go`, qui
  appelle `board.CompareItemsInColumn`) et par `page_test.mjs`, et fige les deux, départages
  compris (même échéance → rang → `createdAt` → id). `testdata/` n'est pas embarqué dans le
  binaire (seuls `index.html`, le favicon et les polices le sont). Écart connu, laissé : le
  dernier départage par id compare des octets en Go et des unités UTF-16 en JS (différent hors
  BMP), et `createdAt` est servi à la seconde ; il ne joue qu'à rangs égaux, que `placeAt` évite.
- `list items` : le texte montre `due` et `waiting` ; le JSON les porte. Nouveau filtre
  **`--due`** (`list items` seulement) : les cartes dont l'échéance est atteinte (`due` ≤
  aujourd'hui à Paris), ni `done` ni `dropped`. C'est ce que le chef relit pour ses rappels, à la
  place de `list later`. `--today` garde son sens (`list done`).
- `chef-board import` et `/api/board` portent les deux champs.

## La page

- **Kanban** : sur la carte, une pastille d'échéance (comme celle de « Plus tard » aujourd'hui,
  en alerte une fois atteinte ; la clé de rendu du kanban inclut la date du jour, pour qu'une
  échéance atteinte à minuit passe en alerte sans attendre un changement du tableau) et la ligne
  « En attente : … ». « À valider » et « Prêt » suivent l'ordre commun ci-dessus ; « En cours »
  garde son tri par étape, et cet ordre à l'intérieur de chaque étape ; « À tester » et « Fait »
  ne changent pas. Dans « Prêt », les cartes en attente passent sous un intertitre « En attente »,
  après celles à lancer, une fois par projet (vue « Tous les projets » comprise) : la première carte
  de « Prêt », que le bloc Projets montre (« Ensuite : »), est la première à lancer.
- **↑ et ↓** ne s'affichent que sur une carte prête sans échéance ni attente, et la déplacent
  parmi ces seules cartes : le geste envoie le rang de la carte voisine visible (au-dessus ou
  au-dessous), que `RankItem` prend comme position dans toute la colonne ; les cartes datées ou en
  attente, placées par l'ordre commun, n'en changent pas de place.
- **Tableau** : le bloc « Plus tard » disparaît avec la collection. Ce qui le remplace est la
  question ouverte ci-dessous.
- La page n'écrit ni l'attente ni l'échéance (non-objectif) : Gabriel dit au chef qu'une attente
  est levée (« la X4 Pro est arrivée »), comme aujourd'hui.

## La migration

Relevé du 05/12 à 19 h : 6 entrées « Plus tard », toutes des engagements ; leurs projets existent
tous, sous un autre libellé pour l'un (`powerdevil-684` dit « poste maison », le projet est
`poste-maison` : le fichier d'import porte l'id). Règle de la migration précédente (choix 5A) :
un engagement devient une carte `ready` ; son déclencheur passe dans `Waiting`, sa date dans
`Due`, son texte et son `when` dans le texte de la carte.

Rien ne se perd :

- **Titre** : celui de l'entrée, tel quel, sauf le nombre de machines de rtk et dashboard.html,
  que l'attente porte (ci-dessous).
- **`when`** : recopié entier en tête du texte de la carte (« Quand : … »), même quand l'attente en
  reprend une part ; la montée de srv-1 du 11 au 20/12 y reste ainsi.
- **Texte** : à la suite, tel quel.
- **Dates** : `createdAt` de l'entrée gardé (l'import le garde), `stateAt` égal à `createdAt`
  (« dans cet état depuis » dit depuis quand l'engagement tient), `updatedAt` à la bascule.
- Le `kind` (`commitment` pour les six) n'a pas d'équivalent : un engagement devient `ready`.

| Entrée | Carte | Attente | Échéance |
|---|---|---|---|
| `colour-crash` | `liseuses-colour-crash` Diagnostic du crash de la Colour | prochaine occurrence du crash | — |
| `x4pro-procedure` | `liseuses-x4pro-installation` Procédure d'installation X4 Pro | réception de la X4 Pro | — |
| `nixos-2611-upgrade` | `srv-1-nixos-2611` Monter srv-1 en NixOS 26.11 | lundi 7/12 (relance de Gabriel) | 2026-12-07 (la montée du 11 au 20/12 reste dans le texte, par le `when`) |
| `powerdevil-684` | `poste-maison-powerdevil-684` PowerDevil 6.8.4 : vérifier le correctif et retirer le debug | arrivée de powerdevil 6.8.4 | — |
| `rtk-autres-machines` | `dotfiles-rtk-autres-machines` Retirer rtk des autres machines | passage sur les autres machines (restent : 3) | — |
| `dashboard-rm-autres-machines` | `dotfiles-dashboard-autres-machines` Appliquer le retrait de dashboard.html sur les autres machines | passage sur les autres machines (restent : 3) | — |

**rtk et dashboard.html, une carte chacune** : le travail se fait sur chacune des trois autres
machines, rien depuis celle-ci. Une seule carte par sujet, dont l'attente compte les machines
restantes (« passage sur les autres machines (restent : 2, <nom>, <nom>) ») : quand une machine
est faite, le chef, ou une session de cette machine-ci, réécrit l'attente (`item set <id>
--waiting "…" --as …`) ; les autres machines n'ont pas de base remplie, la session qui y travaille
le dit au chef. La dernière machine faite, l'attente est levée : il ne
reste que la petite PR dotfiles du texte de l'entrée (retirer les lignes de `.chezmoiremove`),
qui se lance alors de n'importe où, comme toute carte prête. Les noms des machines ne sont pas
dans le board : la session les relève à la bascule (`chef-board list sessions`, ou Gabriel), sinon
l'attente garde le seul compte.

La table est relevée à nouveau le jour de la bascule : une entrée ajoutée d'ici là y entre selon
la même règle (une idée en `validate`).

**La bascule** (script `docs/plans/2026-12-05-cartes-attente-migration.sh`, sur le modèle de
`2026-12-05-backlog-migration.sh`), **sur l'accord de Gabriel dans cette session** : vérifier
que `later` existe (`chef-board list later` accepté, sinon arrêt, voir la reprise), sauvegarde de
la base à côté d'elle (`sqlite3 .backup`, en 600), import des cartes, contrôle (chacune des cartes
de la table existe, sinon arrêt avant tout retrait), puis retrait des entrées migrées. Rejouée
d'abord sur une copie de la vraie base. Elle passe après le déploiement des tâches 1 et 2 :
l'import doit connaître les champs, et la page doit montrer l'attente, sans quoi les six cartes
prêtes, toutes en attente, s'y afficheraient comme du travail à lancer.

**Reprise après un échec** : relancé, le script reprend où il s'est arrêté. L'import (tout ou
rien) est sauté si les six cartes existent déjà ; s'il n'en existe qu'une partie, il s'arrête sans
rien retirer (état imprévu, à regarder). Le contrôle vérifie que chaque carte de la table existe, et
chaque retrait d'une entrée déjà retirée est passé. Chaque relance prend une nouvelle
sauvegarde. Le script ne se rejoue pas après la tâche 4a : `later` n'existe plus, il le constate
(`chef-board list later` refusé) et s'arrête avant la sauvegarde et tout changement.

## Retrait de « Plus tard »

- CLI : `later add|edit|rm` répondent par un message qui renvoie à `item` ; `list later` et
  `get later` disparaissent ; l'import refuse une clé `later` non vide.
- Base : une migration SQL supprime la table `later`, refusée tant qu'il reste une entrée (garde
  comme celle de `project_steps`, pour ne rien perdre), avec un message qui renvoie au script de
  bascule et à la version de `chef-board` qui sait l'appliquer. La base du tableau vit sur cette
  machine seule (les autres machines n'ont que la CLI, sans base remplie) : à vérifier avant la
  tâche 4a.
- Domaine : `LaterItem`, `LaterKind` et le service correspondant retirés ; `/api/board` ne porte
  plus `later` ; la page retire le bloc et son code.
- Se déploie après la bascule, comme #106 après la migration des étapes. Entre la bascule et ce
  déploiement, le bloc « Plus tard » de la page dit « Rien de prévu » : les échéances ne se voient
  que dans le backlog. Écart court accepté ; la tâche 4a suit la bascule de près.

## Chef et sessions (`chef.md`, dotfiles)

Après la PR de `role-worker`, qui réécrit `chef.md` en ce moment : soit décrit dans le rapport au
chef, soit une PR dotfiles ouverte sur la sienne une fois fusionnée. Gabriel fusionne. Le
changement :

- Retirer la puce `later` et `later` des listes (`rm`, sauvegarde `BOARD.md`).
- Réécrire les étapes d'import de l'ancienne page (`## Page`), où Engagements et Idées vont dans
  `later` : ils deviennent des cartes (`ready` avec `--waiting`/`--due` pour un engagement,
  `validate` pour une idée).
- Dans la puce `items` : un engagement à déclencheur extérieur ou daté est une carte avec
  `--waiting` et/ou `--due` ; le ménage et les tâches hors fonctionnalité aussi (projets
  `poste-maison`, `srv-1`, `ynab`, `memo`…).
- Le chef prend la première carte de `list items --state ready --json` sans `waiting` (l'ordre est
  celui de la page) ; il ne lance pas une carte en attente (le domaine le refuse) ; quand Gabriel
  ou un fait lève l'attente, `item set <id> --waiting "" --as chef`. À chaque passe,
  `list items --due --json` pour les échéances atteintes, à la place de `list later`.

## Déploiement

Le serveur refuse une base d'une autre version que la sienne, plus ancienne ou plus récente
(`OpenExisting`, `sqlitestore/lazy.go`) ; `chef-board` migre une base plus ancienne à son premier
appel et ne refuse qu'une base plus récente. Un ancien binaire ne rouvre donc plus une base
migrée. D'où, pour chaque tâche qui migre le schéma
(1 : version 8, colonnes ; 4a : suppression de `later`) :

1. **Sauvegarde d'abord** : `sqlite3 ~/.local/state/claude-chef-ui/board.db ".backup
   ~/.local/state/claude-chef-ui/board.db.avant-<tâche>-<AAAAMMJJ-HHMM>"`, puis `chmod 600`.
   C'est le seul retour arrière.
2. **Les deux binaires ensemble**, depuis `main` au commit de la fusion :
   `GOBIN="$HOME/.local/bin" go install github.com/Crocmagnon/claude-chef-ui/cmd/claude-chef-ui@<sha>`
   puis de même `…/cmd/chef-board@<sha>` (`docs/install.md`).
3. **Serveur aussitôt** : `systemctl --user restart claude-chef-ui`. Le nouveau serveur trouve une
   base v7 et attend sa migration (`lazy.go` : « elle migre au prochain appel de chef-board »),
   sans tomber.
4. **Migration** : `chef-board list chef` ; le serveur rouvre la base au sondage suivant.
5. Vérifier : `journalctl --user -u claude-chef-ui` (« base ouverte »), la page, `chef-board list
   items --due`.

Fenêtre de panne acceptée : entre l'étape 2 et l'étape 4, quelques secondes où l'ancien serveur
(si un `chef-board` d'une autre session migre avant le redémarrage) ou le nouveau (avant la
migration) dit la base indisponible ; la page le montre et se rétablit seule. Les écritures des
autres sessions par `chef-board` ne se perdent pas : elles migrent ou attendent.

**Retour arrière** : arrêter le serveur ; `go install` des deux binaires à la version d'avant
(`@<sha>`) d'abord, sans quoi un `chef-board` neuf, lancé entre-temps par une autre session,
migrerait de nouveau la copie remise ; supprimer `board.db-wal` et `board.db-shm` s'ils existent :
SQLite rejoue à l'ouverture le WAL resté à côté d'une base, ici les trames de la base migrée sur
la copie remise ; remettre la sauvegarde à la place de la base (une copie `.backup` n'a pas de
WAL) ; si le tag épinglé de `.chezmoidata/claude-chef-ui.yaml` (dotfiles) a été monté depuis,
le remettre à celui d'avant, sans quoi un `chezmoi apply` réinstalle le binaire qui migre ;
redémarrer. Les écritures faites entre-temps sont perdues : à relever avant (`chef-board list …
--json`).

**Tâche 4a, avant l'étape 2** : avec l'ancien binaire, `chef-board list later` doit être vide.
Sinon, une entrée ajoutée depuis la bascule, l'ajouter au script selon la même règle et le
relancer d'abord : le nouveau binaire refuserait la migration (garde de la table non vide), donc
tout appel de `chef-board`, et `later rm`, retiré, ne pourrait plus vider la table.

**Les autres sessions** : un binaire construit d'une branche sans la migration (une session qui
déploie sa branche en local, comme `kanban-gestes`) est refusé par la base migrée. Avant de
déployer, elles rebasent sur `main`. La session qui déploie le leur dit au chef.

**#113 à la fusion** (cette session, accord permanent `web-view-live-deploy`) : `git fetch`, les
étapes 1 à 5 au commit de la fusion, puis un message à `kanban-gestes` (rebaser avant son
prochain déploiement) et au chef (SHA déployé, sauvegarde). Pas de déploiement avant la fusion :
la base passerait en v8 sous les binaires des autres branches.

## Non-objectifs

- Écrire l'attente ou l'échéance depuis la page.
- Un nouvel état « en attente » : l'attente est un champ, la carte reste dans sa colonne.
- Un rappel envoyé à Gabriel à l'échéance (anti-objectif du backlog : aucune sollicitation).

## Découpage

Chaque tâche : une branche, une PR en brouillon, tests d'abord, relecture indépendante, fusion par
le chef, redéploiement local.

- **1. Domaine, base, CLI, API** : champs, migration SQL (colonnes), garde `ready` → lancement,
  ordre commun, `item add|set --waiting|--due`, `list items --due`, import, `/api/board`,
  CHANGELOG. **#113**.
- **2. Page** : pastilles, ordre commun, intertitre « En attente » dans « Prêt », ↑↓, bloc
  Projets, clé de rendu datée ; `page_test.mjs` et captures 390 et 1280 px, clair et sombre ;
  CHANGELOG. Diff étroit (la session `kanban-gestes` change la même vue en parallèle : rebase).
- **3. Bascule** des 6 entrées (script, accord de Gabriel). Après le déploiement de 1 et 2.
- **4a. Retrait de `later`** : CLI, domaine, migration SQL, `/api/board`, bloc « Plus tard » de
  la page ; CHANGELOG. N'attend pas la réponse de Gabriel. Déployé après 3.
- ~~**4b. Remplaçant du bloc « Plus tard »**~~ : abandonnée, Gabriel a choisi C (ci-dessous).
- **5. `chef.md`** (dotfiles), après la PR de `role-worker`.

## Accords de Gabriel à donner dans cette session

- La bascule de la vraie base (tâche 3) : import, puis suppression des 6 entrées « Plus tard ».
- Le déploiement de la tâche 4a, qui supprime la table `later` (vide à ce moment) : donné le 05/12.

## Question tranchée (point `cartes-attente-tableau`) : C

Gabriel, le 05/12 : « pour les échéances rien pour l'instant, on verra si besoin de quelque
chose ». Le tableau ne remplace pas le bloc « Plus tard » ; les échéances se voient sur les cartes
du backlog, et le chef les relit par `chef-board list items --due`.

Que montre le tableau à la place du bloc « Plus tard » ?

- **A. Un bloc « Échéances »** (recommandé) : les cartes datées, ni faites ni écartées, par
  échéance, celles atteintes en alerte, avec leur projet ; plus « en attente » sur celles qui le
  sont. Garde le coup d'œil qu'offrait « Plus tard » sans ouvrir le backlog.
- B. Rien sur le tableau : l'en-tête compte les échéances atteintes (« N échues ») à côté de « N à
  valider · N à tester », le détail est dans le backlog.
- C. Rien du tout : les échéances ne se voient que dans le backlog.

## Handoff

Session `cartes-attente` (id court `0020f407`, relève de `72751e35`), 05/12 vers 20 h 30 (Paris).
Relève pour la taille du contexte et parce que le travail change de nature (4a = nouvelle
implémentation), pas pour un blocage.

- **But** : la carte `chef-cartes-attente-echeance` (en `build`, assignée à `cartes-attente`).
  Mandat : ce plan, la bascule de la vraie base sur l'accord de Gabriel **dans la session**, le
  retrait de `later`, puis `chef.md`.
- **Fait** :
  - #111 (plan), #113 (tâche 1), #117 (tâche 3, script de bascule) fusionnées.
  - #113 **déployée** le 05/12 à 20 h 15 (binaires `@fb9179a`, sauvegarde
    `~/.local/state/claude-chef-ui/board.db.avant-1-20261205-2015`, base en v8). `kanban-gestes`
    prévenue ; elle a redéployé sa branche #115 (rebasée sur main) à 20 h 17 : le serveur local
    tourne sa branche.
- **PR en cours** : #116 (tâche 2, page, branche `cartes-attente-page`, worktree
  `.claude/worktrees/cartes-attente`) : prête, relue (retouches `72156ec`), captures faites, en
  revue chez le chef. Elle porte aussi les mineurs du plan demandés par le chef (retour arrière dans
  l'ordre, reprise, ligne d'Avancement) : ne pas les refaire ici.
- **Points ouverts à Gabriel** (à fermer soi-même une fois répondus) :
  - `cartes-attente-bascule` : accord donné, bascule faite, point fermé.
  - `cartes-attente-tableau` : tranché, C (rien), point fermé ; 4b abandonnée.
- **Suite, dans l'ordre** :
  1. À la fusion de #116 : demander `chef-ui-local` au chef (kanban-gestes y a sa branche),
     redéployer depuis main (`go install …@<sha>` des deux binaires, redémarrage), vérifier la page.
  2. Bascule : accord de Gabriel, puis `docs/plans/2026-12-05-cartes-attente-migration.sh` **sans
     argument** (chemin par défaut ; un chemin faux crée une base vide), après avoir demandé au chef
     de geler les écritures dans `later` pendant la minute du lancement (le contrôle
     `fromUpdatedAt` précède `later rm` de quelques secondes). Si le script s'arrête sur une entrée
     changée, mettre la table à jour (même règle) par une petite PR.
  3. 4a (retrait de `later`) : **écrite**, PR #118 (relue, rebasée sur main après #116 et la
     bascule), branche `cartes-attente-retrait`, worktree
     `.claude/worktrees/cartes-attente-retrait` (session `808be2f6`). Déploiement : accord de
     Gabriel dans la session, et `chef-board list later` vide avec l'ancien binaire avant (section
     Déploiement).
  4. 4b abandonnée (C) ; 5 (`chef.md`) après dotfiles #35 (`role-worker`).
- **Captures** (recette qui marche) : `~/.claude/jobs/0020f407/tmp/cap.sh` construit les binaires
  de la branche et une copie de la base avec les cartes d'essai, puis serveur
  `XDG_STATE_HOME=<dossier> <srv> -db <copie> -socket <dossier>/s` en arrière-plan, `socat
  TCP-LISTEN:18762,… UNIX-CONNECT:<socket>`, `chromium --headless=new --screenshot=…` (sombre :
  `--blink-settings=preferredColorScheme=0`), `firefox --headless --profile <dossier neuf>
  --screenshot`. Arrêter par `kill <pid>` lu à part : un `pgrep -f` dans la même commande se
  trouve lui-même et la commande sort en 144.
- **Pièges** : ne pas changer la branche d'un worktree pendant une relecture par sous-agent ;
  scripts hors du worktree : les écrire dans `~/.claude/jobs/<id>/tmp/` puis les lancer.
- **Ne pas refaire** : relectures de #113, #116, #117 ; rejeux du script (8 scénarios, dans #117).
