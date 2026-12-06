# Limite de sessions en cours : conception

Carte `chef-limiter-l-en-cours-max-5`. Règles validées par Gabriel le 06/12 (point
`limite-sessions-conception` : « ok mais 3 en valeur par défaut »).

## Pourquoi

Le chef lance aujourd'hui toutes les cartes prêtes sans attente, sans limite d'en-cours (décision
du 05/12, « pas de limite d'en-cours pour l'instant »). Gabriel veut borner le nombre de
**sessions** en cours, pas de cartes : une session peut porter plusieurs cartes sans raison de les
limiter, et une session de relecture se rattache à la session qu'elle relit. La limite vit dans la
base et se règle depuis la page.

## Objectifs, non-objectifs, anti-objectifs

- Objectifs : le chef ne démarre pas de session au-delà de la limite ; Gabriel voit « 2/3 sessions »
  et règle la limite en un geste ; quand la limite bloque, chaque carte prête le dit.
- Non-objectifs : arrêter des sessions quand la limite baisse (elles finissent, rien de neuf ne
  démarre) ; une limite par projet ; limiter les relectures, les renvois d'essai ou les passations.
- Anti-objectifs : une page qui ment (compteur faux, carte prête qui ne démarre pas sans qu'on sache
  pourquoi) ; plus de points ou de messages pour Gabriel : la limite n'en ouvre aucun.

## Règles (validées)

1. **Ce qui compte** : chaque ligne de session non terminée (tout état sauf `done`, une ligne
   sans état comprise) compte pour une,
   quel que soit son nombre de cartes ; la ligne du chef n'en est pas. Une ligne de rôle `reviewer`
   se rattache à la session assignée de la carte qu'elle relit (`--item`) : elle ne compte pas en
   plus ; si cette session est déjà terminée, la relecture prend sa place, une seule fois (deux
   relecteurs de la même carte comptent pour un). Un relecteur sans carte ou dont la carte n'a pas
   d'assignée compte pour lui-même.
2. **Où elle tient** : comme la pause, le domaine refuse `ready → design|build` quand la carte
   part sur une session **neuve** et que la limite serait dépassée. Une session est neuve quand
   elle ne porte aucune autre carte en `design`, `build` ou `review`. Le chef crée la ligne de la
   session avant le `item move` : le compte l'inclut déjà, et le refus tombe quand il dépasse la
   limite. Les renvois d'essai (`trial → build`) et les passations (`item set --assignee`) passent.
3. **Sur la page** : à côté du sélecteur de pause (Tableau et Backlog), « 2/3 sessions » avec − et
   + ; la liste des sessions comptées en infobulle, le compteur en ambre à la limite. Quand le
   compte atteint la limite, chaque carte prête dit « limite atteinte (3/3 sessions) » (la pause,
   quand il y en a une, prime). L'en-tête de « Prêt » ne le répète pas : le compteur du haut le
   couvre (Gabriel, 06/12, après déploiement).
4. **Valeur** : 3 par défaut (décision de Gabriel), de 1 à 20 ; 0 ferait doublon avec la pause
   démarrage.

## Approches considérées

| | A. Refus dans le domaine au démarrage (retenue) | B. Règle du chef seule | C. Refus à la création de la ligne de session |
|---|---|---|---|
| Où | `MoveItem`, à côté du refus de pause | `chef.md` : compter avant de lancer | `SetSession` refuse une ligne vivante de trop |
| Pour | même place et même forme que la pause ; garde-fou contre un oubli du chef | rien à coder dans le dépôt | refuse avant que la carte bouge |
| Contre | la session est lancée avant le refus : le chef relit le compteur avant de lancer, comme pour la pause | une limite « en base » qui ne tient rien | casse les passations et les lignes de relecteur ; refuse aussi des sessions hors cartes |

A, dans la ligne du mode pause : le chef lit le compteur avant de lancer, le domaine tient la règle.

## Décisions de l'implémenteur (à revoir si besoin)

- La limite non posée (base d'avant, ou ligne du chef vide) vaut 3 : la colonne `session_limit`
  vaut 0 par défaut et le domaine lit 0 comme « défaut ».
- Monter la limite depuis la page écrit un geste `limit` au journal : `wait board` réveille le chef,
  qui lance la carte prête suivante s'il y a de la place. La baisser n'en écrit pas : il n'y a rien
  à faire.
- `chef-board chef set --session-limit N` règle aussi la limite, pour le chef sur la parole de
  Gabriel ; `chef-board get chef --json` rend `sessionLimit` et `sessionsActive` (les noms comptés).
- Le chef démarre la carte prête suivante quand une session finit (ligne `done`) : règle de
  `~/.claude/agents/chef.md`, dans une PR dotfiles à part que Gabriel fusionne.
