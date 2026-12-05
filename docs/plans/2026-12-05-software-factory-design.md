# Software factory : des agents spécialisés autour du chef (conception)

État : conception du 05/12 (session factory-design). **Choix de Gabriel reçus le 05/12** (point
`factory-design-choix`) et intégrés, avec ses nouveaux objectifs : un backlog par projet (§ 7)
et une économie de tokens mesurable (§ 5). Pas d'implémentation dans ce document.

## Intention

Gabriel délègue à un chef (`~/.claude/agents/chef.md`) qui lance des workers en arrière-plan et
les suit sur le board (`chef-board`, page claude-chef-ui). Son idée du 5/12 : aller vers une
« software factory », des agents spécialisés, chaque tâche confiée à l'agent le plus approprié.
Il cite : de la visibilité, un coordinateur global, puis chef de projet ou product owner,
spécificateur/concepteur/architecte, implémenteur, QA/relecteur, peut-être un agent qui ne fait
que tenir le board. Il a demandé qu'on conteste ses idées si elles ne conviennent pas.

Le but n'est pas d'avoir plus d'agents, mais que chaque tâche soit mieux faite, pour moins de
sollicitations de Gabriel et moins de travail répété du chef.

## Ce que montre le board (3/12 au soir → 5/12 matin)

Source : `chef-board list points|frictions|done|rules|notes --json`, lus le 05/12.

### Les sollicitations de Gabriel

87 points ouverts en ~24 h (du 3/12 23 h au 4/12 23 h 30, heure de Paris).

| Nature | Nombre | Qui pourrait le porter à sa place |
|---|---|---|
| PR dotfiles à relire et fusionner (règle `dotfiles-gabriel`) | 20 | Personne : règle de Gabriel, et le mode auto refuse l'auto-modification |
| Fusion refusée au chef par le mode auto alors qu'une règle la couvre (#1, #14, #37, #40, #48) | 5 | Un mode auto qui applique l'exception (friction déjà connue) |
| Même accord redonné à chaque passation : « redéployer la vue web en local » (chef-ui-3, chef-ui-4, phase2-build ×5) | 7 | Une règle du mode auto, donnée une fois |
| Décisions et questions de conception ou de périmètre | ~25 | Personne : c'est son rôle |
| Essais (appareil, page, téléphone) | 9 | Personne : il est l'utilisateur |
| Autres accords (dossiers à approuver, suppressions, prod, `chezmoi apply`) | ~21 | Pour la plupart personne : actions sensibles |

Deux chiffres :

- **14 % (12 sur 87) sont mécaniques et évitables sans changer ses règles** : les 5 fusions
  refusées et les 7 accords de redéploiement redonnés. Ils ne demandent aucun jugement, seulement
  une permission que le système ne sait pas garder.
- **37 % (32 sur 87)** si l'on y ajoute les 20 PR dotfiles, que Gabriel relit par choix : elles
  ne changent pas ici.

Aucun de ces points ne serait évité par un nouvel agent. Le reste lui appartient vraiment.

### Les frictions

48 frictions. Regroupées :

- **Mode auto et permissions** (≈ 18) : fusions sous règle refusées, stack reader-hub refusée,
  accords relayés refusés (à juste titre), dossiers non approuvés, hook rtk (retiré depuis).
- **Lignes de session périmées** (4) : un worker reprend le travail sans remettre sa ligne en
  `run`, la page ment jusqu'à ce que Gabriel le voie (`chef-lignes-perimees`, `fm-…-15`,
  `fm-…-02`).
- **Heures fausses** (5) : heures de Paris suffixées `Z` écrites à la main par le chef ou un
  worker.
- **Passations** (5) : compliquées, ancien chef pas arrêté, workers à prévenir.
- **Outils divers** (≈ 11) : `--add-dir` qui avale le brief, `gh` dans un fork, garde de
  worktree, Herdr, mise en veille.

Aucune friction ne vient d'un agent qui aurait fait un travail hors de sa compétence. Elles
viennent des permissions, de l'état tenu à la main et des passations.

### Ce qui marche

- **La relecture indépendante** trouve de vrais défauts que l'auteur avait laissés : #6 (deux
  FAIL sur la liste vide), #7 (FAIL), #9 (boucle infinie des liens, coût quadratique), #22
  (gras/italique cassé autour d'une URL, 10 messages réels), #29
  (débordement, perte du focus), #38 (coût quadratique, 4,4 s → 1 ms), #41. C'est le rôle qui
  rapporte le plus.
- **Elle existe déjà comme rôle de fait** : des sessions `review-<n>` lancées par le chef, chacune
  avec un brief de ~2 Ko qu'il réécrit (`~/.cache/claude-chef-briefs/review-*.md`, 13 fichiers,
  ~30 Ko). Un tiers de chaque brief est identique d'une fois à l'autre : plafonds mémoire, heures
  UTC, ne rien pousser, ne pas toucher au serveur local, format du rapport.
- **La chaîne conception → plan → implémentation → relecture** tourne déjà, en phases : une session
  conçoit, une autre écrit le plan, une autre construit, des relecteurs relisent, le chef fusionne.
- **Les workers sont remplacés souvent** : phase2-build en est à sa 5e session en une journée,
  chef-ui à sa 4e. Ce qu'un agent sait meurt avec lui ; seul ce qui est écrit dans le dépôt ou le
  board survit.

## Objectifs

- Chaque tâche lancée avec un prompt, des outils, un modèle et un effort adaptés à sa nature.
- Moins de sollicitations mécaniques de Gabriel ; ses points restent ceux qui demandent son
  jugement.
- Moins de texte répété dans les briefs du chef, donc moins de contexte chef consommé et moins
  d'oublis (date UTC, ligne de session, plafond mémoire).
- Une page qui ne ment pas sur l'état des sessions.
- La vision de chaque projet lisible par n'importe quelle session neuve.
- Ajoutés par Gabriel le 05/12 :
  - **Plus de visibilité et de contrôle sur l'état des projets** : savoir ce qui vient ensuite,
    qui fait quoi et quand, et décider ce qui part en travail, sans avoir à le demander au chef
    (ce qui coûte des tokens et n'est pas efficace).
  - **Voir au niveau de la fonctionnalité** : ce qui est disponible et qu'il n'a pas encore vu ;
    pas le détail des PR, qui remplit aujourd'hui « Fait ».
  - **Faire aussi bien qu'aujourd'hui ou mieux, sans consommer plus de tokens, voire en
    économisant, de façon mesurable.**

## Non-objectifs

- Une hiérarchie d'agents qui se parlent entre eux sans le chef.
- Un agent permanent par rôle : les sessions restent jetables, remplacées par passation.
- Changer qui décide : les décisions, essais, fusions hors règle et actions sensibles restent à
  Gabriel.
- Les PR dotfiles : elles restent à Gabriel (règle `dotfiles-gabriel`). Ce document en ajoute
  quelques-unes, il ne propose pas de changer la règle.

## Anti-objectifs

- **Plus de points qui attendent Gabriel.** Chaque agent qui pose des questions ou demande des
  accords ajoute des sollicitations. Un rôle qui en crée plus qu'il n'en évite est un échec, même
  s'il fait bien son travail.
- **Un état connu par messages, en retard.** Un agent qui apprendrait l'état des autres par
  `SendMessage` serait toujours en retard sur `claude agents --json`.
- **Une vision dans la tête d'un agent.** Elle disparaîtrait à la passation suivante.

## Approches

### A. Des agents permanents par rôle (l'idée telle que dite)

Un chef de projet par projet, un concepteur, un développeur, un QA, un agent du board, qui vivent
longtemps et se passent le travail.

- Pour : la séparation des responsabilités est visible ; chaque rôle a son prompt.
- Contre : les sessions sont remplacées chaque jour, la mémoire d'un rôle permanent ne tient pas ;
  chaque rôle de plus ajoute des messages entre agents et des points pour Gabriel ; l'agent du
  board saurait l'état des autres en retard ; aucune friction constatée ne serait levée.

### B. Des rôles par nature de tâche, lancés par le chef (recommandée)

Un rôle est une **recette de lancement** : un texte de rôle (`~/.claude/roles/<rôle>.md`, source
chezmoi), un modèle et un effort. Le chef lance chaque session avec la commande de son rôle (§ 4).
Les sessions restent jetables ; les phases (conception, plan, construction, relecture) restent
des sessions successives. En parallèle, on **automatise** ce qui coûte aujourd'hui des
sollicitations ou des oublis, au lieu d'en faire des agents.

- Pour : prend ce qui marche (relecteurs, phases), le rend régulier et moins cher pour le chef ;
  zéro point de plus pour Gabriel ; chaque étape est livrable seule.
- Contre : la spécialisation est moins visible qu'une équipe d'agents nommés ; chaque texte de
  rôle passe par une PR dotfiles (une sollicitation de Gabriel par phase).

**Pourquoi pas un fichier d'agent (`--agent`)** : d'après la doc Claude Code (sub-agents,
« Frontmatter reference »), le corps d'un fichier d'agent lancé en session principale **remplace
entièrement** le prompt système par défaut. C'est voulu pour le chef, qui coordonne ; pour une
session qui code ou relit du code, on perdrait les consignes par défaut de Claude Code sur les
outils, git et la sécurité. Le texte de rôle est donc **ajouté** au prompt par défaut
(`--append-system-prompt-file`), et le modèle et l'effort passent par `--model` et `--effort`.
Qu'`--append-system-prompt-file` soit pris par `claude --bg` est à vérifier par un essai jetable
au début de la phase 1 ; à défaut, un fichier d'agent dont le corps reprend ce qu'il faut du
prompt par défaut.

### C. Rien de nouveau côté agents, seulement de l'automatisation

Permissions, état des sessions déduit, et c'est tout.

- Pour : le moins cher.
- Contre : laisse le chef réécrire les mêmes briefs ; ne répond pas à l'envie de Gabriel d'avoir
  des rôles nets ; ne règle pas le choix du modèle et de l'effort par tâche.

**Recommandation : B**, qui contient C.

## Conception

### 1. Les rôles : lesquels valent la peine

| Rôle proposé par Gabriel | Verdict | Pourquoi (preuve du board) | Forme |
|---|---|---|---|
| Visibilité | **Existe** | La page claude-chef-ui ; la règle `vision-chef-ui` en fait le maître mot | Page ; l'améliorer (§ 3) |
| Coordinateur global | **Existe** | L'agent chef | `chef.md` ; on l'allège (§ 4) |
| QA / relecteur | **Oui, en premier** | Défauts réels trouvés sur #6, #7, #9, #22, #29, #38, #41 ; 13 briefs réécrits à la main | Rôle `reviewer` |
| Implémenteur / développeur | **Oui, comme socle** | C'est le worker d'aujourd'hui ; son brief répète à chaque fois les mêmes paragraphes (points, ligne, passation, accords, heures UTC) | Rôle `worker` |
| Spécificateur / concepteur / architecte | **Phase, pas agent permanent** | La chaîne brainstorming → plan existe et marche ; ce qui change est l'effort et le fait qu'elle parle à Gabriel | `worker` sur Opus, effort élevé (choix 2A) |
| Chef de projet / PO | **Pas maintenant** | Un seul projet a eu plusieurs workers en même temps (claude-chef-ui), le chef l'a tenu ; la vision vit mieux dans un document (§ 2) ; un PO poserait des questions de plus à Gabriel | Seuil de réévaluation (ci-dessous) |
| Agent qui tient le board | **Non** | Une mise à jour coûte une commande ; un agent dédié saurait l'état des autres en retard ; les frictions de lignes périmées se règlent en déduisant l'état (§ 3) | Automatisation |

Rôles non cités par Gabriel, examinés et écartés :

- **Essayeur** (trials) : les essais sur liseuse, page ou téléphone sont faits par Gabriel, qui
  est l'utilisateur. Les essais automatiques (simulateur, captures headless) sont déjà dans la
  relecture.
- **Déployeur** : la règle `nixos-deploy-main` délègue déjà le déploiement à un sous-agent ; un
  rôle de plus n'ajouterait rien.

**Seuil pour un chef de projet** (à réévaluer, pas à construire) : un projet a au moins deux
workers d'implémentation en même temps pendant plusieurs jours, et le chef y perd le fil (des
conflits entre PR, un ordre de tâches oublié, une décision de Gabriel transmise à l'un et pas à
l'autre). Alors un `project-lead` par projet, qui ne parle qu'au chef et tient le plan du projet,
jamais directement à Gabriel.

### 2. La vision de chaque projet

**Où** : dans le dépôt du projet, un document unique que toute session lit au démarrage.

- claude-chef-ui : `docs/vision.md`, à créer. Il reprend ce qui est aujourd'hui éparpillé dans
  le board : la règle `vision-chef-ui` (« la visibilité est le maître mot »), les notes
  `ordre-vue-web` (ordre des prochaines tâches), `web-view-style` (style doux, thème du système),
  `work-constraints` (bureau : SSH, pas de Desktop ni Remote Control), et les décisions de
  conception de Gabriel listées dans les plans. Le `CLAUDE.md` du dépôt y renvoie.
- Liseuses : `reader-hub/docs/plans/ecosystem.md` joue déjà ce rôle (suites ouvertes,
  arbitrages) ; rien à créer, seulement le nommer comme vision dans le `CLAUDE.md` des trois
  dépôts.
- Projets sans dépôt de code (srv-1, poste maison, YNAB) : pas de vision, ce sont des tâches.

**Contenu** : pour qui et pourquoi ; ce que Gabriel veut et ne veut pas (objectifs, anti-objectifs) ;
ses décisions durables, datées ; l'ordre des prochains chantiers. Pas d'état d'avancement : il
est dans le board (`projects`) et dans les plans.

**Qui la tient** : Gabriel la décide, le chef la tient à jour. Quand Gabriel énonce ou change une
vision ou un ordre, le chef le note d'abord dans le board (comme aujourd'hui), puis confie la mise
à jour du document à un worker (PR de doc, fusionnée par le chef après relecture selon la règle
`web-view-merge` ou `docs-merge`). Les entrées du board qui ont migré dans le document sont
retirées pour ne pas avoir deux vérités.

### 3. Ce qu'on automatise au lieu d'en faire un agent

| Problème constaté | Automatisation | Gain |
|---|---|---|
| Accord « redéployer la vue web en local » redonné à chaque passation (7 fois) | **Essai** : une règle `autoMode.allow` dans `settings.json` (une session dans un worktree claude-chef-ui peut réinstaller `claude-chef-ui` et `chef-board` depuis son code et redémarrer le service utilisateur `claude-chef-ui`, sans `chezmoi apply`) | Jusqu'à ~7 points par jour de construction, **si** le mode auto applique la règle |
| Fusions sous règle refusées au chef (5 fois) | Revoir le texte de l'exception de fusion ; noter chaque refus avec la commande exacte pour un `/feedback` groupé | Jusqu'à 5 points, même réserve |
| Lignes de session périmées (4 frictions) | La page croise la ligne écrite par le worker avec `claude agents --json --all` (`state`, `waitingFor`) : une session arrêtée, finie ou bloquée sur une permission est montrée comme telle, quoi que dise sa ligne ; la ligne garde le libellé et la phrase | La page ne ment plus sur l'état |
| Heures fausses écrites à la main (5 frictions) | La CLI date déjà ses écritures ; `chef-board` refuse une date `--at` dans le futur (phase 4) | Plus d'heures fausses |
| Paragraphes répétés dans chaque brief | Les mettre dans les textes de rôle `roles/worker.md` et `roles/reviewer.md` | Briefs de quelques lignes |

Ce que donne `claude agents --json --all` (doc « agent view ») : pour une session de fond, `state`
(`working`, `blocked`, `done`, `failed`, `stopped`) ; tant que le processus vit, `status`
(`busy`, `waiting`, `idle`) et, en attente, `waitingFor` (`permission prompt`, `input needed`,
`sandbox request`, `worker request`, `dialog open`). Relevé réel du 05/12 : les sessions en
cours lisent `working`/`busy`, le chef inactif `working`/`idle` (pas `done` comme le laisse
entendre la doc), les sessions remplacées par passation `done` sans `status`. Six entrées
portent le nom `phase2-build` (une par passation) : **le croisement se fait par `sessionId`**,
celui de la ligne (`--session-id`), jamais par nom.

Correspondance proposée, **confirmée en phase 4 sur des relevés réels du 05/12** (colonne
« relevé ») :

| `claude agents` | La carte montre | Relevé |
|---|---|---|
| `working` + `busy` | travaille, quoi que dise la ligne | vu (8 sessions) |
| `working` + `idle` | au repos ; la ligne dit pourquoi (`you`, `hold`, `done`, `run`) | vu (le chef) |
| `blocked` + `waiting` + `waitingFor: permission prompt` | bloquée sur une permission, quoi que dise la ligne | vu : session jetable qui demandait un `WebFetch` en mode `default` |
| `waiting` + autre `waitingFor` | attend une réponse dans la session | non vu : valeurs de la doc |
| `blocked` sans `waiting` | la ligne ; sinon « t'attend » | non vu : l'état existe dans les `timeline.jsonl` des jobs (59 fois, détail du type « awaiting user approval ») |
| `stopped`, `failed` | arrêtée, quoi que dise la ligne | `stopped` vu (sans nom ni `status`) ; `failed` non vu |
| ligne avec un id de session absent de la vue | arrêtée, sauf ligne `done` | non vu |
| `done` sans `status` (processus mort) | finie, quoi que dise la ligne | vu (10 sessions) |
| `done` + `idle` (processus vivant) | finie ; une ligne `you` ou `hold` l'emporte tant que le processus vit | vu : session jetable qui avait fini sa tâche |

Deux lignes que la première table n'avait pas : l'état `blocked` (c'est lui qui accompagne
`waiting`) et `done` + `idle`, une session finie dont le processus vit encore.

La ligne du worker garde ce que seul lui sait : son libellé, sa phrase, sa PR, et `hold` (il
attend un relecteur ou une ressource).

**Réserve sur les règles du mode auto** : elles n'empêchent pas tous les refus. L'exception de
fusion existe, et #37, #40 et #48 ont pourtant été refusées ; #40 a été refusée puis acceptée au
même format. La stack reader-hub a sa règle, et `up.sh` a encore été refusé le 4/12 à 22 h 03
(friction `hub-collections-stack`). La phase 3 est donc une expérience, jugée sur le compte des
refus, pas un gain acquis.

Option examinée : des hooks (`UserPromptSubmit` → `run`, `PermissionRequest` ou `Notification`
`permission_prompt` → `you`, `Stop` → ?) qui écrivent la ligne. La doc confirme que c'est
faisable (l'entrée d'un hook porte `session_id`, et `agent_type` pour une session `--agent`).
Écartée en premier choix : le hook ne connaît pas le nom de la session (il faudrait le retrouver
par `session_id`), `Stop` ne distingue pas « attend Gabriel » d'« attend un relecteur », et chaque
tour de chaque session écrirait dans la base. La lecture de `claude agents --json --all` par le
serveur règle le vrai problème (une ligne qui dit « travaille » d'une session arrêtée ou bloquée)
sans rien écrire.

### 4. Comment le chef choisit l'agent d'une tâche

**Table de choix** (dans `chef.md`) :

| Nature de la tâche | Rôle | Modèle / effort | Exemples récents |
|---|---|---|---|
| Conception, étude, diagnostic qui demande des choix à Gabriel | `worker` | Opus, effort élevé | bascule-plan, web-view-study, factory-design, diag-lag |
| Plan d'implémentation | `worker` | Opus, effort moyen | bascule-plan-2 |
| Construction d'un plan (PR par tâche) | `worker` | **Sonnet** (essai, voir ci-dessous) | phase2-build, chef-ui |
| Petite tâche isolée (doc, config, ménage) | `worker` | Sonnet | eco-doc, kobo-versions, rtk-remove |
| Relecture d'une PR de code | `reviewer`, session à part | Opus, effort moyen | review-57, review-109 |
| Relecture d'une PR de doc, de plan, ou minuscule | `reviewer` en sous-agent du chef | Sonnet | review-44, review-46 |

**Choix de Gabriel (05/12)** : concevoir avec Opus, implémenter avec un modèle moins cher
(Sonnet) ; il a déjà des problèmes de quota. Recommandation de la session : garder Opus pour les
relectures de code, qui trouvent les défauts. À juger sur la mesure (§ 5) : une
implémentation Sonnet qui demande trois tours de relecture Opus peut coûter plus qu'une
implémentation Opus relue une fois. Si la mesure le montre, la construction repasse sur Opus.

**Le lancement** : `claude --bg -w <nom> -n <nom> --model <modèle> --effort <effort>
--append-system-prompt-file ~/.claude/roles/<rôle>.md "<but>"`, le but avant toute option
variadique (friction `--add-dir`). Le chef copie la ligne de la table ; pas de script de plus.
Si `claude --bg` ne prend pas `--append-system-prompt-file`, repli : la première ligne du brief
dit « Lis `~/.claude/roles/<rôle>.md` et suis-le » (moins solide : après une compaction, le
premier message peut être résumé). Un relecteur en sous-agent du chef est un sous-agent
`general-purpose` dont le prompt commence par la même phrase : une seule source, pas de fichier
`~/.claude/agents/reviewer.md` en double.

**Le texte `worker`** porte ce que chaque brief répète aujourd'hui : suivre les règles de
Gabriel (branche, PR en brouillon), le rapport au chef par `SendMessage`, les étapes qui demandent
l'accord direct de Gabriel et le refus de l'accord relayé, la règle des points et de la ligne
(avec le nom de session pris de `claude agents --json`), la passation par le chef, les heures
UTC, le plafond mémoire des jobs lourds. Le brief du chef ne garde que le but, ce qui est su, les
décisions de Gabriel déjà prises et le nom.

**Le texte `reviewer`** porte la méthode : tu n'as pas écrit ce code ; lire le diff et le but,
pas les conclusions de l'auteur ; `mise run test` et `mise run lint` ou leur équivalent ; fuzz
seulement sur parsing ou JS de page (règle `review-fuzz`) ; captures headless pour une page ;
plafonds mémoire ; ne rien pousser, ne pas commenter la PR, ne pas fusionner, ne toucher ni au
serveur local ni à la vraie base ; rapport au chef : verdict, défauts avec `fichier:ligne` et
scénario, ce qui a été vérifié et pas ; rester disponible pour revérifier ; ne pas modifier le
code relu. Le brief du chef se réduit à : l'URL de la PR, sa tête, son but, les points à
surveiller.

**Ce qui change dans `chef.md`** :

- « Workers / New task » : la commande de lancement et la table ci-dessus ; le paragraphe des
  points et de la ligne sort du brief (il est dans `worker.md`).
- Une section « Reviews », après « Workers » : quand relire (toute PR avant fusion), session à
  part ou sous-agent (table ci-dessus), le rôle `reviewer`, le brief réduit. Elle remplace la
  note du board `chef-relectures-briefs`, retirée.
- « Bothering the user » : rien ne change sur qui décide ; chaque point mécanique (fusion refusée, accord redonné) porte « [méca] »
  en tête de titre, pour la mesure des phases 3 et 6.

**Ce qui change dans le board** : un champ `role` sur la ligne de session, affiché sur la carte,
pour voir d'un coup d'œil qui relit et qui construit (choix de Gabriel) ; il demande une option
`--role` à `chef-board session set` et une migration de la base (comme la v2 des projets). Le
backlog par projet (§ 7) change davantage le board.

### 5. Le coût

**Sollicitations de Gabriel** (ce qui compte le plus) :

| Étape | Points en plus (une fois) | Points évités (chaque jour) |
|---|---|---|
| Rôle `reviewer` | 1 PR dotfiles ; probablement 1 accord pour l'essai jetable d'une session de fond (comme `phase2-build-essai-mode-auto`) | 0 directement ; relectures plus régulières |
| Rôle `worker` | 1 PR dotfiles | 0 directement ; moins d'oublis (lignes, heures) |
| Règle de redéploiement local | 1 PR dotfiles + son accord sur le texte de la règle | jusqu'à ~7 les jours de construction de la vue web, si le mode auto applique la règle |
| État déduit de `claude agents` | 0 (code claude-chef-ui, fusionné par le chef sous `web-view-merge`) ; 1 essai sur la page | les fois où Gabriel repère une ligne périmée |
| `docs/vision.md` | 1 lecture (artifact) ; 1 accord pour retirer du board la règle `vision-chef-ui` et les notes migrées | les questions d'ordre et de style redemandées par les sessions neuves |
| Chef de projet (non retenu) | — | — ; en ajouterait (questions de vision, d'ordre) |

**Tokens** :

- Un texte de rôle ajoute son texte au prompt de chaque session qui l'utilise (~1 à 2 Ko), mais
  le même texte quitte le brief : bilan nul pour le worker, gain pour le chef (~1 Ko de moins par
  brief dans son contexte, un brief par session lancée ; 19 briefs gardés dans le cache depuis
  le 4/12 au soir).
- Les relecteurs existent déjà : pas de session de plus. Sonnet pour la construction, les petites
  tâches et les relectures de doc réduit la dépense si le nombre de tours de relecture n'augmente
  pas ; le quota de la semaine était à ~80 % le 4/12.
- Un rôle permanent (chef de projet, agent du board) coûterait une session vivante de plus par
  projet et des messages à chaque changement d'état : non retenu.

**Mesurer les tokens** (objectif de Gabriel : économie mesurable). Les transcripts que
claude-chef-ui lit déjà portent, pour chaque réponse, le modèle et l'usage (tokens d'entrée, de
sortie, de cache). La phase 0 en tire un relevé par session, ramené à ce qui compte :

- **par session, rôle et modèle** (phase 0) ;
- **tours de relecture par PR** : sessions `review-<n>` et sous-agents de relecture du chef
  rattachés à la PR `<n>` (phase 0) ;
- **par fonctionnalité livrée** : somme des sessions d'un élément du backlog, conception,
  construction et relectures comprises ; arrive avec le backlog (§ 7).

Une base est relevée avant tout changement, sur les transcripts des derniers jours ; chaque phase
est comparée à elle. Les tokens bruts ne se comparent pas d'un modèle à l'autre : le relevé les
pondère par les prix publics par modèle et par type de token (entrée, sortie, écriture et
lecture de cache), faute de mieux pour approcher le quota ; les coefficients viennent de la page
de prix d'Anthropic au moment de la phase 0 et sont écrits dans le code.

### 6. Phases

Chaque phase est livrable seule et mesurable sur le board.

0. **Mesure des tokens** (claude-chef-ui, petite). Relevé par session, rôle et modèle et tours de
   relecture par PR, tirés des transcripts, base des derniers jours ; donné par une commande
   (`chef-board tokens`, sortie texte et `--json`), la page viendra avec le backlog. Vient avant
   tout changement de modèle, pour avoir la base.

1. **Relecteur** (petite). Essai jetable de `--append-system-prompt-file` avec `claude --bg` ;
   `~/.claude/roles/reviewer.md` dans dotfiles ; la section « Reviews » de `chef.md` ; le préfixe
   « [méca] » des points commence ici. Fini quand : trois relectures lancées avec un brief de
   moins de 10 lignes, chaque défaut rapporté avec `fichier:ligne` et scénario, et une PR déjà
   relue (par exemple #22) rejouée sur sa tête d'avant correctif : le défaut connu est retrouvé.
   PR dotfiles à Gabriel.
2. **Worker**. `~/.claude/roles/worker.md` ; `chef.md` allégé (brief = but). Fini quand : une
   semaine de workers lancés ainsi, briefs de moins de 15 lignes, aucun worker qui ignore une
   consigne passée du brief au rôle (rapport au chef, points, passation). Les lignes oubliées ne
   sont pas son critère : le texte est déjà dans chaque brief et les workers l'oublient quand
   même ; c'est la phase 4 qui les traite. PR dotfiles à Gabriel.
3. **Permissions des accords récurrents (expérience)**. Règle `autoMode.allow` du choix 1B
   (ci-dessous) et texte de l'exception de fusion revu. Jugée sur une journée de
   construction de la vue web : nombre de points « [méca] » et de refus, comparé aux 12 du 4/12.
   Si les refus restent, on s'arrête là et on groupe les refus dans un `/feedback`. PR dotfiles à
   Gabriel, qui en valide le texte.
4. **État des sessions déduit** (claude-chef-ui). Le serveur croise les lignes avec
   `claude agents --json --all` par `sessionId`, selon la table du § 3 ; la carte dit « arrêtée »,
   « bloquée sur une permission » ou « finie » quand la ligne le contredit. `chef-board` refuse
   une date `--at` dans le futur. Plan et PR dans ce dépôt ; fusion par le chef sous
   `web-view-merge`. Champ `role` sur la carte.
5. **Vision des projets**. `docs/vision.md` de claude-chef-ui, renvoi dans les `CLAUDE.md` ;
   entrées du board migrées retirées. PR de doc, fusion par le chef ; lecture par Gabriel en page.
6. **Réévaluation** (deux semaines après la phase 2). Relire les points, frictions et tokens des
   deux semaines : la part mécanique a-t-elle baissé, la construction sur Sonnet coûte-t-elle
   moins par fonctionnalité que sur Opus (tours de relecture compris), le seuil du chef de projet
   est-il atteint, `designer` vaut-il un texte à part.
7. **Backlog par projet** (§ 7) : d'abord une conception à part avec le chef, puis ses phases.

Ordre (Gabriel : on parallélise ce qui peut l'être) :

- **Série dotfiles** : 1, 3, 2. Elles touchent toutes `chef.md` ou `settings.json` et passent par
  Gabriel ; en parallèle elles se mettraient en conflit et ses PR s'empileraient.
- **En parallèle, dans claude-chef-ui** : 0 d'abord (la base de mesure), puis 4 et 5, et la
  conception du backlog (7).

**Observabilité** : chaque phase se juge sur le board, qui garde déjà les points (30 jours) et les
frictions. Ce qui manque : la nature mécanique ou non d'un point. Le préfixe « [méca] » commence
avec la phase 1, pour que les phases 3 et 6 aient une base de comparaison.

### 7. Backlog par projet (demande de Gabriel du 05/12)

> [!IMPORTANT]
> Gabriel veut voir et piloter ce qui vient ensuite, qui le fait et quand, au niveau de la
> fonctionnalité. Cette section pose le modèle ; sa conception détaillée se fait à part, avec le
> chef, parce qu'elle touche `chef.md`, la base et l'écriture depuis la page.

**Un élément de backlog** = une fonctionnalité ou un chantier, nommé comme Gabriel le dirait
(règle `parler-sans-numeros`), rattaché à un projet. Il remplace à terme les étapes des projets
(`project step`) et les idées de « plus tard » liées à un projet.

**États**, dans l'ordre où un élément les traverse :

| État | Qui y met | Qui en sort |
|---|---|---|
| À valider | une session, le chef, ou Gabriel (une idée) | Gabriel seul : il valide ou rejette |
| Prêt pour un agent | Gabriel (validé) | le chef, quand il lance une session |
| Conception | le chef, au lancement | la session, quand la conception est approuvée |
| Implémentation | la session | la session, à l'ouverture de la PR |
| Relecture | la session | le chef, à la fusion |
| À tester par Gabriel | le chef, à la fusion (et au déploiement) | Gabriel : essayé, ou renvoyé avec un retour |
| Fait | Gabriel (vu) | — |

Une fonctionnalité sans conception passe directement de « Prêt » à « Implémentation ».

**Assigné** : le nom de la session qui porte l'élément (et son rôle) ; le chef quand personne ne
le porte. Un élément a au plus une session à la fois.

**Ce que ça donne à Gabriel** :

- **le contrôle** : rien ne part en travail sans être passé par « Prêt pour un agent », qu'il
  fixe lui-même ; l'ordre de la colonne « Prêt » est l'ordre de travail du chef ;
- **la visibilité** : une vue kanban par projet (colonnes = états, cartes = éléments avec leur
  assigné), lisible d'un coup d'œil ;
- **« disponible et pas encore vu »** : la colonne « À tester par Gabriel ». Elle remplace, pour
  lui, la liste « Fait » au niveau des PR : les PR restent en détail dans l'élément.

**Face à l'anti-objectif « plus de points qui attendent Gabriel »** : valider un élément et le
marquer vu sont des sollicitations nouvelles, mais elles se font sur la page, quand il veut, sans
point du board ni message au chef ; elles remplacent les questions d'ordre qu'il pose aujourd'hui
au chef. Le compromis est à confirmer avec le chef.

**Ce que ça demande** :

- la page écrit dans la base (valider, rejeter, ordonner, marquer vu) : c'est l'idée
  `vue-web-ecrire-depuis-page`, dont ce serait la première utilisation ; le chef sait ce qui
  change en lisant le board, sans message ;
- `chef-board` : une collection d'éléments (`item add|set|move`), l'état et l'assigné ;
- `chef.md` : le chef prend le travail dans « Prêt », tient l'assigné, passe les éléments en
  « Relecture » et « À tester » ; une session tient l'état de son élément comme elle tient sa
  ligne ;
- la mesure des tokens (§ 5) se rapporte à l'élément : le coût d'une fonctionnalité devient
  visible.

**À discuter avec le chef** : migration des étapes de projet et des « plus tard » ; qui écrit un
élément « À valider » (toute session, ou seulement le chef) ; ce qui reste dans « Fait »
(probablement les tâches hors projet : ménage, diagnostics).

## Choix de Gabriel (05/12)

Répondus dans la session factory-design (point `factory-design-choix`).

1. **Accords récurrents : B, élargi.** Ce qui est fusionné est déployable : une session peut
   déployer ce qui est fusionné sur `main` à la maison (redéploiement local de claude-chef-ui,
   `chezmoi apply` d'un fichier cible après fusion d'une PR dotfiles). **Au bureau, on passe par
   les pipelines de CI/CD : pas de déploiement manuel, sauf demande explicite.** La règle
   `autoMode.allow` doit donc être limitée aux machines de la maison (mécanisme laissé au
   constructeur, par exemple une condition sur l'hôte dans le modèle chezmoi de `settings.json`). Toujours en expérience
   (§ 3).
2. **Concepteur : A.** Pas de rôle à part ; un `worker` sur Opus, effort élevé, avec la skill de
   brainstorming ; réévalué en phase 6.
3. **Modèle : B, et plus.** Sonnet pour l'implémentation, les petites tâches et les relectures de
   doc ; Opus pour la conception. (Opus pour les relectures de code : recommandation de la
   session, pas un choix de Gabriel.) Qualité et nombre de tours de
   relecture réévalués sur la mesure (§ 5).
4. **Rôle sur la carte : A.** Un champ `role` (phase 4).
5. **Chef de projet / PO : pas maintenant**, avec le seuil de réévaluation.

## Calls de la session (acceptés par Gabriel le 05/12)

- Les 87 points et leurs catégories sont comptés sur les titres et issues des points ; un point
  peut relever de deux catégories, le compte est approché.
- « Agent qui tient le board » : non, sur l'avis du chef, confirmé par les frictions (le retard
  serait le même que celui des lignes périmées).
- Les hooks pour tenir les lignes : écartés au profit de l'état déduit (§ 3).
- Un rôle est un texte ajouté au prompt par défaut, pas un fichier d'agent qui le remplace (§ B) ;
  le relecteur en sous-agent lit le même texte.
- Correspondance entre `claude agents` et la carte établie sur un seul relevé (§ 3) ; confirmée
  en phase 4, sauf les lignes marquées « non vu ».
- La vision vit dans le dépôt, pas dans le board.
- Ordre des phases : 1, 3, 2 en série ; 0, 4, 5 et la conception du backlog en parallèle.

## Laissé au constructeur

- Le texte exact de `roles/worker.md` et `roles/reviewer.md`, en partant des briefs existants
  (`~/.cache/claude-chef-briefs/`) et du paragraphe standard de `chef.md`.
- Le texte exact de la règle `autoMode.allow`, d'après les commandes de redéploiement de
  phase2-build, limitée à la maison (à faire valider par Gabriel).
- La présentation sur la carte de l'état déduit et sa contradiction avec la ligne.
