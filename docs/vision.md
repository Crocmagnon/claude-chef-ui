# Vision de claude-chef-ui

Ce document dit pour qui et pourquoi existe claude-chef-ui, ce que Gabriel veut et ne veut pas, ses
décisions durables et l'ordre des prochains chantiers. **Gabriel le décide, le chef le tient à
jour.** Il ne dit rien de l'avancement : celui-ci est dans le board (`chef-board list projects`)
et dans les plans de `docs/plans/`. Une session qui hésite sur un choix de conception ou sur
l'ordre de deux retouches tranche d'après ce document.

## Pour qui et pourquoi

Gabriel délègue à un chef qui lance et coordonne des dizaines de sessions Claude Code en
arrière-plan. claude-chef-ui est son poste de pilotage : un serveur web local qui liste les sessions, streame
leurs transcripts et montre le tableau du chef (ce qui l'attend, les sessions, les projets, ce
qu'il reste).

**La visibilité est le maître mot** (Gabriel, 04/12). Les choix de conception et l'ordre des
retouches s'arbitrent en ce sens.

## Ce que Gabriel veut

- **Un tableau fidèle, lisible d'un coup d'œil** : ce qui l'attend en premier, l'état de chaque
  session, la fraîcheur de ce qu'il voit.
- **Une page agréable et harmonieuse**, pas plate ni grise (04/12) :
  - toujours selon le thème du système (`prefers-color-scheme`, clair le jour) ; le terminal suit
    le même mode que la page ;
  - un fond en dégradé pastel, tout doux, comme la page artifact d'origine du tableau de bord ;
    le thème entièrement Catppuccin ne lui plaît pas pour le moment ;
  - disposition à barre latérale (sessions à gauche, tableau ou transcript à droite), verre dépoli
    un peu adouci, police Inter embarquée (licence OFL) ;
  - terminal et code en police Codelia, sous licence : désignée par son nom seulement
    (`"Codelia", monospace`), jamais distribuée avec le dépôt.
- **Que la construction avance sans lui** : une fois un plan approuvé, elle va le plus loin possible
  sans le solliciter (04/12). Ce qui ne peut pas se faire sans lui est regroupé pour ne le déranger
  qu'à peu de moments.
- **Contrôler ce qui part en travail** (05/12) : voir et piloter ce qui vient ensuite, qui le fait
  et quand, au niveau de la fonctionnalité (backlog par projet, `docs/plans/2026-12-05-software-factory-design.md`
  § 7).
- **Pouvoir s'en servir au bureau** : quand et comment, c'est lui qui décide, pas avant le 07/12.
  Contraintes ci-dessous.

## Ce que Gabriel ne veut pas

- **Une page qui ment** : un point traité encore affiché, une session marquée active alors qu'elle
  est arrêtée, un tableau périmé sans que son âge se voie.
- **Deux sources pour le tableau**, même quelques jours : la bascule se fait d'un coup.
- **Une CLI qui reproduit les erreurs de `db_write`** : champs mal nommés, conflits de version à
  la main.
- **Plus de sollicitations pour lui** (anti-objectif de la conception du 05/12, acceptée par
  Gabriel) : un changement qui ajoute des points qui l'attendent doit s'en justifier.
- **Des numéros de phase ou de tâche dans ce qu'il lit** (page, mots du chef, points, rapports) :
  les choses se nomment en clair.
- **Relire le code** : il ne relit pas les PR de ce dépôt. Une PR de code est fusionnée par le
  chef après relecture indépendante et CI verte ; une PR de doc ou de plan, après relecture
  indépendante. Le rapport dit ce qui a été vraiment vérifié.

## Décisions durables

Les plus récentes en dernier. Une décision change seulement sur la parole de Gabriel, datée ici.

| Date | Décision |
|---|---|
| 04/12 | Dépôt `Crocmagnon/claude-chef-ui`, public, branche par défaut `main`. Gabarit Go de Gabriel : `cmd/`, `internal/domain/` (types et ports), `internal/adapters/` (qui ne s'importent pas entre eux). |
| 04/12 | La page lit le tableau, elle n'y écrit pas : l'écriture depuis la page est une étape à part, après quelques jours d'usage. |
| 04/12 | Le tableau vit dans un fichier SQLite en mode WAL, écrit directement par une CLI `chef-board` aux commandes par objet (`point open`, `session set`, `later add`…). Le serveur voit les changements et les pousse à la page. |
| 04/12 | Bascule de l'artifact vers la page d'un coup, à un moment calme ; l'artifact reste figé une semaine, puis suppression sur le oui de Gabriel. |
| 04/12 | Style doux et thème du système, police Inter, verre dépoli adouci, disposition à barre latérale (voir ci-dessus). Les réglages fins se font par petites PR, sans le bloquer. |
| 04/12 | « Terminées » replié ; « Fait aujourd'hui » replié avec « Voir les N autres » ; même chose par groupe dans « Plus tard ». (« Fait aujourd'hui » : remplacé le 06/12, voir plus bas.) |
| 04/12 | Le serveur écoute directement sur un port TCP, sert lui-même en TLS autosigné et vérifie lui-même le mot de passe : Caddy, le socket Unix et leurs unités disparaissent (un seul binaire, le même à la maison et au bureau). Pas urgent, mais avant l'accès depuis le bureau, qui en dépend. Caddy avec `basic_auth` n'est que l'état transitoire. Au bureau, chezmoi gère l'hôte et `go install` passe. |
| 04/12 | La bascule du tableau passe avant le terminal des sessions dans la page. |
| 04/12 | Accord permanent pour toute session qui travaille sur la vue web : réinstaller et redémarrer le serveur local, et `chezmoi apply` des fichiers d'une PR dotfiles fusionnée. Jamais fusionner une PR dotfiles (Gabriel le fait) ni committer sur `main`. |
| 05/12 | Au bureau, pas de déploiement manuel : on passe par les pipelines de CI/CD, sauf demande explicite. À la maison, ce qui est fusionné sur `main` peut être déployé par une session. |
| 05/12 | La vision de chaque projet vit dans son dépôt, pas dans le board. |
| 05/12 | Le backlog par projet remplace les étapes de projet et les idées de « Plus tard » : « à valider » est un état, pas un point ; une carte par fonctionnalité ; pas de limite d'en-cours pour l'instant. |
| 05/12 | Sonnet pour l'implémentation, les petites tâches et les relectures de doc ; Opus pour la conception. |
| 05/12 | Pas de chef de projet ni de PO pour l'instant ; pas de rôle de concepteur à part (un worker sur Opus avec la skill de brainstorming). |
| 05/12 | Dépendances : préférer la bibliothèque standard est une recommandation, pas une règle ; on ajoute une dépendance quand elle est vraiment pertinente (`modernc.org/sqlite`, `golang.org/x/crypto`). On n'écrit pas l'OIDC soi-même : go-oidc + `golang.org/x/oauth2`, comme reader-hub. Une ancienne ligne du 04/12, « Bibliothèque standard seulement », venait d'une session, pas de Gabriel : elle est retirée. |
| 06/12 | Une seule vue pour le tableau du chef : le kanban en pleine largeur, sous un en-tête aux contrôles harmonisés (« Nouveau projet » devient « + »). Le mot du chef et les ressources prises (seulement les prises) tiennent sur une ligne de bandeau ; rappels, consignes, notes, frictions et la liste des ressources sont dans un tiroir à droite. Un point ouvert sans carte affichée va dans un bloc « Hors carte » au-dessus du kanban ; un pli replié qui cache un point le dit par une pastille. Disparaissent la vue « Backlog », « T'attend », « Fait aujourd'hui », « Projets », « Jours précédents » et « Détail » : Gabriel ne s'en servait plus. La disposition (sessions à gauche, tableau ou transcript à droite) reste. Conception : `docs/plans/2026-12-06-vue-unique-design.md`. |

## Contraintes du travail

- Au bureau, Remote Control est interdit par la politique de l'entreprise ; Claude Desktop est
  probablement interdit (installation non autorisée). Claude Code tourne surtout sur un serveur
  distant joint en SSH.
- Un outil desktop n'est acceptable que s'il pilote des sessions par SSH.
- Le serveur du bureau n'est joignable que par une petite plage de ports NATés dédiée : un outil
  web là-bas doit être authentifié, idéalement en TLS autosigné. Un reverse proxy type Caddy est
  possible.

## Ordre des prochains chantiers

Ce qui reste de l'ordre fixé par Gabriel le 04/12 au soir, dans cet ordre ; l'avancement est dans
le board.

1. Les petits défauts d'affichage de la page.
2. Écrire depuis la page : sa première utilisation est le backlog par projet.
3. Le terminal des sessions dans la page.
4. Un serveur sans Caddy : pas urgent, mais avant le bureau, qui en dépend.
5. L'accès depuis le bureau, dès le 07/12, sur sa décision et sa date.

Le backlog par projet et la mesure des tokens (05/12, `docs/plans/2026-12-05-software-factory-design.md`)
s'ajoutent à cet ordre ; leur place est à fixer avec Gabriel quand il le voudra.

## Où est le reste

- Conception et décisions détaillées : `docs/plans/`. En cas d'écart sur un détail technique, le
  plan prime sur ce document.
- Règles de Gabriel et état d'avancement : le board (`chef-board list rules|notes|projects`).
- Vision des liseuses : `reader-hub/docs/plans/ecosystem.md`, dans le dépôt reader-hub.
