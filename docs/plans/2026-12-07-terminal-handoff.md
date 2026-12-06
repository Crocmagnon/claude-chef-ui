# Terminal : passation vers la session de la PR 3

Carte `chef-terminal`. Session sortante : `terminal` (contexte plein). Écrit le 07/12/2026.
Plan : `docs/plans/2026-12-06-terminal-design.md` (conception, fusionnée, tient lieu de plan ;
« Mesure d'Authelia » y a sa note). Ce fichier ne répète pas la conception : il dit où on en est
et ce qu'il ne faut pas refaire.

## Où on en est

| PR | État |
| --- | --- |
| 0 CSP durcie (#187) | fusionnée, déployée |
| 1 Mesure d'Authelia (#190, note du document) | fusionnée |
| 2 Verrou et serveur WebSocket (#191) | fusionnée (1331a9a), déployée, `-terminal` **désactivé** |
| 3 La page : terminal de base | **à faire** (voir ci-dessous) |
| 4 Thème et police, 5 téléphone, 6 bouton des points… | après la 3, dans l'ordre du document |

Une PR par étape, brouillon, fusionnée et déployée par le chef avant la suivante ; relecture
indépendante lancée par le chef (ne pas lancer la sienne) ; retouches en commits séparés.

## Décisions de Gabriel (prises, ne pas redemander)

Connexion Authelia de moins de 12 h ; terminal coupé à l'expiration ; onglet « Transcript |
Terminal » ; téléphone avec rangée de touches et champ de dictée ; bouton sur les points ;
fermeture automatique ; CSP durcie en première PR ; `-terminal` désactivé par défaut ; second
facteur exigé si Authelia le rend.

**Point ouvert, sans réponse** : `terminal-2fa-frais` (decision, priorité 2). La mesure a montré
qu'`amr` garde `mfa` après un simple `prompt=login` : le serveur est construit sur l'option 1
(second facteur déjà dans la session Authelia, mot de passe de moins de 12 h). Si Gabriel choisit
le second facteur frais, c'est une PR séparée, la PR 2 ne se défait pas. Il faut aussi lui
demander (le point le fait) si `prompt=login` a redemandé un second facteur.

## PR 3 : ce qu'il y a à faire

Selon « La page » et « Découpage » du document : xterm.js et son module d'ajustement embarqués
(versions exactes figées, licence servie comme celle d'Inter, fichiers dans `isShell` pour passer
sans session), onglet « Transcript | Terminal » dans l'en-tête de la vue d'une session (visible
pour une session vivante d'arrière-plan, quand le serveur annonce le terminal : un champ de
`/api/sessions` ou de configuration reste à définir), fragment `#<sessionId>/terminal`, WebSocket
vers `/api/sessions/{id}/terminal?k=<clé>&cols=&rows=`, états et codes de fermeture 4001-4010
(constantes de `terminal.go`), redirection vers `/auth/login?next=…&terminal=1` avec garde-fou
anti-boucle, fermeture automatique (vue quittée, arrière-plan 30 s). Tests `page_test.mjs` pour
chaque état. `connect-src 'self'` doit couvrir `wss://` : **à essayer sur le téléphone de
Gabriel**, sinon ajouter `wss://<hôte>` à la CSP de la page.

Les trois remarques mineures de la relecture de #191, à mettre dans cette PR (chef) :

- a) un test httpui pour le câblage de `TerminalConfig.Running` (sans `wg.Add`/`wg.Done` de
  `terminal.go`, toute la suite reste verte) ;
- b) `cmd/claude-chef-ui/main.go` : si `srv.Shutdown` rend une erreur, `run` retourne avant
  `waitTerminals`, alors que c'est le cas lent : appeler `waitTerminals` avant le `return` ;
- c) le code 4005 et sa raison disent « session interactive » aussi pour un `kind` vide ou
  inconnu : un libellé juste (« pas une session d'arrière-plan »).

L'essai d'un vrai `claude attach` sur une session vivante n'est **pas fait** : à ouvrir comme
point `trial` pour Gabriel (Gabriel est court en quota : pas de session jetable sans nécessité),
ou sur une session jetable `claude --bg` Haiku si c'est sobre. Le vrai `claude` démarre avec
l'environnement en liste blanche (vérifié : « No session matching » sur un id inconnu) ; le
service tourne sans `CLAUDE_CONFIG_DIR` ni `TMPDIR`.

## Pièges rencontrés (ne pas les refaire)

- `coder/websocket` ferme la connexion **sans code** quand le contexte d'une lecture, d'une
  écriture ou d'un ping est annulé : les opérations sur la connexion utilisent `connCtx`
  (`context.WithoutCancel`), jamais le contexte annulé par `finish`.
- `conn.Close` attend la poignée de fermeture jusqu'à 5 s : pour un client parti ou muet,
  `CloseNow` (champ `clientGone`), sinon la place sous le plafond reste prise.
- Un client WebSocket de test ne répond aux pings que lorsqu'il lit : un client qui ne lit pas
  simule le téléphone muet.
- `slog.Default` est global : le journal capturé d'un essai peut recevoir la fermeture tardive
  d'un terminal d'un essai précédent (les attentes `srvOpen() <= 0`).
- Les timers Go ne comptent pas la veille : le verrou relit l'horloge à chaque revérification.
- `AccessLog` et `statusRecorder` laissent passer `Hijack` (WebSocket) ; la porte passe
  `termAuth` par le contexte (`withTermAuth`), à ne pas confondre avec `authInfo` d'`accesslog.go`.
- L'unité systemd lance avec `EnvironmentFile` (hash) et `PATH` seulement.

## État du dépôt et des branches

- Dépôt : `~/Projects/github.com/Crocmagnon/claude-chef-ui`, worktree de la session sortante :
  `.claude/worktrees/terminal` (la session suivante y est lancée sous le même nom). `main` à jour
  sur 1331a9a au moment de l'écriture.
- Branches locales à supprimer quand la suite est lancée : `terminal-conception`, `terminal-csp`,
  `terminal-mesure`, `terminal-mesure-note`, `terminal-verrou` (toutes fusionnées en squash).
  Partir d'une **nouvelle branche** sur `origin/main` pour la PR 3.
- La sonde Authelia (binaire et branche `terminal-probe`) est supprimée.

## À savoir sur la coordination

La vue unique (`vue-build`, #188/#189) a modifié `index.html` et `app.js` : repartir de `main`.
`app.js` est le seul script de la page (`script-src 'self'`, aucun script ni `on…=` en ligne :
un test le garde) ; `page_test.mjs` le charge.
