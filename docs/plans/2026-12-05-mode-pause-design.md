# Mode pause du chef

État : conception du 05/12 (session `pause-chef`, carte `chef-mode-pause`), décidée avec Gabriel
dans la session. Le plan d'implémentation vient après l'approbation de ce document.

## Pourquoi

Gabriel veut pouvoir couper le robinet quand son quota de tokens est serré, sans toucher au
backlog : les cartes restent dans « Prêt », dans leur ordre, et repartent telles quelles à la
reprise. Aujourd'hui, une carte prête sans attente vaut feu vert : le chef la démarre à sa
prochaine passe (`~/.claude/agents/chef.md`, « Starting work »). Le seul moyen d'empêcher un
démarrage est de renvoyer la carte en « À valider » ou de lui mettre une attente, ce qui défait le
rangement.

## Ce que Gabriel a décidé (05/12)

- **Trois états, une seule portée, globale** (pas par projet) :
  - **normal** : rien ne change ;
  - **pause démarrage** : le chef ne démarre plus aucune carte de « Prêt » ; tout le reste continue
    (sessions en cours, relectures, fusions, « À tester ») ;
  - **pause complète** : en plus, le chef demande aux sessions de se mettre en pause. Rien ne gèle
    à l'instant : chaque session termine proprement l'étape qu'elle a en cours, puis s'arrête et
    attend la reprise du chef.
- **Le statut se voit tout de suite**, sur le tableau et sur le kanban.
- **Un bouton sur la page** pour passer d'un état à l'autre, et une commande `chef-board` pour le
  chef.
- **Le domaine refuse le démarrage** d'une carte pendant une pause, comme il refuse déjà une carte
  en attente : le chef ne peut pas oublier la pause. Pour lancer une carte précise, Gabriel lève la
  pause.
- **Approche A pour la pause complète : le chef fait le relais** (voir « Approches »).

## Objectifs, non-objectifs, anti-objectifs

- Objectifs : arrêter les démarrages en un geste ; arrêter proprement les sessions qui travaillent
  en un geste ; voir l'état et, en pause complète, ce qui tourne encore ; reprendre en un geste.
- Non-objectifs : une pause par projet ; une pause déclenchée seule par le chef (sur un seuil de
  quota, par exemple) : une idée pour une autre carte, pas celle-ci ; geler une session au milieu
  d'une action ; la limite d'en-cours (carte `chef-limiter-l-en-cours-max-5`, à valider), qui
  reste séparée et compatible : une pause démarrage revient à une limite à 0.
- Anti-objectifs : une pause qui défait le backlog (ordre, états, attentes) ; une pause qui ment
  (bandeau « tout est arrêté » alors qu'une session travaille encore) ; plus de points ou de
  messages pour Gabriel : la pause n'en ouvre aucun.

## Approches considérées pour la pause complète

| | A. Le chef relaie (retenue) | B. Chaque session lit le tableau |
|---|---|---|
| Qui prévient les sessions | le chef, par `SendMessage`, réveillé par un `Monitor` sur l'état de la pause | un hook Claude Code (dotfiles) qui signale la pause à la session à son prochain appel d'outil |
| Qui les relance | le chef, par message | la session elle-même, qui surveille le tableau |
| Coût | un tour par session à la pause et à la reprise, plus un tour du chef | aucun tour du chef |
| Fragilité | dépend du chef : chef arrêté, rien ne se propage | hook global à restreindre aux sessions du tableau, à ne pas répéter ; touche toutes les sessions |

Gabriel a choisi A : simple, sur les mécanismes qui existent déjà (rôles, `SendMessage`, lignes
du tableau). B reste possible plus tard si le coût des tours du chef gêne.

## Le modèle

L'état de la pause vit dans la ligne unique `chef` du tableau, à côté du mot du chef : il est
global, et c'est la ligne que le chef lit déjà à chaque tour.

| Champ | Type | Règle |
|---|---|---|
| `Pause` | `PauseLevel` : `""` (normal), `start` (pause démarrage), `full` (pause complète) | toute autre valeur est refusée |
| `PauseAt` | heure UTC | depuis quand l'état tient ; posée quand le niveau change, vidée au retour à normal ; reposer le même niveau ne la change pas |

- Migration : deux colonnes ajoutées à la table `chef` (`pause TEXT NOT NULL DEFAULT ''`,
  `pause_at TEXT NOT NULL DEFAULT ''`) ; une base sans ligne `chef` reste en état normal.
- Export, import et `get chef --json` portent `pause` et `pauseAt`.

## Le refus du domaine

`MoveItem` de `ready` vers `design` ou `build` est refusé, quel que soit l'acteur, tant que
`Pause` n'est pas vide, avec une erreur `ErrTransition` qui dit l'état et comment le lever :
« pause démarrage : aucune carte ne démarre ; Gabriel la lève depuis la page, ou le chef à sa
demande : chef-board chef set --resume ». Pas d'heure dans le message : le domaine n'a pas de
fuseau, et la page montre déjà depuis quand.

Rien d'autre n'est refusé : ajouter, valider, ranger, modifier, renvoyer ou écarter une carte,
faire passer une carte déjà commencée de `design` à `build`, `build` à `review`, etc. La pause
complète ne change rien au domaine de plus que la pause démarrage : ce qu'elle ajoute passe par le
chef et les sessions.

## La CLI

- `chef-board chef set --pause start|full` pose l'état ; `chef-board chef set --resume` revient à
  normal. Les deux options s'excluent ; une autre valeur que `start` ou `full` est refusée.
- `chef-board get chef [--json]` montre `pause` et `pauseAt`.
- C'est la commande du chef : il ne s'en sert que sur la demande de Gabriel (voir `chef.md`
  ci-dessous). Rien dans la CLI ne vérifie qui l'appelle, comme pour le reste de `chef set`.

## La page

### Le bouton

Un sélecteur à trois positions, « Normal · Pause démarrage · Pause complète », dans l'en-tête du
Tableau et dans celui du Backlog, à droite du titre. Un clic écrit l'état par
`POST /api/board/pause` (corps `{"pause": "" | "start" | "full"}`), derrière la même protection
que les autres écritures de la page. `SetChef` n'a pas d'acteur et la pause n'enregistre pas qui
l'a posée (pas de `pauseBy`) : le port d'écriture de la page (`httpui.ItemWriter`, ou un port
voisin) gagne seulement de quoi poser la pause. Pas de
confirmation (mon choix : le geste se défait d'un clic ; voir « Choix laissés ou faits »).

```
┌ Tableau ───────────────────────────── [ Normal | Pause démarrage | Pause complète ] ┐
│ ⏸ Pause complète depuis 23 h 10 : les sessions finissent leur étape — 2 travaillent  │
│   encore.                                                                            │
│ Mot du chef…                                                                         │
```

### Ce qui se voit

- **Un bandeau** sous le titre, dans le Tableau comme dans le Backlog, tant que l'état n'est pas
  normal, de couleur distincte selon le niveau :
  - pause démarrage : « Pause démarrage depuis 23 h 10 : le chef ne démarre aucune carte. » ;
  - pause complète : « Pause complète depuis 23 h 10 : les sessions finissent leur étape — N
    travaillent encore. », puis « … — toutes les sessions sont arrêtées. » quand N vaut 0.
  N compte les **sessions de l'équipe** qui sont `busy` dans `claude agents` (`status ===
  "busy"`, pas `stateOf`, qui reprend le `run` d'une ligne au repos) : pour que le bandeau ne
  mente pas, seul ce que fait vraiment le processus compte. Les sessions de l'équipe sont celles
  qui ont une ligne au tableau avec le rôle `worker` ou `reviewer`, chef exclu ; une session de
  Gabriel sans ligne n'est ni visée par la pause ni comptée. Le chef utilise le même filtre.
- **La colonne « Prêt »** du kanban porte « en pause » à côté de son titre.
- **Dans la colonne de gauche**, les liens Tableau et Backlog portent une icône pause, pour que
  l'état se voie aussi depuis une session ouverte ou la colonne réduite en rail.

## Le chef (`chef.md`, changement proposé, fait dans les dotfiles par Gabriel ou à sa demande)

Le texte ci-dessous est à ajouter à `~/.claude/agents/chef.md` (source chezmoi), dans la partie
`items` et dans « Waiting » ; ce document le propose, il ne le fait pas.

- **Lire la pause** : `chef-board get chef --json` à chaque tour, champ `pause`. Pendant une
  pause, ne démarrer aucune carte (le domaine le refuse de toute façon) ; ne pas la signaler à
  Gabriel à chaque réponse : la page la montre.
- **La poser ou la lever** seulement sur la demande de Gabriel : `chef set --pause start|full`,
  `chef set --resume`. Jamais de sa propre initiative.
- **Être réveillé par un changement** : tant que le chef vit, un `Monitor` attend que `pause`
  change (une boucle `until` sur `chef-board get chef --json`, toutes les 30 s, qui sort sur un
  changement) ; il ne coûte aucun token tant qu'il attend et réveille le chef quand Gabriel
  clique sur la page. Le chef le réarme à chaque réveil et à chaque reprise de passation.
- **Passer en pause complète** (depuis normal ou pause démarrage) : envoyer à chaque session de
  l'équipe qui travaille (une ligne au tableau avec le rôle `worker` ou `reviewer`, et `busy` dans
  `claude agents --json --all`) un message court :
  « Pause complète : termine l'étape en cours, committe et pousse ce qui doit l'être, mets ta
  ligne en `hold` avec le label `en pause` et dans `--now` où tu en es, puis attends ma reprise. »
  Les sessions au repos ou qui attendent Gabriel ne reçoivent rien : elles ne consomment pas.
  Pour un relecteur, dont il tient la ligne, et pour un worker sans `chef-board`, le chef pose
  lui-même `hold` et `en pause` en envoyant le message. Ses propres sous-agents de relecture en
  cours finissent leur relecture (l'arrêter jetterait ce qu'elle a déjà coûté) ; il n'en lance
  pas d'autre.
- **Pendant la pause complète** : ne lancer aucune session (ni worker ni relecteur), ne pas
  transmettre de travail aux sessions (retours de relecture, essais), ne pas faire de passe de sa
  propre initiative ; répondre à Gabriel, noter au tableau les rapports qui arrivent. Une session
  à qui Gabriel parle directement travaille : c'est son geste.
- **Reprendre** (de pause complète vers normal ou pause démarrage) : envoyer à chaque session
  dont la ligne a le label `en pause` « Reprise : reprends où tu en étais. », puis transmettre ce
  qui a été retenu pendant la pause. Depuis la pause démarrage vers normal : démarrer les cartes
  prêtes comme d'habitude, à la passe suivante.

## Les sessions (`worker.md`, `reviewer.md`, changement proposé)

À ajouter à `worker.md` (`~/.claude/roles/`, source chezmoi) : « Pause complète. Quand le chef te
demande de te mettre en pause, termine l'étape en cours (la commande, le test, le commit) sans
commencer la suivante ; committe et pousse ce qui doit l'être ; `chef-board session set <nom>
--state hold --label "en pause" --now "<où tu en es>"` ; puis arrête-toi sans rapport au chef. À
la reprise, repasse ta ligne en `run` et continue. » Le label `en pause` est la convention que le
chef lit à la reprise.

À ajouter à `reviewer.md`, qui ne pousse rien et dont le chef tient la ligne : « Pause complète.
Quand le chef te demande de te mettre en pause, termine la vérification en cours sans commencer
la suivante, note où tu en es dans ta réponse au chef, puis arrête-toi. À la reprise,
continue. » 

## Chevauchement

La carte `chef-avec-le-board-la-conversation-avec-le-chef-devient-un-flux-i` (flux du chef, en
conception en parallèle) touche aussi `chef.md`. Les deux changements visent des parties
différentes (démarrage des cartes et relais de pause ici, forme de la conversation là) ; celle
qui passe en second rebase son texte sur l'autre.

## Choix laissés ou faits

- Mes choix, à corriger si besoin :
  - pas de confirmation au clic sur « Pause complète » : le geste se défait d'un clic, et une
    confirmation ajoute une étape à chaque usage ;
  - l'état vit dans la ligne `chef` plutôt que dans une table à part : un seul réglage global ;
  - la pause vise et compte les seules sessions de l'équipe (ligne au tableau, rôle `worker` ou
    `reviewer`), `busy` dans `claude agents` ;
  - les sous-agents de relecture du chef en cours finissent ; il n'en lance pas d'autre ;
  - le chef pose lui-même `en pause` sur la ligne d'un relecteur ou d'un worker sans `chef-board` ;
  - pas de `pauseBy`, pas d'heure dans l'erreur du domaine ;
  - le `Monitor` du chef sonde toutes les 30 s, sans nouvelle commande `chef-board` ;
  - le label `en pause` comme convention entre chef et sessions.
- Laissés au constructeur : le découpage en PR (domaine et CLI, page, puis dotfiles), les
  couleurs exactes du bandeau dans les deux thèmes, la forme du sélecteur à 390 px, le nom des
  types Go, l'entrée de `CHANGELOG.md`.

## Limites connues

- Si le chef est arrêté, la pause démarrage tient (le domaine refuse), mais la pause complète ne
  se propage pas aux sessions : le bandeau le montre, puisque le compte des sessions qui
  travaillent ne baisse pas.
- Une session qui ne lit pas son message (bloquée sur une permission) ne se met pas en pause :
  elle reste comptée dans « travaillent encore » seulement si elle travaille vraiment.
