# Cartes en attente et échéances, fin de « Plus tard »

État : plan du 05/12 (session `cartes-attente`, carte `chef-cartes-attente-echeance`). Part du
backlog par projet (`docs/plans/2026-12-05-backlog.md` : modèle des cartes, migration précédente).

## Décision de Gabriel (05/12, relayée par le chef comme décidée)

Tout devient carte. Les cartes prennent un champ « en attente de … » (la condition qui les
déclenche) et une échéance facultative, visibles dans la page : les cartes datées triées en tête,
une carte en attente ne passe pas pour du travail à lancer, ni dans la page ni pour le chef qui
démarre les cartes prêtes. Les entrées « Plus tard » restantes deviennent des cartes, puis la
collection `later` disparaît : CLI, base, page.

## Le modèle

Deux champs de plus sur `Item`, sans changer les états ni les transitions :

| Champ | Type | Règle |
|---|---|---|
| `Waiting` | texte d'une ligne, vide | la condition attendue, écrite pour suivre « en attente de » : « réception de la X4 Pro » |
| `Due` | `Due` (`AAAA-MM-JJ`), vide | l'échéance, le type de `later` repris tel quel |

- Écrits par `item add` et `item set` (`--waiting …`, `--due AAAA-MM-JJ` ; une valeur vide les
  vide), par le chef ou une session, comme le titre et le texte ; ni l'un ni l'autre ne change
  `StateAt`. Une carte `done` ou `dropped` les garde, sans effet.
- **Garde** : le domaine refuse de sortir de `ready` vers `design` ou `build` une carte en attente,
  avec un message qui dit de lever l'attente d'abord (`item set <id> --waiting "" --as …`). Comme
  les autres règles des cartes, c'est une garde contre l'oubli.
- L'échéance seule ne bloque rien : une carte datée sans attente se lance normalement.
- `list items` : le texte montre `due` et `waiting` ; le JSON les porte. Le filtre `--today`
  s'étend aux cartes : celles dont l'échéance est atteinte (`due` ≤ aujourd'hui), ni `done` ni
  `dropped`. C'est ce que le chef relit pour ses rappels, à la place de `list later`.
- `chef-board import` connaît les deux champs (chemin de la migration).

## La page

- **Kanban** : sur la carte, une pastille d'échéance (comme celle de « Plus tard » aujourd'hui,
  en alerte une fois atteinte) et la ligne « en attente de … ». Dans chaque colonne, les cartes
  datées d'abord, par échéance, puis les autres dans l'ordre du rang. Dans « Prêt », les cartes en
  attente passent sous un intertitre « En attente », après celles à lancer : la première carte de
  « Prêt » (montrée par le bloc Projets) est la première à lancer. Les boutons ↑ et ↓ ne s'affichent
  pas sur une carte datée (l'échéance fixe sa place) ni en attente.
- **Tableau** : le bloc « Plus tard » disparaît avec la collection. Ce qui le remplace est la
  question ouverte ci-dessous.
- La page n'écrit ni l'attente ni l'échéance (non-objectif) : Gabriel dit au chef qu'une attente
  est levée (« la X4 Pro est arrivée »), comme aujourd'hui.

## La migration

Relevé du 05/12 à 19 h : 6 entrées « Plus tard », toutes des engagements, dont les projets
existent tous. Règle de la migration précédente (choix 5A) : un engagement devient une carte
`ready` ; son déclencheur passe dans `Waiting`, sa date dans `Due`, son texte et son `when`
dans le texte de la carte.

| Entrée | Carte | Attente | Échéance |
|---|---|---|---|
| `colour-crash` | `liseuses-colour-crash` Diagnostic du crash de la Colour | la prochaine occurrence du crash | — |
| `x4pro-procedure` | `liseuses-x4pro-installation` Procédure d'installation X4 Pro | la réception de la X4 Pro | — |
| `nixos-2611-upgrade` | `srv-1-nixos-2611` Monter srv-1 en NixOS 26.11 | — | 2026-12-07 (relance ; montée du 11 au 20/12, dans le texte) |
| `powerdevil-684` | `poste-maison-powerdevil-684` PowerDevil 6.8.4 : vérifier le correctif et retirer le debug | l'arrivée de powerdevil 6.8.4 | — |
| `rtk-autres-machines` | `dotfiles-rtk-autres-machines` Retirer rtk des trois autres machines | une session sur chacune des trois autres machines | — |
| `dashboard-rm-autres-machines` | `dotfiles-dashboard-autres-machines` Retrait de dashboard.html sur les trois autres machines | un passage sur chacune des trois autres machines | — |

La table est relevée à nouveau le jour de la bascule : une entrée ajoutée d'ici là y entre selon
la même règle (une idée en `validate`).

**La bascule** (script `docs/plans/2026-12-05-cartes-attente-migration.sh`, sur le modèle de
`2026-12-05-backlog-migration.sh`), **sur l'accord de Gabriel dans cette session** : sauvegarde
de la base à côté d'elle (`sqlite3 .backup`, en 600), import des cartes, contrôle du compte
(cartes après = avant + importées, sinon arrêt avant tout retrait), puis retrait des entrées
migrées. Rejouée d'abord sur une copie de la vraie base. Elle passe après le déploiement de la
tâche 1 (l'import doit connaître les champs).

## Retrait de « Plus tard »

- CLI : `later add|edit|rm` répondent par un message qui renvoie à `item` ; `list later` et
  `get later` disparaissent ; l'import refuse une clé `later` non vide.
- Base : une migration SQL supprime la table `later`, refusée tant qu'il reste une entrée (garde
  comme celle de `project_steps`, pour ne rien perdre).
- Domaine : `LaterItem`, `LaterKind` et le service correspondant retirés ; `/api/board` ne porte
  plus `later` ; la page retire le bloc et son code.
- Se déploie après la bascule, comme #106 après la migration des étapes.

## Chef et sessions (`chef.md`, dotfiles)

Après la PR de `role-worker`, qui réécrit `chef.md` en ce moment : soit décrit dans le rapport au
chef, soit une PR dotfiles ouverte sur la sienne une fois fusionnée. Gabriel fusionne. Le
changement :

- Retirer la puce `later` et `later` des listes (`rm`, sauvegarde `BOARD.md`, import).
- Dans la puce `items` : un engagement à déclencheur extérieur ou daté est une carte avec
  `--waiting` et/ou `--due` ; le ménage et les tâches hors fonctionnalité aussi (projets
  `poste-maison`, `srv-1`, `ynab`, `memo`…).
- Le chef ne lance pas une carte en attente ; quand Gabriel ou un fait lève l'attente,
  `item set <id> --waiting "" --as chef`. À chaque passe, `list items --today --json` pour les
  échéances atteintes, à la place de `list later`.

## Non-objectifs

- Écrire l'attente ou l'échéance depuis la page.
- Un nouvel état « en attente » : l'attente est un champ, la carte reste dans sa colonne.
- Un rappel envoyé à Gabriel à l'échéance (anti-objectif du backlog : aucune sollicitation).

## Découpage

Chaque tâche : une branche, une PR en brouillon, tests d'abord, relecture indépendante, fusion par
le chef, redéploiement local.

1. **Domaine, base, CLI** : champs, migration SQL (colonnes), garde `ready` → lancement, `item
   add|set --waiting|--due`, `list items --today`, import.
2. **Page** : pastilles, tri, intertitre « En attente » dans « Prêt », ↑↓ masqués, bloc Projets ;
   `page_test.mjs` et captures 390 et 1280 px, clair et sombre. Diff étroit (la session
   `kanban-gestes` change la même vue en parallèle : rebase).
3. **Bascule** des 6 entrées (script, accord de Gabriel). Après le déploiement de 1.
4. **Retrait de `later`** : CLI, domaine, migration SQL, page, et le remplaçant du bloc du tableau
   selon la réponse de Gabriel. Déployé après 3.
5. **`chef.md`** (dotfiles), après la PR de `role-worker`.

## Accords de Gabriel à donner dans cette session

- La bascule de la vraie base (tâche 3) : import, puis suppression des 6 entrées « Plus tard ».
- Le déploiement de la tâche 4, qui supprime la table `later` (vide à ce moment).

## Question ouverte (point `cartes-attente-tableau`)

Que montre le tableau à la place du bloc « Plus tard » ?

- **A. Un bloc « Échéances »** (recommandé) : les cartes datées, ni faites ni écartées, par
  échéance, celles atteintes en alerte, avec leur projet ; plus « en attente » sur celles qui le
  sont. Garde le coup d'œil qu'offrait « Plus tard » sans ouvrir le backlog.
- B. Rien sur le tableau : l'en-tête compte les échéances atteintes (« N échues ») à côté de « N à
  valider · N à tester », le détail est dans le backlog.
- C. Rien du tout : les échéances ne se voient que dans le backlog.
