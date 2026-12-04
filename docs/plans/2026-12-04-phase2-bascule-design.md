# Phase 2 : bascule du tableau de bord du chef vers la vue web (conception)

État : conception du 04/12 (session bascule-plan), choix de Gabriel faits dans la session,
relue par un sous-agent « constructeur » (questions reprises), **approuvée par Gabriel le 04/12**.
Le plan d'implémentation suit dans `docs/plans/2026-12-04-phase2-bascule.md` (à écrire).

Numérotation : la phase 1 a appelé « phase 2 » le terminal `claude attach` et « phase 3 » la
bascule. Gabriel a passé la bascule devant (04/12) : **la bascule est la phase 2**, le terminal
devient la phase 3.

## Intention

Gabriel délègue à un chef qui coordonne des dizaines de sessions. Le chef tient aujourd'hui son
tableau de bord dans la base d'une page artifact sur claude.ai : ce qui attend Gabriel, l'état
des sessions, les ressources, ce qui est gardé pour plus tard, les consignes. Cette page a deux
limites :

- au bureau, elle n'est pas utilisable : Claude Code tourne sur un serveur joint en SSH, sans
  Remote Control ni Desktop, derrière le proxy d'API de l'entreprise (les outils
  `claude-artifacts` peuvent y manquer) ;
- elle vit à part de la vue web, qui montre déjà les sessions et leurs transcripts en direct.

La phase 2 fait de la vue web locale **l'appli qui remplace complètement l'artifact**, sur chaque
machine où tournent des sessions : même serveur, même montage Caddy (port NATé, TLS autosigné,
`basic_auth` au bureau). L'artifact est abandonné ensuite.

## Objectifs

- La vue web montre tout ce que montre l'artifact : en-tête « N points t'attendent », compteurs,
  mot du chef, points ouverts triés, sessions, ressources, plus tard, fait aujourd'hui, et repliés
  les consignes, les notes et les jours précédents. Elle se met à jour en direct.
- Le chef et les workers écrivent le tableau par une CLI locale, `chef-board`, à la place de
  `mcp__claude-artifacts__db_write`.
- La base de l'artifact est importée une fois, à la maison, au moment de la bascule. Au bureau,
  le chef verse son board existant au premier démarrage.
- `chef.md` et la consigne des workers passent à la CLI.
- Demandes de Gabriel intégrées :
  - la session chef épinglée en haut de la liste ;
  - « plus tard » regroupé par projet, groupes bien marqués ;
  - les sous-agents en cours de chaque session ;
  - une carte de session plus agréable ;
  - une page agréable, pas plate ni grise : fond en verre dépoli sur un dégradé doux, un peu
    adouci par rapport à la maquette ; police Inter embarquée ; mode clair ou sombre selon le
    système.

## Non-objectifs

- **La page n'écrit pas dans le tableau** (choix A de Gabriel). Marquer vu, repousser, changer
  la priorité, notes par conversation : une phase à part, après quelques jours d'usage.
- Le terminal `claude attach` (phase 3). À y vérifier : `/voice` à travers le terminal
  embarqué, à la maison puis au bureau.
- Les panes Herdr, l'accès téléphone, une page qui agrège plusieurs machines.
- Le bandeau dans le terminal du chef (mod).
- Les tâches de fond qui ne sont pas des sous-agents (`Bash` en arrière-plan) : pas de fichier
  qui les décrive ; seuls les sous-agents sont montrés.

## Anti-objectifs

- Une page qui ment : un point traité encore affiché, une session marquée active alors qu'elle est
  arrêtée, un tableau périmé sans que son âge se voie.
- Deux sources pour le tableau, même quelques jours (choix de Gabriel : bascule d'un coup).
- Une CLI qui reproduit les erreurs de `db_write` : champs mal nommés, conflits de version à
  rejouer, dates écrites à la main.
- Une page plate, grise ou criarde : la couleur signale un état, le fond donne de la douceur.

## Contraintes

Toutes celles de la phase 1 restent : gabarit Go (`cmd/`, `internal/domain`,
`internal/adapters`, adaptateurs indépendants), socket Unix `0600` derrière Caddy, en-têtes de
sécurité, contrôle d'`Origin`, aucune ressource externe dans la page, texte inséré par
`textContent`, Codelia par son nom seulement, textes en français, journaux `slog`, `mise run lint`
et `mise run test`, CHANGELOG, dépôt public (aucune donnée réelle dans les commits).

S'y ajoutent :

- **Première dépendance hors bibliothèque standard** : le pilote SQLite pur Go
  `modernc.org/sqlite` (sans CGO, donc rien à installer sur l'hôte du bureau). Choix de la
  session.
- **Police Inter** (licence SIL OFL 1.1, embarquement permis) servie par le binaire avec sa
  licence ; la CSP gagne `font-src 'self'`. Codelia, sous licence fermée, reste désignée par son
  nom seulement.
- **Sous-agents** : aucune source documentée. Claude Code écrit, pour chaque sous-agent,
  `~/.claude/projects/<projet>/<sessionId>/subagents/agent-<id>.meta.json` (relevé le 04/12 sur
  608 fichiers locaux : `agentType`, `description`, `finished` posé à la fin, `toolUseId`,
  `spawnDepth`…) à côté de son transcript `agent-<id>.jsonl`. Format interne, qui peut changer :
  au premier écart, la vue affiche « format inconnu » plutôt que de mentir.
- La CLI est appelée par des workers en mode auto. La phase 0 l'a vérifié pour une CLI qui
  parlait à un socket ; une CLI qui écrit un fichier hors du worktree est à revérifier en
  première étape (aucun sandbox n'est configuré dans `~/.claude/settings.json` le 04/12).
  **Repli si le mode auto refuse** (prévu par l'étude) : proposer à Gabriel une exception du mode
  auto pour `chef-board`, par une PR dotfiles qu'il relit ; le plan s'arrête à ce point jusqu'à
  sa décision. Revenir à l'approche 1 (socket) seulement s'il refuse l'exception.
- `chef.md` vit dans la source chezmoi (`dot_claude/agents/chef.md`) : sa modification passe par
  une PR du dépôt dotfiles, que Gabriel relit et fusionne lui-même.

## Approches

### Forme de la CLI (choix de Gabriel : B)

- **A. Générique, calquée sur `db_write`** (`set`, `merge`, `update`, `delete`,
  `--if-version`) : `chef.md` change peu, mais les mêmes erreurs restent possibles.
- **B. Des commandes par objet** (`point open`, `point close`, `session set`, `later add`…) :
  la CLI valide, pose les dates, fusionne sans `ifVersion` ; consigne des workers plus courte ;
  plus de code et `chef.md` plus réécrit. **Retenue**, pour le chef aussi.
- **C. B pour les workers, A pour le chef** : écartée, deux modèles à tenir.

### Chemin des écritures (choix de Gabriel : 2)

- **1. Par le serveur**, sur un second socket Unix qui n'accepte que les écritures du
  tableau : un seul processus touche la base, mais toute écriture échoue pendant un
  redémarrage du serveur, fréquents (redéploiement à chaque étape).
- **2. Directement dans le fichier SQLite**, en mode WAL : la CLI écrit même serveur arrêté, sans
  second socket ni API d'écriture ; le serveur voit les changements par `PRAGMA data_version`
  (sonde chaque seconde) et pousse le tableau à la page. Le schéma porte un numéro de version.
  **Retenue.**

### Bascule (choix de Gabriel : A)

- **A. D'un coup**, à un moment calme : import, nouveau `chef.md`, passation du chef, nouvelle
  consigne envoyée aux workers vivants ; l'artifact reste figé une semaine, puis suppression sur
  le oui de Gabriel. **Retenue.**
- **B. Quelques jours à deux bases** recopiées par le chef : écartée, une recopie à la main finit
  par décrocher.

### Disposition de la page (choix de Gabriel : B)

Maquettes : https://claude.ai/artifact/8dAxyKA1apqSXEzsSkKeLh

- **A. Accueil puis session** : le tableau sur toute la page, une session en plein écran.
- **B. Barre latérale** : les sessions à gauche en permanence ; à droite le tableau, ou le
  transcript de la session choisie. **Retenue** (la structure de la page actuelle).
- **C. Trois colonnes** : sessions, transcript, « T'attend » toujours visible.

Fond retenu : **verre dépoli**, un peu adouci (Gabriel). Police : **Inter**.

## Conception

### Vue d'ensemble

```
 chef, workers ──► chef-board (CLI) ──┐ écrit (WAL)
                                      ▼
                              board.db (SQLite)
                                      ▲ lit, sonde data_version (1 s), purge
 claude agents --json --all ──► claude-chef-ui (serveur) ──► socket 0600 ──► Caddy ──► page
 transcripts, subagents/*.meta.json ──┘
```

Deux binaires du même module, même version :

- `cmd/claude-chef-ui/` : le serveur actuel, qui lit aussi le tableau ;
- `cmd/chef-board/` : la CLI.

Code nouveau :

- `internal/domain/board/` : types du tableau (`Point`, `SessionLine`, `Resource`, `LaterItem`,
  `Note`, `DoneItem`, `Rule`, `ChefMeta`, `Snapshot`), constructeurs qui valident, ports
  (`Store` pour lire et écrire, `Watcher` pour être prévenu d'un changement).
- `internal/adapters/sqlitestore/` : la base, son schéma, ses migrations, la sonde de
  changement, la purge.
- `internal/adapters/cli/` : l'analyse des arguments de `chef-board` et la sortie (texte ou JSON).
  Il appelle le domaine, jamais `sqlitestore` directement (câblage dans `cmd/chef-board`).
- `internal/adapters/transcripts/` gagne la lecture des sous-agents ; `httpui` gagne les routes
  du tableau, la police et la nouvelle page.

### La base

- Fichier : `${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/board.db`, dossier `0700`,
  fichier `0600`. Même chemin par défaut pour le serveur et la CLI ; option `-db` et variable
  `CHEF_BOARD_DB` pour le changer (essais, tests).
- Mode WAL, `busy_timeout` 5 s, `foreign_keys` sans objet. Une table par collection, colonnes
  typées (pas de documents JSON) : le domaine valide, la base garde. Identifiants lisibles,
  comme aujourd'hui (`<session>-<sujet>`), clé primaire texte.
- Champs : ceux de `chef.md` aujourd'hui, plus :
  - `later.project` (texte libre, vide = « Autres ») ;
  - `updated_at` sur chaque ligne, posé par la CLI.
  Les dates sont stockées en UTC (RFC 3339) et affichées en heure de Paris.
- Table `schema_version`. À l'ouverture, un binaire plus récent que la base la migre (dans une
  transaction) ; un binaire plus ancien refuse d'écrire et le dit (`base en version N, ce binaire
  connaît M : mets à jour claude-chef-ui`). Le serveur, lui, n'écrit que la purge.
- **Purge** (par le serveur, au démarrage puis toutes les heures) : points fermés depuis plus de
  30 jours (`closed_at`), lignes `done` de plus de 30 jours (`at`). Journalisée (nombre de lignes).
  Elle remplace l'étape de ménage de `chef.md`.

### La CLI `chef-board`

Une commande par objet. Les champs non donnés ne changent pas (fusion) ; aucune version à
passer : deux écritures de champs différents ne se gênent pas, la dernière l'emporte sur un même
champ. Les dates (`createdAt`, `closedAt`, `updatedAt`) sont posées par la CLI. Chaque commande
valide avant d'écrire et sort en code non nul avec un message en français qui dit quoi corriger.

| Commande | Effet |
|---|---|
| `point open <id> --as <session> --kind <k> --title … --context … [--where …] [--session-id …]` | crée le point ouvert ; refuse un `<id>` existant (choisir un autre sujet) ; `where` par défaut `claude attach <session-id>` ; `author` = `--as` |
| `point close <id> --as <session> --outcome …` | ferme ; refuse si `--as` n'est ni l'auteur ni `chef` |
| `point priority <id> <1-3>` | le chef pose la priorité |
| `point edit <id> --as <session> [--title …] [--context …] [--where …]` | l'auteur corrige son point ouvert |
| `session set <name> [--state …] [--label …] [--now …] [--pr …] [--repo …] [--worktree …] [--session-id …]` | crée ou fusionne la ligne ; `updatedAt` posé seulement si `--state` change |
| `session rm <name>` | supprime la ligne (session supprimée) |
| `resource set <id> [--name …] [--holder …] [--queue a,b] [--note …]`, `resource rm <id>` | ressources exclusives |
| `later add <id> --kind commitment\|idea --title … [--text …] [--when …] [--due AAAA-MM-JJ] [--project …]`, `later edit <id> …`, `later rm <id>` | plus tard |
| `note set <id> --title … --text …`, `note rm <id>` | notes durables |
| `done add <id> --title … [--text …] [--at …]` | fait |
| `rule set <id> --title … --text … --given …`, `rule rm <id>` | consignes |
| `chef set [--word …] [--checked] [--session-id …] [--reminders …]` | `meta/chef` ; `--word ""` efface le mot ; `--checked` pose `checkedAt` à maintenant |
| `list <collection> [--open] [--json]`, `get <collection> <id> [--json]` | lecture, pour le chef au démarrage et pour vérifier |
| `import <fichier.json>` | import unique (voir Bascule) ; refuse une base non vide |

Valeurs fermées : `kind` d'un point (`question`, `decision`, `approval`, `pr`, `trial`), `state`
d'une session (`run`, `you`, `hold`, `done`), `kind` de plus tard, priorité 1 à 3. Un titre tient
sur une ligne. Les textes multilignes passent par l'argument (le shell les accepte entre
guillemets) ou par `-` pour lire l'entrée standard.

Pourquoi `--as` : la règle « une session n'écrit que ses propres points » devient vérifiée au lieu
d'être seulement écrite dans la consigne. Ce n'est pas une sécurité (un worker peut mentir), c'est
un garde-fou contre l'erreur.

### Le serveur

- Il ouvre la base en lecture (et pour la purge). Une goroutine sonde `PRAGMA data_version`
  chaque seconde ; à chaque changement, elle relit le tableau entier (quelques centaines de
  lignes) et le publie aux abonnés.
- Routes nouvelles :
  - `GET /api/board` : le tableau en JSON (points ouverts, sessions du tableau, ressources, plus
    tard, notes, consignes, faits des 30 derniers jours, `meta/chef`) ;
  - `GET /api/board/stream` : SSE, le tableau entier à l'ouverture puis à chaque changement,
    `: ping` toutes les 15 s, commentaire initial comme le transcript ;
  - `GET /fonts/inter.woff2` (et sa licence `GET /fonts/LICENSE.txt`).
- `GET /api/sessions` gagne, pour chaque session vivante, `subagents` :
  `[{"description","type","startedAt","unknown"}]`.
- Base absente ou illisible : `/api/board` répond 502 avec le message ; la page l'affiche en tête
  et garde le dernier tableau connu, qui vieillit visiblement (même règle que les quotas).

### Les sous-agents

Un sous-agent est **en cours** quand sa session est vivante, que son `meta.json` n'a pas de
champ `finished`, et que son `agent-<id>.jsonl` a été écrit depuis moins de 15 minutes (un
sous-agent tué sans fin propre ne reste pas affiché). On montre `description`, `agentType` et
l'heure de lancement (date de création du `meta.json`, sinon première ligne du jsonl). Un
`meta.json` illisible donne une entrée « format inconnu », journalisée une fois. La recherche
réutilise celle des transcripts (`os.ReadDir` + `Stat`, jamais de calcul depuis `cwd`).

### La page

Disposition **B**, d'après la maquette :

- **Barre latérale** (gauche, toujours là) :
  - « Tableau », avec le nombre de points ouverts en pastille ;
  - la carte de la session chef, épinglée (la session nommée `chef`, ou celle de
    `meta/chef.chefSessionId`), puis un filet, puis les autres sessions vivantes ;
  - **« Terminées (N) », replié par défaut** : les sessions qui ne tournent plus et les lignes
    du tableau en `done`, comme le repli de l'artifact et de la page actuelle (absent de la
    première maquette, ajouté à la demande de Gabriel) ;
  - les quotas en bas.
- **Zone principale** : le tableau par défaut ; le transcript quand une session est choisie (le
  fragment d'URL garde la vue : `#tableau` ou `#<sessionId>`).
- **Le tableau**, dans l'esprit de l'artifact :
  - en-tête : « N points t'attendent » (ou « Rien ne t'attend »), compteurs (sessions,
    travaillent, attendent, faits aujourd'hui), mot du chef avec son heure ;
  - colonne gauche : **T'attend**, points triés par priorité puis date, chacun dépliable pour son
    contexte complet, « où répondre » et un bouton Copier pour la commande ; puis **Fait
    aujourd'hui**, **replié par défaut** (demande de Gabriel : la liste de l'artifact fait
    énormément défiler) : les 5 plus récents, puis un bouton « Voir les N autres » qui déplie le
    reste ;
  - colonne droite : **Plus tard** groupé par `project` (intertitre marqué, compteur, filet ; les
    entrées datées d'abord dans chaque groupe, par `due`, puis engagements, puis idées ; groupe
    « Autres » en dernier). Chaque groupe montre ses 3 premières entrées, puis « Voir les N
    autres », groupe par groupe (validé par Gabriel). Puis **Ressources** ;
  - replié en bas : consignes, notes, jours précédents ;
  - âge visible : « sessions vues il y a N min » d'après `meta/chef.checkedAt`.
- **La carte de session** (sert à la barre latérale) :
  - ligne 1 : nom, état en français dans une pastille (t'attend, travaille, attend, finie) ;
    l'état vient de la ligne du tableau si elle existe, sinon de `claude agents` (`waiting` →
    t'attend, `busy` → travaille, `idle` → au repos) ; « input needed » disparaît, `waitingFor`
    passe dans la ligne 3 ;
  - ligne 2 : `dépôt · worktree` (dernier élément du `cwd` et du worktree, plus de chemin tronqué
    au milieu d'un mot) ;
  - ligne 3 : `now` de la ligne du tableau et son âge, la PR ;
  - sous un filet pointillé : les sous-agents en cours (description, âge) ;
  - sélection : fond légèrement teinté de la couleur de l'état, sans bordure lourde.
  Les lignes du tableau se rattachent aux sessions de `claude agents` par `sessionId` court,
  sinon par nom. Une ligne du tableau sans session dans `claude agents` (arrêtée, ou d'une autre
  sorte) reste affichée avec son état et un mot « hors de la vue agents ».
- **Style** : fond en dégradé doux (pêche, lilas, menthe en clair ; leurs teintes de nuit en
  sombre), panneaux en verre dépoli **moins opaques et moins saturés que la maquette** (réglage à
  l'essai avec Gabriel) ; couleurs d'état de l'artifact (orange t'attend, bleu travaille, violet
  attend, vert fini) ; Inter pour le texte, `"Codelia", monospace` pour les identifiants et le
  code. Clair ou sombre selon `prefers-color-scheme`. Le thème Catppuccin actuel est remplacé sur
  toute la page, transcript compris. `backdrop-filter` jamais animé.
- Lisible à 400 px : la barre latérale passe au-dessus, repliable.

### Chef et workers

- `chef.md` (PR dotfiles) : la section Board décrit la base locale et la CLI au lieu de l'artifact
  (outils MCP, slug, `ifVersion`, publication de la page, `pageSha256`, déclaration de capacités :
  retirés). Démarrage :
  1. `chef-board` absent : le dire à Gabriel et s'arrêter ;
  2. base vide et `BOARD.md` avec `## Page` (artifact) : import depuis l'artifact (ci-dessous) ;
  3. base vide et `BOARD.md` aux anciennes sections : migration par la CLI, élément par élément,
     comme l'actuelle étape 4 ;
  4. lecture du tableau (`chef-board list … --json`), réconciliation des sessions comme
     aujourd'hui.
  `BOARD.md` garde `## Passation` et une section `## Vue` (adresse de la page sur cette machine).
  Le chef pose `project` sur chaque entrée « plus tard ».
- Consigne des workers : le paragraphe des points et celui de la ligne de session sont réécrits
  pour la CLI (`chef-board point open …`, `point close …`, `session set …`), sans slug ni
  `ifVersion`. Un worker sans `chef-board` envoie son point au chef par `SendMessage`, comme
  aujourd'hui.
- Le fichier `~/.claude/chef/dashboard.html` et la page artifact sont retirés une semaine après
  la bascule, sur le oui de Gabriel.

### La bascule (maison)

D'un coup, à un moment calme choisi avec Gabriel :

1. `v0.3.0` déployée par chezmoi (les deux binaires), PR dotfiles de `chef.md` prête.
2. Une session (le chef sortant) exporte la base de l'artifact : `db_list` de chaque collection,
   écrites dans un fichier JSON `{"<collection>": [{"id", "data"}…]}` hors dépôt.
3. `chef-board import <fichier>` : base vide exigée ; champs connus versés, champs inconnus
   listés dans le rapport (aucun ne doit être perdu sans le voir) ; compte par collection
   comparé à l'export.
4. Gabriel fusionne la PR `chef.md`, `chezmoi apply` (son accord direct).
5. Passation vers un nouveau chef, qui lit la base locale et envoie la nouvelle consigne aux
   workers vivants. Gabriel vérifie la page.
6. L'artifact reste figé une semaine (personne n'y écrit plus), puis suppression sur son oui.

Au bureau : le binaire et Caddy sur l'hôte (essai du 07/12, `bind` sur l'adresse du port NATé,
linger, décision de conformité de Gabriel), puis le nouveau chef verse son board au démarrage
(cas 2 ou 3 ci-dessus, selon ce qu'il trouve). Faits donnés par Gabriel (04/12) : chezmoi gère
l'hôte du bureau et `go install` passe le réseau de l'entreprise ; le déploiement se fait donc
comme à la maison, sous la condition `work` du dépôt dotfiles. L'accès (tunnel SSH, ou port NATé
avec `basic_auth`) sera choisi par Gabriel à ce moment-là : seuls l'adresse de `bind` et la
présence de `basic_auth` changent. C'est la **dernière tâche de la phase**, la seule qui attend
une décision et une date (essai à partir du 07/12) ; rien d'autre n'en dépend.

### Autonomie et ordre

Demande de Gabriel (04/12) : une fois la conception et le plan approuvés, la construction avance
le plus loin possible sans lui. L'ordre entre refonte visuelle et bascule lui est indifférent ;
choix de la session : **la refonte vient avant la bascule**, avec des réglages par défaut tirés
de la maquette v2, pour que la bascule soit faite une seule fois sur la page finale. Les réglages
fins (dosage du verre) se font ensuite par petites PR, sans bloquer.

Ce qui ne peut pas se faire sans lui, regroupé pour ne le déranger qu'à peu de moments :

1. au début de la construction, son accord direct pour les redéploiements locaux (règle
   `web-view-live-deploy`), dans la session qui construit ;
2. avant la bascule, en une fois : relire et fusionner la PR dotfiles (`chef.md`, version
   `v0.3.0` des deux binaires), accord pour `chezmoi apply`, choix du moment calme ; puis un
   coup d'œil à la page ;
3. une semaine après : oui pour supprimer l'artifact et `dashboard.html` ;
4. au bureau : choix de l'accès et essai avec lui.

Tout le reste (code, tests, relectures, PR de ce dépôt fusionnées par le chef sous la règle
`web-view-merge`, essai de la base importée sur une copie) avance sans lui.

## Laissé au constructeur

- Le découpage exact des types et du schéma, les messages de la CLI, la forme de sa sortie texte.
- Le dosage exact du verre dépoli (à régler à l'essai avec Gabriel, qui veut « un peu adouci »).
- La version d'Inter (la dernière publiée par rsms/inter, fichier variable woff2), avec son
  empreinte notée dans le commit.

## Calls de la session (à vérifier par Gabriel en lisant)

- Pilote `modernc.org/sqlite`, sans CGO.
- `later.project` en texte libre, posé par le chef ; « Autres » pour les entrées sans projet.
- Purge des points fermés et des faits de plus de 30 jours par le serveur, plus par le chef.
- Sous-agents : « en cours » = session vivante, pas de `finished`, jsonl écrit depuis moins de
  15 minutes.
- `--as` vérifié par la CLI pour ouvrir, corriger et fermer un point.
- Le tableau poussé en entier à chaque changement (pas de différentiel) : il est petit.
- La bascule est la phase 2, le terminal la phase 3.

## Handoff

Écrit le 04/12 vers 15 h 20 (Paris) par la session bascule-plan (`edbbb674`), avant sa passation
(contexte long ; le travail passe de la conception au plan). Passation coordonnée par le chef.

**Goal de la session suivante.** Écrire le plan par phases de la phase 2
(`docs/plans/2026-12-04-phase2-bascule.md`) avec `superpowers:writing-plans`, d'après cette
conception approuvée : chaque tâche relisible seule, une branche et une PR par tâche (CLAUDE.md
du dépôt). Puis : PR de plan en brouillon (avec cette conception), relecture indépendante,
corrections en commits séparés, PR prête ; le chef fusionne. La session s'arrête au plan
fusionné, sans implémentation.

**Où.** Worktree `.claude/worktrees/bascule-plan`, branche `plan-phase-2-bascule`, partie de
`origin/main` `df35801`. Commits : la conception. Pas encore de PR.

**Pages.**
- Conception : https://claude.ai/artifact/8rdeMAL6QVwqQyf1mmfQQs (titre
  `claude-chef-ui: docs/plans/2026-12-04-phase2-bascule-design.md`) : republier au même lien si ce
  fichier change.
- Maquettes v2 (données d'exemple, disposition B, verre adouci, Inter, « Terminées » replié,
  « Voir les N autres ») : https://claude.ai/artifact/8dAxyKA1apqSXEzsSkKeLh. Référence visuelle
  pour la tâche de la page ; son HTML se relit par `read_artifact`. Ne pas le copier dans le
  dépôt public : il porte des noms de sessions réels.
- Le plan se publie de même, titre `claude-chef-ui: docs/plans/2026-12-04-phase2-bascule.md`
  (Gabriel veut des pages soignées : skill ou guide `artifact-design`).
- Scripts de mise en page de cette session (`md2page.py`, `crop.py`) : dans le dossier
  temporaire du job `edbbb674`, supprimé avec lui ; signalés au chef comme base d'une skill.

**Décisions de Gabriel (04/12, ne pas rejouer).** Page en lecture seule sur le tableau (A) ; CLI
par objet (B) ; bascule d'un coup (A) ; disposition B, verre dépoli un peu adouci, Inter (OFL,
embarquée ; d'autres polices sous licence compatible seraient acceptées) ; écritures directes
dans SQLite (2) ; « Terminées » replié ; « Fait aujourd'hui » replié avec « Voir les N autres » ;
même chose par groupe dans « Plus tard » ; ordre refonte/bascule indifférent, **avancer le plus
loin possible sans lui** une fois le plan approuvé ; au bureau chezmoi gère l'hôte et
`go install` passe, accès (SSH ou `basic_auth`) à décider plus tard.

**Points du tableau du chef** (base de l'artifact `02be1e52-…`) : tous ceux de bascule-plan
sont fermés. La ligne `sessions/bascule-plan` est à reprendre par la session suivante sous son
nom.

**Pour le plan, pistes de découpage** (à juger par la session suivante) : 2.1 domaine `board` et
`sqlitestore` (schéma, migrations, purge) ; 2.2 CLI `chef-board` + vérification qu'un worker en
mode auto l'appelle (point d'arrêt si refus, voir Contraintes) ; 2.3 serveur : `/api/board`,
flux, sous-agents dans `/api/sessions` ; 2.4 page : disposition B, carte, style, police ; 2.5
`chef.md` et consigne des workers (PR dotfiles, relue par Gabriel), version `v0.3.0` et
déploiement chezmoi des deux binaires ; 2.6 bascule à la maison (moments Gabriel regroupés, voir
« Autonomie et ordre ») ; 2.7 bureau. Faits mesurés utiles : 608 `meta.json` de sous-agents en
local le 04/12, dont 3 sans `finished`.
