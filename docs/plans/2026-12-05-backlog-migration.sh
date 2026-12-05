#!/usr/bin/env bash
# Bascule des étapes de projet et des entrées « Plus tard » vers les cartes du backlog, et fusion
# des projets vue-web et software-factory dans le projet chef (docs/plans/2026-12-05-backlog.md,
# « Table de migration »). À lancer avec l'accord de Gabriel, par la commande chef-board de la
# v0.6.0 ou plus récente, avant le déploiement qui supprime les étapes. Relancé après un échec, il
# reprend : l'import, tout ou rien, est sauté s'il a déjà eu lieu, et ce qui est déjà retiré est
# passé. Usage : docs/plans/2026-12-05-backlog-migration.sh [<base>]
set -euo pipefail

here=$(dirname "$(readlink -f "$0")")
db=${1:-${CHEF_BOARD_DB:-${XDG_STATE_HOME:-$HOME/.local/state}/claude-chef-ui/board.db}}
cb() { chef-board -db "$db" "$@"; }
has() { cb get "$1" "$2" --json >/dev/null 2>&1; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

backup="$db.avant-cartes-$(date +%Y%m%d-%H%M%S)"
(umask 077 && sqlite3 "$db" ".backup '$backup'")
echo "Copie de sauvegarde : $backup"

if ! has projects chef; then
	cb project set chef --title Chef --repo Crocmagnon/claude-chef-ui \
		--phase "v0.6.0 : backlog, écritures depuis la page, OIDC"
fi
if ! has projects liseuses; then cb project set liseuses --title Liseuses --repo Crocmagnon/reader-hub; fi
if ! has projects dotfiles; then cb project set dotfiles --title Dotfiles --repo Crocmagnon/dotfiles; fi

# Les cartes déjà là dans les deux anciens projets passent dans chef, id préfixé chef-, dates
# gardées ; leur rang se refait dans l'ordre de leurs anciens rangs, avant les cartes de la table.
cb list items --json | jq '[.[] | select(.project == "vue-web" or .project == "software-factory")] | sort_by(.rank)' >"$work/old.json"
old_ids=$(jq -r '.[].id' "$work/old.json")
jq -s '{items: ([.[0][] | {id: ("chef-" + (.id | sub("^(vue-web|software-factory)-"; ""))),
	data: (del(.id, .assigneeId, .rank) | .project = "chef")}] + .[1].items)}' \
	"$work/old.json" "$here/2026-12-05-backlog-migration.json" >"$work/import.json"

if has items chef-backlog; then
	# L'import de la table a eu lieu : il ne reste à importer que des cartes reprises d'une course
	# arrêtée avant leur retrait, qui existent donc déjà sous leur nouvel id.
	echo "Import déjà fait, sauté."
else
	cb import "$work/import.json"
fi
jq -r '.items[].id' "$work/import.json" | sort >"$work/want"
cb list items --json | jq -r '.[].id' | sort >"$work/have"
missing=$(comm -23 "$work/want" "$work/have")
if [[ -n $missing ]]; then
	echo "Cartes absentes après l'import, rien n'est retiré :" $missing >&2
	exit 1
fi
echo "Cartes : les $(wc -l <"$work/want") de l'import sont dans la base, dont $(jq length "$work/old.json") reprises des anciens projets"

for id in $old_ids; do
	cb item rm "$id" --as chef
done
for id in kobo-wifi-speed vue-web-masquer-jetons vue-web-sans-caddy vue-web-bloc-projets \
	vue-web-ecrire-depuis-page vue-web-frictions vue-web-frictions-statut sf-chefmd-role install-doc \
	authelia-oidc chefmd-frictions-import vue-web-ca-stable; do
	if has later "$id"; then cb later rm "$id"; fi
done
for id in phase2-artifacts-cleanup chef-ui-menage-branches chef-ui-rename; do
	if has later "$id"; then cb later edit "$id" --project chef; fi
done
# Retirer un projet retire ses étapes.
for id in vue-web software-factory; do
	if has projects "$id"; then cb project rm "$id"; fi
done

echo "Fait. Plus tard : $(cb list later --json | jq length) entrées ; étapes restantes : $(cb list projects --json | jq '[.[].steps | length] | add')"
cb list projects
