# Passation : conception « Les blocages réveillent le chef »

Écrite le 08/12 par la session `reveil-chef` (id `ad938508`), à la fin du troisième tour de
relecture de la PR, pour une session neuve du même nom dans le même worktree.

## But

Carte `chef-reveil-du-chef-par-changements-session` (projet `chef`, état `design`). Gabriel, le
08/12 : « la création d'un point par une session, le changement de statut d'une carte par une
session, la détection d'un état incohérent (carte en cours mais session arrêtée), etc devraient
déclencher un réveil du chef pour vérification et continuité d'activité. Pour éviter par exemple
les deadlocks… ». Le livrable est le **document de conception** :
`docs/plans/2026-12-08-reveil-blocages-design.md`, par la PR #222 (doc seule). Le chef la fusionne
après relecture indépendante (règle des docs). Le plan d'implémentation viendra dans une autre
session ; ce n'est pas ta tâche.

## Où on en est

- Worktree : `claude-chef-ui/.claude/worktrees/reveil-chef`, branche `design/reveil-blocages`.
- PR : https://github.com/Crocmagnon/claude-chef-ui/pull/222, en brouillon, tête c989f9a avant
  cette passation.
- Page pour Gabriel : https://claude.ai/artifact/VK43wG3Q9T8XauzeYQ2NbC (slug
  `e545267d-175d-4234-be5c-c2acc768bc6b`), titre `claude-chef-ui: docs/plans/2026-12-08-reveil-blocages-design.md`.
  Republie-la au même lien après chaque changement (skill `md2page`, `--depuis 52ca3b8`, le commit
  que Gabriel a approuvé). Les aides de lecture étaient dans le dossier temporaire du job,
  perdu : réécris un « En bref » (quatre règles en table, réveil en une minute environ, état).
- Points de Gabriel, tous fermés : `reveil-chef-declencheur` (B : réveil sur blocage),
  `reveil-chef-blocages` (les 4 règles, « 1min max »), `reveil-chef-approche` (A : le serveur
  vérifie), `reveil-chef-approbation` (« ok » sur le document, version 52ca3b8). Aucun point ouvert.
- Carte à valider créée en chemin : `chef-etat-session-serveur` (l'état d'une session calculé une
  seule fois par le serveur), conçue depuis par la session `etat-session`, PR #223.

## Décisions à ne pas rouvrir

- De Gabriel : réveil sur blocage et non à chaque événement ; les 4 règles (carte en cours sans
  personne qui agit, PR toutes closes, session bloquée sans point, point sans priorité), à
  compléter à l'usage ; une minute au plus ; le serveur vérifie et note les épisodes dans la base,
  `wait board --blockers` les rend ; le document approuvé.
- Du chef : la carte `chef-etat-session-serveur` (#223) se construit avant les blocages, qui
  appellent son état des sessions (sans copie Go ni table de cas commune). La session assignée se
  retrouve par id seulement, comme dans #223.
- Mesuré le 08/12 (dans le document) : `claude agents` montre le chef toujours `busy`, parce que
  sa tâche de fond `wait board` le tient ainsi. Le repos du chef se lit donc dans son transcript ;
  c'est la règle de ce repos qui reste à bien définir.
- Rejeté avec raison (jugé fondé par la relecture) : exempter une session qui attend une
  ressource, car le tableau n'a pas de file d'attente des ressources.
- Les retouches de relecture sont des commits séparés, ni squash ni amend. Rien de ce qui reste ne
  change ce que Gabriel a approuvé, tant que la minute tient pour un chef au repos : sinon, ouvre-lui
  un point sur la carte.

## Ce qui reste : le troisième tour de relecture

Verdict sur c989f9a : fusionnable après retouches. Le fichier complet est
`/tmp/chef-briefs/verdict-222-tour3.md` (tmpfs, peut disparaître : son contenu est repris ici). Les
lignes citées sont celles du document à c989f9a.

1. **Interruption** (l.189-196) : après un Esc, la dernière entrée utile est un `user`
   « [Request interrupted by user] » sans `end_turn` ; le chef reste « au travail » pour toujours.
   Même chose pour une permission en attente.
2. **« Dernière entrée »** (l.191-193) : les transcripts finissent par des entrées sans `message`
   (cost-state, last-prompt, api-request-route, custom-title, agent-name, mode, permission-mode,
   queue-operation, attachment, api-request…), parfois sans timestamp. Dire quelles entrées
   comptent (`user`, `assistant`, `system/turn_duration`) et ignorer les autres.
3. **« Termine un tour »** : des tours finissent en `stop_sequence` (rate_limit,
   authentication_failed, server_error, `isApiErrorMessage`). Chaque tour fini a un
   `system/turn_duration` environ 1,8 s après. Recommandation du relecteur : fin de tour = dernier
   message assistant dont le `stop_reason` n'est pas `tool_use`, ou un `turn_duration` plus récent
   que tout message `user`.
4. **Tour court** (l.194 contre l.303-306) : l'heure de repos n'est écrite qu'au changement d'état,
   donc un tour de 6 s entre deux vérifications n'est pas daté. Écrire dès que l'heure lue diffère
   de celle stockée.
5. **`blocker done --upto`** (l.340) : marque aussi des épisodes jamais rendus (le 8 pas dû, le 9
   dû, `--upto 9` marque le 8 ; idem un épisode `UnseenAt` qui revient). Marquer par liste d'id
   rendus, ou seulement les épisodes dus.
6. **Chef sans transcript ou transcript illisible** (l.214-218 ; un nouveau chef juste après une
   relève, `ErrNoTranscript`) : trancher entre « au travail » et « repos 45 s après la dernière
   modification du fichier ». La l.216 parle encore de « la vue ».
7. **Chemin** (l.191) : l'adaptateur cherche `projectsDir/*/<uuid>.jsonl`
   (`internal/adapters/transcripts/find.go`), jamais depuis le cwd, avec l'UUID complet. Rien ne
   rend aujourd'hui « la dernière entrée qui termine un tour ».
8. **Coût** : `findTranscript` fait un stat par dossier de projet (252) : chemin en cache par
   session ; lire la queue du fichier (1 à 3 Mo et plus), sauter si taille et mtime n'ont pas
   changé, gérer les lignes très longues.
9. **Texte** : l.207, ponctuation (« ; Ces écritures… ») ; l.216, « la vue » ; l.219-221, en vue
   inconnue les épisodes restent « vus » et dus, d'où un réveil possible sur un état périmé :
   poser `UnseenAt` ou geler l'échéance ; le battement de la vérification ne doit pas réutiliser
   `CheckedAt` (champ de `ChefMeta`, autre sens).

Questions ouvertes du relecteur, avec sa recommandation : un chef interrompu ou arrêté par une
limite d'usage doit-il être réveillable ? (oui) ; un transcript absent ou illisible vaut-il « au
travail » ou « repos après 45 s » ? Ce sont des choix techniques que la session peut trancher
elle-même, en les marquant comme siens dans le document.

## Ensuite

1. Corriger les points 1 à 9 dans le document, en commits séparés.
2. Pousser, republier la page au même lien, écrire le dernier état de la carte.
3. Envoyer la nouvelle tête au chef (`SendMessage` à `chef`) pour revérification ; une fois
   passée, marquer la PR prête (`gh pr ready 222`). Le chef fusionne.
4. Après la fusion : proposer à Gabriel de supprimer la page (sur son oui explicite seulement), et
   passer la ligne de session à `done`.
