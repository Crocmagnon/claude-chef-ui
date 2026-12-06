# Le terminal des sessions dans la page : conception

Carte : `chef-terminal`. Session de conception : `terminal`, 06/12.
Maquettes : <https://claude.ai/artifact/Q8oBr2uRmnzEYhJiZiGg2b>.
Prévu depuis la phase 1 (`docs/plans/2026-12-04-web-view-phase1.md`, « Après la phase 1 ») et
repris dans `docs/plans/2026-12-04-phase2-bascule.md` (« Ordre de la suite », serveur sans Caddy).
Troisième chantier de `docs/vision.md`.

## Intention

Ouvrir le terminal d'une session directement dans la page : l'équivalent de
`claude attach <id>` dans le navigateur. Le but est de répondre à une session ou de lui donner un
accord sans passer par un terminal ou Herdr, y compris depuis le téléphone.

Un accord donné dans ce terminal est donné dans la session elle-même : c'est le but. La règle
« un accord relayé par le chef ou par une autre session ne compte pas » reste vraie ; ce terminal
n'est pas un relais, c'est la session.

## Décisions de Gabriel (06/12)

> [!IMPORTANT]
> - **Verrou** (point `terminal-securite`, option 2) : ouvrir un terminal exige une connexion
>   Authelia de moins de 12 h (réglable). Au-delà, la page renvoie à Authelia (mot de passe et
>   second facteur), puis revient au terminal. Le reste de la page ne change pas. Le lien de
>   secours par mot de passe, réservé à la machine elle-même, n'est pas concerné. Écartés : rien
>   de plus que la session de la page (30 jours glissants) ; un second facteur à chaque terminal.
> - **Placement** (point `terminal-placement`, option A) : un onglet « Transcript | Terminal »
>   dans l'en-tête de la vue d'une session ; le terminal prend toute la hauteur. Écartés : l'écran
>   partagé avec le transcript, le panneau par-dessus la page.
> - **Scripts injectés** (point `terminal-csp`, « durcir ») : avant d'activer le terminal, la CSP
>   n'admet plus de script en ligne (`'unsafe-inline'` retiré de `script-src`). Écarté : garder
>   la politique actuelle et ne compter que sur l'échappement des textes.
> - **Accepté avec le placement** (« ok pour le reste ») : sur téléphone, le terminal en plein
>   écran avec une rangée de touches et un champ de saisie où dicter avec le clavier du
>   téléphone ; un bouton « Ouvrir le terminal » sur un point qui porte l'id de sa session ; le
>   terminal fermé quand on quitte la vue ou que la page passe en arrière-plan.

## Objectifs, non-objectifs, anti-objectifs

- **Objectifs**
  - Depuis la vue d'une session, ouvrir son terminal, y lire ce qu'elle attend, taper une
    réponse ou choisir une option d'accord ; la session le reçoit comme d'un `claude attach`.
  - Depuis un point du kanban qui attend une réponse dans une session, y arriver en un clic.
  - Le faire depuis le téléphone, avec les touches qui manquent à son clavier et la dictée du
    téléphone.
  - Un terminal qui suit le thème de la page (clair le jour, sombre la nuit) et la police
    Codelia (`docs/vision.md`).
- **Non-objectifs**
  - Un shell libre sur la machine : le serveur ne lance que `claude attach` sur une session de
    la liste.
  - Les sessions interactives (lancées dans un terminal, pas en arrière-plan) : `claude attach`
    ne les ouvre pas.
  - `/voice` à travers ce terminal (voir « La voix »).
  - Garder un terminal vivant entre deux connexions, ou enregistrer ce qui s'y tape.
  - Changer la vue unique (#181, `docs/plans/2026-12-06-vue-unique-design.md`) : elle ne touche
    pas à la vue d'une session, où s'ouvre le terminal.
  - L'accès depuis le bureau : il reste la décision de Gabriel (voir « Au bureau »).
- **Anti-objectifs**
  - Une page qui donne un shell à qui la vole : un téléphone déverrouillé, un cookie capté sur
    un autre port, une faille dans la page.
  - Un terminal qui casse celui de Herdr (le chasser, le laisser durablement à la largeur du
    téléphone).
  - Une page qui ment sur l'état du terminal (« connecté » alors que le lien est tombé).
  - Plus de sollicitations pour Gabriel : la reconnexion à Authelia ne doit pas tomber plus
    d'une fois par demi-journée de travail.

## Ce que l'on sait

### Faits mesurés (06/12, Claude Code 2.1.337)

Sur une session jetable (`claude --bg`, Haiku, supprimée ensuite), deux `claude attach` ouverts
par un script Python sur deux pseudo-terminaux :

- **Plusieurs clients coexistent.** Le second n'a pas chassé le premier : les deux restent
  ouverts et voient la même chose, et ce que tape l'un s'affiche chez l'autre, comme dans tmux.
  Ouvrir le terminal dans la page ne coupe donc pas Herdr.
- **La session prend la taille du dernier client ouvert.** Le premier client en 120 colonnes a
  été redessiné en 50 dès l'ouverture du second en 50. À la fermeture du second, le premier a
  été redessiné en 120 sans rien faire. Conséquence : tant que le terminal du téléphone est
  ouvert, Herdr sur le poste est en 40 à 50 colonnes ; il retrouve sa largeur à la fermeture.
- **Fermer un client ne touche pas la session** : un SIGHUP au processus `claude attach` le
  termine, la session reste vivante (`done idle` ensuite).
- `claude attach` redessine tout l'écran de la session à chaque ouverture : une reconnexion n'a
  besoin d'aucun historique côté serveur.
- `claude attach` accepte l'id court (8 caractères) ou le nom ; « ← » à l'invite vide revient à
  la vue des agents (la liste de toutes les sessions), d'où l'on peut en ouvrir une autre.

### La voix

D'après la documentation de Claude Code (voice dictation) : `/voice` enregistre le micro **de la
machine où tourne Claude Code**, et ne marche pas dans les environnements distants (SSH, Claude
Code sur le web). Dans ce terminal, Claude Code tourne sur le serveur, pas dans le navigateur :

- au bureau, la VM n'a pas de micro : `/voice` ne peut pas marcher ;
- à la maison, ce serait le micro du poste (un casque y est branché, vu par PipeWire), donc
  seulement assis au poste, où Herdr est déjà là. `sox` et `arecord`, que Claude Code demande
  sous Linux, ne sont pas installés aujourd'hui ;
- depuis le téléphone, jamais le micro du téléphone.

Le remplaçant est le champ de saisie du terminal (voir « Téléphone ») : le micro du clavier du
téléphone y dicte une phrase, que « Envoyer » tape dans la session. Sur le poste, la dictée du
système fait de même dans le terminal. Ce n'est pas encore essayé : c'est un des essais de
Gabriel.

### Aujourd'hui dans le code

- `internal/adapters/httpui/server.go` : routes de la page ; `guard` pose la CSP (`connect-src
  'self'`) et refuse une `Origin` d'un autre hôte, ce qui couvre aussi le WebSocket (le
  navigateur envoie toujours `Origin` à l'ouverture d'un WebSocket).
- `internal/adapters/httpui/gate.go` : session signée (cookie `__Host-chef_session-<port>`) et
  clé de page (`X-Chef-Key` ou paramètre `k`, que le plan Authelia prévoyait déjà pour le
  WebSocket). `login_at` est l'heure où **ce serveur** a ouvert la session, pas celle où Gabriel
  s'est authentifié chez Authelia : un retour silencieux d'Authelia (session Authelia encore
  valide) ouvre une session neuve sans mot de passe ni second facteur. Le verrou ne peut donc
  pas s'appuyer sur `login_at`.
- `internal/adapters/httpui/oidc.go` : `oidcLogin` (avec `next`), `oidcCallback`, `exchange`
  (vérifie l'`id_token`, lit `preferred_username` dans userinfo).
- `isLocal` : la requête vient d'un navigateur de la machine elle-même (bouclage, `localhost`,
  sans `X-Forwarded-For`) ; seule condition du lien de secours `/auth/basic`.
- Liste des sessions : `claude agents --json` par `internal/adapters/claudecli` ; `Session.Live()`
  (un `status` est présent), `ShortID`, `Kind` (`background`, `interactive`).
- Les points portent `sessionId` (l'id court, venu de `--session-id`) et `session` (le nom).
- La page route sur le fragment : `#tableau`, `#<sessionId>` pour la vue d'une session.
- Pas de `WriteTimeout` global (plan de la bascule, « Derrière `tailscale serve` ») : les flux
  longs sont déjà prévus.

## Approches considérées

| Approche | Ce qu'elle donne | Verdict |
|---|---|---|
| **Le serveur lance `claude attach <id>` dans un pseudo-terminal, un par terminal ouvert, relié à la page par un WebSocket ; xterm.js embarqué dans le binaire** | Un seul binaire, le contrôle d'accès existant ; `creack/pty` et `coder/websocket` (annoncés dès la phase 1) | **Retenue** (choix de la session de conception : Gabriel a laissé le comment) |
| ttyd ou gotty en processus à part, derrière le serveur | Moins de code à écrire | Écartée : un second serveur à authentifier, surveiller et déployer, alors que tout le contrôle d'accès est dans `claude-chef-ui` |
| Terminaux gardés vivants entre deux connexions (tmux ou tampon côté serveur) | Reprise instantanée | Écartée : `claude attach` redessine tout à l'ouverture (mesuré) ; un terminal vivant sans client garderait Herdr à la largeur du téléphone |

## La conception

### Ce que le serveur lance

- Une seule commande : le binaire `claude` déjà configuré pour `claude agents` (même chemin),
  avec les arguments `attach <id court>`, sans shell entre les deux.
- L'id vient de l'URL, mais le serveur ne le passe qu'après l'avoir retrouvé dans la liste
  courante des sessions (`claude agents --json`) : une session **vivante** (`Live()`) et
  **d'arrière-plan** (`kind` `background`). Il passe alors l'`ShortID` de la liste, pas la
  chaîne reçue. Sinon : refus « session inconnue », « session arrêtée » ou « session
  interactive », journalisé (par un code de fermeture, voir « Le WebSocket »).
- Environnement : celui du serveur, **moins** toute variable `CLAUDE_CHEF_UI_*` (le hash du mot
  de passe est déjà retiré au démarrage, `os.Unsetenv` dans `main.go` ; la règle garde ce
  principe pour les variables à venir), plus `TERM=xterm-256color` et `COLORTERM=truecolor`.
  Dossier de travail : le dossier personnel.
- Taille initiale : celle que la page envoie à l'ouverture (colonnes, lignes), puis à chaque
  redimensionnement (`TIOCSWINSZ`).
- Un processus par terminal ouvert, dans sa propre session Unix (le pseudo-terminal comme
  terminal de contrôle). À la fermeture du WebSocket : fermeture du pseudo-terminal (SIGHUP),
  puis SIGKILL au groupe s'il vit encore après 2 s, et `Wait` pour ne laisser aucun zombie. À la
  fin du processus (`claude attach` qui se termine seul, par exemple la session arrêtée) : le
  serveur ferme le WebSocket avec un code et une raison lisibles par la page.
- Plafond : 4 terminaux ouverts à la fois sur tout le serveur (réglage), au-delà refus « trop de
  terminaux ouverts ». Un onglet oublié ne peut pas en ouvrir cent.
- Arrêt du serveur : tous les terminaux se ferment comme ci-dessus.

### Le WebSocket

- Route : `GET /api/sessions/{id}/terminal`, derrière `guard` et la porte d'authentification
  comme toute l'API ; la clé de page passe en paramètre `k` (un WebSocket ne pose pas d'en-tête),
  comme pour les flux SSE. Taille initiale en paramètres (`cols`, `rows`).
- Messages : binaires dans les deux sens pour les octets du terminal ; texte JSON pour le
  contrôle venu de la page (`{"resize":{"cols":…,"rows":…}}`). Taille d'un message reçu
  plafonnée (64 Kio) ; au-delà, fermeture.
- Ping du serveur toutes les 30 s ; un client muet 60 s est fermé (téléphone mis en veille sans
  fermeture propre).
- Codes de fermeture que la page distingue (codes applicatifs 4xxx) : session terminée, session
  inconnue, arrêtée ou interactive, reconnexion Authelia requise, trop de terminaux, non local,
  erreur du serveur. Un refus en HTTP pendant la poignée de main n'arrive à la page que comme une
  fermeture 1006, sans son statut : pour tous ces refus, le serveur **accepte** la connexion puis
  la ferme aussitôt avec son code et une raison lisible. Seuls restent des refus HTTP ceux de
  `guard` (`Origin`) et de la porte d'authentification (session de page absente ou expirée, clé
  fausse) : la page, qui interroge déjà `/api/sessions`, les voit par là. Le verrou des 12 h vit
  donc dans le gestionnaire du terminal, pas dans la porte.
- Pas de `WriteTimeout` global ; une écriture vers le client a son propre délai (10 s) pour
  qu'un client bloqué ne retienne pas le processus.

### Le verrou : une connexion de moins de 12 h

- Le cookie de session gagne un champ `auth_at` : l'heure d'authentification chez Authelia,
  lue dans le claim `auth_time` de l'`id_token`. Une session sans `auth_at` (ouverte avant ce
  changement) n'en a pas : elle garde la page, mais le terminal lui demande la reconnexion.
- Pour ouvrir un terminal, une session `oidc` doit avoir `maintenant − auth_at` inférieur au
  réglage `-terminal-auth-max-age` (défaut 12 h). Sinon, le WebSocket est refusé avec le code
  « reconnexion Authelia requise ».
- La page, sur ce refus, envoie d'elle-même vers `/auth/login?next=<la vue terminal de la session>&max_age=<réglage>`,
  mais seulement quand Gabriel vient de demander le terminal (onglet choisi, bouton d'un point,
  lien direct ouvert). Une réouverture automatique (retour au premier plan, reconnexion après une
  coupure) ne redirige jamais : elle montre l'état « reconnexion Authelia requise » avec son
  bouton. Garde-fou anti-boucle, comme `LOGIN_MARK` pour la connexion de la page : si un retour
  d'Authelia de moins de 2 minutes est encore refusé, la page s'arrête sur l'état et son bouton,
  et le serveur journalise l'`auth_time` reçu. *(Choix de la session de conception.)*
- Le serveur transmet `max_age` à Authelia, qui redemande mot de passe et second facteur si sa
  propre authentification est plus vieille. Si elle est plus récente, Authelia revient sans rien
  demander, avec un `auth_time` qui suffit : pas de sollicitation inutile.
- Retour : `oidcCallback` ouvre la session avec le nouvel `auth_at` et renvoie vers `next`, la
  vue terminal de la session, qui s'ouvre.
- Une session `basic` (le lien de secours, réservé à `isLocal`) ouvre un terminal sans ce
  verrou, mais seulement si la requête du WebSocket est elle-même `isLocal` : depuis la machine,
  c'est déjà un accès à la machine.
- Mode mot de passe seul (sans OIDC) : terminal seulement pour une requête `isLocal`.
- Mode `-socket` (déprécié, sans TLS ni mot de passe) : le terminal n'existe pas ;
  `-terminal` avec `-socket` refuse de démarrer.
- **À vérifier à l'implémentation** : qu'Authelia (version de nixos-config) rend `auth_time`
  dans l'`id_token` et honore `max_age`. S'il ne rend pas `auth_time`, repli : demander
  `prompt=login` à chaque reconnexion exigée et prendre l'heure du retour comme `auth_at` (une
  reconnexion forcée au plus toutes les 12 h, toujours avec le second facteur).

### Activation

- Option `-terminal` (défaut : désactivée). Désactivée, la route n'existe pas et la page ne
  montre ni l'onglet ni les boutons (le serveur l'annonce dans `/api/sessions` ou un champ de
  configuration lu par la page).
- À la maison, activée par chezmoi au déploiement (accord permanent de Gabriel pour la vue web).
- **Au bureau** : non activée tant que Gabriel ne l'a pas décidé, au moment de l'accès depuis le
  bureau (décision de conformité qui lui revient, `docs/vision.md`).

### Journaux

- Une ligne `slog` à l'ouverture d'un terminal : utilisateur, méthode (`oidc` ou `basic`), âge
  de l'authentification, session (nom et id court), adresse du client (`clientAddr`), taille.
- Une ligne à la fermeture : durée, octets reçus et envoyés, raison (client parti, session
  terminée, ping manqué, arrêt du serveur), code de sortie de `claude attach`.
- Chaque refus avec sa raison (session inconnue, arrêtée, interactive, reconnexion requise,
  plafond, non local).
- Jamais le contenu de ce qui se tape ou s'affiche : un mot de passe tapé dans une session
  finirait dans les journaux.
- Le nombre de terminaux ouverts figure dans chaque ligne d'ouverture et de fermeture.

### La page

- **Onglet** : dans l'en-tête de la vue d'une session (`#session-view`, `.view-head`), une bascule
  « Transcript | Terminal ». Visible seulement pour une session vivante d'arrière-plan, quand le
  serveur a le terminal activé. Choisir « Terminal » ouvre le terminal à la place du transcript,
  sur toute la hauteur ; « Transcript » le ferme.
- **Lien direct** : la vue terminal d'une session a son fragment (par exemple
  `#<sessionId>/terminal`), pour le bouton des points et le retour d'Authelia. Il s'ouvre sur
  l'onglet « Terminal ».
- **Thème** : les couleurs de xterm.js viennent des variables de la page (fond, encre, et une
  palette ANSI accordée au clair et au sombre) ; un changement de `prefers-color-scheme` change
  le thème du terminal ouvert. Jamais un terminal sombre dans une page claire.
- **Police** : `"Codelia", monospace`, nommée seulement ; la mise en page ne dépend pas de ses
  métriques (le Firefox de Gabriel peut la masquer). La taille du terminal se recalcule
  (`FitAddon` ou équivalent) quand la vue change de taille, puis le serveur reçoit `resize`.
- **États**, dans l'en-tête à la place de `#conn` : « connexion… », « connecté »,
  « déconnecté, reconnexion… » (nouvelle tentative avec délai croissant, plafonné à 30 s), « la
  session s'est terminée », « reconnexion Authelia requise » (avec un bouton qui mène à la
  reconnexion, quand la page n'y est pas partie d'elle-même : voir « Le verrou »), « trop de
  terminaux ouverts ». Le terminal ne se dit jamais connecté quand le
  WebSocket ne l'est pas.
- **Fermeture automatique** : quitter la vue de la session (autre session, tableau) ou revenir
  sur « Transcript » ferme le terminal tout de suite. La page passée en arrière-plan
  (`visibilitychange` vers `hidden`) le ferme au bout de 30 s ; revenue au premier plan, elle le
  rouvre (le redessin de `claude attach` rend l'écran tel qu'il est).
- **Focus** : le terminal prend le focus à l'ouverture. Échap, Tab et les flèches vont à la
  session, pas à la page : la page n'intercepte aucune touche quand le terminal a le focus.
- **« ← » vers la vue des agents** : la page ne le bloque pas (la touche sert aussi à éditer la
  saisie). Si Gabriel y va et ouvre une autre session, le terminal montre cette autre session
  alors que l'en-tête garde le nom de la première ; la page ne peut pas le savoir. Accepté,
  dit en une ligne dans l'aide de l'onglet (infobulle) : « le terminal a été ouvert sur
  <session> ».

### Téléphone et écran tactile

- Le terminal prend tout l'écran sous l'en-tête de la session, comme sur la maquette.
- **Rangée de touches** sous le terminal, sur un écran tactile (`pointer: coarse`) : Échap, ↑, ↓,
  Entrée, Tab, ⇧Tab, Ctrl C, 1, 2, 3. Elle défile de côté si elle déborde. Chaque touche envoie sa
  séquence au terminal, sans fermer le clavier du téléphone s'il est ouvert.
- **Champ de saisie** sous la rangée : on y écrit une phrase avec la correction du téléphone, ou
  on la dicte avec le micro du clavier. « Envoyer » (ou Entrée dans le champ) colle le texte dans
  la session comme un collage (`paste` de xterm.js, qui respecte le collage entre crochets si la
  session l'a demandé, pour qu'un texte de plusieurs lignes ne parte pas ligne par ligne), puis
  envoie Entrée, et vide le champ. Sur le poste aussi, le champ est là, replié derrière un bouton :
  il sert à la dictée du système.
- La largeur du téléphone redessine la session pour tous ses clients, Herdr compris, tant que le
  terminal est ouvert (mesuré) ; la fermeture automatique la rend.

### Depuis un point du kanban

- Un point ouvert qui porte un `sessionId` dont la session est vivante et d'arrière-plan gagne un
  bouton « Ouvrir le terminal », à côté de « où répondre ». Il mène à la vue terminal de cette
  session (lien direct), en passant par Authelia si le verrou l'exige.
- Pour tout type de point (`approval`, `question`, `decision`…) : le bouton dit seulement où
  aller ; répondre sur la page reste possible pour les points qui l'acceptent.
- Ce rendu est celui des points (`pointCard`) que la vue unique garde tel quel : celle des deux
  PR qui fusionne en second s'accorde avec l'autre.

### Sécurité, en résumé

| Qui | Avec quoi | Peut-il ouvrir un terminal ? |
|---|---|---|
| Gabriel, page ouverte depuis moins de 12 h d'authentification Authelia | session + clé | Oui |
| Gabriel, authentification Authelia plus vieille | session + clé | Après Authelia (mot de passe et second facteur si Authelia les redemande) |
| Quelqu'un avec le téléphone déverrouillé de Gabriel, page ouverte | session + clé | Seulement dans les 12 h qui suivent la dernière authentification de Gabriel ; au-delà, il lui faut son mot de passe et son second facteur |
| Un service sur un autre port du même hôte (bureau, `localhost`) | le cookie | Non : sans la clé de page, refusé (comme toute l'API) |
| Un script injecté dans la page | la clé, la session | Ne devrait plus s'exécuter : la CSP n'admet plus de script en ligne (voir « Durcir la CSP »). S'il s'exécutait quand même, oui, tant que le verrou est ouvert. Autres défenses : textes des données en `textContent` (aucun `innerHTML` de données aujourd'hui, vérifié par la relecture), `connect-src 'self'` (pas de WebSocket ailleurs) |
| Une autre page web | rien | Non : `Origin` refusée, cookie `SameSite=Lax`, clé absente |
| Un compte local sur la machine | `localhost` | Le lien de secours demande le mot de passe ; un compte local qui a la machine a déjà tout |

Le serveur ne lance jamais autre chose que `claude attach` sur une session de la liste ; mais
une session Claude Code exécute des commandes : ce terminal reste un accès à la machine, et le
verrou est là pour ça.

### Durcir la CSP

Aujourd'hui `script-src 'self' 'unsafe-inline'` (`server.go`, figé par un test de
`server_test.go`) : tout le code de la page tient dans un `<script>` en ligne
(`page/index.html`), et la page de retour de connexion (`returnTemplate`, `gate.go`) en a un
aussi. Un script injecté par un défaut d'échappement s'exécuterait.

- Le code de la page sort dans un fichier embarqué servi par le serveur (par exemple
  `/app.js`, `Cache-Control` comme la police), chargé par `<script src>`.
- Le script de la page de retour sort de même dans un fichier, ou s'admet par son empreinte
  (`'sha256-…'`) dans la CSP de cette seule réponse ; le bloc `<script type="application/json">`
  n'est pas exécuté et ne demande rien.
- `script-src 'self'` sans `'unsafe-inline'` sur toutes les réponses ; le test qui fige la CSP
  suit. Les gestionnaires d'événements écrits dans le HTML (`onclick="…"`) n'ont plus cours : à
  vérifier qu'il n'en reste aucun.
- `style-src 'unsafe-inline'` reste (xterm.js et la page posent des styles en ligne) : un style
  injecté ne donne pas de shell.
- Aucun changement visible ; `page_test.mjs` charge le code depuis son nouveau fichier.
- Cette PR passe en tête du chantier : le terminal n'est activé nulle part avant elle.

### Dépendances

- `github.com/creack/pty` : le pseudo-terminal (Linux ; le serveur ne vise que Linux).
- `github.com/coder/websocket` : le WebSocket côté serveur (contexte, ping, plafond de message,
  compression désactivée).
- xterm.js et son module d'ajustement à la taille (`@xterm/xterm`, `@xterm/addon-fit`, licence
  MIT), version exacte figée, fichiers embarqués dans le binaire et servis par le serveur
  (`script-src 'self'` les admet, aucun CDN), avec leur licence servie comme celle d'Inter. Leur
  CSS va dans la page (`style-src 'unsafe-inline'` l'admet déjà).
- À noter dans `CLAUDE.md` (dépendances hors bibliothèque standard).

## Essais de Gabriel

À la maison, une fois déployé :

1. Sur le poste, ouvrir le terminal d'une session en cours depuis la page, y taper une réponse,
   la voir arriver dans la session (et dans Herdr si elle y est ouverte).
2. Depuis un point d'accord sur le kanban, « Ouvrir le terminal », donner l'accord.
3. Depuis le téléphone, par le tailnet (`tailscale serve`) : même chose, avec la rangée de
   touches et une phrase dictée dans le champ.
4. `/voice` dans le terminal du poste : attendu, ne marche pas sans `sox` (et au mieux avec le
   micro du poste) ; à confirmer pour l'écrire dans la doc.
5. Au bureau, quand Gabriel décidera de l'y activer : les mêmes essais, `/voice` attendu
   impossible.

## Laissé à l'implémentation

- Le découpage en PR, sauf la première, fixée : (0) durcir la CSP (voir plus haut). Proposition
  pour la suite : (1) serveur : route WebSocket, pseudo-terminal, plafond,
  journaux, option `-terminal`, tests par un faux `claude` ; (2) le verrou : `auth_at`,
  `max_age`, refus et retour, tests contre le faux Authelia des tests OIDC ; (3) la page : xterm.js
  embarqué, onglet, thème, états, fermeture automatique, lien direct ; (4) téléphone : rangée de
  touches et champ de saisie ; (5) bouton sur les points ; (6) déploiement à la maison (chezmoi).
- Les noms (fragment de la vue terminal, champs, fonctions, codes de fermeture).
- Les tests : processus enfant tué à la fermeture du WebSocket (pas de zombie), environnement
  nettoyé, refus de chaque cas (session inconnue, arrêtée, interactive, verrou, non local,
  plafond, `Origin`, clé), redimensionnement, ping manqué ; côté page, les états et la fermeture
  automatique dans `page_test.mjs`.
- La version de xterm.js et la palette ANSI claire et sombre.
- L'entrée de `CHANGELOG.md`, le README (option `-terminal`, `-terminal-auth-max-age`).
- Le WebSocket à travers `tailscale serve` et en HTTP/2 : à essayer pour de vrai (la mesure de
  la bascule n'a couvert que les SSE).
