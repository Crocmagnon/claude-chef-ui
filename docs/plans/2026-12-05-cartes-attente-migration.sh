#!/usr/bin/env bash
# Bascule des entrées « Plus tard » restantes en cartes en attente
# (docs/plans/2026-12-05-cartes-attente.md, « La migration »). À lancer avec l'accord de Gabriel,
# par une commande chef-board qui connaît waiting et due (#113 ou plus récente), avant le
# déploiement qui retire later (tâche 4a). Relancé après un échec, il reprend : l'import, tout ou
# rien, est sauté si toutes les cartes existent, et une entrée déjà retirée est passée.
# Usage : docs/plans/2026-12-05-cartes-attente-migration.sh [<base>]
set -euo pipefail

here=$(dirname "$(readlink -f "$0")")
table="$here/2026-12-05-cartes-attente-migration.json"
db=${1:-${CHEF_BOARD_DB:-${XDG_STATE_HOME:-$HOME/.local/state}/claude-chef-ui/board.db}}
cb() { chef-board -db "$db" "$@"; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Après la tâche 4a, later n'existe plus : rien à faire, et surtout pas de sauvegarde inutile.
if ! cb list later --json >"$work/later.json"; then
	echo "chef-board list later refusé (voir ci-dessus). Base déjà sans later (tâche 4a) :" \
		"la bascule est sans objet. Base qui refuse sa migration ou « later est retiré » :" \
		"ce chef-board est trop récent, installe celui d'avant le retrait" \
		"(go install github.com/Crocmagnon/claude-chef-ui/cmd/chef-board@e1b03c7) et relance." >&2
	exit 1
fi

# Une entrée hors de la table, ajoutée depuis le relevé, attend d'y être ajoutée (même règle) :
# rien n'est touché tant qu'elle n'y est pas.
jq -r '.[].id' "$work/later.json" | sort >"$work/later"
jq -r '.items[].from' "$table" | sort >"$work/from"
extra=$(comm -23 "$work/later" "$work/from")
if [[ -n $extra ]]; then
	echo "Entrées « Plus tard » hors de la table, à y ajouter d'abord :" "${extra//$'\n'/ }" >&2
	exit 1
fi

jq -r '.items[].id' "$table" | sort >"$work/want"
cb list items --json | jq -r '.[].id' | sort >"$work/have"
present=$(comm -12 "$work/want" "$work/have" | wc -l)
total=$(wc -l <"$work/want")

# La table fige le contenu des entrées au relevé : une entrée changée depuis, ou déjà retirée
# avant le premier import, n'en sortirait pas telle qu'elle est. Rien n'est touché.
changed=$(jq -r --slurpfile t "$table" '
	($t[0].items | map({key: .from, value: .fromUpdatedAt}) | from_entries) as $at
	| .[] | select($at[.id] != null and $at[.id] != .updatedAt) | .id' "$work/later.json")
if [[ -n $changed ]]; then
	echo "Entrées modifiées depuis le relevé, table à mettre à jour d'abord :" "${changed//$'\n'/ }" >&2
	exit 1
fi
gone=$(comm -13 "$work/later" "$work/from")
if ((present == 0)) && [[ -n $gone ]]; then
	echo "Entrées de la table déjà retirées de « Plus tard », à en ôter :" "${gone//$'\n'/ }" >&2
	exit 1
fi

backup="$db.avant-bascule-later-$(date +%Y%m%d-%H%M%S)"
if [[ -e $backup ]]; then
	echo "La sauvegarde $backup existe déjà : relancer dans une seconde." >&2
	exit 1
fi
(umask 077 && sqlite3 "$db" ".backup '$backup'")
echo "Copie de sauvegarde : $backup"

if ((present == total)); then
	echo "Import déjà fait, sauté."
elif ((present == 0)); then
	jq '{items: [.items[] | del(.from, .fromUpdatedAt)]}' "$table" >"$work/import.json"
	cb import "$work/import.json"
else
	echo "Seules $present cartes sur $total existent : état imprévu, rien n'est retiré." >&2
	comm -12 "$work/want" "$work/have" >&2
	exit 1
fi

cb list items --json | jq -r '.[].id' | sort >"$work/have"
missing=$(comm -23 "$work/want" "$work/have")
if [[ -n $missing ]]; then
	echo "Cartes absentes après l'import, rien n'est retiré :" "${missing//$'\n'/ }" >&2
	exit 1
fi
echo "Cartes : les $total de la table sont dans la base."

while read -r id; do
	if grep -qxF "$id" "$work/later"; then cb later rm "$id"; fi
done <"$work/from"

echo "Fait. Plus tard : $(cb list later --json | jq length) entrées."
cb list items --state ready --json |
	jq -r '.[] | select(.waiting) | "\(.id) · \(.waiting)\(if .due then " · " + .due else "" end)"'
