# claude-chef-ui

Petit serveur web local qui liste les sessions Claude Code (`claude agents --json --all`) et
affiche leur transcript en direct, ainsi que le tableau de bord de la session chef (base SQLite
locale écrite par `chef-board`). Un seul binaire : il écoute sur un port TCP, sert en HTTPS avec un
certificat auto-signé et vérifie lui-même un mot de passe (basic auth).

Installer l'ensemble (binaires, base, accès, dotfiles, board, Herdr), sur une machine neuve ou
une machine qui a déjà un chef : [docs/install.md](docs/install.md).

## Construire et lancer

```sh
go build -o claude-chef-ui ./cmd/claude-chef-ui
CLAUDE_CHEF_UI_HASH='$2a$14$…' ./claude-chef-ui            # https://localhost:8743
CLAUDE_CHEF_UI_HASH='$2a$14$…' ./claude-chef-ui -listen 192.168.1.5:8743
```

- `-listen` : adresse TCP (défaut `127.0.0.1:8743` ; au bureau, l'adresse du port NATé).
  Répétable : une écoute TLS par adresse, avec le même certificat (au bureau, l'adresse NATée et
  `127.0.0.1:21761` pour le tunnel SSH).
- Connexion par Authelia (OpenID Connect), en client public (PKCE, sans secret) :
  `-oidc-issuer https://auth.example` (vide : mot de passe seul), `-oidc-client-id <client>` et
  `-oidc-users <nom,nom>` (le `preferred_username` admis) vont ensemble, et refusent `-socket`. La
  `redirect_uri` à déclarer chez Authelia est `https://<hôte et port d'accès>/auth/callback`, une
  par adresse d'accès (`https://localhost:8743/auth/callback`, le nom `ts.net`, …). La session
  dure 30 jours glissants (90 au plus) ; la clé qui la signe est dans
  `${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/session-signing.key` (0600, créée au premier
  démarrage ; la supprimer et redémarrer coupe toutes les sessions). Authelia injoignable n'empêche
  pas de démarrer : la découverte est retentée au plus une fois par minute.
- `-terminal` (désactivé par défaut) : ouvre le terminal d'une session (`claude attach`, session
  vivante d'arrière-plan) par un WebSocket, `GET /api/sessions/<id>/terminal`. Refusé avec
  `-socket`. Une session `oidc` n'y accède qu'avec une authentification Authelia de moins de
  `-terminal-auth-max-age` (défaut 12 h) et un `amr` contenant `mfa` ; le terminal ouvert est
  coupé à l'expiration. `-terminal-max` (défaut 4) borne les terminaux ouverts. Le lien de secours
  par mot de passe (`/auth/basic`, depuis la machine) n'est pas soumis au verrou.
- Lien de secours **`/auth/basic`** (`https://localhost:8743/auth/basic`) : avec OIDC, le mot de
  passe seul n'ouvre une session que depuis la machine du serveur (adresse de bouclage, hôte
  `localhost`, sans `X-Forwarded-For` ni `Tailscale-User-*`), donc aussi par un tunnel SSH. Par le
  tailnet ou le bureau, seule la voie Authelia est ouverte : Authelia en panne, il ne reste que
  la machine même ou un tunnel.
- `CLAUDE_CHEF_UI_HASH` : hash bcrypt du mot de passe, obligatoire (le serveur refuse de démarrer
  sans). L'utilisateur est `gabriel`. Un hash, mot de passe demandé au clavier (jamais sur la ligne de commande) :
  `htpasswd -nBC 14 x` ou `caddy hash-password` (la partie après `x:` pour `htpasswd`). Le serveur
  refuse un hash de coût inférieur à 10 ou qui n'est pas un bcrypt complet de 60 caractères.
- `-max-auth-failures` : mots de passe refusés par minute (global, défaut 10) avant de répondre
  429 avec `Retry-After`. Une requête sans en-tête `Authorization` ne compte pas ; le couple déjà
  accepté passe même pendant un blocage (une page déjà ouverte continue). Le cache porte sur le couple
  utilisateur et mot de passe, pas sur l'appareil, et il est vide au démarrage : tant qu'aucun couple
  n'a été accepté, quiconque atteint le port peut bloquer la première connexion pendant une minute.
  C'est le prix d'une limite globale (derrière `tailscale serve`, tout arrive de 127.0.0.1).
  Le compteur est en mémoire : pour lever un blocage à la main, `systemctl --user restart
  claude-chef-ui`, puis se connecter tout de suite (un attaquant qui continue rebloque dans la
  minute).
- Certificat : créé au premier démarrage dans `${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/tls/`
  (`cert.pem`, `key.pem`, dossier `0700`), noms `localhost`, `127.0.0.1`, `::1`, le nom de la
  machine, l'hôte de `-listen` et chaque `-tls-name <nom ou IP>` (répétable : le nom par lequel
  on atteint le serveur quand `-listen` ne le donne pas, par exemple `-tls-name sdev.g4b.ovh` pour
  un port NATé écouté en `0.0.0.0`) ; ASCII seulement, pas de joker. Changer cette liste, même en la
  réduisant, refait le certificat. Réutilisé d'un démarrage à l'autre (l'exception acceptée dans le
  navigateur tient), refait s'il manque, si les noms changent ou à 30 jours de l'expiration
  (825 jours de validité) ; le navigateur demande alors une nouvelle exception.
- Journal d'accès sur la sortie d'erreur : une ligne par requête (méthode, chemin, statut, durée,
  adresse, hôte), une ligne « flux ouvert » à l'ouverture d'un flux SSE ou d'un WebSocket ; jamais
  l'en-tête `Authorization` ni le mot de passe.
- Depuis le tailnet : `tailscale serve --https=443 https+insecure://localhost:8743`. `serve`
  garde l'hôte `<machine>.<tailnet>.ts.net` de la requête, que le serveur accepte (il refuse
  seulement une `Origin` d'un autre hôte que `Host`).
- `-socket <chemin>` (déprécié, retiré à la version suivante) : socket Unix sans TLS ni mot de
  passe, derrière un proxy ; incompatible avec `-listen`.

## Tableau du chef

Le serveur lit aussi le tableau du chef dans une base SQLite, sans jamais la créer ni la migrer
(c'est le rôle de `chef-board`). Chemin : option `-db`, sinon `CHEF_BOARD_DB`, sinon
`${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/board.db`. Une base absente ou illisible ne
l'empêche pas de démarrer : il la rouvre dès qu'elle devient lisible.

- `GET /api/board` : le tableau en JSON (points ouverts, sessions, ressources, notes,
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
chef-board project set vue-web --title "Vue web" --phase "Finitions de la page tableau"
chef-board item add vue-web-favicon --project vue-web --title "Favicon" --as chef
chef-board list points --open --json
```

Une commande par objet (`chef-board -h` les liste toutes) : `point open|close|priority|edit`,
`session set|rm`, `resource set|rm`, `note set|rm`, `done add`,
`rule set|rm`, `project set|rm`, `friction add|rm|import`, `item add|set|move|pr add|rank|rm`, `chef set`, puis `list <collection>
[--open] [--today] [--json]`, `get <collection> <id> [--json]` et `import <export.json>`
(`import -` lit l'export sur l'entrée standard). Les collections : `points`, `sessions`,
`resources`, `notes`, `done`, `rules`, `projects`, `frictions`, `items`, `chef`.

- Les options non données ne changent rien (fusion) ; les dates sont posées par la CLI.
- Un texte libre donné `-` (`--context -`, `--text -`…) se lit sur l'entrée standard, un seul par
  commande ; les identifiants, valeurs fermées et dates ne le peuvent pas.
- Seul l'auteur d'un point, ou `--as chef`, le corrige ou le ferme ; `--session <nom>` ouvre un
  point pour une autre session, seulement avec `--as chef`.
- `done add --at` prend une date RFC 3339 ou `AAAA-MM-JJ` (midi, heure de Paris) ; `list done
  --today` ne garde que le jour de Paris en cours.
- `project set` crée (avec `--title`) ou fusionne un projet en cours : `--repo` et `--phase`
  (une ligne). Son avancement se calcule sur ses cartes (voir `item` plus bas) ; `project rm` le
  retire s'il n'a plus de carte. `project step …`, `--next`, `--progress`, `--done-text` et `--left`
  n'existent plus : la CLI renvoie à `chef-board item …`. `list projects` donne fait/total.
- `friction add <id> --as <session> --text …` note une friction (une ligne), datée de maintenant
  ou de `--at` (comme `done add`) ; `friction rm <id>` la retire. Une friction ne se purge jamais ;
  `list frictions` les donne de la plus récente à la plus ancienne.
- `friction import <FRICTIONS.md | -> --as <auteur>` verse, une seule fois (la collection
  `frictions` doit être vide), un fichier dont chaque ligne est `- AAAA-MM-JJ : texte` ou
  `- AAAA-MM-JJ (précision) : texte` ; titres `# …` et lignes vides ignorés. La précision reste en
  tête du texte, la date vaut midi à Paris, l'identifiant est `fm-<jour>-<rang dans le jour>`.
  Une autre ligne fait tout refuser, avec son numéro.
- Le backlog (`docs/plans/2026-12-05-backlog.md`) tient une carte par fonctionnalité d'un projet.
  `item add <id> --project <projet> --title … --as <session>` la crée à valider, en haut de la
  colonne (`--requested "<date et circonstance>"`, réservé à `--as chef`, pour une tâche que Gabriel a
  demandée explicitement dans le chat : la carte naît prête, la mention reste sur la carte et sur la
  page ; « Reprendre » la renvoie à valider) ; `item move <id> <état> --as <session> [--assignee <session>] [--note …]` la déplace
  selon la table des
  transitions du plan, qui dit qui a le droit de chacune (le chef lance, la session assignée passe
  de conception à implémentation puis relecture, le chef passe à tester) ; `item set` change titre,
  texte, ou assigné (chef seul) ; `item pr add <id> <url>` ajoute une PR ; `item rank <id> <rang>`
  place la carte dans sa colonne ; `item rm <id> --as chef` la retire. Valider une carte, la
  reprendre, la marquer vue et la renvoyer sont à Gabriel, depuis la page : la CLI refuse `--as gabriel`. À
  l'assignation, la carte copie le `--session-id` de la ligne de session de l'assigné (elle doit
  exister, avec son id). `session set <nom> --item <carte>` dit la carte que la session travaille.
  `list items [--project <projet>] [--state <état>]`. L'avancement d'un projet est ses cartes
  faites sur ses cartes (écartées exclues).
- La sortie texte donne une ligne par entrée, dates en heure de Paris ; la sortie JSON garde les
  noms de champs du tableau (`createdAt`, `sessionId`…), dates en RFC 3339 UTC, champs vides omis.
- Toute erreur sort en code 1 avec un message qui dit quoi corriger.

`import` verse une seule fois, dans une base vide, l'export de l'ancienne page artifact
(`{"<collection>": [{"id", "data"}…]}`). Il imprime le compte par collection, les champs non
versés, les titres tirés de la première ligne du texte, et les entrées invalides : s'il y en a
une, rien n'est écrit. La collection `items` (`{"id", "data": {"project", "title", "text", "state",
"rank", "assignee", "prs", "note", "createdAt", "stateAt", "updatedAt"}}`) fait exception : c'est le
chemin qui crée des cartes dans tous les états, et un export de cartes seules se verse dans une
base déjà remplie, dont les projets existent ; il refuse seulement un `id` de carte qui existe.

## Développement

`mise run lint` et `mise run test`. Le plan en cours :
[docs/plans/2026-12-04-phase2-bascule.md](docs/plans/2026-12-04-phase2-bascule.md) (phase 1 :
[docs/plans/2026-12-04-web-view-phase1.md](docs/plans/2026-12-04-web-view-phase1.md)).
