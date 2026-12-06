# Limite de sessions en cours : plan

> Exécution : en ligne par la session `limite-sessions`, tâche par tâche, tests d'abord ; une
> seule PR dans ce dépôt (un commit par tâche), plus une PR dotfiles pour `chef.md`.

**But :** le domaine refuse de démarrer une carte prête sur une session neuve au-delà d'une limite
réglable (3 par défaut), et la page montre « n/limite sessions » avec − et +.

**Conception :** `docs/plans/2026-12-06-limite-sessions-design.md` (règles validées par Gabriel).

## Contraintes

- Défaut 3, bornes 1 à 20 ; 0 en base veut dire « défaut ».
- Ne compte que les lignes non `done` (une ligne sans état compte) ; jamais la ligne `chef` ; un `reviewer` se rattache à
  l'assignée de sa carte.
- Le refus ne vise que `ready → design|build` vers une session qui ne porte aucune autre carte en
  `design|build|review`.
- Monter la limite depuis la page journalise un geste `limit` ; la baisser, non.

## Points de vigilance (testés)

- Limite baissée sous le compte : une session existante qui porte déjà une carte en reçoit une autre.
- Deux relecteurs de la même carte, dont l'implémenteur est fini : un seul compte.
- Relecteur dont la carte n'a pas d'assignée : il compte pour lui-même.
- Base d'avant la migration : la limite lue vaut 3, `get chef --json` rend `sessionLimit: 3`.
- Pause et limite ensemble : la colonne « Prêt » dit la pause, pas la limite.

---

### Tâche 1 : domaine

**Fichiers :** `internal/domain/board/types.go`, `ports.go`, `items.go`, `service.go`,
`gestures.go` ; tests `internal/domain/board/limit_test.go` (nouveau), `service_test.go` (memStore).

**Interfaces produites :**
- `const DefaultSessionLimit = 3`, `MinSessionLimit = 1`, `MaxSessionLimit = 20`.
- `ChefMeta.SessionLimit int` (0 : défaut) ; `func (c ChefMeta) Limit() int`.
- `func ActiveSessions(lines []SessionLine, items []Item) []ID` : les clés comptées, triées.
- `Tx.Sessions() ([]SessionLine, error)`, `Tx.Items() ([]Item, error)`.
- `func (s *Service) SetSessionLimit(ctx, as string, n int) error` ; `ChefPatch.SessionLimit *int`.
- `GestureLimit GestureKind = "limit"`.

- [x] Tests : `ActiveSessions` (lignes done et chef exclues ; relecteur rattaché ; deux relecteurs
  d'une carte à l'assignée finie → 1 ; relecteur sans assignée → lui-même) ; `MoveItem` refusé
  (`ErrTransition`, message avec « limite de 3 sessions atteinte » et les noms) quand 3 autres
  sessions vivent et la ligne neuve fait 4 ; accepté à 3 ; accepté vers une session qui porte déjà
  une carte même au-delà ; `trial → build` jamais refusé ; `SetSessionLimit` hors 1..20 →
  `ErrInvalid` ; geste `limit` journalisé seulement à la hausse et seulement pour Gabriel ;
  `Limit()` vaut 3 à 0 ; import d'une limite hors bornes refusé.
- [x] Les voir échouer (`go test ./internal/domain/board/`).
- [x] Implémenter, `mise run test` et `mise run lint` verts ; commit avec la tâche 2, pour que
  chaque commit compile.

### Tâche 2 : stockage SQLite

**Fichiers :** `internal/adapters/sqlitestore/schema.go`, `store.go` ; test `store_test.go`.

- [x] Test : la limite posée se relit ; `Sessions()` et `Items()` (PR comprises) rendent toutes
  les lignes ; une base migrée depuis la version précédente lit 0.
- [x] Migration `ALTER TABLE chef ADD COLUMN session_limit INTEGER NOT NULL DEFAULT 0;`, colonne
  dans `chefT`, `txn.Sessions`, `txn.Items`. Commit.

### Tâche 3 : CLI

**Fichiers :** `internal/adapters/cli/parse.go`, `run.go` ; tests à côté et `cmd/chef-board/main_test.go`.
L'import (`import.go`) ne lit que l'export de l'ancienne page artifact, qui n'a pas de limite : il
n'est pas touché ; `Import` refuse quand même une limite hors bornes.

- [x] Tests : `chef set --session-limit 4` pose 4 ; `--session-limit x` refusé ; `get chef --json`
  rend `sessionLimit` et `sessionsActive`.
- [x] Implémenter, commit.

### Tâche 4 : serveur et page

**Fichiers :** `internal/adapters/httpui/server.go`, `items.go`, `board.go` ;
`internal/adapters/httpui/page/index.html`, `page_test.mjs` ; `CHANGELOG.md`.

- [x] Tests Go : `POST /api/board/session-limit {"limit": 4}` pose 4 au nom de Gabriel ; valeur
  absente ou hors bornes → 400 ; le JSON du tableau porte `chef.sessionLimit` (effective) et
  `chef.sessionsActive` (noms).
- [x] Tests page : compteur « 2/3 sessions », infobulle avec les noms ; − désactivé à 1, + à 20 ;
  un clic poste la nouvelle valeur ; à 3/3, la carte prête porte le motif « limite atteinte (3/3
  sessions) » et l'en-tête de « Prêt » rien (le compteur du haut le couvre) ; en pause, la carte
  dit la pause.
- [x] Implémenter, `CHANGELOG.md`, commit.

### Tâche 5 : chef.md (PR dotfiles)

- [ ] Dans « Starting work » : lire `sessionLimit` et `sessionsActive` (`chef-board get chef
  --json`) avant chaque lancement ; ne pas lancer de session neuve à la limite ; une carte pour une
  session qui en porte déjà une passe ; refus de `item move` pour la limite traité comme celui de
  la pause ; relancer le démarrage quand une session passe `done` et sur un geste `limit`.
- [ ] PR dotfiles en brouillon, que Gabriel fusionne.

## Handoff

(vide tant que la session travaille)
