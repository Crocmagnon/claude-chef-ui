# Connexion par Authelia (OpenID Connect)

Décision de Gabriel (05/12, relayée par le chef, décidée) : la vue web s'authentifie auprès de son
Authelia (`https://auth.srv-1.augendre.info`) comme client OpenID Connect, directement dans le
binaire. Pourquoi : sur son téléphone, la basic auth lui est redemandée après chaque période
d'inactivité ; une session longue en cookie règle ce problème, et le même binaire fonctionne sur
toute machine qui joint Authelia (desktops perso, serveur du bureau). Authelia est public, donc
joignable hors du tailnet.

Ce travail arrive **par-dessus le serveur sans Caddy** (PR #86, tâche 2.12 du plan de la phase 2) :
TLS autosigné, basic auth (`CLAUDE_CHEF_UI_HASH`), journal d'accès et `guard` restent tels quels.
La basic auth reste en secours.

## Résumé

- Flux *authorization code* + PKCE (S256) + `state` + `nonce`, client confidentiel
  (`client_secret_basic`), écrit avec la bibliothèque standard seule.
- Une session de 30 jours glissants dans un cookie signé (`__Host-chef_session`, `Secure`,
  `HttpOnly`, `SameSite=Lax`), plafonnée à 90 jours ; elle survit aux redémarrages du serveur.
- Entrée : politique Authelia `group:admins`, puis liste d'utilisateurs côté serveur (`gaugendre`).
- Un client Authelia par machine (`claude-chef-ui-desktop-gab`, `…-framework-gab`, `…-bureau`) ;
  dans nixos-config, seulement l'empreinte pbkdf2 du secret ; le secret en clair dans les dotfiles
  (git-crypt) et Bitwarden.
- Sans configuration OIDC, le serveur se comporte exactement comme aujourd'hui (basic auth seule).

## Flux

```
navigateur ── GET / (sans cookie) ──────────────► claude-chef-ui
           ◄── 302 /auth/login?next=/ ───────────
           ── GET /auth/login ───────────────────►  tire state, nonce, verifier ;
           ◄── 302 Authelia /authorize + cookie __Host-chef_login (10 min)
           ── passkey sur Authelia (ou rien : session Authelia déjà ouverte) ──►
           ◄── 302 https://<Host>/auth/callback?code=…&state=… ──
           ── GET /auth/callback ────────────────►  vérifie state (cookie) ;
                                                    POST /api/oidc/token (code + verifier, secret)
                                                    contrôle id_token (iss, aud, exp, nonce)
                                                    GET /api/oidc/userinfo (preferred_username, groups)
                                                    contrôle sub et utilisateur autorisé
           ◄── 302 next + cookie __Host-chef_session ──
```

- **Découverte** : `/.well-known/openid-configuration` de l'issuer, lue au premier besoin puis
  gardée en mémoire ; un échec n'empêche pas le serveur de démarrer (la basic auth doit marcher
  quand Authelia est injoignable), il est journalisé et retenté à la connexion suivante.
- **`redirect_uri`** : `https://<Host de la requête>/auth/callback`. Pas de liste côté serveur :
  Authelia refuse toute URI qui n'est pas déclarée pour le client, c'est lui le contrôle.
- **`response_mode=query`** (pas `form_post` : un POST venu d'`auth.srv-1` porterait une `Origin`
  étrangère que `guard` refuse).
- **Scopes** : `openid profile groups`.
- **Contrôle du jeton** : l'`id_token` est reçu directement du point de jeton, en TLS vérifié
  (certificats système) ; OpenID Connect Core § 3.1.3.7, point 6, autorise alors à se fier à TLS au
  lieu de la signature. On vérifie `iss`, `aud` (contient le `client_id`), `exp`, `nonce` ; pas de
  JWKS ni de bibliothèque JOSE. Les claims d'identité viennent de `userinfo` (Authelia 4.39 ne les
  met plus dans l'`id_token` par défaut), dont le `sub` doit égaler celui de l'`id_token`.
- **Pas de jeton de rafraîchissement** : le serveur ne garde ni `access_token` ni `refresh_token`
  après la connexion ; la durée de la session est celle du cookie (ci-dessous).
- **Client HTTP** vers Authelia : `http.ProxyFromEnvironment` (suit `HTTPS_PROXY` s'il est
  défini), délai de 10 s.
- **Dépendances** : aucune nouvelle (décision durable du 04/12 : bibliothèque standard, plus
  sqlite et `x/crypto`). `go-oidc` + `x/oauth2` (ce qu'utilise reader-hub) ne sont pas nécessaires
  pour ce flux.

## Le cookie de session

- **Nom** `__Host-chef_session` : le préfixe impose `Secure`, `Path=/` et l'absence de `Domain`,
  donc un cookie par hôte (`localhost:8743` et `desktop-gab.….ts.net` se connectent chacun une fois).
- **Attributs** : `Secure` (le serveur ne parle que HTTPS, en direct ou derrière `tailscale serve`),
  `HttpOnly` (la page n'a pas à le lire), `SameSite=Lax` (le retour d'Authelia est une navigation
  GET intersite : `Strict` perdrait le cookie de connexion ; `Lax` suffit, la page n'écrit que par
  des requêtes de même origine, que `guard` contrôle déjà).
- **Contenu** : `base64url(JSON).base64url(HMAC-SHA-256)` avec `{v, user, sub, method, auth_time,
  exp}` ; ni jeton ni secret. La clé (32 octets) vit dans `$XDG_STATE_HOME/claude-chef-ui/session.key`
  (0600, dossier 0700, à côté du certificat), créée au premier démarrage puis réutilisée : la
  session survit aux redéploiements. **Tout révoquer** : supprimer le fichier et redémarrer.
- **Durée** : 30 jours glissants. Une requête authentifiée dont le cookie a plus de 24 h le
  réémet (nouvel `exp` à 30 jours) ; au-delà de 90 jours depuis `auth_time`, il n'est plus
  réémis : retour par Authelia, qui revérifie la politique d'accès (groupes) — transparent si sa
  propre session (`remember_me = 1M`) est encore ouverte. Un téléphone qui ouvre la page au moins
  une fois par mois ne se reconnecte donc qu'une fois par trimestre, et sans saisie si Authelia
  se souvient de lui.
- **Cookie de connexion** `__Host-chef_login` (10 min, mêmes attributs, signé par la même clé) :
  `state`, `nonce`, `code_verifier`, `next`. Il lie le retour d'Authelia au navigateur qui a
  commencé la connexion (pas de *login CSRF*). Deux onglets qui se connectent en même temps : le
  second écrase le premier, dont le retour échoue sur `state` et relance une fois `/auth/login`.
- **`next`** : chemin relatif seulement (commence par `/`, pas par `//` ni `/\`), sinon `/`.
- **`/auth/logout`** (POST, même origine) : efface le cookie de session. Il ne ferme pas la
  session Authelia.

## Qui a le droit d'entrer

1. **Authelia** : nouvelle politique `admins_seulement` (`one_factor`, `group:admins`) sur les
   clients `claude-chef-ui-*`. Le groupe `famille` (Claire) n'y a pas accès, contrairement aux
   clients Readeck/Miniflux. `one_factor` comme les autres clients : Gabriel se connecte par
   passkey.
2. **Le serveur** : `preferred_username` doit être dans `-oidc-users` (défaut vide : refus de
   démarrer si l'issuer est configuré sans utilisateur). Valeur : `gaugendre` (son nom Authelia,
   comme `login` dans reader-hub). Seconde barrière si une politique Authelia est un jour élargie.

## Configuration

| Réglage | Où | Valeur |
|---|---|---|
| `-oidc-issuer` | option | `https://auth.srv-1.augendre.info` ; vide = OIDC désactivé |
| `-oidc-client-id` | option | `claude-chef-ui-<machine>` |
| `-oidc-users` | option | `gaugendre` (liste séparée par des virgules) |
| `CLAUDE_CHEF_UI_OIDC_SECRET` | environnement | secret en clair du client |

Issuer configuré mais client, secret ou utilisateurs manquants : le serveur refuse de démarrer
avec un message clair (comme sans hash bcrypt).

## Le secret du client

- Tiré par `authelia crypto rand --length 72 --charset rfc3986`, puis
  `authelia crypto hash generate pbkdf2 --variant sha512` (même méthode que les clients
  existants).
- **nixos-config** : seulement l'empreinte pbkdf2 dans `authelia.nix` (sans danger dans un dépôt
  public, comme pour les autres clients). Pas de fichier agenix sur srv-1 : contrairement à
  reader-hub, aucun service de srv-1 n'a besoin du secret en clair, et srv-1 ne le distribue pas
  aux autres machines.
- **dotfiles** : le secret en clair dans `.secrets/encrypted_claude_chef_ui_oidc_<machine>`
  (git-crypt, comme `encrypted_claude_chef_ui_hash`), rendu dans le fichier d'environnement du
  service (`~/.config/claude-chef-ui/…env`, 0600) ; une copie dans Bitwarden.
- **Un client par machine** : chacun son secret, révocable seul (retirer le client du bureau ne
  touche pas la maison). Trois au plus : `desktop-gab`, `framework-gab`, le bureau.

## Les `redirect_uri`

| Client | `redirect_uris` |
|---|---|
| `claude-chef-ui-desktop-gab` | `https://localhost:8743/auth/callback`, `https://desktop-gab.taila7a600.ts.net/auth/callback` |
| `claude-chef-ui-framework-gab` | `https://localhost:8743/auth/callback`, `https://framework-gab.taila7a600.ts.net/auth/callback` |
| `claude-chef-ui-bureau` | `https://<hôte ou IP du port NATé>:<port>/auth/callback` (**à donner par Gabriel**) |

Authelia n'a pas besoin de joindre ces adresses : c'est le navigateur qui y revient. Le
certificat autosigné de `localhost:8743` et du port NATé ne le gêne donc pas.

## SSE, WebSocket et refus d'une autre origine

- Le cookie part avec `fetch`, `EventSource` et le WebSocket de même origine : rien à changer dans
  la page pour s'authentifier. Il est vérifié à l'ouverture du flux ; un flux ouvert ne se coupe
  pas quand le cookie expire.
- **Sans session valide** : une navigation de page (`Sec-Fetch-Mode: navigate`, ou `GET` qui
  accepte `text/html`) reçoit 302 vers `/auth/login?next=…` ; une requête d'API, un flux SSE ou un
  WebSocket reçoit 401 sans redirection (ni `WWW-Authenticate`, qui ferait surgir la fenêtre de
  basic auth). La page, sur un 401 d'API, se recharge une fois : la navigation repasse par
  Authelia.
- **`guard` inchangé** : en-têtes de sécurité et refus d'une `Origin` étrangère, avant toute
  authentification. Le retour d'Authelia est une navigation GET sans `Origin` (mode `query`), il
  passe. Le contrôle d'`Origin` reste ce qui protège le WebSocket contre une page d'une autre
  origine qui l'ouvrirait avec le cookie de Gabriel.
- CSP inchangée : la redirection vers Authelia est une réponse 302 du serveur, pas une requête de
  la page.

## Le repli sur la basic auth

- Toujours actif (le hash `CLAUDE_CHEF_UI_HASH` reste obligatoire) : un en-tête `Authorization:
  Basic` valide passe sur toute requête, comme aujourd'hui (`curl -u`, scripts, et la page quand
  Authelia est injoignable). La limite globale d'essais et l'empreinte du couple accepté de #86
  sont inchangées.
- **`/auth/basic`** : demande la basic auth (401 + `WWW-Authenticate`), et une fois passée, pose le
  même cookie de session (`method=basic`) et renvoie vers `next`. La page d'erreur de connexion
  (Authelia injoignable, refus, `state` périmé) propose ce lien.
- Sans `-oidc-issuer`, rien ne change : 401 + `WWW-Authenticate` comme dans #86.
- Partout, y compris au bureau : sans elle, Authelia en panne ou injoignable fermerait la porte.
  Le cookie change le risque noté pour le port NATé (tâche 2.9) : un tiers qui épuise la limite
  globale ne bloque plus que le repli, pas une session ouverte par Authelia.

## Observabilité

Des lignes `slog`, sans jamais le `code`, un jeton, le `code_verifier`, le secret ni le cookie :

- `oidc discovery` (issuer, durée) au premier succès ; `oidc discovery failed` (erreur) à chaque
  échec.
- `auth login start` (hôte, `redirect_uri`, `next`).
- `auth login ok` (`user`, `sub`, `method=oidc|basic`, fin de session).
- `auth login refused` (`reason` : `authelia_error` avec le code d'erreur renvoyé,
  `state_mismatch`, `login_cookie_missing`, `token_exchange` avec le statut HTTP, `id_token`
  (champ en cause), `userinfo`, `sub_mismatch`, `user_not_allowed` avec le nom refusé).
- `auth session invalid` (`reason` : `expired`, `max_age`, `bad_signature`, `malformed`) : une
  ligne par requête refusée, avec l'adresse.
- Le journal d'accès de #86 gagne `user` et `auth` (`cookie`, `basic` ou vide).

Ces lignes suffisent à répondre « pourquoi me redemande-t-il de me connecter ? » sans relancer en
debug : la raison du dernier refus et l'âge de la session sont dans le journal.

## Le bureau

Rien de ce qui précède ne dépend du bureau ; la maison avance sans lui. Avant d'y déclarer le
client, trois réponses de Gabriel (point `authelia-oidc-bureau`) :

1. Le serveur du bureau joint-il `https://auth.srv-1.augendre.info` pour l'échange de jeton
   (`curl` sur la découverte), et passe-t-il par un proxy d'entreprise ? Le binaire suit
   `HTTPS_PROXY` ; un proxy qui intercepte TLS demanderait d'ajouter son autorité au système, à ne
   pas deviner.
2. L'adresse du port NATé vue de son navigateur, pour le `redirect_uri`.
3. Son avis sur le principe : un outil du bureau branché sur son IdP perso (le serveur du bureau
   détient un secret client, son identité perso y donne accès). Recommandation : oui, avec un
   client dédié révocable seul et la politique `admins_seulement` ; sinon, basic auth seule au
   bureau (rien à configurer).

Le navigateur du bureau doit aussi joindre `auth.srv-1.augendre.info` (public, en HTTPS).

## Tâches

1. **Ce plan** (PR de plan, relecture indépendante, fusion par le chef).
2. **Code** (`claude-chef-ui`, branche `authelia-oidc`), après la fusion de #86 :
   - `internal/adapters/httpui/oidc.go` (découverte, `/auth/login`, `/auth/callback`,
     `/auth/basic`, `/auth/logout`) et `session.go` (cookie signé, clé, réémission) ; câblage dans
     `cmd/claude-chef-ui/main.go` (options, variable d'environnement, refus de démarrer) ; la page
     se recharge sur un 401 d'API.
   - Tests d'abord, avec un faux Authelia `httptest` : flux complet ; `state`, `nonce`, `aud`,
     `iss`, `exp`, `sub` faux refusés ; utilisateur non autorisé refusé ; `next` externe ramené à
     `/` ; cookie expiré, au-delà de 90 jours, mal signé ; réémission après 24 h ; navigation →
     302, API/SSE → 401 sans `WWW-Authenticate` ; basic auth toujours acceptée ; `/auth/basic`
     pose le cookie ; Authelia injoignable au démarrage → serveur démarré, page d'erreur avec
     repli ; clé de session créée en 0600 puis réutilisée ; sans issuer, comportement de #86 ;
     aucun secret dans les journaux.
   - CHANGELOG, README (options, variable, lien de secours), `CLAUDE.md` si besoin.
   - Relecture indépendante, fusion par le chef, redéploiement local (`web-view-live-deploy`).
     Jusqu'à la PR dotfiles, le serveur local tourne sans `-oidc-issuer` : comportement inchangé.
3. **nixos-config** (branche `claude-chef-ui-oidc`) : politique `admins_seulement` et les clients
   `claude-chef-ui-desktop-gab` et `-framework-gab` (empreintes), `consent_mode = "implicit"`,
   `require_pkce`, `S256`, `client_secret_basic`, scopes `openid profile groups` ; commentaire
   d'en-tête et section SSO du `CLAUDE.md` mis à jour. Build à blanc de srv-1, relecture
   indépendante ; **Gabriel fusionne**, le chef déploie `main` sur srv-1 (`nixos-deploy-main`).
   Le client du bureau vient dans une seconde PR, après ses réponses.
4. **dotfiles** (branche `claude-chef-ui-oidc`) : secrets chiffrés par machine, fichier
   d'environnement, options `-oidc-*` dans `claude-chef-ui.service` ; **Gabriel fusionne**, puis
   `chezmoi apply` et redémarrage (accord permanent du 04/12).
5. **Essai** avec Gabriel : son téléphone par `tailscale serve`, puis le desktop en local ;
   vérifier dans le journal `auth login ok` puis, le lendemain, l'absence de nouvelle demande.

L'installation (session `install-doc`) change ainsi : un client Authelia par machine, un secret de
plus dans l'environnement du service, trois options de plus ; la basic auth reste obligatoire.
