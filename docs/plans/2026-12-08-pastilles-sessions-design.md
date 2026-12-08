# Une pastille par session sur la carte — conception

Carte : `chef-review-par-session-a-marquer-plus-clairement`. Session de conception :
`review-pastille`, 08/12.

## Intention

La demande de Gabriel (08/12) : « quand une carte est en review par une autre session, sa
pastille de session est généralement "attend" alors qu'il y a du travail en cours par une autre
session. Peut-être qu'on pourrait imaginer deux slots de session sur une carte ? ou plusieurs
slots avec des rôles ? […] en attendant le board ment un peu. »

Ce qui ment : pendant une relecture, l'assignée attend le relecteur (sa ligne est en `hold`,
« attend » est vrai pour elle) et sa pastille est la seule de la carte. Le relecteur, qui
travaille, n'apparaît que dans une ligne grise « relue par review-N », sans pastille. D'un coup
d'œil, la carte semble arrêtée.

## Décision de Gabriel

Point `review-pastille-face`, 08/12, réponse « A » : **une pastille par session, chacune avec son
rôle**, en pied de carte.

```
review-pastille ● attend   relecture review-12 ● travaille   depuis 2 h   #220
```

Les autres options écartées par Gabriel : la session qui a la main passe devant et l'assignée en
retrait (l'état de l'assignée disparaît de la face) ; une pastille de carte qui résume (« relecture
en cours »), les noms dans le Détail (on ne voit plus qui sans ouvrir).

## Objectifs, non-objectifs, anti-objectifs

- **Objectifs**
  - Toute session qui travaille sur la carte sans en être l'assignée et dont la ligne a le rôle
    `reviewer` a sa pastille sur la face, avec son rôle et son état, à côté de celle de
    l'assignée.
  - La pastille du relecteur suit son vrai état, comme celle de l'assignée (`claude agents`
    d'abord, sa ligne ensuite) : « travaille », « au repos », « bloquée »…
  - La ligne grise « relue par … » disparaît : la pastille la remplace.
- **Non-objectifs**
  - D'autres rôles que `reviewer` (session d'essai, de déploiement…) : aucun n'existe aujourd'hui.
    L'affichage est écrit pour un rôle quelconque, mais une session non assignée d'un autre rôle
    reste signalée comme aujourd'hui (« travaillée par … », contradiction).
  - Changer la barre latérale : la ligne du relecteur y montre déjà son rôle et son état.
  - Changer le modèle de données : la ligne de session porte déjà la carte (`--item`) et le rôle
    (`--role`) ; pas de champ « relecteur » sur la carte.
- **Anti-objectifs**
  - Cacher l'état de l'assignée : son « attend » reste, il est vrai.
  - Une pastille pour une session finie ou arrêtée : elle mentirait dans l'autre sens.
  - Plus de sollicitations pour Gabriel (`docs/vision.md`).

## Aujourd'hui

- Le domaine (`internal/domain/board/contradictions.go`) range chaque ligne de session non `done`
  qui cite la carte (`l.Item == it.ID`), autre que l'assignée et dont la session n'est pas finie :
  rôle `reviewer` → `ReviewedBy`, « relue par <nom> » (commenté « n'est pas une contradiction »),
  sinon `WorkedBy`, « travaillée par <nom> ».
- La page (`internal/adapters/httpui/page/app.js`, `itemCard`) met `ReviewedBy` dans une ligne
  `k-reviewed` sans pastille et les autres dans la ligne d'alerte. Le pied (`k-foot`) montre
  l'assignée et sa pastille (`assigneeCard`, `stateOf`), puis « depuis » et les PR.
- L'état d'une pastille se calcule dans la page (`stateOf`), qui combine `claude agents` et la
  ligne du tableau.

## Approches

1. **Dans la page seulement** (retenue). La page trouve, parmi les sessions en cours
   (`joined.live`, qui écarte déjà les finies et les arrêtées), les lignes qui citent la carte
   avec le rôle `reviewer`, et met une pastille pour chacune dans le pied, après l'assignée. Le
   domaine cesse de produire
   `ReviewedBy`, qui n'était pas une contradiction mais servait à faire passer cette ligne à la
   page. Une seule place calcule l'état d'une pastille (`stateOf`), comme pour l'assignée.
2. **Le serveur calcule les emplacements de la carte** (assignée et autres, avec rôle et état) et
   la page les affiche. Écartée : il faudrait refaire `stateOf` en Go, deux calculs de l'état
   d'une même session qui finiraient par diverger.
3. **Des emplacements nommés sur la carte** (`item set --reviewer …`). Écartée : la ligne de
   session porte déjà la carte et le rôle ; un second endroit pour la même information
   contredirait le premier, et le chef aurait une commande de plus à tenir.

## Conception

- **Qui a une pastille** : l'assignée (inchangé), puis chaque ligne de session dont `item` est la
  carte, de rôle `reviewer`, qui n'est pas l'assignée (ni par le nom ni par `sessionId`), non
  `done`, et dont l'état calculé n'est ni « finie » ni « arrêtée ». Ce sont les règles d'exclusion
  de `ReviewedBy` aujourd'hui, appliquées par la page.
- **Ligne `done`, session encore active** : la pastille disparaît, comme aujourd'hui (le domaine
  écarte toute ligne `done`). Le chef pose `done` à la réception du rapport, parfois pendant que
  le relecteur tourne encore ; sa relecture est finie pour la carte. `joined.live` ne suffit pas
  ici : `stateOf` rend « travaille » pour un processus `busy` même si sa ligne est `done`, d'où un
  test explicite sur `c.line.state !== "done"`.
- **Ce qu'elle montre** : le rôle en clair (`reviewer` → « relecture »), le nom de la session, sa
  pastille d'état. Dans l'ordre : l'assignée, puis les relecteurs par nom.
- **Où** : dans le pied de carte, dans le même `k-who` que l'assignée ou un `k-who` voisin ; le
  pied passe à la ligne en colonne étroite (il le fait déjà). Les pastilles de relecteurs
  s'affichent aussi sur une carte sans assignée (`limit.go` compte alors le relecteur pour
  lui-même) : le pied ne les conditionne pas à `it.assignee`, contrairement à celle de
  l'assignée.
- **Redessin** : le kanban ne se reconstruit que si sa clé change (`backlogKey`, dans
  `renderBacklog`). Elle contient aujourd'hui l'assignée de chaque carte et ses contradictions,
  qui portaient `ReviewedBy` ; sans lui, un relecteur qui apparaît, disparaît ou change d'état
  sans que l'assignée bouge laisserait une pastille périmée. La clé reçoit donc, par carte,
  `[nom, rôle, état]` de chacun de ses relecteurs.
- **Quelles cartes** : toute carte qui n'est pas écartée, quel que soit son état ; un
  relecteur peut passer sur une carte en conception (relecture d'un document) ou en construction
  (une PR intermédiaire), comme `ReviewedBy` aujourd'hui.
- **La phrase de la carte** (`k-now`) : inchangée, celle de l'assignée quand la carte n'a pas de
  dernier état. La ligne du relecteur est tenue par le chef ; sa phrase reste dans la barre
  latérale.
- **Domaine** : `ReviewedBy` disparaît de `Contradictions` et de ses tests ; la ligne `reviewer`
  qui cite la carte n'y produit plus rien : la branche `l.Role == RoleReviewer` reste et garde son
  `continue`, pour que le relecteur ne tombe pas dans `WorkedBy`, qui reste pour les autres rôles.
- **Relecteur en sous-agent** (relecture d'un document par le chef) : il n'a pas de `sessionId`.
  Si le chef lui tient une ligne (`session set review-<n> --role reviewer --item <carte>`, ce que
  demande `chef.md`), sa pastille suit l'état de la ligne ; sans ligne, pas de pastille, comme
  aujourd'hui pas de « relue par ».

## Laissé à l'implémenteur

- Le libellé exact d'un rôle inconnu (le texte du rôle tel quel, a priori).
- Le détail du CSS du pied quand trois éléments ou plus s'y suivent.
- Les tests : un test de page (`page_test.mjs`) qui remplace celui de `k-reviewed` (assignée en
  `hold` et relecteur en `run` : deux pastilles, « attend » et « travaille ») et les cas
  d'exclusion (ligne `done`, session arrêtée, relecteur qui est l'assignée) ; le redessin (seul
  l'état du relecteur change, l'assignée non : la pastille suit) ; la carte sans assignée (la
  pastille du relecteur s'affiche) ; les cas
  `ReviewedBy` du domaine deviennent « aucune contradiction ».
- Retirer la classe `.k-reviewed` (`index.html`), qui n'a plus d'usage.
- Une entrée de `CHANGELOG.md`.

## Recouvrements

- `chef.md` (dotfiles, `~/.claude/agents/chef.md`, description de `session set --item`) parle de
  « relue par » et de « while it is in `review` » ; c'est déjà inexact (le domaine ne regarde pas
  l'état de la carte). À mettre à jour par une PR dotfiles avec l'implémentation : une pastille
  par relecteur, quel que soit l'état de la carte.

- `reveil-chef` (réveil du chef sur les changements de session) : pas de recouvrement de code.
  Les deux dépendent de ce que le chef tient la ligne du relecteur à jour (`run`, puis `done` à la
  réception du rapport).
