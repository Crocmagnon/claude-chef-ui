# Connexion par Authelia (OpenID Connect)

Décisions de Gabriel (05/12). Toutes sont les siennes, prises directement ou avec le chef ; aucune
n'est à confirmer :

- La vue web s'authentifie auprès de son Authelia (`https://auth.srv-1.augendre.info`) comme client
  OpenID Connect, directement dans le binaire. Pourquoi : sur son téléphone, la basic auth lui est
  redemandée après chaque période d'inactivité ; une session longue règle ce problème, et le même
  binaire fonctionne sur toute machine qui joint Authelia. Authelia est public, donc joignable hors
  du tailnet.
- La vue web du bureau se branche elle aussi sur son Authelia perso.
- Un client Authelia **public** (sans secret, PKCE obligatoire), un par machine.
- Au bureau, la vue web a son propre nom : `https://sdev.g4b.ovh:21761`.
- **Session en deux moitiés** (cookie + clé de page), et le nom `sdev.g4b.ovh` est gardé (décidé
  par Gabriel dans la session `authelia-oidc`).
- **Mot de passe seul en local seulement** (Gabriel, 05/12, avec le chef) : quand OIDC est
  configuré, la basic auth (`/auth/basic`, tout en-tête `Basic`, session `method=basic`) n'est
  acceptée qu'en local (§ « Le repli ») ; par le tailnet et au bureau, seule la voie Authelia est
  ouverte. Conséquence acceptée : Authelia en panne, plus d'accès par le téléphone, le tailnet
  ou le bureau ; seulement depuis la machine même ou par un tunnel SSH.
- **Tunnel SSH vers le bureau** (Gabriel, 05/12, avec le chef) : `-listen` devient répétable,
  le serveur du bureau écoute aussi sur `127.0.0.1:21761`, et le tunnel
  `ssh -L 21761:127.0.0.1:21761` le vise (même port des deux côtés : 8743 est pris sur le poste
  par sa propre vue web). Les trois conditions du local restent strictes.
- **OIDC par une bibliothèque éprouvée** (Gabriel, 05/12, avec le chef, en voyant la taille de
  #94) : on n'écrit pas l'OIDC soi-même. La phase B reprend `github.com/coreos/go-oidc/v3` et
  `golang.org/x/oauth2`, comme reader-hub. go-oidc vérifie la signature de l'`id_token` par le
  JWKS d'Authelia : cela remplace « pas de JWKS », la confiance dans TLS au lieu de la signature
  et « aucune dépendance nouvelle ». Préférer la bibliothèque standard est une recommandation,
  pas une règle (`docs/vision.md`).
- **Deux facteurs** : la politique `admins_seulement` est en `two_factor` (Gabriel, 05/12, avec le
  chef). Une passkey seule ne compte que pour un facteur (doc webauthn d'Authelia) : Authelia
  demande aussi le mot de passe. `experimental_enable_passkey_uv_two_factors` reste désactivé
  (expérimental, non supporté) : mot de passe plus second facteur.

Ce travail arrive **par-dessus le serveur sans Caddy** (PR #86, tâche 2.12 du plan de la phase 2) :
TLS autosigné, basic auth (`CLAUDE_CHEF_UI_HASH`), journal d'accès et `guard` restent. La basic auth
reste en secours.

## Résumé

- Flux *authorization code* + PKCE (S256) + `state` + `nonce`, client public, avec go-oidc et
  `x/oauth2` (comme reader-hub) ; signature de l'`id_token` vérifiée par JWKS.
- **Session en deux moitiés**, exigées ensemble : un cookie `HttpOnly` signé, et une clé aléatoire
  gardée dans le `localStorage` de l'origine, que la page envoie à chaque requête. Les cookies
  partent vers tous les ports d'un même nom d'hôte ; le `localStorage` est isolé par port.
- 30 jours glissants, plafonnés à 90 jours depuis la connexion ; la session survit aux
  redémarrages du serveur et du navigateur.
- Entrée : politique Authelia `group:admins` en `two_factor`, puis liste d'utilisateurs côté serveur (`gaugendre`).
- La coquille de la page (HTML, polices, icône) devient publique quand OIDC est configuré ; les
  données restent derrière la session, ou la basic auth en local seulement.
- Sans configuration OIDC, le serveur se comporte comme dans #86 (basic auth seule), à deux écarts
  près : la chaîne réordonnée refuse une `Origin` étrangère non authentifiée en 403 au lieu de 401,
  et un même couple refusé ne compte qu'une fois dans la limite globale (§ « Requêtes »).

## Ce qu'OIDC apporte par rapport à la basic auth seule

`/auth/basic` (§ « Le repli ») pose la même session longue après un mot de passe, mais en local
seulement : il ne règle pas la redemande sur le téléphone. OIDC ajoute un second facteur (une passkey, en plus
du mot de passe Authelia), une seule connexion Authelia pour toutes les machines,
et une révocation centrale à la reconnexion suivante (au plus 90 jours). En échange : du code en
plus, une dépendance à Authelia (d'où le repli), et, au bureau, quiconque visite le port voit une
redirection vers son domaine perso (`auth.srv-1.augendre.info`).

## Flux

Schéma illustratif : les adresses d'Authelia viennent de la découverte, pas de chemins écrits en dur.

```
page (sans clé, ou 401) ── location = /auth/login?next=<chemin + fragment> ──► claude-chef-ui
           ◄── 302 Authelia /authorize + cookie __Host-chef_login-<port> (10 min)
           ── deux facteurs sur Authelia (ou rien : session Authelia déjà ouverte) ──►
           ◄── 302 https://<Host>/auth/callback?code=…&state=…&iss=… ──
           ── GET /auth/callback ────────────────►  vérifie cookie de connexion, state, iss ;
                                                    POST point de jeton (oauth2.Exchange : code,
                                                      code_verifier, redirect_uri gardée dans le
                                                      cookie, client_id)
                                                    go-oidc vérifie l'id_token (signature par
                                                      JWKS, iss, aud, exp), puis nonce
                                                    GET userinfo (preferred_username)
                                                    contrôle sub et utilisateur autorisé
           ◄── 200 page de retour : cookie __Host-chef_session-<port> posé, cookie de connexion effacé ;
               la page range la clé dans localStorage puis location.replace(next)
```

Le flux suit `internal/adapters/web/oidc.go` de reader-hub, adapté au client public, à la
`redirect_uri` calculée par requête et au cookie de connexion chiffré.

- **Découverte** : `oidc.NewProvider` lit `/.well-known/openid-configuration` de l'issuer au
  premier besoin ; le `*oidc.Provider` est gardé en mémoire. go-oidc refuse un `issuer` de
  découverte différent de `-oidc-issuer` (OIDC Discovery § 4.3). Un échec n'empêche pas le
  serveur de démarrer (la basic auth doit marcher quand Authelia est injoignable, en local
  seulement : par le téléphone, le tailnet ou le bureau, il n'y a alors plus d'accès, sauf par un
  tunnel SSH) ; il est journalisé, et retenté au plus une fois par minute (sinon chaque visite
  attendrait les 10 s du délai) : ce garde-fou est à nous, reader-hub retente à chaque appel. Le
  contexte passé à `NewProvider` est `oidc.ClientContext(context.Background(), client)`, pas
  celui de la requête : go-oidc le garde pour ses lectures du JWKS.
- **`redirect_uri`** : `https://<Host de la requête>/auth/callback`, calculée à `/auth/login` et
  gardée dans le cookie de connexion pour l'échange de jeton (elle doit y être identique) ; un
  `oauth2.Config` est donc construit par requête, avec cette `RedirectURL`. Pas de liste côté
  serveur : Authelia compare à l'identique avec les URI déclarées pour le client, c'est lui le
  contrôle. Derrière `tailscale serve`, le `Host` d'origine est transmis (mesuré pour #86) ;
  l'essai le revérifie dans `auth login start`.
- **`response_mode=query`** (le défaut du flux *code*, qu'`AuthCodeURL` ne change pas) :
  `form_post` serait un POST intersite, qui ne porte pas le cookie de connexion (`SameSite=Lax`)
  et dont l'`Origin` étrangère serait refusée par `guard`.
- **`iss` du retour** (RFC 9207) : ni go-oidc ni `x/oauth2` ne le traitent ; à nous. Comparé à
  l'issuer dès qu'il est présent ; obligatoire quand la découverte annonce
  `authorization_response_iss_parameter_supported` (lu par `Provider.Claims` ; Authelia l'annonce,
  vérifié le 05/12 sur sa découverte).
- **Autorisation et échange de jeton** : `state`, `nonce` et `code_verifier` tirés par
  `oauth2.GenerateVerifier` (32 octets aléatoires en base64url, soit 43 caractères, le minimum de
  RFC 7636) ; `AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier))`, puis
  `Exchange(ctx, code, oauth2.VerifierOption(verifier))`. Client public : `ClientSecret` vide et
  `Endpoint.AuthStyle = oauth2.AuthStyleInParams`, donc `client_id` dans le corps de la requête
  (RFC 6749 § 4.1.3), sans authentification. `state` comparé en temps constant au cookie de
  connexion.
- **Scopes** : `openid profile` (comme reader-hub). Le serveur ne lit pas les groupes : le filtre
  par groupe est la politique Authelia.
- **Contrôle du jeton** : `Provider.Verifier(&oidc.Config{ClientID, SupportedSigningAlgs: RS256,
  ES256})` (comme reader-hub) vérifie la signature, `iss`, `aud` (chaîne ou tableau, qui contient
  le `client_id`) et `exp` (sans tolérance d'horloge : l'`id_token` est vérifié dès sa
  réception) ; il refuse aussi un `nbf` de plus de 5 minutes dans le futur. Le JWKS d'Authelia
  n'a qu'une clé RSA `RS256` (vérifié le 05/12). Le `nonce` est comparé par nous, en temps constant : go-oidc ne le vérifie pas.
  Un `id_token` où `iss`, `aud`, `exp` ou `nonce` manque est donc refusé. `azp` n'est pas
  vérifié (go-oidc ne le fait pas, reader-hub non plus) : Authelia émet un seul `aud`, le
  `client_id`. Les claims d'identité viennent de `userinfo` (`Provider.UserInfo` ; Authelia 4.39
  ne les met plus dans l'`id_token` par défaut), dont le `sub` doit égaler celui de l'`id_token`.
- **JWKS** : go-oidc lit le `jwks_uri` de la découverte au premier `Verify`, garde les clés en
  mémoire et ne les relit que devant un `kid` inconnu (rotation de clé chez Authelia). Un JWKS
  injoignable fait échouer la connexion (`id_token`), pas le serveur.
- **Pas de jeton de rafraîchissement** : le serveur ne garde ni `access_token` ni `refresh_token`
  après la connexion ; la durée de la session est la sienne (ci-dessous).
- **Client HTTP** vers Authelia (découverte, JWKS, jeton, `userinfo`) : un `http.Client` au
  transport par défaut (il suit `HTTPS_PROXY` s'il est défini ; au bureau, la sortie est
  directe), délai de 10 s, passé à go-oidc par `oidc.ClientContext` et à `x/oauth2` par la clé
  de contexte `oauth2.HTTPClient`.
- **Dépendances** : `github.com/coreos/go-oidc/v3` et `golang.org/x/oauth2` (versions de
  reader-hub ou plus récentes), qui amènent `github.com/go-jose/go-jose/v4`. `CLAUDE.md` les
  ajoute à sa liste avec la phase B.

## La session

### Pourquoi deux moitiés

Les cookies ne sont pas isolés par port, et `SameSite` ne regarde pas le port non plus : un cookie
part vers **tous les ports du même nom d'hôte**. Le `localStorage` et l'`Origin`, eux, tiennent
compte du port.

Au bureau, la vue web tourne dans une VM où Gabriel est seul ; seule la passerelle vers le NAT est
partagée : chaque collègue y a sa plage de ports, celle de Gabriel lui est exclusive (personne ne
peut se faire passer pour la vue web sur son port). Le nom
`sdev.g4b.ovh` n'est utilisé que par Gabriel, mais il pointe vers la même adresse, où les ports des
collègues répondent aussi : si le navigateur de Gabriel va sur `https://sdev.g4b.ovh:<port d'un
collègue>` (un lien, une redirection depuis une page que ce collègue contrôle), il lui envoie le
cookie. À la maison, `localhost` a le même défaut avec tout serveur de développement local.

D'où :

- **Le cookie** `__Host-chef_session-<port>` (`Secure`, `HttpOnly`, `SameSite=Lax`, `Path=/`, sans
  `Domain`, `Max-Age` égal à `exp − maintenant` à chaque émission : sans lui, le cookie
  disparaîtrait à la fermeture du navigateur) porte la session signée par le serveur.
- **La clé de page** : 32 octets aléatoires tirés par le serveur à la connexion, rendus une seule
  fois à la page de retour, qui la range dans `localStorage`. Le cookie n'en contient que
  l'empreinte (SHA-256). La page relit la clé dans `localStorage` à chaque requête (un autre onglet
  a pu se reconnecter) et l'envoie dans l'en-tête `X-Chef-Key` de chaque `fetch`, et en paramètre
  `k` des URL `EventSource` (un `EventSource` ne peut pas poser d'en-tête). Le futur terminal
  (WebSocket) suivra la même règle.
- Le serveur exige **les deux** : cookie valide et clé dont l'empreinte correspond (comparaison en
  temps constant).
- **La page de retour** pose la clé et `next` dans un `<script type="application/json">` lu par
  `JSON.parse` (rendu par `html/template`), jamais par concaténation dans un script : un `next`
  comme `/</script><script>…` y deviendrait sinon un XSS sur une route publique.

### Ce que chacun peut en faire

| Qui | Obtient | Peut |
|---|---|---|
| Un collègue dont le service répond sur `sdev.g4b.ovh:<son port>`, si Gabriel y navigue | le cookie (et le cookie de connexion) | rien avec : sans la clé, le cookie est refusé ; le cookie de connexion est chiffré (il ne lit ni `state`, ni `nonce`, ni `code_verifier`, de toute façon inutiles sans le `code`, qui ne revient qu'au port de Gabriel). Il peut **écraser ou effacer** le cookie : Gabriel est déconnecté, et se reconnecte. Il ne peut pas en fabriquer un (HMAC). Il lui faut de toute façon du HTTPS pour `sdev.g4b.ovh` : la CAA de `g4b.ovh` l'empêche d'obtenir un certificat public pour ce nom, et un certificat autosigné fait apparaître un avertissement que Gabriel devrait accepter ; en HTTP, un `Set-Cookie` `Secure` est refusé. |
| Un service local de la machine perso (`localhost`, autre port) | le cookie | rien, comme le collègue. |
| Un script injecté dans la page (par exemple par un transcript mal échappé ; la CSP autorise les scripts en ligne) | la clé, pas le cookie (`HttpOnly`) | agir comme Gabriel tant que la page est ouverte (avec le futur terminal, c'est un shell). Il peut aussi emporter la clé (une navigation `location = "https://…?k="` n'est pas bloquée par la CSP) : seule, elle ne sert à rien, mais combinée à un cookie capté sur un autre port, elle donne la session jusqu'à son terme. |
| **Quiconque obtient un accès à la VM du bureau** (Gabriel y est seul) | tout : clé de signature, mémoire du processus, transcripts sur le disque, hash bcrypt | tout. Aucune mesure web n'y peut rien, comme sur toute machine compromise. Les collègues ne passent que par la passerelle et arrivent sur l'adresse NATée, jamais en bouclage. |

### Un nom de cookie par port

Un cookie `__Host-` ne tient pas compte du port : sur le poste, la vue locale (`localhost:8743`)
et celle du bureau par tunnel (`localhost:21761`) écraseraient mutuellement leurs cookies de
session et de connexion, et les deux onglets se déconnecteraient en boucle. Chaque nom porte donc
le port de l'hôte de la requête (`r.Host`, 443 s'il n'en a pas) : `__Host-chef_session-8743`,
`__Host-chef_login-21761`. C'est le port de l'origine, donc la même frontière que le
`localStorage` qui garde la clé ; deux noms d'hôte différents ont déjà des cookies distincts
(décision du chef : un nom propre à chaque instance). Le suffixe vient de `r.Host`, donc du
client, y compris pour les hôtes non locaux (`*.ts.net`, `sdev.g4b.ovh`) : en mode session, une
requête dont l'hôte porte un port qui n'est pas un entier décimal de 1 à 65535 (`x:abc`,
`x:a;b=c`, `x:0`, `x:70000`, `x:`, `x:+80`, `x:080` : chiffres ASCII seulement, sans zéro de tête) reçoit 400 avant toute lecture ou pose de cookie ; pas de repli
sur 443, qui mélangerait deux instances.

### Contenu, durée, renouvellement

- **Cookie** : `base64url(JSON).base64url(HMAC-SHA-256)` avec `{v, user, sub, method, login_at,
  iat, exp, key_hash}` (`method` : `oidc` ou `basic`), plus `pw` pour `method=basic` : 8 octets
  de `HMAC(HMAC(clé, "basic-pw"), hash bcrypt courant)`, revérifiés à chaque requête, pour qu'un changement de
  `CLAUDE_CHEF_UI_HASH` coupe les sessions ouvertes par l'ancien mot de passe ; ni jeton ni
  secret.
- **Clé de signature** : 32 octets dans `$XDG_STATE_HOME/claude-chef-ui/session-signing.key`
  (créée en 0600 au premier démarrage puis réutilisée ; le serveur refuse de démarrer si elle est
  lisible par le groupe ou les autres) : la session survit aux redéploiements. Elle protège deux
  sortes de cookies, avec une clé dérivée par usage (`HMAC(clé, "session")` pour signer le
  cookie de session en HMAC-SHA-256, `HMAC(clé, "login")` pour chiffrer le cookie de connexion
  en AES-256-GCM), pour qu'un cookie de connexion ne puisse jamais passer pour un cookie de
  session, ni l'inverse ; `HMAC(clé, "basic-pw")` calcule le champ `pw` d'une session basic.
  Phase B : la clé est écrite dans un fichier temporaire du même dossier, synchronisé, puis
  liée au chemin par `os.Link` (et le dossier synchronisé), pour qu'un crash entre la création et
  l'écriture ne laisse pas un fichier vide qui bloque le démarrage (le cas de #94). `os.Link`
  plutôt qu'un renommage : il échoue si le fichier existe, donc une clé existante n'est jamais
  remplacée (deux démarrages simultanés gardent la même).
- **Durée** : 30 jours glissants, plafond de 90 jours depuis `login_at`, vérifié à chaque requête
  (refus si `maintenant > login_at + 90 j`). Une requête authentifiée dont le cookie a été émis il
  y a plus de 24 h (`maintenant − iat`) le réémet, avec `exp = min(maintenant + 30 j, login_at +
  90 j)` et la même empreinte de clé (la page n'a rien à faire).
- **Quand repasser par Authelia** : sur un navigateur de bureau qui ouvre la page au moins une fois
  par mois, tous les 90 jours. Sur iPhone, Safari efface le stockage écrit par script d'un site non
  visité pendant 7 jours d'usage de Safari : la clé disparaît, la page repasse par Authelia.
  Authelia ne redemande rien tant que sa propre session est ouverte (`remember_me = 1M`, une durée
  fixe et non glissante à ce qu'on en sait : à vérifier) ; sinon, mot de passe et second facteur (une passkey).
- **À chaque requête**, `user` est revérifié : contre `-oidc-users` pour `method=oidc`, contre
  l'utilisateur basic (`gabriel`) pour `method=basic`. Retirer quelqu'un de la configuration coupe
  ses sessions au redémarrage suivant.
- **Révocation** : un retrait côté Authelia (groupe, utilisateur, client) ne coupe pas une session
  ouverte avant son terme (90 jours au plus). Le levier immédiat (téléphone perdu, par exemple) :
  supprimer `session-signing.key` et redémarrer, ce qui coupe toutes les sessions.
- **Pas de déconnexion** : avec le consentement implicite et la session Authelia d'un mois, la
  navigation suivante reconnecterait sans rien demander. Effacer la clé de `localStorage` suffit à
  un essai.
- **Une page installée en web app** sur l'écran d'accueil de l'iPhone a son propre stockage ; la
  navigation vers Authelia en sort vers une vue Safari au stockage distinct : à vérifier à
  l'essai ; `/auth/basic` n'y est pas un recours (le téléphone n'est jamais local).

### Cookie de connexion

`__Host-chef_login-<port>` (`Max-Age` 10 min, mêmes attributs) : `state`, `nonce`, `code_verifier`,
`redirect_uri`, `next` et `exp` (émission + 10 min, vérifié par `/auth/callback` : `Max-Age`
n'est appliqué que par le navigateur), **chiffrés** en AES-256-GCM (décision de Gabriel, 05/12, relayée par le
chef ; nonce GCM aléatoire de 12 octets, clé dérivée « login », bibliothèque standard) : le cookie
part aussi vers les autres ports de l'hôte, et le `code_verifier` n'a pas à y être lisible. Il lie le retour d'Authelia au navigateur qui a commencé
la connexion (pas de *login CSRF*), et il est effacé (`Max-Age=0`) à la fin de `/auth/callback`,
réussi ou non. Deux onglets qui se connectent en même temps : le second écrase le premier, dont le
retour échoue sur `state` ; la page d'erreur propose « se reconnecter », sans relance automatique
(deux relances croisées s'écraseraient sans fin).

### `next`

Refusé (remplacé par `/`) s'il dépasse 1 Kio (le cookie de connexion qui le porte dépasserait
sinon les 4 Kio qu'un navigateur garde), s'il contient `\`, si `url.Parse` échoue (il refuse
déjà les octets < 0x20 et 0x7F) ou y trouve un schéma ou un hôte, ou s'il ne commence pas par `/` ou commence par `//`. Les navigateurs retirent
tabulations et sauts de ligne d'une URL : `/<TAB>/evil.com` deviendrait `//evil.com`. Règle
appliquée à `/auth/login` et `/auth/basic`, revérifiée au retour. Le fragment y est gardé (la vue
choisie vit dans `location.hash`).

## Qui a le droit d'entrer

1. **Authelia** : nouvelle politique `admins_seulement` (`two_factor`, `group:admins`) sur les
   clients `claude-chef-ui-*`. Le groupe `famille` (Claire) n'y a pas accès, contrairement aux
   clients Readeck/Miniflux. `two_factor`, contrairement aux autres clients (`one_factor`) : la
   vue web donne la main sur les sessions Claude Code.
2. **Le serveur** : `preferred_username` doit être dans `-oidc-users`. Valeur : `gaugendre` (son
   nom Authelia, comme `login` dans reader-hub). Seconde barrière si une politique Authelia est un
   jour élargie.

## Configuration

| Réglage | Où | Valeur |
|---|---|---|
| `-oidc-issuer` | option | `https://auth.srv-1.augendre.info` ; vide = OIDC désactivé |
| `-oidc-client-id` | option | `claude-chef-ui-<machine>` |
| `-oidc-users` | option | `gaugendre` (liste séparée par des virgules) |

Le serveur refuse de démarrer, avec un message clair (comme sans hash bcrypt), si l'issuer est
configuré sans client ou sans utilisateurs, ou avec `-socket` (déprécié, sans TLS : les cookies
`Secure` n'y marcheraient pas). Au bureau, le certificat autosigné doit porter `sdev.g4b.ovh` :
l'hôte de `-listen` ne le donne pas avec `0.0.0.0:21761`. L'option répétable `-tls-name` (noms DNS ou
IP ajoutés aux noms du certificat, refait quand la liste change) est dans `main` (#89) ; le
bureau passera `-tls-name sdev.g4b.ovh`.

## Le client Authelia

Client **public** (décision de Gabriel) : `public = true`, `token_endpoint_auth_method = "none"`,
`require_pkce = true` (Authelia l'impose déjà aux clients publics ; écrit pour être explicite),
`pkce_challenge_method = "S256"`, `consent_mode = "implicit"`, `authorization_policy =
"admins_seulement"`, scopes `openid profile`.

Pourquoi pas de secret : il ne protégerait que l'échange d'un `code` volé, ce que PKCE fait déjà (le
`code_verifier` ne quitte pas le serveur, et le cookie de connexion lie le `code` au navigateur) ;
le serveur n'accepte aucun jeton venu de l'extérieur. Un secret aurait coûté un gabarit de service,
un fichier d'environnement, une copie Bitwarden et une rotation, alors que les dotfiles mettent les
secrets perso et pro dans le même git-crypt, que l'hôte du bureau déchiffre aussi. Pire cas sans
secret : un `code` intercepté par un processus local sur `localhost:8743` pendant que le serveur est
arrêté, qui ne rapporte qu'un jeton pour `userinfo`, que le serveur n'accepte pas.

Un client par machine, pour révoquer les `redirect_uri` d'une machine seule (retirer le client du
bureau ne touche pas la maison) :

| Client | `redirect_uris` |
|---|---|
| `claude-chef-ui-desktop-gab` | `https://localhost:8743/auth/callback`, `https://desktop-gab.taila7a600.ts.net/auth/callback` |
| `claude-chef-ui-framework-gab` | `https://localhost:8743/auth/callback`, `https://framework-gab.taila7a600.ts.net/auth/callback` |
| `claude-chef-ui-bureau` | `https://sdev.g4b.ovh:21761/auth/callback`, `https://localhost:21761/auth/callback` (tunnel SSH `ssh -L 21761:127.0.0.1:21761` vers le serveur du bureau, Gabriel 05/12) |

Authelia n'a pas besoin de joindre ces adresses : c'est le navigateur qui y revient. Le certificat
autosigné ne le gêne donc pas. Grâce au nom `sdev.g4b.ovh`, aucun nom d'hôte du travail n'entre dans
nixos-config ni dans les dotfiles (dépôts publics), et rien n'est à chiffrer.

## Requêtes, SSE et refus d'une autre origine

La chaîne, de l'extérieur vers l'intérieur : `AccessLog` → `guard` (en-têtes de sécurité, refus
d'une `Origin` étrangère, **avant** toute authentification) → authentification → routes. Dans #86,
`auth.Wrap` est avant `guard` et pose lui-même les en-têtes : la tâche de code réordonne.

L'authentification, quand OIDC est configuré :

- **Publics** : la coquille de la page (`GET /`, polices, icône : du code public, qui n'embarque
  jamais de donnée, sans rendu côté serveur), `/auth/login`, `/auth/callback`.
- **`/auth/basic`** : basic auth, en local seulement (§ « Le repli »).
- **Le reste** (`/api/*`, les flux SSE), dans cet ordre :
  1. cookie de session valide **et** clé correcte → passe (l'emporte sur des identifiants basic
     périmés que le navigateur garderait en cache) ;
  2. `Authorization: Basic` valide **et** requête locale → passe (`curl -u`, scripts) ; hors
     local, un `Basic`, juste ou faux, n'est pas examiné : ni bcrypt, ni compte dans la limite,
     ni 429 pendant un blocage, mais le 401 du point 4 (avec `X-Chef-Login`), pour que la page
     aille vers Authelia même quand des essais locaux ont bloqué le repli ;
  3. `Authorization` présent mais faux, en local → refus de #86 (401, ou 429 pendant un blocage), mais
     **sans `WWW-Authenticate`** (qui ferait surgir la fenêtre de basic auth) et avec
     `X-Chef-Login: /auth/login`, pour que la page aille se connecter. Un même couple refusé ne
     compte qu'une fois dans la limite globale (empreintes HMAC des 8 derniers couples refusés,
     comme celle du couple accepté ; deux clients périmés qui alternent ne recomptent pas) : sinon, après un changement de hash, les identifiants périmés que
     le navigateur renvoie à chaque interrogation de la page (toutes les 3 s) bloqueraient tout le
     monde en 429 en moins d'une minute ;
  4. sinon → 401 sans `WWW-Authenticate`, avec l'en-tête `X-Chef-Login: /auth/login`.

Côté page :

- Un `fetch` d'API qui reçoit 401 **avec** `X-Chef-Login` : si la clé de `localStorage` est encore
  celle envoyée, elle est effacée (sinon un autre onglet vient de se reconnecter : on réessaie avec
  la nouvelle) ; puis `location = /auth/login?next=<pathname + search + hash, encodé>`. Sans clé,
  la page fait de même au premier 401. Sans cet en-tête (OIDC non configuré, comportement de #86),
  rien ne change : la page ne redirige jamais vers un `/auth/login` qui n'existe pas.
- Une erreur `EventSource` ne montre pas le statut, mais `refreshList` interroge déjà
  `/api/sessions` toutes les 3 s : son 401 déclenche la redirection. Pas de sonde de plus.
- **Une seule fois** : un marqueur dans `sessionStorage` (qui survit au rechargement) empêche une
  seconde redirection en moins d'une minute ; la page affiche alors une erreur avec le lien
  `/auth/basic` (utile en local seulement). Sans lui, un cookie que le navigateur refuse de garder (cookie `Secure` d'un site
  en exception de certificat, par exemple) ferait boucler Authelia. La coquille étant publique, la
  page se charge à chaque tour et le marqueur s'applique.

Sans OIDC configuré, tout reste derrière la basic auth comme dans #86, coquille comprise, à deux
écarts près :

- `guard` passant avant l'authentification, une requête d'une `Origin` étrangère sans mot de
  passe reçoit 403 au lieu de 401. Aucun test de #86 ne couvre ce cas
  (`TestSecureTailscaleHostAndOrigin` envoie le mot de passe et attend déjà 403) : la phase A
  l'écrit (avec mot de passe ; la phase B le refait sans, § Tâches).
- La déduplication des 8 derniers couples refusés (point 3) s'applique aussi sans mode session :
  le même mauvais couple ne compte qu'une fois dans la limite globale. Écart accepté à la
  relecture de #94.

Le cookie part avec `fetch` et `EventSource` de même origine. Il est vérifié, avec la clé, à
l'ouverture d'un flux ; un flux ouvert ne se coupe pas quand la session expire. Le retour d'Authelia
est une navigation GET sans `Origin` (mode `query`) : `guard` le laisse passer. Une requête d'une
autre origine n'a pas la clé (autre `localStorage`) ; `guard` la refuse de toute façon. CSP
inchangée : la redirection vers Authelia est une navigation, pas une requête de la page
(`connect-src 'self'`).

## Le repli sur la basic auth

- **En local seulement** quand OIDC est configuré (le hash `CLAUDE_CHEF_UI_HASH` reste
  obligatoire) : depuis la machine même, ou par tunnel SSH. Par le tailnet et au bureau
  (`sdev.g4b.ovh`), seule la voie Authelia est ouverte. Une requête est locale si les trois
  conditions sont réunies :
  1. l'adresse distante est une adresse de bouclage (127.0.0.0/8, `::1`, `::ffff:127.0.0.1`) ;
  2. l'hôte de la requête (`r.Host`, comparé en minuscules, port facultatif, IPv6 entre
     crochets) est `localhost`, `127.0.0.1` ou `[::1]` : jamais `*.ts.net` ni `sdev.g4b.ovh`, ni
     `localhost.`, ni un port vide (`localhost:`, `127.0.0.1:`, `[::1]:`) ou non numérique. `net.SplitHostPort` échoue sans port : ne
     l'appeler que si un port suit le dernier `]` ou le seul `:` ;
  3. aucun en-tête posé par `tailscale serve` : ni `Tailscale-User-*`, ni `X-Forwarded-For`
     (présence testée par `_, ok := r.Header["X-Forwarded-For"]`, pas par `Get`, qui confond
     absent et vide).
  L'adresse seule ne suffit pas : `tailscale serve` se connecte depuis 127.0.0.1
  (`https+insecure://localhost:8743`). La condition 3 tient grâce à `X-Forwarded-For`, que
  `tailscale serve` pose (il remplace la valeur reçue : un client ne peut ni le forger ni le
  retirer) ; `Tailscale-User-*` n'est qu'un indice de plus, absent pour un nœud étiqueté. Le
  `Host` (condition 2), lui, vient du client : il n'arrête qu'une erreur, pas un tiers. Hors local : un `Basic` même juste reçoit 401 sans
  `WWW-Authenticate`, avec `X-Chef-Login` ; `/auth/basic` répond 403 ; un cookie
  `method=basic` est refusé (`basic_not_local`).
- **Limite** : un autre proxy local qui ne pose pas `X-Forwarded-For` (nginx par défaut, socat,
  `ssh -R`, `tailscale serve --tcp`) rendrait ses clients « locaux ». Seul `tailscale serve` en
  `https+insecure://` est admis devant le serveur.
- **Au bureau** (Gabriel, 05/12, avec le chef) : le serveur tourne dans une VM où Gabriel est
  seul ; seule la passerelle vers le NAT est partagée. Les collègues arrivent par elle sur
  l'adresse NATée, jamais en bouclage : seul Gabriel, par son tunnel vers `127.0.0.1:21761`, est
  « local ». Le mot de passe seul y reste donc accepté en local, comme partout.
- Sans OIDC configuré, la basic auth de #86 est acceptée partout (avec les deux écarts de
  § « Requêtes »).
- La limite globale d'essais et l'empreinte du couple accepté de #86 sont inchangées.
- **Au bureau** : la forme sans Caddy y écoute sur l'adresse NATée (`-listen <adresse>:21761`).
  Un tunnel vers cette adresse arriverait depuis l'adresse du serveur lui-même, pas depuis
  127.0.0.1. D'où (décision de Gabriel) : `-listen` répétable (phase B), un second
  `-listen 127.0.0.1:21761`, et le tunnel `ssh -L 21761:127.0.0.1:21761`. Par ce tunnel, l'hôte
  est `localhost:21761` : la connexion Authelia (URI déclarée pour le client du bureau) et le
  repli par mot de passe y marchent tous deux. Tant que le serveur du bureau n'écoute que sur l'adresse
  NATée (avant la phase B), le tunnel `ssh -L 21761:127.0.0.1:21761` ne mène à rien, même pour
  la voie Authelia : il faut d'ici là un tunnel vers `<adresse>:21761`, par lequel seule la
  connexion Authelia passe (l'hôte est `localhost:21761`, mais la connexion n'arrive pas du
  bouclage).
- **`/auth/basic`** : demande la basic auth (401 + `WWW-Authenticate`, seule route qui l'envoie
  quand OIDC est configuré) ; une fois passée, rend la même page de retour que `/auth/callback`
  (cookie `method=basic` et clé), puis `next`.
- La page d'erreur de connexion du serveur (Authelia injoignable depuis le serveur, refus, `state`
  périmé) propose ce lien, utile en local seulement. Quand c'est **le navigateur** qui ne joint pas Authelia (Authelia en
  panne alors que la découverte est en cache, réseau du bureau), il reste sur sa propre page
  d'erreur, sans lien : `/auth/basic` est donc une URL à connaître (README), en local.
- Le risque noté pour le port du bureau (tâche 2.9) disparaît : hors local, un `Basic` ne compte
  pas dans la limite globale, donc un tiers ne peut plus bloquer le repli depuis le port.

## Observabilité

Des lignes `slog`, sans jamais le `code`, un jeton, le `code_verifier`, la clé de page, le cookie
ni un secret ; aucun journal n'utilise `r.RequestURI` ni `r.URL.RawQuery` (le `code` et la clé `k`
sont dans des requêtes d'URL) :

- `oidc discovery` (issuer, durée) au premier succès ; `oidc discovery failed` (erreur) à chaque
  essai raté (au plus un par minute).
- `auth login start` (hôte, `redirect_uri`, `next`).
- `auth login ok` (`user`, `sub`, `method=oidc|basic`, fin de session).
- `auth login refused` (`reason` : `authelia_error` avec le code d'erreur renvoyé,
  `authelia_unreachable` (découverte impossible), `state_mismatch`, `iss_mismatch`, `login_cookie_missing`, `token_exchange` avec le statut HTTP
  et le code d'erreur OAuth, `id_token` (message de go-oidc, qui ne cite pas le jeton),
  `nonce_mismatch`, `userinfo` avec le statut, `sub_mismatch`, `user_not_allowed` avec le nom
  refusé). Comme reader-hub : jamais `RetrieveError.Error()` ni le message brut d'un refus de
  `userinfo`, qui citent le corps de la réponse.
- `auth session renewed` (`user`, âge depuis `login_at`, nouvelle fin).
- `auth session invalid` (`reason` : `expired`, `max_age`, `bad_signature`, `malformed`,
  `key_missing`, `key_mismatch`, `user_not_allowed`, `basic_not_local`), avec l'adresse et l'âge de la session quand
  il est lisible : une ligne quand la raison change pour une même adresse, les répétitions en
  Debug (les relances de la page et les cookies bidon sur le port du bureau noieraient le journal).
- Le journal d'accès de #86 gagne `user` et `auth` (`session`, `basic` ou vide ; `oidc` pour la
  requête `/auth/callback` qui ouvre une session par Authelia) : `AccessLog`,
  en tête de chaîne, pose dans le contexte de la requête un pointeur vers une petite structure
  que l'authentification remplit, et l'écrit à la fin de la requête.

Ces lignes répondent à « pourquoi me redemande-t-il de me connecter ? » sans relancer en debug :
la dernière réémission donne l'âge de la session, le refus donne la raison.

## Le bureau

- **Joignabilité** (Gabriel, 05/12, relayé par le chef) : depuis le serveur du bureau, la
  découverte répond 200 en 0,06 s ; aucune variable de proxy, la sortie est directe.
- **Adresse** : `https://sdev.g4b.ovh:21761`. `sdev.g4b.ovh` est un enregistrement A vers l'adresse
  publique de la passerelle NAT partagée du bureau (PR terraform-ovh #12, fusionnée et appliquée le 05/12), qui mène à la VM de Gabriel. Le port est dans la plage de Gabriel. Le nom interne du serveur
  n'apparaît dans aucun dépôt.
- Le navigateur du bureau doit aussi joindre `auth.srv-1.augendre.info` (public, en HTTPS).
- La configuration de l'hôte du bureau (service, options) n'existe pas encore dans les dotfiles :
  `claude-chef-ui*.service` et `.config/claude-chef-ui` y sont réservés aux desktops perso Arch.
  Elle relève de la tâche du bureau (2.9) ; ce plan n'y ajoute que les options `-oidc-*`.

## Tâches

1. **Ce plan** (PR de plan, relecture indépendante, fusion par le chef).
2. **DNS** (terraform-ovh #12) : `sdev.g4b.ovh` A ; fusionnée et appliquée le 05/12, le nom résout en `5.196.197.1`, l'adresse NAT du port 21761
   (confirmé par Gabriel, relayé par le chef).
3. **Code, phase A : la session** (`claude-chef-ui`, branche `authelia-oidc`, une PR), après la
   fusion de #86. Pas d'OIDC.
   - `internal/adapters/httpui/session.go` (cookie signé, clé de page, clé de signature,
     réémission) ; chaîne réordonnée (`AccessLog` → `guard` → authentification → routes) ;
     `/auth/basic` (qui pose la session et rend la page de retour) ; la page envoie la clé et gère
     le 401 comme décrit ; les journaux de session. Le mode session est activé par une option
     interne de `httpui`, que la phase B branche sur `-oidc-issuer` : sans elle, comportement de
     #86 (hors l'ordre de la chaîne, § « Requêtes »).
   - Laisse en attente : la découverte, `/auth/login`, `/auth/callback`, le cookie de connexion,
     les options `-oidc-*` et leurs refus de démarrer.
   - Tests d'abord :
     - attributs exacts du cookie de session (`__Host-`, `Secure`, `HttpOnly`, `SameSite=Lax`,
       `Path=/`, sans `Domain`, `Max-Age`) ; nom suffixé du port de l'hôte (443 sans port) ; hôtes `x:abc`, `x:a;b=c`, `x:0`,
       `x:70000`, `x:`, `x:+80` et `x:080` en 400 sans cookie posé ; deux
       sessions sur `localhost:8743` et `localhost:21761` coexistent dans un même jar de
       cookies, chacune acceptée sur son port et ignorée sur l'autre ;
     - cookie sans clé, avec mauvaise clé, expiré, au-delà de 90 jours, mal signé refusés ; clé
       acceptée en en-tête et en paramètre `k` du SSE ; réémission après 24 h (`iat`) bornée à
       `login_at + 90 j`, et pas avant ; session `basic` revérifiée contre l'utilisateur basic,
       et refusée après un changement de hash ;
     - coquille publique, API et SSE en 401 avec `X-Chef-Login` et sans `WWW-Authenticate`, y
       compris avec un `Basic` faux (compté une fois dans la limite globale, même renvoyé en
       boucle, y compris deux couples faux qui alternent ; 429 avec `X-Chef-Login` pendant un blocage) ; session valide prioritaire
       sur un `Basic` périmé ; `Origin` étrangère refusée avant l'authentification ; basic auth
       acceptée en local ; `/auth/basic` pose la session ; `next` hostiles (`//x`, `/\x`,
       `/<TAB>/x`, `https://x`, octets de contrôle, plus de 1 Kio) ramenés à `/` ; `next` contenant `</script>`
       et des guillemets sans effet dans la page de retour ;
     - requête locale : en mode session, pour un `Basic` juste sur l'API, pour `/auth/basic` et
       pour un cookie `method=basic`, accepté depuis le bouclage avec l'hôte `localhost` (le cas
       du tunnel SSH), refusé depuis le bouclage avec l'hôte `x.ts.net`, avec `Tailscale-User-Login`,
       avec `X-Forwarded-For`, et depuis une adresse non locale avec l'hôte `localhost` ; hors
       mode session, un `Basic` du tailnet passe toujours ; de plus : adresses distantes `::1`
       et `::ffff:127.0.0.1` acceptées ; hôtes `127.0.0.1` et `[::1]` avec et sans port, et
       `LOCALHOST:8743`, acceptés ; `Tailscale-User-Name` seul refusé ; `X-Forwarded-For`
       présent mais vide refusé (c'est la présence qui compte) ; `localhost.`, `localhost:`,
       `127.0.0.1:`, `[::1]:` et un port non numérique (`localhost:abc`) refusés ;
     - clé de signature créée en 0600, réutilisée, refusée si trop ouverte ; mode session inactif :
       comportement de #86 ;
     - aucune clé ni secret dans les journaux ; `user` et `auth` présents dans la ligne d'accès ;
       `Origin` étrangère sans mot de passe en 403 (et non plus 401) hors mode session (test
       nouveau) ;
     - test node de la page : sans `X-Chef-Login`, aucune redirection ; redirection sur 401 avec
       `X-Chef-Login`, `next` avec fragment ; clé relue à chaque requête et effacée seulement si
       c'est celle envoyée ; marqueur anti-boucle (une seule boucle, puis l'erreur).
   - Pas de README ni de CHANGELOG pour `/auth/basic` : en production, rien n'y mène avant la
     phase B.
   - Critère de sortie, avant la fusion : mesurer sur le `tailscale serve` installé que
     `X-Forwarded-For` est posé sur chaque requête relayée, qu'une valeur forgée par le client
     est remplacée, et qu'une requête avec `Connection: X-Forwarded-For` (en HTTP/1.1) ne le fait
     pas tomber ; version de `tailscale` notée. La condition 3 du local en dépend. Mesuré le
     05/12 sur tailscale 1.104.7 (desktop-gab), par un écho temporaire derrière
     `tailscale serve --https=10443 http://127.0.0.1:18999`, retiré ensuite, la configuration 443
     inchangée : `X-Forwarded-For` toujours posé à l'adresse tailnet ; `X-Forwarded-For: 1.2.3.4`
     et `Tailscale-User-Login` forgés remplacés ; `Connection: X-Forwarded-For` (et
     `…, Tailscale-User-Login`) sans effet. Refait le même jour en `https+insecure://` (écho TLS
     autosigné derrière `tailscale serve --https=10443 https+insecure://localhost:18999`, retiré
     ensuite) : mêmes résultats, adresse distante 127.0.0.1. Le critère est rempli ; la mesure n'est
     pas à refaire avant la fusion, l'essai de la phase B la revérifie sur le serveur réel.
   - Relecture indépendante, fusion par le chef, redéploiement local (`web-view-live-deploy`) :
     sans mode session, rien ne change pour Gabriel.
4. **Code, phase B : OIDC** (branche `authelia-oidc-b`, une PR), après la phase A.
   - `internal/adapters/httpui/oidc.go` (découverte, `/auth/login`, `/auth/callback`, cookie de
     connexion) ; câblage dans `cmd/claude-chef-ui/main.go` (options `-oidc-*`, refus de
     démarrer) ; `-listen` répétable (une écoute TLS par adresse, même certificat ; décision de
     Gabriel pour le tunnel du bureau, § « Le repli »). `-tls-name` est déjà dans `main` (#89).
   - Laisse en attente : la déclaration des clients (nixos-config) et les options sur chaque
     machine (dotfiles).
   - Dépendances `github.com/coreos/go-oidc/v3` et `golang.org/x/oauth2` (§ « Flux »).
   - Tests d'abord, avec un faux Authelia `httptest` (TLS, client HTTP du test) qui signe ses
     `id_token` (RS256, clé générée par le test) et sert son JWKS :
     - flux complet ; le faux Authelia exige `client_id` dans le corps, un `code_verifier` d'au
       moins 43 caractères dont le S256 égale le `code_challenge` reçu, et la même
       `redirect_uri` qu'à l'autorisation ; réponse non 200 du point de jeton, échec de
       `userinfo` ;
     - `id_token` signé par une autre clé, ou d'un `kid` inconnu, refusé ; `state`, `nonce`,
       `aud` (chaîne et tableau), `iss` (jeton, retour faux annoncé ou non, retour absent quand
       annoncé), `exp`,
       `sub` faux refusés ; `id_token` sans `iss`, `aud`, `exp` ou `nonce` refusé ; `issuer` de
       découverte différent refusé ;
       utilisateur non autorisé refusé, et retiré de `-oidc-users` après la connexion ;
     - cookie de connexion absent, expiré (son `exp` chiffré dépassé), et effacé après le
       retour ; attributs exacts ;
       cookie de connexion présenté comme cookie de session refusé, et l'inverse ; contenu du
       cookie de connexion illisible en clair (ni `state` ni `code_verifier` dans sa valeur),
       cookie de connexion altéré d'un octet refusé ; deux cookies de connexion de même
       contenu différents (nonce GCM aléatoire) ;
     - Authelia injoignable → serveur démarré, page d'erreur avec repli, découverte retentée au
       plus une fois par minute ;
     - refus de démarrer : issuer sans client, sans utilisateurs, ou avec `-socket` ; sans
       issuer, comportement de la phase A sans mode session ;
     - aucun `code` ni jeton dans les journaux ;
     - `-listen` répété : le serveur répond sur chaque adresse ; une adresse en double ou
       invalide refuse le démarrage ; les noms du certificat viennent de **toutes** les adresses
       `-listen` (aujourd'hui `CertNames` et `main.go` n'en prennent qu'une).
   - Retouches de la relecture de #94 (mineures, acceptées par le chef) :
     - `/auth/basic` en GET seulement : un HEAD ouvre aujourd'hui une session orpheline (cookie
       posé, clé jamais lue par une page).
     - Le test d'une `Origin` étrangère hors mode session se fait sans mot de passe (il en
       envoie un aujourd'hui), pour couvrir le 403 au lieu de 401.
     - `cleanNext` : retirer le refus explicite des octets de contrôle, code mort (`url.Parse`
       les refuse déjà) ; le test des octets de contrôle reste.
     - Code inatteignable après le 400 sur port invalide : `validPort` dans `isLocal`, et le
       repli sur 443 de `sessionCookieName` pour un port invalide (le 443 d'un hôte sans port
       reste).
     - Fusionner `outcome` et `verdict`, qui disent la même chose.
     - `refused` : un ensemble borné à 8 empreintes suffit, au lieu de la LRU actuelle.
     - `LoadSigningKey` : fichier temporaire synchronisé, puis `os.Link` (jamais de remplacement
       d'une clé existante ; § « Contenu, durée, renouvellement »), avec un test (un fichier de
       clé vide n'est jamais laissé).
   - CHANGELOG, README (options, lien de secours `/auth/basic`), `CLAUDE.md` (dépendances), et `docs/install.md`, sous-section
     « Forme sans Caddy » de « Serveur et accès » : options `-oidc-*`, basic auth de secours sur
     `/auth/basic`, `redirect_uri` à déclarer, clé de signature dans le dossier d'état, URL du
     bureau et nom dans le certificat, second `-listen 127.0.0.1:21761` et tunnel
     `ssh -L 21761:127.0.0.1:21761` au bureau (la session `install-doc` ne le fait pas).
   - Relecture indépendante, fusion par le chef, redéploiement local (`web-view-live-deploy`).
     Jusqu'à la PR dotfiles, le serveur local tourne sans `-oidc-issuer` : comportement inchangé.
5. **nixos-config** (branche `claude-chef-ui-oidc`) : politique `admins_seulement` (`two_factor`) et les trois
   clients publics (§ « Le client Authelia ») ; commentaire d'en-tête et section SSO du
   `CLAUDE.md` mis à jour. Build à blanc de srv-1, relecture indépendante ; **Gabriel fusionne**
   (consigne de cette tâche : un écart voulu au `CLAUDE.md` de nixos-config, qui prévoit une
   fusion immédiate, parce que la PR touche son IdP), le chef déploie `main` sur srv-1
   (`nixos-deploy-main`).
6. **dotfiles** (branche `claude-chef-ui-oidc`) : options `-oidc-*` dans `claude-chef-ui.service`
   des desktops ; **Gabriel fusionne**, puis `chezmoi apply` et redémarrage (accord permanent du
   04/12). Le bureau suit avec la tâche 2.9.
7. **Essai** avec Gabriel : son téléphone par `tailscale serve`, le desktop en local, puis le
   bureau une fois son service en place. Vérifier : `auth login ok` dans le journal, et le
   `redirect_uri` de `auth login start` (le `Host` transmis par `tailscale serve`) ; le lendemain,
   l'absence de nouvelle demande ; que la session (cookie **et** `localStorage`) survit au
   redémarrage du navigateur sur un site en exception de certificat (`localhost`, bureau : à
   vérifier, pas à supposer) ; la web app de l'iPhone si Gabriel l'utilise ; que la connexion
   Authelia (mot de passe et second facteur, une passkey) propose « se souvenir de moi » (la reconnexion sans saisie en dépend) ;
   qu'Authelia demande bien les deux facteurs ; les en-têtes que pose le `tailscale serve`
   installé (`X-Forwarded-For` présent, `Tailscale-User-*`), mesurés (acquis le 05/12 par le
   journal, version non notée : voir le § Handoff).

L'installation change ainsi : un client Authelia public par machine, trois options de plus, le nom
du bureau dans le certificat, l'URL de secours `/auth/basic` (en local) ; la basic auth reste
obligatoire.

## Handoff

Passation de la session `authelia-oidc` (id `be7b7c9b`, 05/12 au soir, contexte plein ; elle avait
repris `e9411337`). Le code est livré et en service : ce qui reste est du suivi (vérification du
06/12) et le bureau (à partir du 07/12). Le chef lance la session suivante quand l'une de ces deux
choses arrive, dans le worktree `.claude/worktrees/authelia-oidc` (se mettre sur `origin/main`), en
gardant le nom `authelia-oidc`.

**État (05/12, 18 h 30)** : la connexion par Authelia est en service sur desktop-gab.

- **Code** : phase A (#94) et phase B (#101) fusionnées, livrées en `v0.6.0` (#103, tag posé
  par le chef sur `4c27b92`). Plan remanié pour go-oidc + `x/oauth2` : #98. `install.md` à jour
  pour `-tls-name` : #102.
- **dotfiles#32** (fusionnée par Gabriel) : `v0.6.0` et options `-oidc-*` sur les desktops perso
  (client `claude-chef-ui-<hostname>`), appliquée sur desktop-gab à 16 h 54 (`chezmoi apply`
  ciblé sur ses trois fichiers : le mode auto a refusé un `chezmoi apply` complet). framework-gab
  la prendra à son prochain `chezmoi apply`. Le serveur local a depuis été redéployé par une autre
  session sur `main` (`0e0364e`, 17 h 41), OIDC toujours actif (l'unité porte les options).
- **Essai (tâche 7)**, point `authelia-oidc-essai` :
  - par le tailnet : `auth login ok`, `method=oidc`, depuis le laptop (framework-gab, 16 h 54),
    l'iPhone (16 h 55) et le desktop lui-même par son nom `ts.net` (18 h 21) ; `redirect_uri`
    `https://desktop-gab.taila7a600.ts.net/auth/callback` (le `Host` transmis par `tailscale serve`
    est le bon) ; le journal montre `adresse="127.0.0.1 via 100.x"` : `X-Forwarded-For` est posé
    et lu, la mesure des en-têtes de `tailscale serve` est acquise (version non notée, pas à
    refaire) ;
  - en local sur le desktop : la page marche, mais par la basic auth que le navigateur garde en
    cache (`auth=basic` dans le journal, accepté en local comme prévu) ; la voie Authelia en local
    n'est pas encore essayée par `localhost` ;
  - reste, le 06/12 avec Gabriel : laptop et iPhone ne redemandent rien ; Authelia a-t-il
    demandé les deux facteurs et proposé « se souvenir de moi » ; la session (cookie et
    `localStorage`) survit-elle au redémarrage du navigateur sur `localhost` (exception de
    certificat), après une vraie connexion Authelia en local (effacer d'abord la basic auth en
    cache : Firefox, Effacer l'historique récent, « Connexions actives » ; Chrome, fermer toutes
    ses fenêtres. Une fenêtre privée n'a pas ce cache, mais la passkey Bitwarden n'y marche pas
    bien (Gabriel, 05/12). Sinon, le vérifier au bureau, où le certificat autosigné compte le
    plus) ; la web app de l'iPhone s'il l'utilise. Puis fermer le point.
  - Vérifié sur Authelia : `authorization_response_iss_parameter_supported` annoncé, JWKS d'une
    clé RSA `RS256`. La connexion réussie montre que l'`aud` contient le client ; le nombre
    d'`aud` et l'absence de claims d'identité dans l'`id_token` ne sont pas vérifiés (sans effet :
    `azp` n'est pas contrôlé, l'identité vient de `userinfo`).
  - Pas encore vu : la reconnexion automatique d'`EventSource` avec une clé `k` périmée.
- **Page du plan** : supprimée sur le oui de Gabriel.
- nixos-config#90 et #91, terraform-ovh#12 : fusionnées et appliquées.
- Worktrees : celui-ci (`.claude/worktrees/authelia-oidc`, sur la branche `authelia-oidc-handoff`
  de #107) est gardé pour la session suivante. Celui de dotfiles
  (`~/.local/share/chezmoi-wt/claude-chef-ui-oidc`) et sa branche `claude-chef-ui-oidc` sont
  retirés.

**À faire** :

1. Le 06/12 : vérification de l'essai (ci-dessus), point `authelia-oidc-essai`.
2. **Le bureau** (tâche 2.9 du plan de la phase 2, à partir du 07/12, sur la décision de
   Gabriel) : sur le serveur du travail, `v0.6.0` et l'unité de `docs/install.md` (cas 2) avec
   `-listen <adresse NATée>:21761 -listen 127.0.0.1:21761 -tls-name sdev.g4b.ovh` et
   `-oidc-issuer https://auth.srv-1.augendre.info -oidc-client-id claude-chef-ui-bureau
   -oidc-users gaugendre` ; le client `claude-chef-ui-bureau` est déjà déclaré (nixos-config#90).
   Rien n'est faisable depuis la maison : le serveur du travail n'est joint que par Gabriel (SSH),
   et au bureau on ne déploie pas à la main sans sa demande explicite (vision, 05/12).

**Choix de la phase A (dans le code de #94)** : `session.go` (codec signé, clés dérivées
« session » et « basic-pw », fichier de clé 0600, `LoadSigningKey(dir)` exportée mais pas encore
appelée), `gate.go` (`Gate`, `GateConfig`, `isLocal`, `validHostPort`, cookie
`__Host-chef_session-<port>`, 400 sur port invalide), chaîne `AccessLog` → `guard` → `Protect`,
`Auth.Wrap` sans en-têtes de sécurité (posés par `guard`), page : `localStorage["chef_key"]`,
`sessionStorage["chef_login_at"]`, `#login-error`. Phase B : `-oidc-client-id` ou `-oidc-users`
sans `-oidc-issuer` → refus de démarrer.

**À ne pas refaire** : le choix de go-oidc + `x/oauth2` (Gabriel), les relectures du plan et de #94, la validation Authelia de #90, la
mesure de `X-Forwarded-For`, les questions à Gabriel tranchées (en-tête du plan : deux facteurs
avec passkey, mot de passe seul en local seulement, VM du bureau où il est seul, tunnel du bureau
sur `127.0.0.1:21761`).

**Étapes qui demandent l'accord direct de Gabriel** : l'installation au bureau (accès, date,
déploiement).

Lancement (fish), après la fusion de #107, quand le chef le décide :

```fish
cd ~/Projects/github.com/Crocmagnon/claude-chef-ui/.claude/worktrees/authelia-oidc; and git fetch -q; and git switch --detach origin/main; and claude -n authelia-oidc "Reprends la connexion OIDC de claude-chef-ui : lis le § Handoff de docs/plans/2026-12-05-authelia-oidc.md et fais la vérification du 06/12 avec Gabriel (point authelia-oidc-essai), ou le bureau s'il l'a décidé."
```
