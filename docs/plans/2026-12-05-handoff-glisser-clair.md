# Passation de glisser-clair (5/12)

Session de travail `glisser-clair` du chef, worktree
`.claude/worktrees/glisser-clair` du dépôt `Crocmagnon/claude-chef-ui`. Le rôle est décrit dans
`~/.claude/roles/worker.md` : le suivre. Ce fichier sert à la passation ; il se supprime une fois
les deux cartes ci-dessous livrées.

## Déjà livré (rien à refaire)

- #119 : glisser-déposer, la place d'arrivée en pointillés ; validée par Gabriel, fusionnée.
- #121 : colonnes du kanban dans l'ordre du flux sur téléphone ; validée par Gabriel, fusionnée.
- #123 : le défilement des colonnes est gardé quand le kanban se redessine ; fusionnée.

## À faire, dans cet ordre (priorité donnée par Gabriel via le chef)

### 1. `chef-je-dois-pouvoir-ajouter-des-details-ou-des-questions-ou-reno` (en build, à toi)

Rien n'est commencé. Partir de `origin/main` à jour, dans une nouvelle branche.

- **But :** depuis la page, sur une carte de la vue Backlog, un geste « Modifier » qui édite le
  titre et le texte de la carte.
- **Enregistrement :** par le serveur, comme les autres écritures de la page (journal « écriture
  depuis la page »).
- **Hors périmètre :** prévenir la session ou le chef du changement.
- **Test d'acceptation (sur la carte) :** Backlog, ouvrir une carte, Modifier, changer le titre et
  ajouter une ligne au texte, enregistrer. La carte affiche le nouveau titre et le nouveau texte, et
  les garde après rechargement. Au téléphone aussi.
- **Pistes :**
  - le domaine a déjà `item set` (titre, texte) côté CLI ;
  - les routes d'écriture de la page sont dans `internal/adapters/httpui`, par exemple
    `POST /api/board/items/<id>/rank` et `/move` ;
  - les gestes de la page passent par `gesture(id, url, body)`, avec `gestures.forms`, comme les
    notes de « Renvoyer » et « Écarter » ;
  - vérifier qui a le droit d'écrire (acteur `gabriel` depuis la page).

### 2. `chef-attente-repliee` (remise en ready par le chef, à reprendre après)

Branche `kanban-attente-repliee`, poussée, commit WIP `b0680f2`, pas de PR.

- **Décision de Gabriel (option A) :** dans chaque colonne du Backlog, les cartes en attente forment
  en bas un sous-groupe « En attente (N) ▸ », replié par défaut et déplié au clic. L'état du repli est
  gardé par colonne dans le navigateur (`localStorage`, clé `kanban_waiting_open`). Une carte en
  attente dont l'échéance est atteinte (jour de Paris) n'est pas repliée : elle reste en tête avec son
  alerte. Pas de nouvel état.
- **Choix pris :** le repli s'applique à toutes les colonnes sauf « Fait ».
- **Fait :** `cards()` dans `index.html` (sous-groupe, bouton `.k-fold` avec `aria-expanded`), et le
  repli entre dans la clé `backlogKey`. Les 4 nouveaux tests passent.
- **Reste à faire :**
  - adapter 3 anciens tests qui supposent les cartes en attente visibles : « ↑ et ↓ seulement sur une
    carte prête… », « la carte montre son attente et son échéance… », « la poignée seulement sur les
    cartes sans échéance ni attente… ». Les déplier par `storage: { kanban_waiting_open: … }` (5e
    argument de `backlogPage`), ou viser une carte non repliée ;
  - CHANGELOG, captures Chromium à 1280 et 390 px en clair et en sombre ;
  - PR en brouillon, carte en build puis en review.

## Usages de cette installation

- Déploiement local (accord permanent de Gabriel) : à chaque étape aux tests verts,
  `go build -o ~/.local/bin/claude-chef-ui ./cmd/claude-chef-ui`, puis
  `systemctl --user restart claude-chef-ui`, puis vérifier `version=` dans le journal.
  Construire aussi `chef-board` si le schéma change.
- Toujours construire depuis une base qui contient main à jour : la base est en schéma 9, et un
  binaire plus ancien est refusé.
- Le garde-fou du worktree refuse les commandes shell longues qui contiennent certains mots : passer
  les scripts Python par un fichier dans `$CLAUDE_JOB_DIR/tmp`.
- Captures : Playwright 1.57 dans `$CLAUDE_JOB_DIR/tmp/pw` (`executablePath: /usr/bin/chromium`).
  Serveur de test sur un autre port, avec `XDG_STATE_HOME` et `-db` dans `$CLAUDE_JOB_DIR/tmp`
  (dossier en 700). Mot de passe `test` (hash fait par `caddy hash-password`, utilisateur `gabriel`).
  Ce dossier part avec l'ancienne session : le recréer au besoin.
- Le chef relit chaque PR (ne pas lancer sa propre relecture). Corrections de relecture en commits
  séparés, nouveau SHA envoyé au chef.
