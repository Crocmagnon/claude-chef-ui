# Vision de claude-chef-ui

Ce document dit pour qui et pourquoi existe claude-chef-ui, ce que Gabriel veut et ne veut pas, ses
décisions durables et l'ordre des prochains chantiers. **Gabriel le décide, le chef le tient à
jour.** Il ne dit rien de l'avancement : celui-ci est dans le board (`chef-board list projects`)
et dans les plans de `docs/plans/`. Une session qui hésite sur un choix de conception ou sur
l'ordre de deux retouches tranche d'après ce document.

## Pour qui et pourquoi

Gabriel délègue à un chef qui lance et coordonne des dizaines de sessions Claude Code en arrière-plan.
claude-chef-ui est son poste de pilotage : un serveur web local qui liste les sessions, streame
leurs transcripts et montre le tableau du chef (ce qui l'attend, les sessions, les projets, ce
qu'il reste).

**La visibilité est le maître mot** (Gabriel, 04/12). La page lui montre d'un coup d'œil où en est
chaque chose : les sessions, les projets, ce qui l'attend, ce qu'il reste. Les choix de
conception et l'ordre des retouches s'arbitrent en ce sens.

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
- **Pouvoir s'en servir au bureau** (décision et date à lui, dès le 07/12), dans les contraintes
  ci-dessous.

## Ce que Gabriel ne veut pas

- **Une page qui ment** : un point traité encore affiché, une session marquée active alors qu'elle
  est arrêtée, un tableau périmé sans que son âge se voie.
- **Deux sources pour le tableau**, même quelques jours : la bascule se fait d'un coup.
- **Une CLI qui reproduit les erreurs de `db_write`** : champs mal nommés, conflits de version à
  la main.
- **Plus de sollicitations pour lui** : un changement qui ajoute des points qui l'attendent doit
  s'en justifier.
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
| 04/12 | Bibliothèque standard seulement, sauf `modernc.org/sqlite` (pilote pur Go, sans CGO) pour la base du tableau. |
| 04/12 | La page lit le tableau, elle n'y écrit pas : l'écriture depuis la page est une étape à part, après quelques jours d'usage. |
| 04/12 | Le tableau vit dans un fichier SQLite en mode WAL, écrit directement par une CLI `chef-board` aux commandes par objet (`point open`, `session set`, `later add`…). Le serveur voit les changements et les pousse à la page. |
| 04/12 | Bascule de l'artifact vers la page d'un coup, à un moment calme ; l'artifact reste figé une semaine, puis suppression sur le oui de Gabriel. |
| 04/12 | Style doux et thème du système, police Inter, verre dépoli adouci, disposition à barre latérale (voir ci-dessus). Les réglages fins se font par petites PR, sans le bloquer. |
| 04/12 | « Terminées » replié ; « Fait aujourd'hui » replié avec « Voir les N autres » ; même chose par groupe dans « Plus tard ». |
| 04/12 | Serveur local derrière Caddy avec `basic_auth` à la maison ; au bureau, chezmoi gère l'hôte, `go install` passe, l'accès (SSH ou `basic_auth`) reste à décider. |
| 05/12 | Au bureau, pas de déploiement manuel : on passe par les pipelines de CI/CD, sauf demande explicite. À la maison, ce qui est fusionné sur `main` peut être déployé par une session. |
| 05/12 | La vision de chaque projet vit dans son dépôt, pas dans le board. |
| 05/12 | Pas de chef de projet ni de PO pour l'instant ; pas de rôle de concepteur à part (un worker sur Opus avec la skill de brainstorming). |

## Contraintes du travail

- Au bureau, Remote Control est interdit par la politique de l'entreprise ; Claude Desktop est
  probablement interdit (installation non autorisée). Claude Code tourne surtout sur un serveur
  distant joint en SSH.
- Un outil desktop n'est acceptable que s'il pilote des sessions par SSH.
- Le serveur du bureau n'est joignable que par une petite plage de ports NATés dédiée : un outil
  web là-bas doit être authentifié, idéalement en TLS autosigné. Un reverse proxy type Caddy est
  possible.

## Ordre des prochains chantiers

Fixé par Gabriel le 04/12 au soir, dans cet ordre :

1. Accès depuis Tailscale (`tailscale serve`, session à part dans dotfiles).
2. Les frictions sur la page.
3. Les étapes cochées des projets.
4. Le favicon.
5. Les petits défauts d'affichage.
6. Écrire depuis la page.
7. Le terminal des sessions dans la page.
8. Un serveur sans Caddy : pas urgent, mais avant le bureau, qui en dépend.
9. L'accès depuis le bureau, dès le 7/12, sur sa décision et sa date.

Ajouts du 05/12 : le backlog par projet et la mesure des tokens, décrits dans
`docs/plans/2026-12-05-software-factory-design.md`. Leur place dans cet ordre est à fixer avec
Gabriel quand il le voudra.

## Où est le reste

- Conception et décisions détaillées : `docs/plans/`.
- Règles de Gabriel et état d'avancement : le board (`chef-board list rules|notes|projects`).
- Vision des liseuses : `reader-hub/docs/plans/ecosystem.md`, dans le dépôt reader-hub.
