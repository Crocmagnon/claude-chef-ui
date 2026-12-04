# claude-chef-ui

Petit serveur web local qui liste les sessions Claude Code (`claude agents --json --all`) et
affiche leur transcript en direct, ainsi que le tableau de bord de la session chef (base SQLite
locale écrite par `chef-board`). Il n'écoute que sur un socket Unix (mode `0600`) ; un reverse
proxy (Caddy) porte TLS et authentification.

## Construire et lancer

```sh
go build -o claude-chef-ui ./cmd/claude-chef-ui
./claude-chef-ui -socket "$XDG_RUNTIME_DIR/claude-chef-ui/ui.sock"
```

## Tableau du chef

Le serveur lit aussi le tableau du chef dans une base SQLite, sans jamais la créer ni la migrer
(c'est le rôle de `chef-board`). Chemin : option `-db`, sinon `CHEF_BOARD_DB`, sinon
`${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/board.db`. Une base absente ou illisible ne
l'empêche pas de démarrer : il la rouvre dès qu'elle devient lisible.

- `GET /api/board` : le tableau en JSON (points ouverts, sessions, ressources, plus tard, notes,
  faits, consignes, projets, `chef`, `readAt`) ; 502 avec `{"error": …}` si la base est illisible.
- `GET /api/board/stream` : SSE, `event: board` (le tableau entier) ou `event: error` à
  l'ouverture puis à chaque changement (base sondée chaque seconde), `: ping` toutes les 15 s.
- Purge au démarrage puis toutes les heures : points fermés et faits de plus de 30 jours (les
  projets ne se purgent pas).

La police Inter (SIL OFL 1.1, licence servie sous `/fonts/LICENSE.txt`) est embarquée et servie
sous `/fonts/inter.woff2`.

## Le tableau du chef : `chef-board`

`chef-board` écrit et lit le tableau de bord de la session chef, rangé dans une base SQLite
locale : `${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/board.db` (dossier `0700`, fichier
`0600`), ou le chemin de `CHEF_BOARD_DB`, ou celui de l'option `-db` (placée avant la commande,
elle l'emporte). Seul `chef-board` crée et migre la base.

```sh
go install ./cmd/chef-board
chef-board point open w-sujet --as w --kind question --title "Une ligne" --context "Quelques lignes"
chef-board point close w-sujet --as w --outcome "Ce qui a été répondu"
chef-board session set w --state run --label "travaille" --now "Une phrase"
chef-board project set vue-web --title "Vue web" --phase "Phase 2" --progress 3/7 --next "2.10b"
chef-board list points --open --json
```

Une commande par objet (`chef-board -h` les liste toutes) : `point open|close|priority|edit`,
`session set|rm`, `resource set|rm`, `later add|edit|rm`, `note set|rm`, `done add`,
`rule set|rm`, `project set|rm`, `friction add|rm|import`, `chef set`, puis `list <collection>
[--open] [--today] [--json]`, `get <collection> <id> [--json]` et `import <export.json>`
(`import -` lit l'export sur l'entrée standard). Les collections : `points`, `sessions`,
`resources`, `later`, `notes`, `done`, `rules`, `projects`, `frictions`, `chef`.

- Les options non données ne changent rien (fusion) ; les dates sont posées par la CLI.
- Un texte libre donné `-` (`--context -`, `--text -`…) se lit sur l'entrée standard, un seul par
  commande ; les identifiants, valeurs fermées et dates ne le peuvent pas.
- Seul l'auteur d'un point, ou `--as chef`, le corrige ou le ferme ; `--session <nom>` ouvre un
  point pour une autre session, seulement avec `--as chef`.
- `done add --at` prend une date RFC 3339 ou `AAAA-MM-JJ` (midi, heure de Paris) ; `list done
  --today` ne garde que le jour de Paris en cours.
- `project set` crée (avec `--title`) ou fusionne un projet en cours : `--repo`, `--phase` et
  `--next` (une ligne), `--progress <fait>/<total>` (les deux ensemble, `0 ≤ fait ≤ total` ;
  `--progress 0/0` efface l'avancement), `--done-text` (ce qui est fait) et `--left` (ce qu'il
  reste). Dans le JSON, l'avancement est `progressDone` et `progressTotal`.
- `friction add <id> --as <session> --text …` note une friction (une ligne), datée de maintenant
  ou de `--at` (comme `done add`) ; `friction rm <id>` la retire. Une friction ne se purge jamais ;
  `list frictions` les donne de la plus récente à la plus ancienne.
- `friction import <FRICTIONS.md | -> --as <auteur>` verse, une seule fois (la collection
  `frictions` doit être vide), un fichier dont chaque ligne est `- AAAA-MM-JJ : texte` ou
  `- AAAA-MM-JJ (précision) : texte` ; titres `# …` et lignes vides ignorés. La précision reste en
  tête du texte, la date vaut midi à Paris, l'identifiant est `fm-<jour>-<rang dans le jour>`.
  Une autre ligne fait tout refuser, avec son numéro.
- La sortie texte donne une ligne par entrée, dates en heure de Paris ; la sortie JSON garde les
  noms de champs du tableau (`createdAt`, `sessionId`…), dates en RFC 3339 UTC, champs vides omis.
- Toute erreur sort en code 1 avec un message qui dit quoi corriger.

`import` verse une seule fois, dans une base vide, l'export de l'ancienne page artifact
(`{"<collection>": [{"id", "data"}…]}`). Il imprime le compte par collection, les champs non
versés, les titres tirés de la première ligne du texte, et les entrées invalides : s'il y en a
une, rien n'est écrit.

## Développement

`mise run lint` et `mise run test`. Le plan en cours :
[docs/plans/2026-12-04-phase2-bascule.md](docs/plans/2026-12-04-phase2-bascule.md) (phase 1 :
[docs/plans/2026-12-04-web-view-phase1.md](docs/plans/2026-12-04-web-view-phase1.md)).
