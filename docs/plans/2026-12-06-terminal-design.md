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
>   second facteur), puis revient au terminal : **à trancher**, la mesure du 06/12 montre qu'Authelia peut ne redemander que le mot de passe (« Mesure d'Authelia », point `terminal-2fa-frais`). Le reste de la page ne change pas. Le lien de
>   secours par mot de passe, réservé à la machine elle-même, n'est pas concerné. Écartés : rien
>   de plus que la session de la page (30 jours glissants) ; un second facteur à chaque terminal.
> - **Placement** (point `terminal-placement`, option A) : un onglet « Transcript | Terminal »
>   dans l'en-tête de la vue d'une session ; le terminal prend toute la hauteur. Écartés : l'écran
>   partagé avec le transcript, le panneau par-dessus la page.
> - **Scripts injectés** (point `terminal-csp`, « durcir ») : avant d'activer le terminal, la CSP
>   n'admet plus de script en ligne (`'unsafe-inline'` retiré de `script-src`). Écarté : garder
>   la politique actuelle et ne compter que sur l'échappement des textes.
> - **Expiration pendant un terminal ouvert** (point `terminal-expiration`, option 1, confirmée
>   dans la session) : le terminal est coupé à l'heure exacte où les 12 h expirent, avec
>   « reconnexion Authelia requise ». Écartée : une durée maximale par terminal.
> - **Preuve du second facteur** (point `terminal-2fa`, option 1, confirmée dans la session) :
>   exiger `amr` ou `acr` montrant un second facteur, si Authelia le rend. Écarté : se fier à la
>   seule politique d'Authelia.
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
- L'URL porte l'id long de la session (l'UUID, `sessionId`), comme la route du transcript et le
  fragment de la page. Le serveur ne lance rien avant d'avoir retrouvé cet id dans la liste
  courante des sessions (`claude agents --json`) : une session **vivante** (`Live()`) et
  **d'arrière-plan** (`kind` `background`). Il passe alors l'`ShortID` de la liste, jamais la
  chaîne reçue. Une session sans `ShortID` dans la liste n'a pas de terminal (refus « session
  inconnue »). Autres refus : « session arrêtée », « session interactive », journalisés (par un
  code de fermeture, voir « Le WebSocket »).
- Environnement : une **liste blanche** prise dans celui du serveur (`HOME`, `USER`, `LOGNAME`,
  `PATH`, `SHELL`, `LANG` et `LC_*`, `XDG_RUNTIME_DIR`, `XDG_CONFIG_HOME`, `XDG_STATE_HOME`,
  `XDG_DATA_HOME`, `XDG_CACHE_HOME`), plus `TERM=xterm-256color` et `COLORTERM=truecolor`. Rien
  d'autre ne passe, ni les variables du serveur ni celles qu'on lui ajoutera ; si `claude attach`
  en demande une de plus, elle s'ajoute à la liste. Dossier de travail : le dossier personnel.
- Taille initiale : celle que la page envoie à l'ouverture (colonnes, lignes), puis à chaque
  redimensionnement (`TIOCSWINSZ`). Colonnes et lignes sont des entiers de 1 à 1000 ; une valeur
  absente, nulle, négative, plus grande ou non entière, ou un message de contrôle JSON mal formé,
  ferme la connexion (code « erreur de la page », journalisé).
- Un processus par terminal ouvert, dans sa propre session Unix (le pseudo-terminal comme
  terminal de contrôle). À la fermeture du WebSocket : fermeture du pseudo-terminal (SIGHUP),
  puis SIGKILL au groupe s'il vit encore après 2 s, et `Wait` pour ne laisser aucun zombie.
- Fin du processus `claude attach` de lui-même : ce n'est pas forcément la fin de la session
  (Ctrl+Z dans `claude attach` le termine, la session continue). Le serveur relit alors la liste
  des sessions : session encore vivante, code « terminal fermé, la session continue » ; sinon,
  code « session terminée ». La page dit l'un ou l'autre, jamais « terminée » à tort.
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
  fermeture propre), ce qui libère sa place sous le plafond (testé).
- `coder/websocket` : `Accept` sans `InsecureSkipVerify` ni `OriginPatterns` (son contrôle
  d'origine par défaut, même hôte, s'ajoute à celui de `guard`), compression désactivée.
- Codes de fermeture que la page distingue (codes applicatifs 4xxx) : session terminée, terminal
  fermé (la session continue), session inconnue, arrêtée ou interactive, reconnexion Authelia
  requise, session de page plus valide, trop de terminaux, erreur de la page, erreur du serveur. Un refus en HTTP pendant la poignée de main n'arrive à la page que comme une
  fermeture 1006, sans son statut : pour tous ces refus, le serveur **accepte** la connexion puis
  la ferme aussitôt avec son code et une raison lisible. Seuls restent des refus HTTP ceux de
  `guard` (`Origin`) et de la porte d'authentification (session de page absente ou expirée, clé
  fausse) : la page, qui interroge déjà `/api/sessions`, les voit par là. Le verrou des 12 h vit
  donc dans le gestionnaire du terminal, pas dans la porte : la porte lui passe, par le contexte
  de la requête, la méthode (`oidc` ou `basic`) et les champs de la session validée.
- Pas de contrôle « local » propre au terminal : la porte refuse déjà une session `basic` hors
  de la machine (`refuse`, `basic_not_local`) et n'admet le mot de passe seul qu'en local
  (`authenticate`). Une requête qui arrive au terminal en `basic` est donc locale.
- Pas de `WriteTimeout` global ; une écriture vers le client a son propre délai (10 s) pour
  qu'un client bloqué ne retienne pas le processus.

### Le verrou : une connexion de moins de 12 h

- Le cookie de session gagne un champ `auth_at` : l'heure d'authentification chez Authelia,
  lue dans le claim `auth_time` de l'`id_token`. Une session sans `auth_at` (ouverte avant ce
  changement) n'en a pas : elle garde la page, mais le terminal lui demande la reconnexion.
- Pour ouvrir un terminal, une session `oidc` doit avoir `maintenant − auth_at` qui ne dépasse
  pas le réglage `-terminal-auth-max-age` (défaut 12 h). Sinon, le WebSocket est refusé avec le code
  « reconnexion Authelia requise ».
- **Pendant qu'il est ouvert**, le serveur revérifie chaque minute les champs de la session
  validée à l'ouverture (expiration, plafond de 90 jours, utilisateur admis, empreinte du mot de
  passe pour `basic`) et ferme le terminal (code « session de page plus valide ») s'ils ne
  passent plus. À l'expiration du verrou lui-même (`auth_at` + réglage), le terminal est
  **coupé à cette heure exacte** (décision de Gabriel) : code « reconnexion Authelia requise » ;
  la page montre l'état et son bouton, sans partir d'elle-même chez Authelia, et rouvre le
  terminal au retour. Une reconnexion dans un autre onglet n'invalide pas un terminal ouvert : la session
  est sans état côté serveur, l'ancien cookie reste valide jusqu'à ses propres bornes ; les autres
  onglets relisent la nouvelle clé dans `localStorage` et ne tombent pas en `key_mismatch` au
  prochain appel ; un terminal ouvert garde la connexion validée avec l'ancienne.
- **Preuve du second facteur** (décision de Gabriel) : exiger dans la réponse d'Authelia un
  `amr` ou `acr` montrant un second facteur, en plus de l'âge, si Authelia le rend (mesure de la
  PR 1) ; s'il ne le rend pas, la politique `two_factor` d'Authelia reste la garantie et le
  serveur journalise l'absence. Le contrôle se fait dans `oidcCallback`, pour **tout** retour
  d'Authelia (connexion ordinaire comme voie du terminal) : `auth_at` n'est posé que si la preuve
  du second facteur est présente, ou absente parce qu'Authelia ne la fournit pas du tout (ce que
  la mesure de la PR 1 établit, et que le journal redit à chaque retour). Une réponse qui fournit
  `amr` ou `acr` sans second facteur laisse `auth_at` vide : la page s'ouvre, pas le terminal.
- La page, sur ce refus, envoie d'elle-même vers `/auth/login?next=<la vue terminal de la session>&terminal=1`,
  mais seulement quand Gabriel vient de demander le terminal (onglet choisi, bouton d'un point,
  lien direct ouvert). Une réouverture automatique (retour au premier plan, reconnexion après une
  coupure) ne redirige jamais : elle montre l'état « reconnexion Authelia requise » avec son
  bouton. Garde-fou anti-boucle, comme `LOGIN_MARK` pour la connexion de la page : si un retour
  d'Authelia de moins de 2 minutes est encore refusé, la page s'arrête sur l'état et son bouton,
  et le serveur journalise l'`auth_time` reçu. *(Choix de la session de conception.)*
- `terminal=1` ne fait que demander la voie du terminal : la valeur de `max_age` n'est **jamais**
  lue de la requête, le serveur la fixe seul (le réglage). *(Mesure du 06/12 : `max_age=0` a échoué
  chez Authelia, un `max_age` positif n'est pas essayé ; la PR 2 envoie `prompt=login` à la place,
  voir « Mesure d'Authelia ».)* Dans la forme prévue au départ, il l'envoie à Authelia, qui redemande
  mot de passe et second facteur si sa propre authentification est plus vieille ; si elle est
  plus récente, Authelia revient sans rien demander, avec un `auth_time` qui suffit : pas de
  sollicitation inutile. Le cookie de connexion chiffré (`loginState`, `oidc.go`) note que cette
  voie a été demandée.
- Retour : `oidcCallback` vérifie que l'`id_token` porte `auth_time` ; un `auth_time` dans le
  futur (au-delà d'une minute de décalage d'horloge) est refusé : `auth_at` reste vide et le
  journal le dit. Sinon il pose `auth_at` à cette valeur (bornée à maintenant), et vérifie lui-même, pour une connexion de la voie du terminal, que
  `maintenant − auth_time` ne dépasse pas le réglage (sinon, `auth_at` reste posé, le terminal
  refusera, et la ligne de journal le dit). Puis il ouvre la session et renvoie vers `next`, la
  vue terminal de la session, qui s'ouvre. Une connexion ordinaire de la page pose aussi
  `auth_at` depuis `auth_time` quand il est présent.
- Une session `basic` (le lien de secours, réservé à la machine par la porte) ouvre un terminal
  sans ce verrou : depuis la machine, c'est déjà un accès à la machine.
- Mode `-socket` (déprécié, sans TLS ni mot de passe) : le terminal n'existe pas ;
  `-terminal` avec `-socket` refuse de démarrer.
- **Mesuré avant la PR du verrou** (résultat : « Mesure d'Authelia » ci-dessous ; ce qui suit est
  la grille de lecture prévue) : ce qu'Authelia (version de nixos-config)
  rend pour ce client : `auth_time` dans l'`id_token`, `amr` et `acr`, et s'il honore `max_age`
  et `prompt=login`. S'il ne rend pas `auth_time`, repli : la voie du terminal demande
  `prompt=login`, `loginState` le note, et **seul** un retour de cette voie peut poser
  `auth_at` à l'heure du retour ; une connexion ordinaire sans `auth_time` laisse `auth_at`
  vide (un retour silencieux d'Authelia, sans mot de passe ni second facteur, ne doit jamais
  dater une authentification à maintenant). S'il rend `auth_time` mais **ignore `max_age`**
  (il revient sans redemander, avec un `auth_time` trop vieux, et le terminal ne s'ouvrirait plus
  jamais après 12 h), la voie du terminal demande aussi `prompt=login`, avec les mêmes règles.

### Mesure d'Authelia (PR 1, faite le 06/12/2026 à 23 h 47, heure de Paris)

Un binaire d'essai jetable (supprimé depuis ; il ne journalisait que les noms des claims, `amr`,
`acr` et l'âge d'`auth_time`) a fait trois connexions réelles de Gabriel, par l'URL tailnet, avec
le client `claude-chef-ui-desktop-gab`. Les observations d'Authelia viennent de la réponse de
Gabriel (« a rien, b mot de passe mais fail, c mot de passe et ok ») ; le reste, du journal de la
sonde, lu par la session.

| Connexion | Ce qu'Authelia a demandé (réponse de Gabriel) | Résultat (journal de la sonde) |
| --- | --- | --- |
| ordinaire | rien | `id_token` reçu, `auth_time` vieux de 1 min 2 s |
| `max_age=0` | le mot de passe, puis un échec (cause non relevée) | aucun retour n'est arrivé au serveur |
| `prompt=login` | le mot de passe, puis « ok » ; **non établi** : s'il a aussi saisi un second facteur | `id_token` reçu, `auth_time` de 2 s |

- Claims de l'`id_token` : `amr at_hash aud auth_time azp exp iat iss jti nonce sub`. Pas d'`acr`
  dans le jeton ; la découverte n'annonce aucune `acr_values_supported`. `auth_time` et `amr` sont
  rendus.
- `auth_time` suit l'authentification réelle : il reste vieux quand Authelia revient sans rien
  demander, et repart à l'heure du mot de passe après `prompt=login`.
- `amr` vaut `[pwd kba pop swk user pin mfa]` dans les deux retours. Il **semble** porter les
  méthodes de la session Authelia plutôt que de la dernière saisie (rien ne l'établit : le second
  facteur n'a pas été mesuré après son expiration). Si c'est le cas, `mfa` prouve qu'un second
  facteur a eu lieu dans la session Authelia en cours, pas qu'il vient d'être redonné.
- `prompt_values_supported` : `consent login none select_account`. `max_age` avec une valeur
  positive (celle du réglage) n'a pas été essayé ; `max_age=0` a échoué.

**La décision de Gabriel sur le second facteur n'est pas tenue telle quelle** : elle disait
« mot de passe et second facteur » au-delà de 12 h. Si `amr` décrit la session Authelia, `prompt=login`
ne redemande que le mot de passe et le `mfa` de `amr` peut dater de bien plus de 12 h. C'est un
changement de portée à trancher par Gabriel (point `terminal-2fa-frais`) : option 1, mot de passe
de moins de 12 h et second facteur déjà présent dans la session Authelia ; option 2, second
facteur frais à chaque ouverture, ce qu'Authelia n'offre pas par la requête (aucune
`acr_values_supported`) et qui demande soit sa configuration, soit un second facteur propre à ce
serveur. La PR 2 se construit sur l'option 1 en attendant.

Conséquence pour la PR 2 : `auth_time` existe, donc `auth_at` en vient. La voie du terminal
(`terminal=1`) demande `prompt=login`, **par défaut** et faute de mesure d'un `max_age` positif
(`max_age=0` a échoué : le repli du document pour un `max_age` ignoré n'est pas ce qui a été
observé, mais il mène au même choix). Seul un retour de cette voie peut rafraîchir `auth_at` au-delà
de 12 h ; une connexion ordinaire de moins de 12 h l'ouvre aussi, avec l'`auth_at` tiré de son
`auth_time` (un retour silencieux d'Authelia donne un `auth_time` vieux, jamais « maintenant »).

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
  plafond, erreur de la page) ; chaque fermeture par la revérification ou l'expiration du
  verrou.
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
  « déconnecté, reconnexion… » (nouvelle tentative avec délai croissant, plafonné à 30 s, **seulement**
  sur une coupure réseau ; aucune nouvelle tentative sur un code applicatif 4xxx : reconnexion
  requise, session de page plus valide, trop de terminaux, session finie ou inconnue), « la
  session s'est terminée », « terminal fermé, la session continue » (avec « Rouvrir »),
  « reconnexion Authelia requise » (avec un bouton qui mène à la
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

- Un point porte l'id **court** de sa session (`sessionId`, 8 caractères, venu de
  `--session-id`), alors que la page route sur l'id long (UUID). La page résout l'un en l'autre
  par la liste des sessions qu'elle interroge déjà (`/api/sessions`, champ `shortId` à côté de
  `sessionId`). Un point ouvert dont l'id court correspond à une session vivante et
  d'arrière-plan de cette liste gagne un bouton « Ouvrir le terminal », à côté de « où
  répondre ». Pas de correspondance (point sans `sessionId`, session absente de la liste,
  arrêtée, interactive, ou sans `shortId`) : pas de bouton. Le bouton mène à la vue terminal de
  la session (lien direct, id long), en passant par Authelia si le verrou l'exige.
- Pour tout type de point (`approval`, `question`, `decision`…) : le bouton dit seulement où
  aller ; répondre sur la page reste possible pour les points qui l'acceptent.
- Ce rendu est celui des points (`pointCard`) que la vue unique garde tel quel : celle des deux
  PR qui fusionne en second s'accorde avec l'autre.

### Sécurité, en résumé

| Qui | Avec quoi | Peut-il ouvrir un terminal ? |
|---|---|---|
| Gabriel, page ouverte depuis moins de 12 h d'authentification Authelia | session + clé | Oui |
| Gabriel, authentification Authelia plus vieille | session + clé | Après Authelia (le mot de passe ; le second facteur seulement si Authelia le redemande : voir « Mesure d'Authelia ») |
| Quelqu'un avec le téléphone déverrouillé de Gabriel, page ouverte | session + clé | Seulement dans les 12 h qui suivent la dernière authentification de Gabriel ; au-delà, il lui faut son mot de passe, et son second facteur seulement si celui de la session Authelia a expiré (à trancher : voir « Mesure d'Authelia ») |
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
  (`TestSecurityHeaders`, `server_test.go`) suit. Les gestionnaires d'événements écrits dans le
  HTML (`onclick="…"`) n'ont plus cours : aucun aujourd'hui dans `index.html` (vérifié le 06/12),
  un test le garde.
- `isShell` (`gate.go`) laisse passer sans session la page, le favicon et la police : `/app.js`
  (et plus tard les fichiers de xterm.js) y entrent, sinon une page non connectée reçoit un 401
  sur son script et reste blanche sans partir vers la connexion. Test : `/app.js` servi sans
  session.
- `page_test.mjs` extrait aujourd'hui le script en ligne de `index.html` (ligne 8) : il lit
  désormais `app.js`.
- `connect-src 'self'` doit couvrir le `wss://` de même origine (CSP de niveau 3 ; d'anciens
  Safari ne le faisaient pas) : à essayer sur le téléphone de Gabriel avec la PR de la page ; si
  le WebSocket y est bloqué, la CSP de la page ajoute `wss://<hôte de la requête>`.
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

- Les noms (fragment de la vue terminal, champs, fonctions, codes de fermeture).
- La version de xterm.js et la palette ANSI claire et sombre.
- Le découpage ci-dessous, sauf la PR 0 (en tête, décision de Gabriel) et la règle « pas de
  terminal activable sans verrou ».

## Découpage en PR

Dans cet ordre ; chaque PR tient seule, tests d'abord. Le terminal n'est activable (`-terminal`)
qu'à partir de la PR 2, qui contient déjà le verrou.

0. **Durcir la CSP** (section du même nom). Fichiers : `page/index.html` → `page/app.js`,
   `server.go` (route, CSP), `gate.go` (`isShell`, page de retour `returnTemplate`),
   `page_test.mjs`. Tests : `TestSecurityHeaders` sans `'unsafe-inline'` ; `/app.js` servi sans
   session ; aucun `on…=` dans `index.html` ; la page de retour fonctionne (test OIDC existant).
   Fini quand la page marche comme avant, servie avec la nouvelle CSP, en local et par le tailnet.
1. **Mesurer Authelia** (pas une PR de code : une note dans ce document) : `auth_time`, `amr`,
   `acr`, `max_age`, `prompt=login` pour ce client, avec un `id_token` réel obtenu par Gabriel
   (le jeton ne passe jamais dans un transcript : seule la liste des claims présents y est
   notée).
2. **Le verrou et le serveur du terminal.** Fichiers : `session.go` (`auth_at`), `oidc.go`
   (`loginState`, `max_age` ou `prompt=login`, `auth_time`, preuve du second facteur selon le
   point `terminal-2fa`), `gate.go` (champs de session dans le contexte), un nouveau fichier du
   terminal dans `httpui` (route, `Accept`, codes de fermeture, revérification, expiration),
   un adaptateur du pseudo-terminal (`internal/adapters/pty` ou équivalent, derrière un port du
   domaine : lancer, écrire, lire, redimensionner, fermer), `server.go` (route, dépendances),
   `cmd/claude-chef-ui/main.go` (`-terminal`, `-terminal-auth-max-age`, refus avec `-socket`).
   Essai avec le vrai `claude` de la liste blanche d'environnement (`CLAUDE_CONFIG_DIR`,
   `TMPDIR` et toute variable qu'il lui faudrait). Tests, avec un faux `claude`
   (script qui écrit sa taille et ce qu'il reçoit) et le faux Authelia des tests OIDC : chaque
   refus (inconnue, arrêtée, interactive, sans `shortId`, verrou, plafond, `Origin`, clé) ;
   bornes de `cols`, `rows` et du JSON de contrôle ; liste blanche d'environnement ; processus
   tué et attendu à la fermeture (pas de zombie) ; place libérée par un ping manqué ; fin de
   `claude attach` avec session vivante ou finie ; coupure à l'expiration du verrou et à la
   revérification ; `auth_at` jamais daté à maintenant hors de la voie `prompt=login` ; `max_age`
   ignoré s'il vient de la requête. Fini quand un client WebSocket de test tape dans le faux
   `claude` à travers la porte, et que tous les refus ont leur code.
3. **La page : terminal de base.** xterm.js et son module d'ajustement embarqués (et dans
   `isShell`), licence servie, onglet « Transcript | Terminal », WebSocket, états et codes,
   redirection vers Authelia avec garde-fou. Tests `page_test.mjs` : chaque état, pas de
   redirection sur une réouverture automatique, garde-fou anti-boucle. Fini quand Gabriel peut,
   sur le poste, taper dans une session depuis la page (premier essai).
4. **Thème et police** : palette claire et sombre, bascule avec `prefers-color-scheme`,
   `"Codelia", monospace`, recalcul de la taille. Fini quand le terminal suit le thème de la page
   sans recharger.
5. **Fermeture automatique et lien direct** : fragment de la vue terminal, fermeture en quittant
   la vue, `visibilitychange`. Tests `page_test.mjs`. Fini quand Herdr retrouve sa largeur dès
   que le terminal du téléphone se ferme.
6. **Téléphone** : rangée de touches, champ de saisie (collage puis Entrée). Fini à l'essai sur
   le téléphone de Gabriel par le tailnet (CSP `wss://` à vérifier là).
7. **Bouton sur les points** : résolution id court → id long, conditions d'affichage. Tests
   `page_test.mjs` pour chaque cas sans bouton.
8. **Déploiement à la maison** (chezmoi, `-terminal`) et essais de Gabriel.

Dans chaque PR visible : son entrée de `CHANGELOG.md` ; le README avec la PR 2 (options
`-terminal`, `-terminal-auth-max-age`). Le WebSocket à travers `tailscale serve` et en HTTP/2 est
à essayer pour de vrai avec la PR 3 (la mesure de la bascule n'a couvert que les SSE).
Non lus pendant la conception : le code de `coder/websocket` et de `creack/pty`.

## Notes de la PR 3 (la page)

- **CSP et xterm.js** : xterm injecte des éléments `<style>`. Retirer un jour `'unsafe-inline'` de
  `style-src` casserait le terminal (`style-src 'self'` ne sert que sa feuille de style
  `/vendor/xterm-5.5.0.css`).
- **Collage** : le serveur ferme en 1009 au-delà de 64 Kio par message ; la page découpe ce qu'elle
  envoie en morceaux de 32 Kio.
- **Soupçon, non traité** : un 401 ou un 429 à la poignée de main (session de page expirée, limite)
  arrive au navigateur comme une fermeture 1006 sans code lisible ; la page reprend alors toutes
  les 30 s au plus, sans le dire. À reprendre si cela se voit à l'usage (sonder `/api/sessions`
  avant une reprise, par exemple).
- **`-terminal` exige `-oidc-issuer`** : sans OIDC, la porte (`Auth.Wrap`) ne passe pas `termAuth` et
  chaque terminal serait refusé en 4007.
