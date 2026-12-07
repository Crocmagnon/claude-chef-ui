# Terminal : passation (état après la PR du téléphone, #196)

Carte `chef-terminal`. Sessions sortantes : `terminal` (deuxième du nom, contexte plein). Écrit le
07/12/2026. Plan : `docs/plans/2026-12-06-terminal-design.md` (conception, tient lieu de plan ; ses
« Notes de la PR 3 » y sont). Ce fichier dit où on en est et ce qu'il ne faut pas refaire.

## Où on en est

| Étape du document | PR / état |
| --- | --- |
| 0 CSP durcie | #187, fusionnée, déployée |
| 1 Mesure d'Authelia | #190 (note du document), fusionnée |
| 2 Verrou et serveur WebSocket | #191, fusionnée, déployée |
| 3 La page : terminal de base (inclut la fermeture automatique et le lien direct `#<id>/terminal`, étape 5 du document) | #193, fusionnée ; retouches de relecture comprises |
| Release v0.10.0 | #194 fusionnée, tag `v0.10.0` posé. **Le tag précède #195 et #196** : v0.10.0 n'a ni le thème ni le téléphone |
| 4 Thème et police | #195, fusionnée en squash, déployée en local |
| 6 Téléphone (touches, champ de saisie) | #196 : retouches vérifiées par le chef, il la fusionne dès que la CI est verte. À contrôler avant de s'y fier : `gh pr view 196` |
| 7 Bouton « Ouvrir le terminal » sur les points | PR `terminal-point-button` (voir plus bas, point 1 fait) |
| 8 Déploiement à la maison | dotfiles #55 (version v0.10.0) fusionnée ; dotfiles #54 (`-terminal` à l'unité de la maison, prête) **attend Gabriel** |

Une PR par étape, en brouillon, relue par un relecteur indépendant lancé par le chef (ne pas lancer
la sienne), fusionnée (squash) et déployée par le chef ; retouches de relecture en commits séparés.

## Points ouverts

- `terminal-essai-page` (trial, pour Gabriel, carte `chef-terminal`) : Gabriel fusionne dotfiles#54,
  lance `chezmoi update` (installe v0.10.0, redémarre le service avec `-terminal`), puis essaie. Le
  point dit déjà que l'essai porte sur le terminal de base : v0.10.0 n'a ni thème ni téléphone.
  Il couvre aussi ce qui n'a **jamais** été vérifié : un vrai navigateur, un vrai `claude attach`,
  `wss://` par `tailscale serve` en HTTP/2 (si le terminal reste sur « connexion… » : ajouter
  `wss://<hôte>` à `connect-src`), un vrai téléphone (clavier gardé ouvert, dictée, défilement de la
  rangée, collage entre crochets de xterm).
- `terminal-2fa-frais` (decision, priorité 2, sans réponse) : le serveur est construit sur l'option 1
  (second facteur déjà dans la session Authelia, mot de passe de moins de 12 h). Si Gabriel choisit
  le second facteur frais, c'est une PR séparée.
- Rien d'autre n'est ouvert ; la carte est en `review`/`build` selon l'état de #196 (`chef-board get items chef-terminal`).

## À faire ensuite

1. **(Fait dans la PR `terminal-point-button`)** Bouton sur les points (étape 7 du document, « Depuis un point du kanban »). Un point porte
   l'id **court** de sa session (`sessionId`, 8 caractères) ; la page route sur l'id long. La
   liste `/api/sessions` donne déjà `shortId` et, depuis #193, `terminal` (vrai pour une session
   vivante, d'arrière-plan, avec id court, serveur avec `-terminal`). Un point ouvert dont l'id
   court correspond à une session de la liste avec `terminal: true` gagne un bouton « Ouvrir le
   terminal » (à côté de « où répondre », dans `pointCard`), qui mène à `#<id long>/terminal`.
   Aucun bouton pour : point sans `sessionId`, session absente de la liste, arrêtée, interactive,
   sans `shortId`, `terminal: false`. Tests `page_test.mjs` pour chaque cas sans bouton. Le lien
   direct passe par Authelia si le verrou l'exige (déjà géré par la page).
2. Une release (tag v0.11.0 ?) quand #196 et le bouton sont dedans : PR de version (CHANGELOG
   « Unreleased » → « ## vX.Y.Z - date », tiret simple), le chef fusionne et tague, puis une PR
   dotfiles qui ne change que `claudeChefUi.version` dans `.chezmoidata/claude-chef-ui.yaml` (le
   chef la fusionne).
3. Étape 8 du document, ce qui reste : l'essai de Gabriel, et son retour (carte en `trial`). Ses essais sont la liste 5 de la conception (« Essais de Gabriel ») : le 2 (bouton sur un point) et le 3 (rangée et dictée) attendent v0.11.0 ; le 4 (/voice) et le 5 (bureau) ne sont pas encore couverts ici.
4. Ménage : branches locales fusionnées à supprimer (`terminal-handoff`, `terminal-page`,
   `terminal-theme`, `release-v0.10.0`, `terminal-phone` après sa fusion), et dans le dépôt
   dotfiles les worktrees `.claude/worktrees/terminal-flag` et `chef-ui-version` (via
   `git worktree remove`) une fois #54 fusionnée.

## Décisions prises sans Gabriel (il peut vouloir y revenir)

- « connecté » s'affiche à la **première sortie** de la session, pas à l'ouverture du WebSocket
  (un refus du serveur est une fermeture qui suit la poignée de main).
- `-terminal` exige `-oidc-issuer` (sinon la porte ne passe pas `termAuth`, chaque terminal serait
  refusé en 4007) : refus de démarrer, décision du chef.
- Un collage de plus de 64 Kio part en morceaux de 32 Kio (le serveur ferme en 1009 au-delà).
- Le noir ANSI du thème sombre (contraste 1,99) est accepté (convention) ; le CHANGELOG le dit.
- La page ne redirige vers Authelia que sur demande de Gabriel (onglet, lien direct) et pas deux
  fois en moins de 2 minutes ; une reprise automatique montre l'état et son bouton.

## Pièges rencontrés (ne pas les refaire)

- **Faux DOM de `page_test.mjs`** : `byId` ne crée un nœud qu'au premier `getElementById` de la
  page (pour un nœud que la page n'a pas encore demandé, passer par `p.doc.getElementById`) ;
  `deepEqual` d'un objet créé dans le contexte `vm` échoue (prototypes de deux mondes) : comparer
  en `JSON.stringify` ; `TextEncoder` doit être injecté dans le contexte ; `setTimeout` du faux
  rend `1` (un `t.timer` doit être vrai) et `clearTimeout` ne fait rien ; `location.hash` du faux
  n'a pas de `#` quand la page l'assigne ; `window.addEventListener` range un seul écouteur par type.
- Le test « rail : polices et largeur suivies une seule fois » compte désormais les écouteurs du
  terminal aussi (2 `fonts.ready`, 2 `change`) : une nouvelle écoute de média ou de polices le change.
- Une branche de release supprimée à la fusion : rebaser avec `git rebase --onto origin/main
  <ancien SHA de la branche de base> <ma-branche>`.
- `chef-board item status` : première ligne de 120 caractères au plus.
- Un `Monitor` qui fait `pgrep -f "mise run"` se voit lui-même : ne jamais l'écrire ainsi.
- Un 401 ou un 429 à la poignée de main arrive au navigateur comme une fermeture 1006 : la page
  reprend toutes les 30 s au plus, sans le dire (noté dans le document, non traité).
- xterm injecte des `<style>` : retirer un jour `'unsafe-inline'` de `style-src` casserait le terminal.
- Les anciens pièges de la PR 2 (contextes de `coder/websocket`, `CloseNow`, `slog.Default` global,
  timers qui ne comptent pas la veille) restent vrais : voir `terminal.go` et ses tests.
- `go test` des `httpui` dure ~45 s ; la suite complète (`mise run test`, `-race`) ~2,5 min : la
  lancer sous `systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0`, sans `tail` qui
  retient la sortie.

## État du dépôt

- Dépôt : `~/Projects/github.com/Crocmagnon/claude-chef-ui`, worktree `.claude/worktrees/terminal`
  (la session suivante y est lancée sous le même nom). Partir d'une **nouvelle branche** sur
  `origin/main` à jour.
- `app.js` est le seul script de la page (`script-src 'self'`, aucun script ni `on…=` en ligne : un
  test le garde) ; xterm 5.5.0 et addon-fit 0.10.0 sont dans `internal/adapters/httpui/vendor/`.
