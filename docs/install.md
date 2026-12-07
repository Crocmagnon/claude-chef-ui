# Installer l'ensemble du chef

Ce document installe, sur une machine, tout ce qui fait tourner la session chef : la vue web
(`claude-chef-ui`), la CLI du tableau (`chef-board`) et sa base SQLite, l'agent `chef` et ses
règles (dotfiles), le dépôt du board et Herdr. Deux cas :

1. [une machine neuve](#cas-1--machine-neuve-le-laptop) : le laptop ;
2. [une machine qui a déjà un chef](#cas-2--machine-qui-a-déjà-un-chef-le-serveur-du-travail) :
   le serveur du travail, avec un ancien `BOARD.md` et un fichier de frictions à migrer.

Il décrit l'état du 06/12/2026 (binaires jusqu'à `v0.8.0`). Les commandes ont été essayées en lecture
seule sur le desktop perso ; ce qui n'a pas pu l'être est dit dans
[Ce qui n'a pas été vérifié](#ce-qui-na-pas-été-vérifié).

## Les pièces

| Pièce | Où elle vit | Qui l'installe | Machines |
|---|---|---|---|
| `claude-chef-ui` (serveur) et `chef-board` (CLI) | ce dépôt, deux binaires Go (`cmd/`) | `go install …@<version>` ; chezmoi le fait sur les desktops perso Arch | partout où tourne un chef |
| Base du tableau | `~/.local/state/claude-chef-ui/board.db` (dossier `0700`, fichier `0600`) | créée et migrée par `chef-board` seul | idem |
| Accès à la vue (TLS, mot de passe, port) | voir [Serveur et accès](#serveur-et-accès) | dotfiles (perso) ou à la main (travail) | idem |
| Agent `chef`, `~/.claude/roles/reviewer.md`, règles `~/.claude/rules/personal/`, hooks, `settings.json` (dont les règles du mode auto), fonction fish `chef` | dépôt [Crocmagnon/dotfiles](https://github.com/Crocmagnon/dotfiles) | chezmoi | toutes les machines (le profil `work` ajuste le contenu) |
| Dépôt du board | `chef-board/`, sans remote, un `BOARD.md` (`## Vue`, `## Passation`) | à la main | partout où tourne un chef |
| Herdr | outil mise (`herdr = "latest"`) et hook Claude Code posé par un script chezmoi | chezmoi + mise | toutes |
| Claude Code | installeur natif, `~/.local/bin/claude` | script chezmoi | toutes |

Ce que fait chezmoi **selon le profil** (`work`, `headless` dans `~/.config/chezmoi/chezmoi.toml`) :

- l'agent `chef`, `reviewer.md`, la fonction fish `chef`, les hooks, `settings.json` et Herdr
  arrivent sur **toutes** les machines ;
- le script `run_onchange_after_claude-chef-ui.sh.tmpl` (binaires, base, unité du serveur ; un script voisin, `…-tailscale`, active la publication sur le tailnet) et les
  fichiers systemd de la vue ne sont posés que sur les **desktops perso Arch**
  (`work` faux, `headless` faux, Arch). Il ne fait **rien** sur une machine `work` : au
  travail, la vue s'installe à la main (cas 2) ;
- dans `settings.json`, les règles du mode auto qui redéploient claude-chef-ui ou appliquent une
  PR dotfiles sont perso seulement ; celles qui laissent le chef arrêter ses sessions et fusionner
  une PR confiée d'avance valent partout.

## Détecter l'état de la machine

Avant tout, lance ce script (lecture seule : il ne crée, ne migre et ne modifie rien ; il
n'appelle pas `chef-board`, qui migrerait la base). Donne-lui le dossier du board s'il est connu,
sinon il regarde le dossier courant. Sous bash ou zsh :

```sh
sh detect.sh ~/Projects/github.com/Crocmagnon/chef-board
```

<details>
<summary>detect.sh</summary>

```sh
#!/bin/sh
# Détection en lecture seule : ne crée, ne migre et ne modifie rien.
# Usage : sh detect.sh [dossier-du-board]   (défaut : le dossier courant)
board_dir=${1:-.}
has() { command -v "$1" >/dev/null 2>&1; }
say() { printf '%-22s %s\n' "$1" "$2"; }

[ -r /etc/os-release ] && . /etc/os-release
say "système" "${ID:-?} ${VERSION_ID:-?} ($(uname -m))"
say "shell de connexion" "${SHELL:-?}"
say "chassis" "$(hostnamectl chassis 2>/dev/null || echo '?')"
cfg=$HOME/.config/chezmoi/chezmoi.toml
if [ -r "$cfg" ]; then
  say "chezmoi work/headless" "$(grep -E '^(work|headless) ' "$cfg" | tr -d ' ' | tr '\n' ' ')"
else
  say "chezmoi work/headless" "pas initialisé"
fi

for t in chezmoi git-crypt mise gh jq python3 uv sqlite3 claude herdr fish caddy tailscale chef-board claude-chef-ui; do
  if has "$t"; then say "outil $t" "$(command -v "$t")"; else say "outil $t" "absent"; fi
done

for b in chef-board claude-chef-ui; do
  if has "$b" && has go; then
    say "version $b" "$(go version -m "$(command -v "$b")" | awk '$1 == "mod" {print $3}')"
  fi
done

db=${CHEF_BOARD_DB:-${XDG_STATE_HOME:-$HOME/.local/state}/claude-chef-ui/board.db}
if [ -e "$db" ]; then
  say "base" "$db ($(stat -c '%a' "$db"))"
  if has sqlite3; then
    say "version du schéma" "$(sqlite3 -readonly "$db" 'SELECT version FROM schema_version' 2>&1)"
  else
    say "version du schéma" "sqlite3 absent : sera connue après l'étape de migration"
  fi
else
  say "base" "absente ($db)"
fi

if [ -r "$board_dir/BOARD.md" ]; then
  say "BOARD.md" "$board_dir/BOARD.md"
  grep -E '^## ' "$board_dir/BOARD.md" | sed 's/^/                       /'
  if grep -q '^## Page' "$board_dir/BOARD.md"; then
    say "format de BOARD.md" "ARTIFACT : section « Page » (cas B)"
  elif grep -qE '^## (En bref|Workers|Questions ouvertes|Engagements|Ressources exclusives|Rappels|Fait le)' "$board_dir/BOARD.md"; then
    say "format de BOARD.md" "ANCIEN : sections de contenu (cas A)"
  elif grep -q '^## Vue' "$board_dir/BOARD.md"; then
    say "format de BOARD.md" "NOUVEAU : Vue et Passation seulement"
  else
    say "format de BOARD.md" "inconnu : à lire à la main"
  fi
else
  say "BOARD.md" "absent de $board_dir"
fi
for f in FRICTIONS.md frictions.md; do
  [ -r "$board_dir/$f" ] && say "fichier de frictions" "$board_dir/$f ($(grep -c '^- ' "$board_dir/$f") lignes en liste)"
done
[ -d "$board_dir/.git" ] && say "dépôt du board" "git, $(git -C "$board_dir" remote | wc -l) remote(s)"

agent=$HOME/.claude/agents/chef.md
if [ -r "$agent" ]; then
  if grep -q 'chef-board' "$agent"; then say "agent chef" "version base SQLite (chef-board)"; else say "agent chef" "ANCIENNE version (sans chef-board)"; fi
else
  say "agent chef" "absent"
fi
for f in .claude/roles/reviewer.md .config/fish/functions/chef.fish .claude/hooks/herdr-agent-state.sh; do
  [ -e "$HOME/$f" ] && say "~/$f" "présent" || say "~/$f" "absent"
done

if has systemctl; then
  # claude-chef-ui-caddy : seulement pour reconnaître une machine encore en forme Caddy (v0.5.2 et avant).
  for u in claude-chef-ui claude-chef-ui-caddy claude-chef-ui-tailscale; do
    say "unité $u" "$(systemctl --user is-enabled "$u" 2>&1 | head -1) / $(systemctl --user is-active "$u" 2>&1 | head -1)"
  done
  say "linger" "$(loginctl show-user "$USER" -p Linger 2>&1)"
fi
```

</details>

Les versions des binaires ne s'affichent que si `go` est dans le `PATH` (au travail il vient de
mise : `mise exec go@1.27 -- sh detect.sh …`). Ce que dit sa sortie :

| Constat | Cas |
|---|---|
| Ni `chef-board`, ni base, ni `BOARD.md` | cas 1 (machine neuve) |
| `BOARD.md` ANCIEN, pas de base | cas 2, **A** (c'est celui du serveur du travail) |
| `BOARD.md` ARTIFACT (`## Page`), base vide | cas 2, **B** |
| Base présente, schéma inférieur à celui du binaire | cas 2, **C** |
| `BOARD.md` NOUVEAU et schéma à jour | rien à migrer : aller à [Vérifier](#vérifier) |

Le board n'a pas de chemin fixe : au travail, trouve-le avec
`find ~ -maxdepth 4 -name BOARD.md -not -path '*/node_modules/*' 2>/dev/null`, ou regarde d'où le
chef est lancé (`claude agents --json --all`, champ `cwd` de la ligne `chef`).

## Cas 1 : machine neuve (le laptop)

Le laptop est un Framework perso sous Arch (`work` faux, `headless` faux) : c'est le profil où
chezmoi installe tout.

1. **Le système, puis les dotfiles** : suis le README d'[arch-config](https://github.com/Crocmagnon/arch-config)
   (« Installer une machine » : archinstall, decman, Tailscale, puis `scripts/bootstrap-dotfiles.sh`).
   Ce script clone dotfiles, le déverrouille avec la clé git-crypt (Bitwarden, entrée
   « git-crypt dotfiles chezmoi base64 »), répond « travail non », lance `chezmoi apply`,
   `mise install` puis un second `chezmoi apply` pour les scripts qui attendaient un outil mise.
   Caddy, Tailscale, chezmoi, git-crypt et mise viennent de decman (arch-config) ; le script du
   chef ne teste que mise, et sort sans rien faire s'il manque. Caddy ne sert plus qu'à
   `claude-proxy` (étape 3).
2. **Ce que cet `apply` a posé pour le chef** (rien à faire, à vérifier plus bas) :
   `~/.claude/agents/chef.md`, `~/.claude/roles/reviewer.md`,
   `~/.claude/rules/personal/gabriel-workflow.md`, `~/.config/fish/functions/chef.fish`,
   `~/.claude/settings.json` (réglages et règles du mode auto), Herdr et son hook, `claude`
   (`~/.local/bin/claude`), les deux binaires dans `~/.local/bin`, la base (migrée par
   `chef-board list chef`), et les unités utilisateur `claude-chef-ui` et
   `claude-chef-ui-tailscale`, activées et démarrées.
   Le mot de passe de la vue : seul son hash bcrypt est dans le dépôt (secret git-crypt
   `.secrets/encrypted_claude_chef_ui_hash`, rendu dans `~/.config/claude-chef-ui/hash.env`) ;
   le mot de passe en clair n'y est pas, retrouve-le là où tu l'as rangé. Pour en changer :
   [Changer le mot de passe](#changer-le-mot-de-passe).
3. **Se connecter à Claude Code** : `claude`, puis `/login`. Sur ce profil, `settings.json` pointe
   `ANTHROPIC_BASE_URL` sur le proxy local `claude-proxy` (Caddy, port 13862, unité posée par
   chezmoi) : vérifie qu'il tourne (`systemctl --user is-active claude-proxy`).
4. **Créer le dépôt du board** (aucun remote : il ne contient que `BOARD.md`) :

   ```sh
   mkdir -p ~/Projects/github.com/Crocmagnon/chef-board
   cd ~/Projects/github.com/Crocmagnon/chef-board
   git init -b main
   ```

   Écris `BOARD.md` avec ce contenu (l'adresse est celle de la vue, voir
   [Serveur et accès](#serveur-et-accès)), puis `git add BOARD.md` et `git commit -m "Board"` :

   ```md
   # Board

   ## Vue

   - https://localhost:8743 (mot de passe)

   ## Passation

   Aucune.
   ```

5. **Lancer le chef** depuis ce dossier, sous fish : `chef`. La fonction lance
   `claude --agent chef -n chef "Reprends depuis BOARD.md, section Passation."`. Sur une base
   vide sans ancien `BOARD.md`, le chef crée `## Vue` s'il manque et lit un tableau vide (étape 4
   de son démarrage). La commande `chef-board` doit être dans le `PATH` du chef, sans quoi il
   s'arrête dès sa première étape.
6. **Consignes permanentes.** Le tableau neuf n'a ni `rules` ni `notes` : ce sont des données de
   la machine, que chezmoi ne porte pas. Les règles du mode auto de `settings.json` qui laissent
   le chef fusionner une PR « recopiée dans `rules` » ne valent que si la consigne y est : saisis
   celles que tu veux garder avec `chef-board rule set <id> --title … --text … --given "<date et
   circonstance>"`, ou dicte-les au chef. Relis celles de l'autre machine avec
   `chef-board list rules --json` ; l'import d'un export n'existe que sur base vide, au format de
   l'ancienne page artifact : ne recopie pas une base à la main.
7. **Ouvrir la vue** et passer [Vérifier](#vérifier).

## Cas 2 : machine qui a déjà un chef (le serveur du travail)

État connu du serveur du travail (faits de Gabriel, 05/12) : GitHub, `git clone` et `go install`
passent ; claude-chef-ui n'y est pas installé ; le board et les frictions sont des fichiers
`.md` ; il n'y a jamais eu de page artifact ; les outils `claude-artifacts` y sont disponibles ;
l'accès voulu est un port HTTP NATé avec mot de passe, sans Caddy si possible. Le chemin du board,
la version de la distribution et le shell ne sont pas connus : ils se détectent (`detect.sh`).
C'est donc le cas **A** ci-dessus ; B et C sont rédigés pour les autres machines et pour une
reprise après échec.

**Shell.** Les blocs de ce cas sont en bash (le serveur est sous zsh, pas fish, et plusieurs
commandes y utilisent des constructions que fish n'a pas) : tape `bash` avant (les blocs ont des
apostrophes : ne les passe pas par `bash -c '…'`). Les blocs du cas 1 et de « Vérifier » sont des commandes simples, valables sous
fish comme sous bash ou zsh.

Principe : le chef sait migrer seul un ancien `BOARD.md` (étape 3 de son démarrage). Ce qu'il ne
sait pas faire : installer les binaires, poser l'agent à jour, importer le fichier de frictions.
L'ordre compte, car **le chef ne migre que sur une base vide** :

1. sauvegardes ; 2. binaires ; 3. agent à jour (dotfiles) ; 4. accès à la vue ;
5. démarrage du chef, qui migre `BOARD.md` ; 6. contrôle ; 7. **ensuite** les frictions.

Importer les frictions avant l'étape 5 rend la base « non vide » : le chef ne migrerait pas
`BOARD.md` : la condition « base vide » est la sienne (étape 3 de `~/.claude/agents/chef.md`, non
rejouée), pas celle du code. Que `chef-board import` refuse une base non vide, lui, est vérifié.

### 1. Sauvegardes (tous cas)

`BOARD_DIR` est le dossier du board (voir [Détecter](#détecter-létat-de-la-machine)). Les copies
vont **hors du dépôt**, pour qu'un `git add -A` ne les embarque pas :

```bash
BOARD_DIR="$HOME/board"                  # à remplacer par le dossier du board
FRICTIONS="$BOARD_DIR/frictions.md"       # à remplacer par le fichier que detect.sh a trouvé ; "" s'il n'y en a pas
cp -a "$BOARD_DIR/BOARD.md" ~/BOARD.md.avant-migration
[ -n "$FRICTIONS" ] && cp -a "$FRICTIONS" ~/frictions.md.avant-import
```

Le fichier s'appelle `FRICTIONS.md` ou `frictions.md` selon la machine (sur le serveur du travail :
`frictions.md`) ; `FRICTIONS` garde le nom réel pour l'import (étape 7), qui se saute si `FRICTIONS`
est vide.

Le chef commite aussi `BOARD.md` tel quel avant de le toucher. Si une base existe déjà (cas C),
arrête le serveur (`systemctl --user stop claude-chef-ui` ou ton lanceur), puis copie
`board.db` **et** `board.db-wal` et `board.db-shm` s'ils existent. Une migration de schéma ne se
défait pas : un binaire plus ancien refuse ensuite la base (« base en version N, ce binaire
connaît M »), le retour arrière est la restauration de cette copie.

Depuis cette version, `chef-board` copie lui-même la base avant d'appliquer une migration, en
`board.db.avant-mig<N>-<date>` à côté d'elle (`N` : première migration appliquée). Pour restaurer :
arrête le serveur, supprime `board.db-wal` et `board.db-shm`, puis copie la sauvegarde sur
`board.db` (`cp board.db.avant-mig<N>-<date> board.db`, droits 0600) et réinstalle le binaire
d'avant. Ces copies ne sont jamais supprimées : fais le ménage toi-même.

### 2. Binaires

Go 1.27 vient de mise (`mise exec go@1.27`) ; mise lui-même n'est pas installé par dotfiles (sur
Arch il vient de decman ; sur le serveur, vérifie `command -v mise` et installe-le d'abord s'il
manque, par le moyen habituel de la machine). `GOBIN` fixe, parce que le dossier `bin` de mise change avec la
version de Go :

```bash
v=v0.8.0   # la version épinglée dans dotfiles, .chezmoidata/claude-chef-ui.yaml, ou plus récente
GOBIN="$HOME/.local/bin" mise exec go@1.27 -- go install github.com/Crocmagnon/claude-chef-ui/cmd/claude-chef-ui@$v
GOBIN="$HOME/.local/bin" mise exec go@1.27 -- go install github.com/Crocmagnon/claude-chef-ui/cmd/chef-board@$v
```

Vérifie que `~/.local/bin` est dans le `PATH` des sessions Claude Code (shell non interactif
compris : un `PATH` posé seulement dans `.zshrc` ne suffit pas, mets-le dans `.zshenv`). Puis crée
et migre la base : `chef-board list chef` (affiche `{}` ou rien sur une base neuve, et crée le
dossier en `0700`). Seule cette CLI crée et migre la base ; le serveur refuse de la lire tant
qu'elle n'est pas à jour.

### 3. Agent et règles (dotfiles)

Sur le serveur, `chezmoi` est déjà initialisé (`work` vrai et `headless` vrai, très probablement : `detect.sh` le confirme). Dans le clone
dotfiles : `git pull`, `chezmoi diff` pour relire, puis `chezmoi apply`. Contrôle :

```sh
grep -c chef-board ~/.claude/agents/chef.md   # > 0 : version base SQLite
ls ~/.claude/roles/reviewer.md ~/.claude/hooks/herdr-agent-state.sh
```

Le hook Herdr n'est posé que si herdr est déjà installé : sinon `ls` échoue sur lui. Lance
`mise install`, puis **relance `chezmoi apply`** (le script du hook repasse, car le chemin de herdr
entre dans son hash).

`chezmoi apply` écrit aussi `~/.claude/settings.json`. Au travail, `settings.json` contient les
variables d'environnement de l'entreprise (secrets git-crypt) : le clone doit être déverrouillé
(un clone verrouillé a des fichiers qui commencent par `GITCRYPT` : `head -c 10 ~/.local/share/chezmoi/.secrets/encrypted_corp_email`
ne doit pas le montrer ; `git-crypt status` liste les fichiers `encrypted:` même déverrouillé). **`fish` n'est pas forcément le shell du
serveur** : la fonction `chef` n'existe que sous fish. Sous zsh ou bash, lance directement, depuis
le dossier du board :

```sh
claude --agent chef -n chef "Reprends depuis BOARD.md, section Passation."
```

### 4. Accès à la vue

Voir [Serveur et accès](#serveur-et-accès), sous-section « Forme sans Caddy ». Ce n'est pas bloquant
pour la migration : le chef et `chef-board` n'ont pas besoin du serveur. L'adresse, le port et le
mot de passe du montage retenu s'y décident ; cette étape est la seule à refaire quand l'accès
change.

### 5. Démarrer le chef (migration de `BOARD.md`, cas A)

Depuis le dossier du board, lance le chef. Il constate une base vide et un `BOARD.md` aux anciennes
sections, commite `BOARD.md` tel quel, puis verse chaque élément avec `chef-board` sous des
identifiants lisibles (une migration reprise réutilise les mêmes) :

| Ancienne section | Destination |
|---|---|
| En bref et Workers | `sessions` (sa propre ligne : `chef set --session-id`) ; faits durables : `notes` |
| Consigne de Gabriel | `rules` |
| Questions ouvertes | `points` (`--as chef`) |
| Engagements et Idées de chantiers | `items` (`item add … --project`, avec `--waiting` et `--due` pour un engagement) |
| Ressources exclusives | `resources` |
| Rappels | `chef set --reminders` |
| « Fait le AAAA-MM-JJ » | `done add … --at AAAA-MM-JJ` (midi, heure de Paris) |

Quand chaque section est vérifiée dans la base, il réduit `BOARD.md` à `## Vue` et `## Passation`
et commite.

*Cas B (page artifact, base vide)* : le chef exporte la page avec les outils `claude-artifacts`
(`db_list` paginé, limite 1000, tous les `nextCursor`) dans un fichier JSON hors dépôt, puis
`chef-board import <fichier>`. S'il liste des entrées invalides, rien n'est écrit : corrige le
fichier (l'id d'une ligne de session est son `name`) et recommence. Compare le compte par
collection à l'export, puis supprime l'export. Il faut les outils `claude-artifacts`
(`ToolSearch` les trouve) : sinon il s'arrête et te le dit.

*Cas C (base d'une version plus ancienne)* : après la sauvegarde et l'installation des binaires,
le premier appel de `chef-board` migre (v0.3.0 : schéma 1 ; v0.4.0 : 3 ; v0.5.0 : 4 ; v0.5.2 : 5 ; v0.5.3 : 6 ; v0.6.0 : 6 ; v0.7.0 : 9 ; v0.8.0 : 15 ; la table des relèves du chef : schéma 20).
Les lignes de session existantes gardent un rôle vide ; les projets passent de « fait / reste »
en étapes. Rien d'autre à faire. Seules exceptions : la migration qui retire les étapes de projet
(schéma 7) et celle qui retire « Plus tard » (schéma 9) refusent une base qui en a encore, sans la
modifier ; leur message dit quel script de bascule passer d'abord.

### 6. Contrôler la migration

```sh
chef-board list points --open
chef-board list sessions
chef-board list resources
chef-board list items
chef-board list notes
chef-board list rules
chef-board list done
chef-board get chef
```

Compare avec `BOARD.md.avant-migration`, section par section. Le chef donne aussi un `title` aux
entrées de `notes` et `rules` qui n'en ont pas.

### 7. Frictions

Une fois la migration contrôlée, **avant de lancer un worker** : le chef et les workers notent des
frictions dès qu'ils démarrent, et `friction import` refuse dès que la collection n'est pas vide.

```bash
chef-board list frictions          # doit être vide
chef-board friction import "$FRICTIONS" --as chef
chef-board list frictions | head
```

Chaque ligne doit être `- AAAA-MM-JJ : texte` ou `- AAAA-MM-JJ (précision) : texte` (titres `#`
et lignes vides ignorés). Une autre ligne fait **tout refuser**, avec son numéro : corrige-la et
recommence. L'import n'a lieu qu'une fois.

**Si une friction a déjà été notée** (`list frictions` n'est pas vide), l'import est refusé. Mets
les frictions déjà notées de côté, importe, puis remets-les avec leur date (testé sur une base de
test) :

```bash
chef-board list frictions --json > ~/frictions-deja-notees.json
jq -r '.[].id' ~/frictions-deja-notees.json | while read -r id; do chef-board friction rm "$id"; done
chef-board friction import "$FRICTIONS" --as chef
jq -c '.[]' ~/frictions-deja-notees.json | while read -r f; do
  chef-board friction add "$(jq -r .id <<<"$f")" --as "$(jq -r .author <<<"$f")" \
    --text "$(jq -r .text <<<"$f")" --at "$(jq -r .at <<<"$f")"
done
chef-board list frictions
```

Gabriel pense les avoir déjà importées sur le desktop perso : c'est le cas (plus de 50 frictions
dans sa base, 05/12) ; celles du serveur sont un autre fichier, à importer ici. Puis retire le
fichier du dépôt du board (`git rm` s'il est suivi, sinon `rm`, puis commit) ; sa copie de
l'étape 1 reste jusqu'à ce que tu aies relu la page.

## Serveur et accès

> Cette section est la seule qui dépend du montage réseau. Deux formes : la forme Caddy
> (`v0.5.2` et avant) et la forme sans Caddy (depuis `v0.5.3`).

### Forme Caddy (`v0.5.2` et avant) : Caddy devant un socket Unix

`claude-chef-ui` n'écoute que sur un socket Unix (`-socket`, dossier parent en `0700`, socket en
`0600`) ; Caddy porte TLS (`tls internal`) et le mot de passe.

- Unités utilisateur (dotfiles, perso) : `claude-chef-ui.service` lance
  `~/.local/bin/claude-chef-ui -socket %t/claude-chef-ui/ui.sock -db %S/claude-chef-ui/board.db` ;
  `claude-chef-ui-caddy.service` lance
  `caddy run --config ~/.config/caddy/claude-chef-ui.Caddyfile --adapter caddyfile`, avec
  `EnvironmentFile=~/.config/claude-chef-ui/caddy.env`.
- Caddyfile : `https://localhost:8743` (et `https://*.*.ts.net:8743` pour le tailnet),
  `bind 127.0.0.1`, `basic_auth` utilisateur `gabriel`, mot de passe = hash bcrypt de
  `CLAUDE_CHEF_UI_HASH` (`caddy.env`, `0600`), `reverse_proxy` vers le socket.
- Tailnet : `claude-chef-ui-tailscale.service` publie la vue par
  `tailscale serve --bg --https=443 https+insecure://localhost:8743`, soit
  `https://<machine>.<tailnet>.ts.net` ; l'utilisateur doit être opérateur de tailscaled
  (`sudo tailscale set --operator=$USER`, une fois). Jamais de Funnel.
- Navigateur : certificat d'une autorité interne, exception à accepter une fois.
- Sans session ouverte, les unités utilisateur s'arrêtent : sur un serveur, `sudo loginctl
  enable-linger $USER` (une fois ; desktop perso : `Linger=no`, inutile).

### Forme sans Caddy (depuis `v0.5.3`)

Livrée en `v0.5.3` (#86) ; `-tls-name` arrive en `v0.5.4` (#89), et le serveur du travail en a
besoin : installe `v0.5.4` ou plus récent. `v0.5.3` migre la base au schéma 6, sans retour
arrière. Les dotfiles des desktops perso sont sur cette forme (dotfiles#31).

- Un seul binaire : `claude-chef-ui -listen <adresse>` (défaut `127.0.0.1:8743`). `-socket` (sans
  TLS, sans mot de passe ni journal d'accès, derrière un proxy) est encore accepté en `v0.5.4`,
  déprécié (avertissement au démarrage), sans date de retrait, et ne se combine pas avec
  `-listen`.
- TLS auto-signé, créé au premier démarrage dans
  `${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/tls/` (`cert.pem`, `key.pem`, dossier `0700`).
  Noms du certificat : `localhost`, `127.0.0.1`, `::1`, le nom de la machine, l'hôte de
  `-listen` et chaque `-tls-name` (répétable). Réutilisé d'un démarrage à l'autre, refait s'il manque, si les noms changent ou à
  30 jours de l'expiration (825 jours de validité) : le navigateur redemande alors une exception.
- Mot de passe : variable d'environnement `CLAUDE_CHEF_UI_HASH`, hash bcrypt de 60 caractères et de
  coût au moins 10, obligatoire (le serveur refuse de démarrer sans), sauf avec `-socket` ; utilisateur `gabriel`. Pour
  le produire sans mot de passe sur la ligne de commande : `htpasswd -nBC 14 x` (garder ce qui suit
  `x:`) ou `caddy hash-password`.
- Limite d'essais : `-max-auth-failures` mots de passe refusés par minute (global, défaut 10), puis
  429 avec `Retry-After`. Elle est globale, pas par adresse : derrière `tailscale serve`, tout
  arrive de 127.0.0.1. Tant qu'aucun couple n'a été accepté depuis le démarrage, quiconque atteint
  le port peut bloquer la première connexion pendant une minute (redémarrer l'unité lève le
  blocage).
- Journal d'accès sur la sortie d'erreur (une ligne par requête), sans l'en-tête `Authorization`
  ni le mot de passe : `journalctl --user -u claude-chef-ui`.
- Tailnet : `tailscale serve --https=443 https+insecure://localhost:8743`.

**Serveur du travail, avec cette forme** :

1. Hash : `caddy hash-password` (sur une machine qui a Caddy, par exemple le desktop) demande le
   mot de passe sans l'afficher ni le mettre dans l'historique ; ne l'écris que dans le fichier
   suivant. Format et coût minimal : voir ci-dessus.
2. Fichier d'environnement :

   ```bash
   install -d -m 700 ~/.config/claude-chef-ui
   (umask 077; printf 'CLAUDE_CHEF_UI_HASH=%s\n' '<hash>' > ~/.config/claude-chef-ui/server.env)
   ```

3. Port : **21761**, fixé par Gabriel dans sa plage de ports sur ce serveur ; ne le choisis pas
   automatiquement. L'adresse publique est `https://sdev.g4b.ovh:21761` ; `-listen` prend l'adresse
   locale du serveur côté NAT (le nom d'hôte du serveur partagé n'est pas dans ce dépôt public). Vérifie que le port est libre avant
   de démarrer (aucune ligne `LISTEN` attendue) :

   ```bash
   ss -ltn 'sport = :21761'
   ```

   Unité utilisateur `~/.config/systemd/user/claude-chef-ui.service` (dotfiles ne la pose pas sur
   une machine `work`) :

   ```ini
   [Unit]
   Description=claude-chef-ui

   [Service]
   Environment=PATH=%h/.local/bin:/usr/local/bin:/usr/bin:/bin
   EnvironmentFile=%h/.config/claude-chef-ui/server.env
   ExecStart=%h/.local/bin/claude-chef-ui -listen 127.0.0.1:8743 -tls-name sdev.g4b.ovh -db %S/claude-chef-ui/board.db
   Restart=on-failure

   [Install]
   WantedBy=default.target
   ```

   `-tls-name sdev.g4b.ovh` (depuis `v0.5.4`) ajoute le nom public au certificat : `-listen` prend
   une adresse locale, qui ne le donne pas, et sans lui le navigateur signalerait une erreur de nom
   en plus de l'exception. Un certificat déposé à la main ne marche pas : le serveur compare ses
   noms à la liste ci-dessus et le refait au démarrage s'ils diffèrent.

   Le serveur lance `claude agents` : `claude` doit être dans le `PATH` de l'unité. La ligne
   `Environment=PATH` y met `~/.local/bin` ; si `claude` est ailleurs au travail (`command -v claude`),
   change-la. Puis `systemctl --user daemon-reload`, `systemctl --user enable --now claude-chef-ui`,
   `sudo loginctl enable-linger $USER`. Sans systemd, lance la commande dans un panneau Herdr.
4. **Premier démarrage** : l'unité de l'étape 3 écoute d'abord sur `127.0.0.1:8743`. Une fois
   démarrée, teste par tunnel SSH (`ssh -L 8743:127.0.0.1:8743 <serveur>`, puis
   `https://localhost:8743` dans le navigateur du poste). Ensuite seulement passe à
   `-listen <adresse NATée du serveur>:21761`, `systemctl --user restart claude-chef-ui` : le changement d'adresse change l'hôte de
   `-listen`, donc **le certificat est refait** et le navigateur demande une nouvelle exception.
   Ouvre ensuite le port NATé : le mot de passe est la seule
   barrière et la limite d'essais est globale, pas par adresse.
5. Mets l'adresse (`https://sdev.g4b.ovh:21761`) dans `## Vue` de `BOARD.md`.

*Avec `v0.5.2` ou avant*, tu n'as que la forme Caddy, et **installe plutôt la forme sans
Caddy (`v0.5.4` ou plus récent) que d'improviser** : le montage Caddy n'est pas livré pour le
serveur. Il faudrait au minimum : Caddy lui-même, `caddy.env` créé à la main (voir ci-dessus),
le chemin du binaire de `ExecStart` corrigé (`/usr/bin/caddy` n'existe pas si Caddy vient de mise),
le `bind` et l'adresse de site du Caddyfile changés pour l'hôte ou l'IP du port NATé (sans l'hôte
de la requête dans l'adresse de site, Caddy répond un 200 vide, et `tls internal` n'émet de
certificat que pour les noms de l'adresse de site). Ce montage n'a pas été essayé au travail.

#### Connexion par Authelia (OIDC)

Optionnelle ; sans `-oidc-issuer`, la forme ci-dessus ne change pas (plan
`docs/plans/2026-12-05-authelia-oidc.md`).

- Options : `-oidc-issuer https://auth.srv-1.augendre.info`, `-oidc-client-id claude-chef-ui-<machine>`,
  `-oidc-users gaugendre` (les trois ensemble, sans `-socket`). `CLAUDE_CHEF_UI_HASH` reste
  obligatoire : c'est le repli.
- Authelia : un client **public** par machine (`public`, `token_endpoint_auth_method = "none"`,
  PKCE S256, scopes `openid profile`), dont les `redirect_uris` sont
  `https://<hôte:port>/auth/callback` pour chaque adresse d'accès, à l'identique (par exemple
  `https://localhost:8743/auth/callback` et `https://<machine>.<tailnet>.ts.net/auth/callback`).
  Au bureau : `https://sdev.g4b.ovh:21761/auth/callback` et
  `https://localhost:21761/auth/callback` (tunnel). Les clients sont déclarés dans nixos-config.
- Clé de signature des sessions : `${XDG_STATE_HOME:-~/.local/state}/claude-chef-ui/session-signing.key`
  (0600, créée au premier démarrage). La supprimer puis redémarrer coupe toutes les sessions
  (téléphone perdu).
- Bureau : le certificat doit porter le nom d'accès, d'où `-tls-name sdev.g4b.ovh` (l'hôte de
  `-listen <adresse NATée>:21761` ne le donne pas). Ajoute un second `-listen 127.0.0.1:21761` et
  ouvre, depuis le poste, `ssh -L 21761:127.0.0.1:21761 <serveur>` : par ce tunnel l'hôte est
  `localhost:21761`, la connexion Authelia et le repli par mot de passe y marchent, ce que l'adresse
  NATée n'offre pas (mot de passe seul refusé hors de la machine). Le certificat couvre déjà
  `127.0.0.1` : le second `-listen` n'en change pas les noms.
- Repli : `https://localhost:8743/auth/basic` (ou le port du tunnel) ouvre une session par mot de
  passe, depuis la machine du serveur seulement. Pas depuis le téléphone ni par `ts.net`.
- Journal : `auth login start` (hôte, `redirect_uri`), `auth login ok`, `auth login refused` avec
  sa raison, `auth session invalid` avec sa raison (`journalctl --user -u claude-chef-ui`).
  Essayé le 05/12 sur desktop-gab par le tailnet (laptop, iPhone, desktop) ; pas encore essayé par
  `localhost`, ni au bureau.

### Changer le mot de passe

Le hash vit dans `~/.config/claude-chef-ui/` de chaque machine. Sur les machines perso, il vient
du secret git-crypt de dotfiles (`.secrets/encrypted_claude_chef_ui_hash`) : le remplacer est une
PR dotfiles que tu fusionnes toi-même, puis `chezmoi apply` de ce fichier. Au travail, remplace-le
dans le fichier d'environnement et redémarre l'unité. Ne mets jamais le mot de passe ni son hash
dans ce dépôt ni dans un `.md`.

## Vérifier

```sh
chef-board list chef                       # sans erreur : la base est créée et migrée
systemctl --user is-active claude-chef-ui  # active (si unité)
curl -sk -o /dev/null -w '%{http_code}\n' <adresse de la vue>/   # 401 : le mot de passe est exigé (https://localhost:8743 sur le desktop perso ; au travail, l'adresse du port NATé, ou le tunnel SSH)
journalctl --user -u claude-chef-ui -n 20 --no-pager
claude agents --json --all | jq 'map(select(.name == "chef"))'
fish -c 'functions -q chef' && echo oui    # fonction fish chef (si fish est installé)
herdr agent list | head -c 300             # dans un panneau Herdr
```

Puis ouvre la vue dans un navigateur : le tableau doit montrer ce que `chef-board list` montre,
et le chef, une fois lancé, une ligne `chef` dans « Sessions ». Un 200 sans mot de passe est un
défaut d'installation : n'ouvre pas le port tant qu'il persiste.

## Herdr

Le chef n'en dépend pas pour exister, mais son démarrage appelle `herdr agent list` pour
réconcilier ses sessions, et il recopie le titre du tableau dans le titre de son panneau. Herdr
vient de mise (`herdr = "latest"` dans la config mise de dotfiles), son hook Claude Code
(`~/.claude/hooks/herdr-agent-state.sh`) est posé par `run_onchange_after_herdr-claude.sh.tmpl`,
et `settings.json` l'appelle déjà. Hors d'un panneau Herdr le hook ne fait rien. Sans le binaire
herdr, la ligne du hook dans `settings.json` pointe sur un fichier absent (erreur de hook, non
bloquante à ma connaissance, non essayée), et la réconciliation du chef avec `herdr agent list`
échoue. Installe-le avec `mise install` avant le premier chef, puis relance `chezmoi apply` : le script du
hook ne repasse qu'ensuite.

## Mettre à jour

1. Une nouvelle version : change le tag dans `.chezmoidata/claude-chef-ui.yaml` (dotfiles, PR
   que tu fusionnes), puis `chezmoi apply` : le script relance `go install`, migre la base
   (`chef-board list chef`) et redémarre l'unité du serveur. Au travail, refais l'étape 2 du cas 2
   avec la nouvelle version, puis `systemctl --user restart claude-chef-ui`.
2. Sauvegarde la base avant une version qui change le schéma (le CHANGELOG le dit).
3. Retour arrière d'un binaire : impossible après migration sans restaurer la sauvegarde de la base.

## Ce qui n'a pas été vérifié

Essayé en lecture seule sur le desktop perso (Arch, `work` faux) : le script de détection,
`chef-board import` et `friction import` sur une base de test (refus de l'import quand la base
n'est pas vide ; refus du second import de frictions ; dossier de base exigé en `0700`), le rendu
des templates chezmoi pour `work` (le script du chef est vide) et pour le perso, l'état des
unités, le `401` sans mot de passe.

**Pas essayé** : tout ce qui se passe sur le serveur du travail (distribution, shell, chemin du
board, accès au port NATé), l'installation complète d'une machine vierge, la forme sans Caddy
(lue dans le README et le CHANGELOG de `v0.5.4`, jamais lancée par moi), la génération d'un hash par
`htpasswd` ou `caddy hash-password`, le comportement d'un hook Herdr sans binaire herdr, et l'import réel d'un
`BOARD.md` ancien (la procédure du chef est celle de `~/.claude/agents/chef.md`, non rejouée).

Constat hors de la portée de cette doc : le démarrage du chef décrit l'import de la page artifact
et la migration de `BOARD.md`, mais pas l'import de `FRICTIONS.md`, d'où l'étape 7.
