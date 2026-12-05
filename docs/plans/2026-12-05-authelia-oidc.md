# Connexion par Authelia (OpenID Connect)

Décisions de Gabriel (05/12, relayées par le chef ; à confirmer par lui à la relecture de cette PR) :

- La vue web s'authentifie auprès de son Authelia (`https://auth.srv-1.augendre.info`) comme client
  OpenID Connect, directement dans le binaire. Pourquoi : sur son téléphone, la basic auth lui est
  redemandée après chaque période d'inactivité ; une session longue règle ce problème, et le même
  binaire fonctionne sur toute machine qui joint Authelia. Authelia est public, donc joignable hors
  du tailnet.
- La vue web du bureau se branche elle aussi sur son Authelia perso.
- Un client Authelia **public** (sans secret, PKCE obligatoire), un par machine.
- Au bureau, la vue web a son propre nom : `https://sdev.g4b.ovh:21761`, et la session tient dans
  un simple cookie.

Ce travail arrive **par-dessus le serveur sans Caddy** (PR #86, tâche 2.12 du plan de la phase 2) :
TLS autosigné, basic auth (`CLAUDE_CHEF_UI_HASH`), journal d'accès et `guard` restent. La basic auth
reste en secours.

## Résumé

- Flux *authorization code* + PKCE (S256) + `state` + `nonce`, client public, écrit avec la
  bibliothèque standard seule.
- Session dans un cookie signé `__Host-chef_session` (`Secure`, `HttpOnly`, `SameSite=Lax`,
  `Max-Age`) : 30 jours glissants, plafonnés à 90 jours depuis la connexion ; elle survit aux
  redémarrages du serveur et du navigateur.
- Entrée : politique Authelia `group:admins`, puis liste d'utilisateurs côté serveur (`gaugendre`).
- Sans configuration OIDC, le serveur se comporte exactement comme dans #86 (basic auth seule).

## Ce qu'OIDC apporte par rapport à la basic auth seule

`/auth/basic` (§ « Le repli ») pose la même session longue après un mot de passe : à lui seul, il
réglerait déjà la redemande sur le téléphone. OIDC ajoute la connexion par passkey (plus de mot de
passe à taper sur le téléphone ni au bureau), une seule connexion Authelia pour toutes les machines,
et une révocation centrale à la reconnexion suivante (au plus 90 jours). En échange : du code en
plus, une dépendance à Authelia (d'où le repli), et, au bureau, quiconque visite le port voit une
redirection vers son domaine perso (`auth.srv-1.augendre.info`).

## Flux

```
navigateur ── GET / (sans session) ──────────────► claude-chef-ui
           ◄── 302 /auth/login?next=/ ────────────
           ── GET /auth/login ───────────────────►  tire state, nonce, verifier
           ◄── 302 Authelia /authorize + cookie __Host-chef_login (10 min)
           ── passkey sur Authelia (ou rien : session Authelia déjà ouverte) ──►
           ◄── 302 https://<Host>/auth/callback?code=…&state=…&iss=… ──
           ── GET /auth/callback ────────────────►  vérifie cookie de connexion, state, iss ;
                                                    POST /api/oidc/token (code, verifier,
                                                      redirect_uri gardée dans le cookie)
                                                    contrôle id_token (iss, aud, exp, nonce)
                                                    GET /api/oidc/userinfo (preferred_username)
                                                    contrôle sub et utilisateur autorisé
           ◄── 302 next + cookie __Host-chef_session ──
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
- **`iss` du retour** (RFC 9207, annoncé par Authelia) : comparé à l'issuer.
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
- **Client HTTP** vers Authelia : transport par défaut (il suit `HTTPS_PROXY` s'il est défini ; au
  bureau, la sortie est directe), délai de 10 s.
- **Dépendances** : aucune nouvelle. La décision durable du 04/12 (bibliothèque standard, plus
  sqlite) a reçu `golang.org/x/crypto` avec #86 ; `go-oidc` + `x/oauth2` (ce qu'utilise
  reader-hub) ne sont pas nécessaires pour ce flux.

## La session

### Le cookie

- **Nom** `__Host-chef_session` : le préfixe impose `Secure`, `Path=/` et l'absence de `Domain`.
- **Attributs** : `Secure` (le serveur ne parle que HTTPS, en direct ou derrière `tailscale serve`),
  `HttpOnly` (la page n'a pas à le lire, un script injecté non plus), `SameSite=Lax` (le retour
  d'Authelia est une navigation GET intersite : `Strict` perdrait le cookie de connexion),
  `Max-Age` égal à `exp − maintenant` à chaque émission (sans lui, le cookie disparaîtrait à la
  fermeture du navigateur).
- **Contenu** : `base64url(JSON).base64url(HMAC-SHA-256)` avec `{v, user, sub, method, login_at,
  iat, exp}` (`method` : `oidc` ou `basic`) ; ni jeton ni secret.
- **Clé de signature** : 32 octets dans `$XDG_STATE_HOME/claude-chef-ui/session-signing.key`
  (créée en 0600 au premier démarrage puis réutilisée ; le serveur refuse de démarrer si elle est
  lisible par le groupe ou les autres) : la session survit aux redéploiements.

### Durée et renouvellement

- 30 jours glissants, plafond de 90 jours depuis `login_at`, vérifié à chaque requête (refus si
  `maintenant > login_at + 90 j`). Une requête authentifiée dont le cookie a été émis il y a plus de
  24 h (`maintenant − iat`) le réémet, avec `exp = min(maintenant + 30 j, login_at + 90 j)`.
- Au-delà, retour par Authelia, qui revérifie la politique — sans saisie si sa propre session
  (`remember_me = 1M`) est encore ouverte. Un navigateur qui ouvre la page au moins une fois par
  mois ne repasse donc par Authelia qu'une fois par trimestre.
- **À chaque requête**, `user` est revérifié : contre `-oidc-users` pour `method=oidc`, contre
  l'utilisateur basic (`gabriel`) pour `method=basic`. Retirer quelqu'un de la configuration coupe
  ses sessions au redémarrage suivant.
- **Révocation** : un retrait côté Authelia (groupe, utilisateur, client) ne coupe pas une session
  ouverte avant son terme (90 jours au plus). Le levier immédiat : supprimer
  `session-signing.key` et redémarrer, ce qui coupe toutes les sessions.
- **Pas de déconnexion** : avec le consentement implicite et la session Authelia d'un mois, la
  navigation suivante reconnecterait sans rien demander.

### Cookie de connexion

`__Host-chef_login` (`Max-Age` 10 min, mêmes attributs, signé par la même clé) : `state`, `nonce`,
`code_verifier`, `redirect_uri`, `next`. Il lie le retour d'Authelia au navigateur qui a commencé
la connexion (pas de *login CSRF*). Deux onglets qui se connectent en même temps : le second écrase
le premier, dont le retour échoue sur `state` ; la page d'erreur propose « se reconnecter », sans
relance automatique (deux relances croisées s'écraseraient sans fin).

### `next`

Refusé (remplacé par `/`) s'il contient un octet < 0x20, 0x7F ou `\`, si `url.Parse` y trouve un
schéma ou un hôte, ou s'il ne commence pas par `/` ou commence par `//`. Les navigateurs retirent
tabulations et sauts de ligne d'une URL : `/<TAB>/evil.com` deviendrait `//evil.com`. Règle
appliquée à `/auth/login` et `/auth/basic`, revérifiée au retour. `next` ne sert que dans un en-tête
`Location`, jamais dans du HTML ou un script.

### Modèle de menace

Les cookies ne sont pas isolés par port, et `SameSite` ne regarde pas le port non plus : un cookie
part vers **tous les ports du même nom d'hôte**. Le `localStorage` et l'`Origin`, eux, tiennent
compte du port.

- **Au bureau**, le serveur de dev est partagé : chaque collègue y a sa plage de ports, celle de
  Gabriel lui est exclusive (personne ne peut se faire passer pour la vue web sur son port). Sous
  le nom partagé de l'hôte, le cookie de la vue web partirait vers le service de n'importe quel
  collègue dès que Gabriel le visite. D'où le nom propre `sdev.g4b.ovh` : ses collègues ne
  l'utilisent pas, et leurs services, visités sous le nom partagé, ne reçoivent rien.
- **Ce qui reste** : `sdev.g4b.ovh` pointe vers la même adresse, où les ports des collègues
  répondent aussi. Si le navigateur de Gabriel va sur `https://sdev.g4b.ovh:<port d'un collègue>`
  (un lien, ou une redirection depuis une page que ce collègue contrôle), il lui envoie le cookie.
  Le collègue peut alors le rejouer et voir toute la vue web (sessions, transcripts, tableau ;
  plus tard le terminal, donc un shell sous le compte de Gabriel) jusqu'à 90 jours, ou l'écraser
  (Gabriel est déconnecté). Il ne peut pas en fabriquer un (HMAC). Il faut qu'il vise Gabriel
  exprès : une image ou un `fetch` depuis un autre site ne porte pas le cookie (`SameSite=Lax`),
  seule une navigation le fait. Risque accepté (décision de Gabriel, point `authelia-oidc-cookie`
  à confirmer). Ce qui le fermerait : une session en deux moitiés (le cookie plus une clé gardée
  dans le `localStorage` de l'origine, isolé par port, que la page envoie à chaque requête), au
  prix de code en plus et, sur iPhone, d'un passage par Authelia après 7 jours sans visite (Safari
  efface ce stockage).
- **À la maison**, `localhost` a le même défaut avec tout serveur de développement local en HTTPS
  ou sur `http://localhost` : il reçoit le cookie. Le rejouer suppose d'être déjà sur la machine :
  accepté.
- **Un collègue avec docker ou root sur l'hôte du bureau** lit tout : clé de signature, mémoire
  du processus, transcripts sur le disque, hash bcrypt. Aucune mesure web n'y peut rien ; c'est la
  limite acceptée de faire tourner la vue web sur un hôte partagé (les transcripts y sont déjà
  lisibles).
- **Un script injecté dans la page** (par exemple par un transcript mal échappé ; la CSP autorise
  les scripts en ligne) agit comme Gabriel tant que la page est ouverte, mais ne lit pas le cookie
  (`HttpOnly`).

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
message clair (comme sans hash bcrypt). Au bureau, le certificat autosigné doit porter
`sdev.g4b.ovh` : réglage des noms du certificat à fixer avec #86 (l'hôte de `-listen` ne le donne
pas si l'écoute est sur `0.0.0.0` ou l'adresse IP).

## Le client Authelia

Client **public** (décision de Gabriel) : `public = true`, `token_endpoint_auth_method = "none"`,
`require_pkce = true` (Authelia l'impose déjà aux clients publics ; écrit pour être explicite),
`pkce_challenge_method = "S256"`, `consent_mode = "implicit"`, `authorization_policy =
"admins_seulement"`, scopes `openid profile`.

Pourquoi pas de secret : il ne protégerait que l'échange d'un `code` volé, ce que PKCE fait déjà (le
`verifier` ne quitte pas le serveur, et le cookie de connexion lie le `code` au navigateur) ; le
serveur n'accepte aucun jeton venu de l'extérieur. Un secret aurait coûté un gabarit de service, un
fichier d'environnement, une copie Bitwarden et une rotation, alors que les dotfiles mettent les
secrets perso et pro dans le même git-crypt, que l'hôte du bureau déchiffre aussi. Pire cas sans
secret : un `code` intercepté par un processus local sur `localhost:8743` pendant que le serveur est
arrêté, qui ne rapporte qu'un jeton pour `userinfo`, que le serveur n'accepte pas.

Un client par machine, pour révoquer les `redirect_uri` d'une machine seule (retirer le client du
bureau ne touche pas la maison) :

| Client | `redirect_uris` |
|---|---|
| `claude-chef-ui-desktop-gab` | `https://localhost:8743/auth/callback`, `https://desktop-gab.taila7a600.ts.net/auth/callback` |
| `claude-chef-ui-framework-gab` | `https://localhost:8743/auth/callback`, `https://framework-gab.taila7a600.ts.net/auth/callback` |
| `claude-chef-ui-bureau` | `https://sdev.g4b.ovh:21761/auth/callback` |

Authelia n'a pas besoin de joindre ces adresses : c'est le navigateur qui y revient. Le certificat
autosigné ne le gêne donc pas.

## Requêtes, SSE et refus d'une autre origine

La chaîne, de l'extérieur vers l'intérieur : `AccessLog` → `guard` (en-têtes de sécurité, refus
d'une `Origin` étrangère, **avant** toute authentification) → authentification → routes. Dans #86,
`auth.Wrap` est avant `guard` et pose lui-même les en-têtes : la tâche de code réordonne.

L'authentification, quand OIDC est configuré :

- **Publics** : `/auth/login`, `/auth/callback`.
- **`/auth/basic`** : basic auth (§ « Le repli »).
- **Le reste**, dans cet ordre :
  1. cookie de session valide → passe (l'emporte sur des identifiants basic périmés que le
     navigateur garderait en cache) ;
  2. `Authorization: Basic` valide → passe (`curl -u`, scripts) ;
  3. `Authorization` présent mais faux → refus de #86, compté dans la limite globale, mais **sans
     `WWW-Authenticate`** (qui ferait surgir la fenêtre de basic auth) ;
  4. sinon : `GET /` (la seule page HTML) → 302 vers `/auth/login?next=/` ; toute autre requête
     (`/api/*`, flux SSE, fichiers statiques) → 401 sans `WWW-Authenticate`, avec l'en-tête
     `X-Chef-Login: /auth/login`.

Côté page :

- Un `fetch` d'API qui reçoit 401 **avec** `X-Chef-Login` : `location = /auth/login?next=<pathname
  + search + hash, encodé>` (la vue choisie vit dans le fragment). Sans cet en-tête (OIDC non
  configuré, comportement de #86), rien ne change.
- Une erreur `EventSource` ne montre pas le statut, mais `refreshList` interroge déjà
  `/api/sessions` toutes les 3 s : son 401 déclenche la redirection. Pas de sonde de plus.
- **Une seule fois** : un marqueur dans `sessionStorage` (qui survit au rechargement) empêche une
  seconde redirection en moins d'une minute ; la page affiche alors une erreur avec le lien
  `/auth/basic`. Sans lui, un cookie que le navigateur refuse de garder ferait boucler Authelia.

Sans OIDC configuré, tout reste comme dans #86.

Le cookie part avec `fetch` et `EventSource` de même origine : rien d'autre à changer dans la page.
Il est vérifié à l'ouverture d'un flux ; un flux ouvert ne se coupe pas quand le cookie expire. Le
retour d'Authelia est une navigation GET sans `Origin` (mode `query`) : `guard` le laisse passer.
CSP inchangée : la redirection vers Authelia est une navigation, pas une requête de la page
(`connect-src 'self'`). Le futur terminal (WebSocket) suivra la même règle : cookie à l'ouverture,
`Origin` contrôlée par `guard`.

## Le repli sur la basic auth

- Toujours actif (le hash `CLAUDE_CHEF_UI_HASH` reste obligatoire), y compris au bureau : sans
  lui, Authelia en panne ou injoignable fermerait la porte. La limite globale d'essais et
  l'empreinte du couple accepté de #86 sont inchangées.
- **`/auth/basic`** : demande la basic auth (401 + `WWW-Authenticate`, seule route qui l'envoie
  quand OIDC est configuré) ; une fois passée, pose le cookie de session (`method=basic`) et
  renvoie vers `next`.
- La page d'erreur de connexion du serveur (Authelia injoignable depuis le serveur, refus, `state`
  périmé) propose ce lien. Quand c'est **le navigateur** qui ne joint pas Authelia (Authelia en
  panne alors que la découverte est en cache, réseau du bureau), il reste sur sa propre page
  d'erreur, sans lien : `/auth/basic` est donc une URL à connaître (README, marque-page sur le
  téléphone).
- Le risque noté pour le port du bureau (tâche 2.9) change : un tiers qui épuise la limite globale
  ne bloque plus que le repli, pas une session déjà ouverte.

## Observabilité

Des lignes `slog`, sans jamais le `code`, un jeton, le `code_verifier`, le cookie ni un secret ;
aucun journal n'utilise `r.RequestURI` ni `r.URL.RawQuery` (le `code` est dans la requête d'URL du
retour) :

- `oidc discovery` (issuer, durée) au premier succès ; `oidc discovery failed` (erreur) à chaque
  essai raté (au plus un par minute).
- `auth login start` (hôte, `redirect_uri`, `next`).
- `auth login ok` (`user`, `sub`, `method=oidc|basic`, fin de session).
- `auth login refused` (`reason` : `authelia_error` avec le code d'erreur renvoyé,
  `state_mismatch`, `iss_mismatch`, `login_cookie_missing`, `token_exchange` avec le statut HTTP,
  `id_token` (champ en cause), `userinfo`, `sub_mismatch`, `user_not_allowed` avec le nom refusé).
- `auth session renewed` (`user`, âge depuis `login_at`, nouvelle fin).
- `auth session invalid` (`reason` : `expired`, `max_age`, `bad_signature`, `malformed`,
  `user_not_allowed`), avec l'adresse et l'âge de la session quand il est lisible : une ligne quand
  la raison change pour une même adresse, les répétitions en Debug (les relances de la page et les
  cookies bidon sur le port du bureau noieraient le journal).
- Le journal d'accès de #86 gagne `user` et `auth` (`session`, `basic` ou vide).

Ces lignes répondent à « pourquoi me redemande-t-il de me connecter ? » sans relancer en debug :
la dernière réémission donne l'âge de la session, le refus donne la raison.

## Le bureau

- **Joignabilité** (Gabriel, 05/12, relayé par le chef) : depuis le serveur du bureau, la
  découverte répond 200 en 0,06 s ; aucune variable de proxy, la sortie est directe.
- **Adresse** : `https://sdev.g4b.ovh:21761`. `sdev.g4b.ovh` est un enregistrement A vers l'adresse
  du serveur de dev partagé (PR terraform-ovh, que Gabriel fusionne ; la CI applique Terraform à la
  fusion). Le port est dans la plage de Gabriel. Le nom interne du serveur partagé n'apparaît pas
  dans les dépôts.
- Le navigateur du bureau doit aussi joindre `auth.srv-1.augendre.info` (public, en HTTPS).
- La configuration de l'hôte du bureau (service, options) n'existe pas encore dans les dotfiles :
  `claude-chef-ui*.service` et `.config/claude-chef-ui` y sont réservés aux desktops perso Arch.
  Elle relève de la tâche du bureau (2.9) ; ce plan n'y ajoute que les options `-oidc-*`.

## Tâches

1. **Ce plan** (PR de plan, relecture indépendante, fusion par le chef).
2. **DNS** (terraform-ovh) : `sdev.g4b.ovh` A ; **Gabriel fusionne** (la CI applique).
3. **Code** (`claude-chef-ui`, branche `authelia-oidc`), après la fusion de #86 :
   - `internal/adapters/httpui/oidc.go` (découverte, `/auth/login`, `/auth/callback`,
     `/auth/basic`) et `session.go` (cookie signé, clé de signature, réémission) ; chaîne
     réordonnée (`guard` avant l'authentification) ; câblage dans `cmd/claude-chef-ui/main.go`
     (options, refus de démarrer) ; nom `sdev.g4b.ovh` dans le certificat (selon #86) ; la page
     gère le 401 comme décrit.
   - Tests d'abord, avec un faux Authelia `httptest` : flux complet ; `state`, `nonce`, `aud`
     (chaîne et tableau), `iss` (jeton et retour), `exp`, `sub` faux refusés ; `issuer` de
     découverte différent refusé ; utilisateur non autorisé refusé ; `next` hostiles (`//x`, `/\x`,
     `/<TAB>/x`, `https://x`, octets de contrôle) ramenés à `/` ; cookie expiré, au-delà de 90
     jours, mal signé refusés ; `Max-Age` posé ; réémission après 24 h (`iat`) bornée à
     `login_at + 90 j`, et pas avant ; utilisateur retiré de `-oidc-users` refusé ; `GET /` → 302,
     API et SSE → 401 avec `X-Chef-Login` et sans `WWW-Authenticate`, y compris avec un `Basic`
     faux ; `Origin` étrangère refusée avant l'authentification ; basic auth toujours acceptée ;
     `/auth/basic` pose la session ; Authelia injoignable → serveur démarré, page d'erreur avec
     repli, découverte retentée au plus une fois par minute ; clé de signature créée en 0600,
     réutilisée, refusée si trop ouverte ; sans issuer, comportement de #86 ; aucun secret ni
     `code` dans les journaux ; test node de la page (redirection sur 401 avec `X-Chef-Login`
     seulement, `next` avec fragment, marqueur anti-boucle).
   - CHANGELOG, README (options, lien de secours `/auth/basic`), `CLAUDE.md` si besoin, et
     `docs/install.md`, sous-section « Forme sans Caddy » de « Serveur et accès » : options
     `-oidc-*`, basic auth de secours sur `/auth/basic`, `redirect_uri` à déclarer, clé de
     signature dans le dossier d'état, URL du bureau et nom dans le certificat (la session
     `install-doc` ne le fait pas).
   - Relecture indépendante, fusion par le chef, redéploiement local (`web-view-live-deploy`).
     Jusqu'à la PR dotfiles, le serveur local tourne sans `-oidc-issuer` : comportement inchangé.
4. **nixos-config** (branche `claude-chef-ui-oidc`) : politique `admins_seulement` et les trois
   clients publics (§ « Le client Authelia ») ; commentaire d'en-tête et section SSO du
   `CLAUDE.md` mis à jour. Build à blanc de srv-1, relecture indépendante ; **Gabriel fusionne**
   (consigne de cette tâche : un écart voulu au `CLAUDE.md` de nixos-config, qui prévoit une
   fusion immédiate, parce que la PR touche son IdP), le chef déploie `main` sur srv-1
   (`nixos-deploy-main`).
5. **dotfiles** (branche `claude-chef-ui-oidc`) : options `-oidc-*` dans `claude-chef-ui.service`
   des desktops ; **Gabriel fusionne**, puis `chezmoi apply` et redémarrage (accord permanent du
   04/12). Le bureau suit avec la tâche 2.9.
6. **Essai** avec Gabriel : son téléphone par `tailscale serve`, le desktop en local, puis le
   bureau une fois son service en place. Vérifier : `auth login ok` dans le journal, puis le
   lendemain l'absence de nouvelle demande ; que la session survit au redémarrage du navigateur
   sur un site en exception de certificat (`localhost`, bureau : traitement des cookies `Secure`
   dans ce cas à vérifier, pas à supposer) ; si la page est installée en web app sur l'iPhone, la
   navigation vers Authelia sort vers une vue Safari au stockage distinct : prévoir `/auth/basic`
   comme voie normale dans ce cas ; que la connexion par passkey sur Authelia propose « se
   souvenir de moi » (la reconnexion sans saisie en dépend).

L'installation (session `install-doc`) change ainsi : un client Authelia public par machine, trois
options de plus, le nom du bureau dans le certificat, l'URL de secours `/auth/basic` ; la basic
auth reste obligatoire.
