#!/usr/bin/env bash
# Bascule des étapes de projet et des entrées « Plus tard » vers les cartes du backlog
# (docs/plans/2026-12-05-backlog.md, « Migration de l'existant »). À lancer une fois, avec l'accord
# de Gabriel, par la commande chef-board de la v0.6.0 ou plus récente, avant le déploiement qui
# supprime les étapes. Usage : docs/plans/2026-12-05-backlog-migration.sh [<base>]
set -euo pipefail

here=$(dirname "$(readlink -f "$0")")
db=${1:-${CHEF_BOARD_DB:-${XDG_STATE_HOME:-$HOME/.local/state}/claude-chef-ui/board.db}}
cb() { chef-board -db "$db" "$@"; }

backup="$db.avant-cartes-$(date +%Y%m%d-%H%M%S)"
(umask 077 && sqlite3 "$db" ".backup '$backup'")
echo "Copie de sauvegarde : $backup"

cb project set liseuses --title Liseuses --repo Crocmagnon/reader-hub
cb project set dotfiles --title Dotfiles --repo Crocmagnon/dotfiles

before=$(cb list items --json | jq length)
cb import "$here/2026-12-05-backlog-migration.json"
after=$(cb list items --json | jq length)
expected=$(jq '.items | length' "$here/2026-12-05-backlog-migration.json")
if ((after - before != expected)); then
	echo "Comptes faux : $before cartes avant, $after après, $expected attendues en plus ; rien n'est retiré." >&2
	exit 1
fi
echo "Cartes : $before avant, $after après (+$expected)"

for id in kobo-wifi-speed vue-web-masquer-jetons vue-web-sans-caddy vue-web-bloc-projets \
	vue-web-ecrire-depuis-page vue-web-frictions vue-web-frictions-statut sf-chefmd-role install-doc \
	authelia-oidc chefmd-frictions-import vue-web-ca-stable; do
	cb later rm "$id"
done

for s in e1 e2 e3 e4 e5 e6 e7 e8 e9 e10 e11 e12 e13 e14 e15; do
	cb project step rm vue-web "$s"
done
for s in p0 p1 p2 p3 p4 p5 p6 p7; do
	cb project step rm software-factory "$s"
done

echo "Fait. Plus tard : $(cb list later --json | jq length) entrées ; étapes restantes : $(cb list projects --json | jq '[.[].steps | length] | add')"
