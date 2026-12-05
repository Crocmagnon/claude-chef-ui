# Connexion par Authelia (OpenID Connect)

Décision de Gabriel (05/12, relayée par le chef, décidée) : la vue web s'authentifie auprès de son
Authelia (`https://auth.srv-1.augendre.info`) comme client OpenID Connect, directement dans le
binaire. Pourquoi : sur son téléphone, la basic auth lui est redemandée après chaque période
d'inactivité ; une session longue règle ce problème, et le même binaire fonctionne sur toute
machine qui joint Authelia (desktops perso, serveur du bureau). Authelia est public, donc
joignable hors du tailnet. Décision de Gabriel (05/12, relayée par le chef) : la vue web du
bureau se branche elle aussi sur son Authelia perso.

Ce travail arrive **par-dessus le serveur sans Caddy** (PR #86, tâche 2.12 du plan de la phase 2) :
TLS autosigné, basic auth (`CLAUDE_CHEF_UI_HASH`), journal d'accès et `guard` restent tels quels.
La basic auth reste en secours.

## Résumé

- Flux *authorization code* + PKCE (S256) + `state` + `nonce`, écrit avec la bibliothèque standard
  seule.
- **Session en deux moitiés**, exigées ensemble : un cookie `HttpOnly` signé, et une clé aléatoire
  gardée dans le `localStorage` de l'origine, que la page envoie à chaque requête. Le bureau
  partage son nom d'hôte avec les collègues : un cookie seul y partirait vers leurs services.
- 30 jours glissants, plafonnés à 90 jours depuis la connexion ; la session survit aux
  redémarrages du serveur.
- Entrée : politique Authelia `group:admins`, puis liste d'utilisateurs côté serveur (`gaugendre`).
- Un client Authelia par machine, **public** (sans secret, PKCE obligatoire) : recommandation qui
  s'écarte du brief, à valider par Gabriel (point `authelia-oidc-secret`, § « Le secret du
  client »).
- La coquille de la page (HTML, polices, icône) devient publique ; les données restent derrière la
  session ou la basic auth.
- Sans configuration OIDC, le serveur se comporte exactement comme dans #86 (basic auth seule).

## Ce qu'OIDC apporte par rapport à la basic auth seule

Le compromis n'était pas écrit, le voici. `/auth/basic` (§ « Le repli ») pose la même session
longue après un mot de passe : à lui seul, il réglerait déjà la redemande sur le téléphone. OIDC
ajoute la connexion par passkey (plus de mot de passe à taper sur le téléphone ni au bureau), une
seule connexion Authelia pour toutes les machines, et une révocation centrale à la reconnexion
suivante (au plus 90 jours). En échange : du code en plus, une dépendance à Authelia (d'où le
repli), et, sur le port NATé du bureau, quiconque visite le port voit une redirection vers son
domaine perso (`auth.srv-1.augendre.info`).

## Flux

```
page (sans clé dans localStorage) ── location = /auth/login?next=<chemin> ──► claude-chef-ui
           ◄── 302 Authelia /authorize + cookie __Host-chef_login_<port> (10 min)
           ── passkey sur Authelia (ou rien : session Authelia déjà ouverte) ──►
           ◄── 302 https://<Host>/auth/callback?code=…&state=…&iss=… ──
           ── GET /auth/callback ────────────────►  vérifie le cookie de connexion et state ;
                                                    POST /api/oidc/token (code, verifier,
                                                      redirect_uri gardée dans le cookie)
                                                    contrôle id_token (iss, aud, exp, nonce)
                                                    GET /api/oidc/userinfo (preferred_username)
                                                    contrôle sub et utilisateur autorisé
           ◄── 200 petite page HTML : cookie __Host-chef_session_<port> posé,
               la page range la clé dans localStorage puis location.replace(next)
```

- **Découverte** : `/.well-known/openid-configuration` de l'issuer, lue au premier besoin puis
  gardée en mémoire ; son `issuer` doit égaler `-oidc-issuer` (OIDC Discovery § 4.3). Un échec
  n'empêche pas le serveur de démarrer (la basic auth doit marcher quand Authelia est
  injoignable) ; il est journalisé, et retenté au plus une fois par minute (sinon chaque visite
  attendrait les 10 s du délai).
- **`redirect_uri`** : `https://<Host de la requête>/auth/callback`, calculée à `/auth/login` et
  gardée dans le cookie de connexion pour l'échange de jeton (elle doit y être identique). Pas de
  liste côté serveur : Authelia compare à l'identique avec les URI déclarées pour le client, c'est
  lui le contrôle.
- **`response_mode=query`** : `form_post` serait un POST intersite, qui ne porte pas le cookie de
  connexion (`SameSite=Lax`) et dont l'`Origin` étrangère serait refusée par `guard`.
- **Scopes** : `openid profile` (comme reader-hub). Le serveur ne lit pas les groupes : le filtre
  par groupe est la politique Authelia.
- **Contrôle du jeton** : l'`id_token` est reçu directement du point de jeton, en TLS vérifié
  (certificats système) ; OpenID Connect Core § 3.1.3.7, point 6, autorise alors à se fier à TLS au
  lieu de la signature. On vérifie `iss`, `aud` (chaîne ou tableau, qui contient le `client_id`),
  `exp` (tolérance d'horloge d'une minute), `nonce` ; pas de JWKS ni de bibliothèque JOSE. Les
  claims d'identité viennent de `userinfo` (Authelia 4.39 ne les met plus dans l'`id_token` par
  défaut), dont le `sub` doit égaler celui de l'`id_token`.
- **Pas de jeton de rafraîchissement** : le serveur ne garde ni `access_token` ni `refresh_token`
  après la connexion ; la durée de la session est la sienne (ci-dessous).
- **Client HTTP** vers Authelia : `http.ProxyFromEnvironment`, délai de 10 s.
- **Dépendances** : aucune nouvelle. La décision durable du 04/12 (bibliothèque standard, plus
  sqlite) a reçu `golang.org/x/crypto` avec #86 ; `go-oidc` + `x/oauth2` (ce qu'utilise
  reader-hub) ne sont pas nécessaires pour ce flux.

## La session

### Pourquoi deux moitiés

Les cookies ne sont pas isolés par port, et `SameSite` ne regarde pas le port non plus. Au bureau,
la vue web écoute sur l'hôte partagé du bureau, sur un port fixe. La plage de ports de Gabriel lui
est exclusive : personne ne peut se faire passer pour la vue web sur son port. Mais les collègues
ont leurs propres plages sur le même hôte, et un cookie posé par la vue web partirait vers le
service HTTPS de n'importe lequel d'entre eux (dès que le navigateur de Gabriel y charge quoi que ce
soit ; une image suffit, puisque tout le domaine de l'entreprise est le même « site »), qui
pourrait aussi le poser ou l'écraser. À la maison,
`localhost` a le même défaut avec tout serveur de développement local. Un nom de cookie propre au
port n'y change rien : le navigateur envoie tous les cookies de l'hôte à chaque port.

Le `localStorage`, lui, est isolé par origine (schéma, hôte **et port**). D'où :

- **Le cookie** `__Host-chef_session_<port>` (`Secure`, `HttpOnly`, `SameSite=Lax`, `Path=/`,
  sans `Domain`) porte la session signée par le serveur. Le port (celui de `Host`, 443 par défaut)
  dans le nom évite que deux instances sur le même hôte s'écrasent.
- **La clé de page** : 32 octets aléatoires tirés à la connexion, rendus une seule fois à la page
  de retour, qui la range dans `localStorage`. Le cookie n'en contient que l'empreinte
  (SHA-256). La page l'envoie dans l'en-tête `X-Chef-Key` de chaque `fetch`, et en paramètre `k`
  des URL `EventSource` (un `EventSource` ne peut pas poser d'en-tête ; le journal d'accès de #86
  n'écrit pas la requête d'URL). Le futur terminal (WebSocket) suivra la même règle.
- Le serveur exige **les deux** : cookie valide et clé dont l'empreinte correspond (comparaison en
  temps constant).

### Ce que chacun peut en faire

| Qui | Obtient | Peut |
|---|---|---|
| Un collègue dont le service est sur le même hôte, un autre port | le cookie (et le cookie de connexion) | rien avec : sans la clé, le cookie est refusé ; le cookie de connexion ne contient que `state`, `nonce`, `verifier`, inutiles sans le `code`, qui ne revient qu'à notre port. Il peut **écraser ou effacer** le cookie : Gabriel est déconnecté, et se reconnecte (sans saisie si sa session Authelia est ouverte). Il ne peut pas en fabriquer un (HMAC). |
| Un script injecté dans la page (XSS, par exemple par un transcript mal échappé ; la CSP autorise les scripts en ligne) | la clé, pas le cookie (`HttpOnly`) | agir comme Gabriel tant que la page est ouverte, mais rien emporter qui serve plus tard. |
| Un service local de la machine perso (`localhost`, autre port) | le cookie | rien, comme le collègue. |
| **Un collègue avec docker ou root sur l'hôte du bureau** | tout : clé de signature, mémoire du processus, transcripts sur le disque, hash bcrypt | tout. Aucune mesure web n'y peut rien ; c'est la limite acceptée de faire tourner la vue web sur un hôte partagé (les transcripts y sont déjà lisibles). |

Avec un cookie seul (première version de ce plan), le collègue de la première ligne aurait eu
accès à toute la vue web (sessions, transcripts, tableau, plus tard un terminal, donc un shell
sous le compte de Gabriel) pendant jusqu'à 90 jours.

### Contenu, durée, renouvellement

- **Cookie** : `base64url(JSON).base64url(HMAC-SHA-256)` avec `{v, user, sub, method, login_at,
  exp, key_hash}` (`method` : `oidc` ou `basic`) ; ni jeton ni secret.
- **Clé de signature** : 32 octets dans `$XDG_STATE_HOME/claude-chef-ui/session-signing.key`
  (créée en 0600 au premier démarrage puis réutilisée ; le serveur refuse de démarrer si elle est
  lisible par le groupe ou les autres) : la session survit aux redéploiements.
- **Durée** : 30 jours glissants, plafond de 90 jours depuis `login_at`, vérifié à chaque requête
  (refus si `maintenant > login_at + 90 j`). Une requête authentifiée dont le cookie a plus de
  24 h le réémet, avec `exp = min(maintenant + 30 j, login_at + 90 j)` et la même empreinte de
  clé (la page n'a rien à faire). Au-delà, retour par Authelia, qui revérifie la politique — sans
  saisie si sa propre session (`remember_me = 1M`) est encore ouverte. Un téléphone qui ouvre la
  page au moins une fois par mois ne repasse donc par Authelia qu'une fois par trimestre.
- **À chaque requête**, `user` est revérifié : contre `-oidc-users` pour `method=oidc`, contre
  l'utilisateur basic (`gabriel`) pour `method=basic`. Retirer quelqu'un de la configuration
  coupe ses sessions au redémarrage suivant.
- **Révocation** : un retrait côté Authelia (groupe, utilisateur, client) ne coupe pas une session
  ouverte avant son terme (90 jours au plus). Le levier immédiat : supprimer
  `session-signing.key` et redémarrer, ce qui coupe toutes les sessions.
- **Pas de déconnexion** : avec le consentement implicite et la session Authelia d'un mois, la
  navigation suivante reconnecterait sans rien demander. Effacer la clé de `localStorage` suffit à
  un essai.
- **Safari (iPhone)** efface le stockage écrit par script d'un site non visité pendant 7 jours
  d'usage de Safari : la clé disparaît, la page repasse par Authelia (sans saisie si sa session
  est ouverte). Une page installée en web app sur l'écran d'accueil a son propre stockage et ses
  propres cookies : à vérifier à l'essai.

### Cookie de connexion

`__Host-chef_login_<port>` (10 min, mêmes attributs, signé par la même clé) : `state`, `nonce`,
`code_verifier`, `redirect_uri`, `next`. Il lie le retour d'Authelia au navigateur qui a commencé
la connexion (pas de *login CSRF*). Deux onglets qui se connectent en même temps : le second
écrase le premier, dont le retour échoue sur `state` et relance une fois `/auth/login`.

### `next`

Refusé (remplacé par `/`) s'il contient un octet < 0x20, 0x7F ou `\`, si `url.Parse` y trouve un
schéma ou un hôte, ou s'il ne commence pas par `/` ou commence par `//`. Les navigateurs retirent
tabulations et sauts de ligne d'une URL : `/<TAB>/evil.com` deviendrait `//evil.com`. Règle
appliquée à `/auth/login` et `/auth/basic`, revérifiée au retour.

## Qui a le droit d'entrer

1. **Authelia** : nouvelle politique `admins_seulement` (`one_factor`, `group:admins`) sur les
   clients `claude-chef-ui-*`. Le groupe `famille` (Claire) n'y a pas accès, contrairement aux
   clients Readeck/Miniflux. `one_factor` comme les autres clients : Gabriel se connecte par
   passkey.
2. **Le serveur** : `preferred_username` doit être dans `-oidc-users`. Valeur : `gaugendre` (son
   nom Authelia, comme `login` dans reader-hub). Seconde barrière si une politique Authelia est un
   jour élargie.

## Configuration

| Réglage | Où | Valeur |
|---|---|---|
| `-oidc-issuer` | option | `https://auth.srv-1.augendre.info` ; vide = OIDC désactivé |
| `-oidc-client-id` | option | `claude-chef-ui-<machine>` |
| `-oidc-users` | option | `gaugendre` (liste séparée par des virgules) |

Issuer configuré mais client ou utilisateurs manquants : le serveur refuse de démarrer avec un
message clair (comme sans hash bcrypt). Si Gabriel garde un client confidentiel, s'y ajoute la
variable `CLAUDE_CHEF_UI_OIDC_SECRET`.

## Le secret du client

Le brief prévoyait un secret par machine (agenix sur srv-1, environnement sur chaque machine).
**Recommandation : un client public, sans secret.**

- Ce que le secret protégerait : l'échange d'un `code` volé. PKCE le fait déjà (le `verifier` ne
  quitte pas le serveur et le cookie de connexion lie le `code` au navigateur), et le serveur
  n'accepte aucun jeton venu de l'extérieur.
- Ce qu'il coûterait : les dotfiles mettent les secrets perso et pro dans le même git-crypt, que
  l'hôte du bureau déchiffre aussi ; « un secret par machine, révocable seul » n'y protège donc
  pas grand-chose. Il faudrait aussi un gabarit pour le service, un fichier d'environnement de
  plus, une copie Bitwarden, et une rotation.
- **Client public** dans Authelia : `public = true`, `token_endpoint_auth_method = "none"`,
  `require_pkce = true`, `pkce_challenge_method = "S256"`. Toujours **un client par machine**,
  pour révoquer les `redirect_uri` d'une machine seule (retirer le client du bureau ne touche pas
  la maison).
- **Si Gabriel garde un secret** : tiré par `authelia crypto rand --length 72 --charset
  rfc3986`, empreinte `authelia crypto hash generate pbkdf2 --variant sha512` dans `authelia.nix`
  (sans danger dans un dépôt public). Pas de fichier agenix sur srv-1 : aucun service de srv-1 n'a
  besoin du secret en clair, et srv-1 ne le distribue pas. Le secret en clair dans
  `.secrets/encrypted_claude_chef_ui_oidc_<machine>` (dotfiles, git-crypt), rendu dans le fichier
  d'environnement du service, et dans Bitwarden ; `client_secret_basic`, couple encodé avec
  `url.QueryEscape` avant le base64 (RFC 6749 § 2.3.1).

## Les `redirect_uri`

| Client | `redirect_uris` |
|---|---|
| `claude-chef-ui-desktop-gab` | `https://localhost:8743/auth/callback`, `https://desktop-gab.taila7a600.ts.net/auth/callback` |
| `claude-chef-ui-framework-gab` | `https://localhost:8743/auth/callback`, `https://framework-gab.taila7a600.ts.net/auth/callback` |
| `claude-chef-ui-bureau` | `https://<hôte partagé du bureau>:<port fixe>/auth/callback` |

Le `redirect_uri` du bureau nomme un hôte du travail : il ne va pas en clair dans nixos-config,
public lui aussi. La seconde PR nixos-config le met dans un fichier chiffré par agenix, que
Authelia lit au démarrage (filtre de gabarit `X_AUTHELIA_CONFIG_FILTERS=template` et
`{{ secret "…" }}`, ou fichier de configuration supplémentaire : à trancher dans cette PR, selon
ce que le module NixOS permet).

Authelia n'a pas besoin de joindre ces adresses : c'est le navigateur qui y revient. Le
certificat autosigné de `localhost:8743` et du port NATé ne le gêne donc pas.

## Requêtes, SSE et refus d'une autre origine

La chaîne, de l'extérieur vers l'intérieur : `AccessLog` → `guard` (en-têtes de sécurité, refus
d'une `Origin` étrangère, **avant** toute authentification) → authentification → routes. Dans #86,
`auth.Wrap` est avant `guard` et pose lui-même les en-têtes : la tâche de code réordonne.

L'authentification, quand OIDC est configuré :

- **Publics** : la coquille de la page (`GET /`, polices, icône : du code public, sans donnée),
  `/auth/login`, `/auth/callback`.
- **`/auth/basic`** : basic auth (§ « Le repli »).
- **Le reste** (`/api/*`, les flux SSE), dans cet ordre :
  1. cookie de session valide **et** clé correcte → passe (l'emporte sur des identifiants basic
     périmés que le navigateur garderait en cache) ;
  2. `Authorization: Basic` valide → passe (`curl -u`, scripts) ;
  3. `Authorization` présent mais faux → refus actuel de #86, compté dans la limite globale ;
  4. sinon → 401 sans `WWW-Authenticate` (qui ferait surgir la fenêtre de basic auth).

Côté page :

- Sans clé dans `localStorage` au chargement : `location = /auth/login?next=<chemin courant>`.
- Un `fetch` d'API qui reçoit 401 : la clé est effacée, puis même redirection.
- Une erreur `EventSource` (qui ne montre pas le statut, et que la page relance aujourd'hui toutes
  les 2 s) : la page sonde `/api/sessions` par `fetch` ; un 401 déclenche la redirection, sinon
  la relance actuelle continue.
- **Une seule fois** : un marqueur dans `sessionStorage` (qui survit au rechargement) empêche une
  seconde redirection en moins d'une minute ; la page affiche alors une erreur avec le lien
  `/auth/basic`. Sans lui, un cookie que le navigateur refuse de garder ferait boucler Authelia.

Sans OIDC configuré, tout reste derrière la basic auth comme dans #86, coquille comprise.

Le retour d'Authelia est une navigation GET sans `Origin` (mode `query`) : `guard` le laisse
passer. Une requête d'une autre origine n'a ni la clé (autre `localStorage`) ni, depuis un autre
site, le cookie ; `guard` la refuse de toute façon. CSP inchangée : la redirection vers Authelia
est une navigation, pas une requête de la page (`connect-src 'self'`).

## Le repli sur la basic auth

- Toujours actif (le hash `CLAUDE_CHEF_UI_HASH` reste obligatoire), y compris au bureau : sans
  lui, Authelia en panne ou injoignable fermerait la porte. La limite globale d'essais et
  l'empreinte du couple accepté de #86 sont inchangées.
- **`/auth/basic`** : demande la basic auth (401 + `WWW-Authenticate`) ; une fois passée, rend la
  même page de retour que `/auth/callback` (cookie `method=basic` et clé), puis `next`.
- La page d'erreur de connexion du serveur (Authelia injoignable depuis le serveur, refus, `state`
  périmé) propose ce lien. Quand c'est **le navigateur** qui ne joint pas Authelia (Authelia en
  panne alors que la découverte est en cache, réseau du bureau), il reste sur sa propre page
  d'erreur, sans lien : `/auth/basic` est donc une URL à connaître (README, marque-page sur le
  téléphone).
- Le risque noté pour le port NATé (tâche 2.9) change : un tiers qui épuise la limite globale ne
  bloque plus que le repli, pas une session déjà ouverte.

## Observabilité

Des lignes `slog`, sans jamais le `code`, un jeton, le `code_verifier`, la clé de page, le cookie
ni un secret :

- `oidc discovery` (issuer, durée) au premier succès ; `oidc discovery failed` (erreur) à chaque
  essai raté (au plus un par minute).
- `auth login start` (hôte, `redirect_uri`, `next`).
- `auth login ok` (`user`, `sub`, `method=oidc|basic`, fin de session).
- `auth login refused` (`reason` : `authelia_error` avec le code d'erreur renvoyé,
  `state_mismatch`, `login_cookie_missing`, `token_exchange` avec le statut HTTP, `id_token`
  (champ en cause), `userinfo`, `sub_mismatch`, `user_not_allowed` avec le nom refusé).
- `auth session renewed` (`user`, âge depuis `login_at`, nouvelle fin).
- `auth session invalid` (`reason` : `expired`, `max_age`, `bad_signature`, `malformed`,
  `key_missing`, `key_mismatch`, `user_not_allowed`), avec l'adresse et l'âge de la session quand
  il est lisible : une ligne quand la raison change pour une même adresse, les répétitions en
  Debug (les relances SSE et les cookies bidon du port NATé noieraient le journal).
- Le journal d'accès de #86 gagne `user` et `auth` (`session`, `basic` ou vide).

Ces lignes répondent à « pourquoi me redemande-t-il de me connecter ? » sans relancer en debug :
la dernière réémission donne l'âge de la session, le refus donne la raison.

## Le bureau

- **Joignabilité** (Gabriel, 05/12, relayé par le chef) : depuis le serveur du bureau, la
  découverte répond 200 en 0,06 s ; aucune variable de proxy, la sortie est directe : rien à
  prévoir dans le service.
- **Adresse** (Gabriel, 05/12, relayé par le chef) : l'hôte partagé du bureau, sur un port fixe
  de sa plage, qui lui est exclusive. D'où la session en deux moitiés ci-dessus. Le nom d'hôte et
  le port n'apparaissent pas dans ce dépôt public.
- Le navigateur du bureau doit aussi joindre `auth.srv-1.augendre.info` (public, en HTTPS).
- La configuration de l'hôte du bureau (service, options) n'existe pas encore dans les dotfiles :
  `claude-chef-ui*.service` et `.config/claude-chef-ui` y sont réservés aux desktops perso Arch.
  Elle relève de la tâche du bureau (2.9) ; ce plan n'y ajoute que les options `-oidc-*`.

## Tâches

1. **Ce plan** (PR de plan, relecture indépendante, fusion par le chef).
2. **Code** (`claude-chef-ui`, branche `authelia-oidc`), après la fusion de #86 :
   - `internal/adapters/httpui/oidc.go` (découverte, `/auth/login`, `/auth/callback`,
     `/auth/basic`, page de retour) et `session.go` (cookie signé, clé de page, clé de signature,
     réémission) ; chaîne réordonnée (`guard` avant l'authentification) ; câblage dans
     `cmd/claude-chef-ui/main.go` (options, refus de démarrer) ; la page envoie la clé et gère le
     401 comme décrit.
   - Tests d'abord, avec un faux Authelia `httptest` : flux complet ; `state`, `nonce`, `aud`
     (chaîne et tableau), `iss`, `exp`, `sub` faux refusés ; `issuer` de découverte différent
     refusé ; utilisateur non autorisé refusé ; `next` hostiles (`//x`, `/\x`, `/<TAB>/x`,
     `https://x`, octets de contrôle) ramenés à `/` ; cookie sans clé, avec mauvaise clé, expiré,
     au-delà de 90 jours, mal signé refusés ; réémission après 24 h bornée à `login_at + 90 j` ;
     utilisateur retiré de `-oidc-users` refusé ; coquille publique, API et SSE en 401 sans
     `WWW-Authenticate` ; clé acceptée en en-tête et en paramètre `k` du SSE ; `Origin` étrangère
     refusée avant l'authentification ; basic auth toujours acceptée ; `/auth/basic` pose la
     session ; Authelia injoignable → serveur démarré, page d'erreur avec repli, découverte
     retentée au plus une fois par minute ; clé de signature créée en 0600, réutilisée, refusée
     si trop ouverte ; sans issuer, comportement de #86 ; aucun secret dans les journaux ; test
     node de la page (redirection sans clé, sonde après erreur SSE, marqueur anti-boucle).
   - CHANGELOG, README (options, lien de secours `/auth/basic`), `CLAUDE.md` si besoin.
   - Relecture indépendante, fusion par le chef, redéploiement local (`web-view-live-deploy`).
     Jusqu'à la PR dotfiles, le serveur local tourne sans `-oidc-issuer` : comportement inchangé.
3. **nixos-config** (branche `claude-chef-ui-oidc`) : politique `admins_seulement` et les clients
   `claude-chef-ui-desktop-gab` et `-framework-gab`, `consent_mode = "implicit"`, `require_pkce`,
   `S256`, scopes `openid profile`, public ou confidentiel selon la réponse de Gabriel ;
   commentaire d'en-tête et section SSO du `CLAUDE.md` mis à jour. Build à blanc de srv-1,
   relecture indépendante ; **Gabriel fusionne** (consigne de cette tâche : un écart voulu au
   `CLAUDE.md` de nixos-config, qui prévoit une fusion immédiate, parce que la PR touche son IdP),
   le chef déploie `main` sur srv-1 (`nixos-deploy-main`). Le client du bureau vient dans une
   seconde PR, avec son `redirect_uri` chiffré.
4. **dotfiles** (branche `claude-chef-ui-oidc`) : options `-oidc-*` dans `claude-chef-ui.service`
   des desktops (et le secret chiffré si Gabriel en garde un) ; **Gabriel fusionne**, puis
   `chezmoi apply` et redémarrage (accord permanent du 04/12).
5. **Essai** avec Gabriel : son téléphone par `tailscale serve`, puis le desktop en local.
   Vérifier : `auth login ok` dans le journal, puis le lendemain l'absence de nouvelle demande ;
   que la session survit au redémarrage du navigateur sur `localhost` en autosigné (traitement
   des cookies `Secure` d'un site en exception de certificat : à vérifier, pas à supposer) ; si
   la page est installée en web app sur l'iPhone, que le retour d'Authelia revient bien dans
   l'app ; que la connexion par passkey sur Authelia propose « se souvenir de moi » (la reconnexion
   sans saisie en dépend).

L'installation (session `install-doc`) change ainsi : un client Authelia par machine, trois
options de plus (et un secret dans l'environnement si Gabriel en garde un), l'URL de secours
`/auth/basic` ; la basic auth reste obligatoire.
