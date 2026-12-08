# Relève du chef déclenchée par la taille du contexte : conception

Carte : `chef-passation-du-chef-declenchee-par-la-taille-du-contexte`. Session : `releve-contexte`.
Suite de la relève automatique (`docs/plans/2026-12-07-passation-chef-design.md`, approche A).

## Pourquoi

Mots de Gabriel : « actuellement la relève automatique ne regarde que l'âge. il faudrait aussi un
second déclencheur sur la taille du contexte comme le hook le signale aux sessions. conditions de
calme identiques. »

Ce que disent les transcripts des chefs des 07 et 08/12 (`~/.claude/projects/…chef-board/*.jsonl`) :

| Chef | Départ (Paris) | 250k atteints | Compaction auto | Relève |
|---|---|---|---|---|
| `0ea02119` | 08/12 8h44 | 9h47 (+1 h) | 11h01, à 369k ; première requête suivante à 67k | 18h08 |
| `f4f7204c` | 08/12 18h08 | 20h35 (+2 h 30) | aucune : 347k à 21h20 | 21h20 |
| `5bb29648` | 07/12 8h56 | 12h06 (+3 h 10) | aucune : relevé à 257k | 12h08 |
| `425f1133` | 07/12 12h08 | 13h52 (+1 h 45) | aucune : relevé à 303k | 15h04 |

- La règle des 8 h ne joue presque jamais : le contexte du chef passe 250k une à trois heures après
  son départ, et la compaction automatique est tombée à 369k pour le seul chef compacté
  (`0ea02119`) ; les autres sessions compactées en décembre l'ont été entre 367k et 371k. Une
  compaction efface le détail que le chef tient en tête ; c'est ce que la
  relève doit éviter.
- Le hook `session-age.py` (dotfiles) alerte bien le chef à 250k (« context at 252k tokens »), une
  seule fois, quand un message arrive, y compris d'un pair (chez `0ea02119`, l'alerte est arrivée
  avec un rapport de sous-agent, `origin.kind == "peer"`, aucun message de Gabriel depuis 45 min).
  Le chef ne s'en sert pas : sa règle ne
  regarde que l'âge, et le texte du hook lui dit de proposer une relève à Gabriel, ce que la relève
  automatique remplace.
- Avec un calme fixe de 30 min, la course est perdue quand Gabriel écrit souvent : `f4f7204c` a
  passé 250k à 20h35, Gabriel lui écrivait à moins de 25 min d'écart, il était à 347k à 21h20,
  à 20k de la compaction.
- Après une compaction, la requête suivante repart vers 70k (67k chez `0ea02119` ; le résumé seul fait 17k) : un déclencheur sur la seule taille se
  désarme pour des heures (6 h le 08/12).

## Décisions de Gabriel

> [!IMPORTANT]
> 08/12, point `releve-contexte-course-compaction` : « je dirais B, ou bien une variante dans
> laquelle la fenêtre de calme réduit petit à petit à partir de 250k ». B : un plafond au-delà
> duquel la relève part sans attendre le calme.

> [!IMPORTANT]
> 08/12, point `releve-contexte-approche` : « comment chef-board peut savoir la taille du
> contexte ? si on a un moyen fiable ok pour 1 ». Approche 1 : chef-board fait le calcul. Le moyen
> est montré fiable plus bas (Mesure du contexte).

> [!IMPORTANT]
> 08/12, point `releve-contexte-conception` : Gabriel valide la conception avec les six choix
> faits sans lui (dernière section) : « je valide ». L'implémentation est décidée par le chef.

## Buts

- Une relève due quand le contexte du chef dépasse un seuil (250k), en plus de l'âge (8 h).
- Le calme exigé baisse à mesure que le contexte grossit, jusqu'à zéro avant la compaction : la
  relève passe avant elle même quand Gabriel écrit souvent.
- Une compaction survenue malgré tout rend la relève due.
- Le calcul (âge, contexte, compaction, calme exigé, calme constaté) est fait par du code testé,
  pas par le chef dans son prompt ; le chef lit un verdict.
- On voit pourquoi la relève est due ou pas : le verdict dit ses motifs et ses chiffres.

## Non-buts

- Le serveur ne déclenche pas la relève lui-même : c'est toujours le chef qui écrit la passation
  puis `chef handover ready`, à la fin d'un tour (décision du 07/12, « Écartée : le serveur décide
  seul du moment »).
- Ne change rien au hook `session-age.py` ni à ses seuils pour les autres sessions.
- Ne change pas la relève elle-même (runner, `handover ready`, page) ni les déclencheurs par
  Gabriel (bouton, demande dans le chat), qui passent toujours outre le calme.
- Pas de déclencheur sur le nombre de compactions ni sur l'âge en jours pour le chef.

## Anti-buts

- Une relève qui part pendant que Gabriel attend une réponse : même à calme exigé nul, la relève ne
  part qu'en fin de tour, sans geste, réponse ni message en attente.
- Une boucle de relèves : un chef neuf part vers 55k ; un seuil ou une règle qui le rendrait dû dès
  son départ serait un échec. Le garde-fou du runner (`DefaultHandoverCooldown`) reste.
- Un chiffre faux qui déclenche à tort : sur une lecture illisible du transcript, le verdict dit
  « inconnu » pour le contexte et ne rend pas la relève due par ce motif.

## Approches considérées

1. **chef-board calcule (retenue).** Une commande lit le transcript du chef (le serveur le lit
   déjà pour savoir s'il est au repos) et la base, et rend un verdict. `chef.md` dit seulement
   « à chaque fin de tour, si due, relève ». Pour : testé en Go, prompt plus court, le chef ne
   relit pas son transcript à chaque tour. Contre : du code à écrire et à maintenir.
2. **Le chef calcule dans son prompt** (`chef.md` seul) : il relit l'usage de son dernier message
   comme il relit déjà l'heure du dernier message de Gabriel. Pour : aucun code. Contre : de
   l'arithmétique dans le prompt à chaque tour, non testée, et un `chef.md` qui grossit.
3. **Écartée : le hook `session-age.py`.** Il n'alerte qu'une fois, seulement quand un message
   arrive, et ne sait rien du calme ni de la base.

Pour le calme, Gabriel hésitait entre B (un plafond) et une fenêtre dégressive ; la dégressive est
retenue (choix de la session, à revoir si Gabriel préfère B) : elle contient B (calme nul au plafond)
sans saut brusque de 30 min à zéro.

## Mesure du contexte

La taille du contexte d'une session est celle de la dernière requête envoyée au modèle, lue dans le
transcript : sur la dernière ligne `"type":"assistant"` de la session principale (pas
`isSidechain`) dont l'usage n'est pas nul,
`input_tokens + cache_read_input_tokens + cache_creation_input_tokens`. Les messages synthétiques
(erreurs, interruptions) ont un usage nul et sont sautés. C'est le calcul du hook `session-age.py`,
plus le filtre `isSidechain`.

Vérifié sur les 12 compactions automatiques des transcripts de la machine (`compactMetadata.
preTokens`, le compte de Claude Code lui-même au moment de compacter) :

| Session | Transcript | Claude Code | Écart |
|---|---|---|---|
| `df586037` | 573 611 | 573 964 | 0,1 % |
| `92c08bbf` | 267 591 | 267 899 | 0,1 % |
| `92c08bbf` | 352 056 | 352 422 | 0,1 % |
| `f2b7275d` | 668 863 | 669 383 | 0,1 % |
| `e037cf49` | 912 763 | 913 588 | 0,1 % |
| `e037cf49` | 265 601 | 267 228 | 0,6 % |
| `e037cf49` | 593 071 | 593 341 | 0,0 % |
| `0ea02119` | 366 833 | 369 049 | 0,6 % |
| `f68320ec` | 366 641 | 367 579 | 0,3 % |
| `54734029` | 366 951 | 370 664 | 1,0 % |
| `f69ccf37` | 366 620 | 367 597 | 0,3 % |
| `f69ccf37` | 368 138 | 368 886 | 0,2 % |

L'écart, toujours par défaut et d'au plus 1 %, est la dernière réponse et les résultats d'outils
pas encore renvoyés au modèle.

Le point de compaction n'est pas une propriété du modèle : les 12 compactions sont toutes
`claude-opus-5-5`, à 267k, 352k, 367-371k ou 573-913k. Celles de décembre (5, dans 4 sessions dont
un chef) tombent toutes entre 367k et 371k ; les autres, d'octobre et novembre, ont une cause
inconnue (fenêtre de 1M, version de Claude Code, réglage). Le point du chef n'est mesuré qu'une
fois (`0ea02119`, 369k). Ni le transcript ni `claude agents` ne disent la fenêtre ou le seuil de
compaction d'une session lancée par `claude --bg --agent chef` (aucun champ de ce genre dans les
transcripts du chef ; la ligne d'état en reçoit un, mais seulement pour une session affichée dans
un terminal) : le plafond ne peut pas en être lu, d'où un plafond réglable et le motif
`compaction` comme filet.

Une ligne `"subtype":"compact_boundary"` compte une compaction ; après elle, la taille repart de la
première requête suivante.

## Le verdict

### Règle

La relève est **due** si l'un de ces motifs tient :

- `age` : le chef a plus de 8 h ;
- `context` : son contexte atteint 250k ;
- `compaction` : son transcript compte au moins une compaction **automatique**
  (`compactMetadata.trigger == "auto"`) datée d'après son départ. Une `/compact` lancée à la main
  n'en est pas une (choix de la session : c'est un geste voulu, pas une course perdue), ni une ligne
  recopiée d'un transcript antérieur.

Le **calme exigé** est le plus petit des calmes exigés par les motifs présents :

| Motif | Calme exigé |
|---|---|
| `age` | 30 min |
| `context` | 30 min à 250k, puis linéaire jusqu'à 0 à 340k (15 min à 295k) |
| `compaction` | 0 (choix de la session : le mal est fait, chaque tour de plus se fait avec un chef qui a perdu du détail) |

Le **calme constaté** est le temps écoulé depuis le dernier message de Gabriel au chef : la ligne
`"type":"user"` de son transcript la plus récente avec `origin.kind == "human"` ; sans elle,
depuis le départ du chef (règle actuelle de `chef.md`, inchangée).

La relève **peut partir** si elle est due, que le calme constaté atteint le calme exigé, que la
pause n'est pas `full`, qu'aucune relève `failed` n'a ce chef pour `oldId`, et qu'aucune relève
n'est ouverte (`requested`, `ready`, `stopping`, `launching` : un clic « Nouveau chef » pendant que
la relève est due ne doit pas ouvrir une seconde voie vers `handover ready`). Ce sont trois
conditions actuelles de `chef.md`, que la base tient. Reste au chef la seule condition qu'il est seul à
connaître : aucun geste, réponse ou message en attente quand il finit son tour.

### Réglages

Seuils par défaut dans le domaine, réglables par l'opérateur (choix de la session ; la forme est
laissée au constructeur : options de `chef-board`, variables d'environnement ou réglages en base) :

| Réglage | Défaut | Raison |
|---|---|---|
| âge | 8 h | règle actuelle |
| calme de base | 30 min | règle actuelle |
| seuil de contexte | 250 000 | seuil du hook, choisi par Gabriel |
| plafond de contexte (calme nul) | 340 000 | ~29k sous la seule compaction mesurée du chef (369k) |

Un plafond inférieur ou égal au seuil est refusé au démarrage. Si le seuil de compaction du chef
change, le plafond doit suivre : le verdict donne la taille, la page aussi (plus bas), ce qui rend
un plafond mal réglé visible ; une compaction survenue avant lui rend de toute façon la relève due
(motif `compaction`).

### Commande

`chef-board chef handover due [--json]` (nom proposé, laissé au constructeur). Elle lit
`chefSessionId` dans la base, trouve le transcript du chef sous `$HOME/.claude/projects` (comme
`chef-board tokens`), et rend par exemple :

```json
{
  "due": true,
  "canGo": false,
  "reasons": ["context"],
  "ageMinutes": 152,
  "contextTokens": 281000,
  "compactions": 0,
  "quietNeededMinutes": 19,
  "quietMinutes": 7,
  "lastHumanAt": "2026-12-08T19:40:34Z",
  "blockedBy": []
}
```

`blockedBy` dit ce qui retient une relève due (`quiet`, `pause-full`, `failed-handover`,
`open-handover`). En texte : une ligne, par exemple « relève due (contexte 281k) : calme 7 min sur
19 exigées ».

Cas limites de la lecture :

- transcript introuvable, illisible, ou lu en partie (erreur de lecture, ligne au-delà de la limite
  du lecteur) : erreur, sortie 1. Une lecture partielle ne rend pas un verdict partiel : la taille,
  les compactions et le dernier message humain viennent du même parcours ;
- dernière ligne tronquée (écriture en cours) : ignorée, comme toute ligne qui ne se décode pas ;
- aucune ligne d'usage non nul (chef qui vient de partir) : `contextTokens` vaut `null` et le
  motif `context` ne joue pas ; les autres motifs jouent normalement. C'est le seul cas où la
  taille est `null`.

L'âge vient du départ de la session : `startedAt` de `claude agents --json` (règle actuelle). La
première ligne du transcript n'est pas une source sûre : des transcripts de chefs commencent par
des lignes recopiées (`5bb29648` et `7a0d8804` partagent leur premier horodatage). Pour la même
raison, seules les lignes datées d'après `startedAt` comptent (compactions, dernier message
humain).

**Quel chef est jugé** (choix de la session) : la commande juge `chefSessionId` de la base, et
refuse (sortie 1, « le chef de la base n'est pas le chef vivant ») quand cet id n'est pas une
session `chef` vivante. Vivante a le sens du tableau : la ligne de `claude agents --json --all`
dont l'id commence par `chefSessionId`, nommée `chef`, et `Live()` (`internal/domain/sessions`,
comme `board.Join`, `internal/domain/board/join.go`). Pendant une relève, deux lignes `chef` coexistent : seule compte celle de
`chefSessionId`. La commande ne sait pas qui l'appelle ; elle juge le chef de la base, quel que
soit l'appelant. Sans ce garde-fou, un chef neuf qui n'a pas
encore mis son id à jour lirait le transcript de l'ancien, à 340k : relève due sans calme, d'où
une boucle que le délai du runner ralentit sans l'empêcher. Le nouveau chef met déjà son id à jour
à son démarrage (`chef set --session-id`) ; `chef.md` le dit explicitement (plus bas).

**Sur une erreur de la commande**, le chef revient à la règle actuelle (8 h, 30 min de calme et
les autres conditions, qu'il calcule lui-même) et le signale dans son mot, une fois par erreur
distincte et non à chaque tour : un chef qui ne se relèverait plus sans le savoir est pire qu'une
relève tardive.

### Où vit le code

Selon `CLAUDE.md` :

- `internal/domain/board` (ou un paquet voisin) : la règle pure, de (âge, contexte, compactions,
  dernier message humain, pause, relève échouée, réglages, maintenant) au verdict. Toute la logique
  testable est là, en tests de table.
- `internal/adapters/transcripts` : une lecture qui rend (taille du contexte, compactions, dernier
  message humain) d'une session, sur le modèle de `Rest` et de `readUsage`. Le calcul de taille
  peut partager le décodage d'usage de `tokens.go`.
- `internal/adapters/cli` et `cmd/chef-board` : la commande et son câblage. C'est un câblage
  nouveau : `cmd/chef-board` ne branche aujourd'hui que la base (`sqlitestore`) et, pour `tokens`
  seulement, les transcripts ; `due` a besoin de la base, des transcripts et de `claudecli`
  (`claude agents`). Dans `handoverCommand`, tout verbe autre que `ready` est traité comme
  `status` : le nouveau verbe y prend son propre cas.

### La page (choix de la session)

Le bloc « Chef » du tiroir de droite montre déjà l'âge du chef ; il montre aussi la taille de son
contexte, et « relève due » avec son motif quand elle l'est. Le serveur lit déjà le transcript du
chef pour son repos. C'est l'observabilité de la règle : un plafond mal réglé se voit. Peut être une
PR à part, après la commande.

## `chef.md` (dotfiles)

La section « Handing over » de `~/.local/share/chezmoi/dot_claude/agents/chef.md` change :

- « A handover is due when you are more than 8 hours old » devient : due quand
  `chef-board chef handover due --json` le dit (`due`), ou quand Gabriel la demande (inchangé).
- La voie nominale devient : à chaque fin de tour, si `canGo` est vrai et qu'aucun geste, réponse
  ou message n'attend, la relève part (étapes 1 à 4 inchangées). La liste actuelle des conditions
  du moment calme reste dans `chef.md`, comme repli sur erreur de la commande (ci-dessous).
- La ligne « A handover to a fresh chef is made once you are more than 8 hours old » (section
  Context) renvoie à la nouvelle règle.
- Au démarrage, le chef met son id à jour (`chef-board chef set --session-id <son id court>`)
  avant tout `handover due`, pas seulement lors de la migration.
- Sur une erreur de `handover due`, retour à la règle actuelle des 8 h et à sa liste de
  conditions, signalé dans le mot une fois par erreur distincte.
- Une ligne : l'alerte du hook de session lourde (« This session has … ») est couverte par cette
  règle ; le chef ne propose pas de relève à Gabriel.

Une autre session (`sans-import`, carte `dotfiles-chef-sans-import`) édite `chef.md` en parallèle :
la modification de `chef.md` part après la fusion de son travail, rebasée dessus. Elle n'est utile
qu'une fois la commande livrée et déployée ; avant, le chef garde la règle d'âge.

## Laissé au constructeur

- Le nom et la forme exacte de la commande et de sa sortie.
- La forme des réglages.
- Le découpage en PR (commande, page, `chef.md`), dans cet ordre.
- La lecture du transcript : entière ou avec un cache. Les transcripts des chefs mesurent 3 à
  8 Mo ; la taille est en queue, mais les compactions, et le dernier message humain quand il est
  ancien, demandent le fichier entier, que `Rest` ne lit pas (il ne lit que la queue). Lu à chaque
  fin de tour.

## Choix faits sans Gabriel

À vérifier à la lecture ; chacun se change sans toucher au reste :

1. La fenêtre de calme dégressive plutôt que B (plafond franc) : Gabriel proposait l'une ou l'autre.
2. Le plafond de calme nul à 340k (~29k sous la compaction observée, 369k).
3. Un calme exigé nul après une compaction automatique.
4. Seules les compactions automatiques comptent, pas une `/compact` lancée à la main.
5. La commande refuse de juger un chef qui n'est pas le `chef` vivant ; sur son erreur, le chef
   revient à la règle des 8 h et le signale.
6. La taille du contexte et l'état de la relève affichés dans le bloc « Chef » de la page.
