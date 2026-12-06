# Cartes nouvelles et compteurs des colonnes

> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax.

Cartes du backlog (projet chef) :
- `chef-afficher-les-nouvelles-cartes-ajoutees-par-le-chef-dans-a-va` : « afficher les nouvelles cartes
  ajoutées par le chef dans "à valider" comme "nouvelles" pour les mettre en évidence » ;
- `chef-afficher-dans-les-colonnes-le-compteur-de-cartes-nouvelles-e` : « afficher dans les colonnes le
  compteur de cartes nouvelles et de points en attente de réponse ».

## Conception (décidée par Gabriel le 2026-12-06, point `cartes-nouvelles-regle`)

Aujourd'hui une carte porte la pastille « nouveau » et le bouton « Lu » quand son dernier état ou son
attente change après le dernier « Lu » (`Item.NewAt`, `Item.IsNew`, `MarkItemRead`). Une carte créée
sans état n'est jamais nouvelle.

- **Naître nouvelle.** Une carte créée par le chef ou une session naît nouvelle, qu'elle naisse
  « à valider » ou « prête » (`--requested`, ajout de Gabriel à la proposition). Celle que Gabriel crée
  depuis la page ne l'est pas. Même pastille, même « Lu ».
- **Cesser de l'être.** Quand Gabriel clique « Lu », ou dès qu'il agit dessus en la déplaçant (Valider,
  Écarter, Reprendre, Vu, Renvoyer, glisser d'une colonne à l'autre) : agir vaut lecture (choix A).
- **Cartes déjà là** au déploiement : pas nouvelles.
- **Compteurs.** L'en-tête de chaque colonne dit, à côté du compte, « N nouvelles » et « N points » :
  les cartes nouvelles de la colonne, et les points ouverts rattachés à ses cartes qui n'ont pas encore
  de réponse de Gabriel sur la page (une approbation compte jusqu'à sa fermeture). Rien à zéro.

### Approches considérées

- **Retenue : `CreatedBy` sur la carte.** Nouvelle colonne `created_by` (vide par défaut) ; `NewAt`
  compte la création quand l'auteur n'est ni vide ni Gabriel. Les cartes existantes et les exports
  anciens ont un auteur vide : pas nouvelles, sans réécrire de données.
- Écartée : poser `ReadAt = CreatedAt` à la création par Gabriel et migrer `read_at` des cartes
  existantes. Pas de colonne, mais une migration qui réécrit des dates, des tests de migration
  existants à changer, et un import d'export ancien qui rendrait tout nouveau.

### Choix laissés au constructeur (les miens)

- Sans état, la première ligne d'une carte nouvelle par sa création dit « nouvelle carte ».
- Le déplacement par Gabriel pose `ReadAt = NewAt()` après le déplacement : il lit aussi un état
  nouveau, pas seulement la création.
- Une carte que Gabriel crée avec une attente n'est plus nouvelle (elle l'était par `WaitingAt`) :
  il vient de l'écrire.
- `CreatedBy` sort dans `get items --json`, l'export et la page (`createdBy`).

## Global Constraints

- Migration de schéma 17 : `ALTER TABLE items ADD COLUMN created_by TEXT NOT NULL DEFAULT '';`
  CHANGELOG le dit (sauvegarde, binaires installés ensemble).
- La création compte à la seconde (`CreatedAt.Truncate(time.Second)`), comme `StatusAt` et `WaitingAt` :
  la page renvoie `newAt` à la seconde avec « Lu ».

## Review Focus

- « Lu » sur une carte nouvelle par sa création : `MarkItemRead(newAt = création)` l'éteint. Test tâche 1.
- Déplacement par le chef ou une session : ne marque rien lu. Test tâche 1.
- Carte créée par Gabriel avec une attente : pas nouvelle. Test tâche 1.
- Point rattaché à une carte d'une autre colonne, point fermé, point déjà répondu : ne comptent pas.
  Test tâche 2.
- Projet replié sous « Tous les projets », groupe « En attente » replié : les compteurs comptent toute
  la colonne. Test tâche 2.

---

### Task 1 : domaine et base

**Files:** `internal/domain/board/types.go`, `internal/domain/board/items.go`,
`internal/adapters/sqlitestore/schema.go`, `internal/adapters/cli/import.go`, `internal/adapters/cli/run.go`,
`internal/adapters/httpui/board.go`, tests à côté.

**Produces:** `Item.CreatedBy string` ; JSON `createdBy`.

- [ ] Tests (rouges) dans `internal/domain/board/items_new_test.go` :
  `TestAddItemByChefIsNew` (chef et session, à valider ; chef `--requested` prête : `IsNew()` vrai,
  `NewAt() == CreatedAt.Truncate(s)`, `CreatedBy == as`), `TestAddItemByGabrielIsNotNew` (avec et sans
  attente), `TestMarkItemReadClearsCreationNew`, `TestGabrielMoveMarksRead` (validate→ready ; une carte
  en essai avec un état nouveau, trial→done par Gabriel : `IsNew()` faux), `TestChefMoveKeepsNew`,
  `TestEmptyCreatedByIsNotNew`.
- [ ] Test de base : `TestMigrateKeepsItemsWithoutCreatedBy` (base v16, carte relue sans auteur, puis
  écrite avec un auteur et relue).
- [ ] Implémenter : `NewAt` prend le plus récent de `StatusAt`, `WaitingAt` et, si `CreatedBy` n'est
  ni vide ni `Gabriel`, `CreatedAt.Truncate(time.Second)` ; `AddItem` pose `CreatedBy = as` et, pour
  Gabriel, `ReadAt = NewAt()` ; `MoveItem` par Gabriel pose `ReadAt = NewAt()` ; colonne, lecture,
  écriture, import, export, JSON de la page.
- [ ] `mise run lint` et `mise run test` verts ; commit.

### Task 2 : la page

**Files:** `internal/adapters/httpui/page/index.html`, `internal/adapters/httpui/page/page_test.mjs`.

- [ ] Tests (rouges) : `carte : nouvelle par sa création, sans état, dit « nouvelle carte »` ;
  `colonne : l'en-tête compte les cartes nouvelles et les points sans réponse` (2 nouvelles dont une en
  attente repliée → « 2 nouvelles » ; points : ouvert sans réponse sur une carte de la colonne compté ;
  fermé, répondu, sans carte, carte d'une autre colonne non comptés ; « 1 point » / « 2 points » ;
  rien à zéro ; même chose sous « Tous les projets » avec un projet replié).
- [ ] Implémenter : `statusBlock` dit « nouvelle carte » quand `it.newAt === it.createdAt` et pas
  d'état ; `kanbanColumn` ajoute après `.grp-count` un `k-new` (`newLabel`) et un `kcol-pts`
  (« N point(s) ») ; style de `kcol-pts` sur celui de `k-pts`.
- [ ] `mise run test-js` vert ; commit.

### Task 3 : CHANGELOG

- [ ] Entrée sous « Unreleased » : cartes nouvelles, compteurs, migration 17 ; commit.
