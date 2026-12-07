package httpui

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	sessionLifetime = 30 * 24 * time.Hour // glissante
	sessionMaxAge   = 90 * 24 * time.Hour // depuis login_at
	sessionRenewAge = 24 * time.Hour
	maxNextLen      = 1024
)

// GateConfig règle l'authentification. Basic est obligatoire. Sans SigningKey, la barrière est la
// basic auth seule ; avec elle, les sessions sont actives.
type GateConfig struct {
	Basic      *Auth
	SigningKey []byte
	// OIDCUsers : utilisateurs admis pour une session method=oidc.
	OIDCUsers []string
	// OIDC active la connexion par un fournisseur OpenID Connect ; il exige SigningKey.
	OIDC *OIDCConfig
	// LoginPath : adresse que la page rejoint sur un 401 pour se connecter, annoncée dans
	// X-Chef-Login ; vide, l'en-tête n'est pas envoyé.
	LoginPath string
	// Now : horloge des sessions. Défaut time.Now.
	Now func() time.Time
	// TerminalAuthMaxAge : âge maximal de l'authentification Authelia pour ouvrir un terminal ;
	// il sert ici à signaler un retour de la voie du terminal déjà trop ancien.
	TerminalAuthMaxAge time.Duration
}

// Gate authentifie les requêtes : une session (cookie signé et clé de page) ou la basic auth.
type Gate struct {
	basic     *Auth
	codec     *sessionCodec // nil sans mode session
	oidc      *oidcClient   // nil sans OIDC
	pwKey     []byte
	users     []string
	loginPath string
	now       func() time.Time
	invalid   invalidLog
	// terminalMaxAge : voir GateConfig.TerminalAuthMaxAge.
	terminalMaxAge time.Duration
}

// NewGate refuse une configuration sans basic auth, une clé de signature qui n'a pas la bonne
// taille ou OIDC sans clé. Il ne contacte pas le fournisseur : la découverte se fait à la première
// connexion.
func NewGate(c GateConfig) (*Gate, error) {
	if c.Basic == nil {
		return nil, errors.New("basic auth absente")
	}
	g := &Gate{basic: c.Basic, users: c.OIDCUsers, loginPath: c.LoginPath, now: c.Now, terminalMaxAge: c.TerminalAuthMaxAge}
	if g.now == nil {
		g.now = time.Now
	}
	if c.SigningKey != nil {
		if len(c.SigningKey) != signingKeySize {
			return nil, errors.New("clé de signature : 32 octets attendus")
		}
		g.codec = newSessionCodec(c.SigningKey)
		g.pwKey = derive(c.SigningKey, "basic-pw")
	}
	if c.OIDC != nil {
		if g.codec == nil {
			return nil, errors.New("OIDC exige une clé de signature")
		}
		o, err := newOIDCClient(*c.OIDC, c.SigningKey, g.now)
		if err != nil {
			return nil, err
		}
		g.oidc = o
	}
	return g, nil
}

// Protect pose l'authentification devant next. Sans mode session, c'est la basic auth de la
// version précédente. Avec lui :
//   - publics : la coquille de la page (HTML, polices, icône), qui n'embarque aucune donnée ;
//   - /auth/login et /auth/callback (avec OIDC) : la connexion par le fournisseur ;
//   - /auth/basic : la basic auth, qui ouvre une session ;
//   - le reste : session et clé, sinon basic auth, mais seulement en local.
func (g *Gate) Protect(next http.Handler) http.Handler {
	if g.codec == nil {
		// Sans OIDC, la basic auth est la seule porte : une requête locale y est fraîche, comme plus bas.
		return g.basic.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isLocal(r) {
				r = r.WithContext(withTermAuth(r.Context(), termAuth{method: "basic", user: g.basic.User(), now: g.now, recheck: func() string { return "" }}))
			}
			next.ServeHTTP(w, r)
		}))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !validHostPort(r.Host) {
			http.Error(w, "hôte invalide", http.StatusBadRequest)
			return
		}
		switch {
		case r.URL.Path == "/auth/basic":
			g.basicLogin(w, r)
		case r.URL.Path == "/auth/login" && g.oidc != nil:
			g.oidcLogin(w, r)
		case r.URL.Path == "/auth/callback" && g.oidc != nil:
			g.oidcCallback(w, r)
		case isShell(r):
			next.ServeHTTP(w, r)
		default:
			g.authenticate(w, r, next)
		}
	})
}

// sessionCookieName porte le port de la requête : les cookies partent vers tous les ports d'un nom
// d'hôte, alors que le localStorage et la clé de page sont propres à un port. Deux serveurs sur
// localhost (la vue locale et un tunnel) ne s'écrasent ainsi pas leurs cookies.
func sessionCookieName(r *http.Request) string { return cookieName(sessionCookie, r) }

// cookieName suffixe prefix du port de l'hôte de la requête, 443 sans port. Protect a déjà refusé
// un hôte dont le port n'est pas valide.
func cookieName(prefix string, r *http.Request) string {
	port := "443"
	if _, p, err := net.SplitHostPort(r.Host); err == nil {
		port = p
	}
	return prefix + "-" + port
}

// setHostCookie pose un cookie __Host- : Secure, HttpOnly, SameSite=Lax, Path=/, sans Domain. Un
// maxAge négatif l'efface.
func setHostCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// validPort : des chiffres ASCII seulement, sans zéro de tête, de 1 à 65535. Le nom du cookie en
// dépend, et « 080 » ou « +80 » désigneraient le même port qu'« 80 » sous un autre nom.
func validPort(port string) bool {
	if port == "" || port[0] == '0' || len(port) > 5 {
		return false
	}
	n := 0
	for _, c := range []byte(port) {
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int(c-'0')
	}
	return n <= 65535
}

// validHostPort : un hôte avec port exige un port valide ; sans port, il ne doit ni porter de
// deux-points hors crochets ni de crochet orphelin (« x:1:2 » n'aurait aucun port lisible).
func validHostPort(host string) bool {
	if _, port, err := net.SplitHostPort(host); err == nil {
		return validPort(port)
	}
	if inner, ok := strings.CutPrefix(host, "["); ok {
		inner, closed := strings.CutSuffix(inner, "]")
		return closed && !strings.ContainsAny(inner, "[]")
	}
	return !strings.Contains(host, ":")
}

func isShell(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	switch r.URL.Path {
	case "/", "/app.js", "/return.js", "/favicon.svg", "/fonts/inter.woff2", "/fonts/LICENSE.txt",
		"/vendor/xterm-5.5.0.js", "/vendor/xterm-addon-fit-0.10.0.js", "/vendor/xterm-5.5.0.css", "/vendor/xterm-LICENSE.txt":
		return true
	}
	return false
}

// isLocal (après validHostPort) dit si la requête vient d'un navigateur de la machine elle-même :
// bouclage, adressée à localhost, sans trace de proxy. `tailscale serve` se connecte depuis 127.0.0.1 et garde le nom
// ts.net comme hôte, mais il pose toujours X-Forwarded-For en remplaçant la valeur reçue : c'est la
// présence de cet en-tête qui tient la condition. Tailscale-User-* n'est qu'un indice de plus,
// absent pour un nœud étiqueté.
func isLocal(r *http.Request) bool {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !ap.Addr().Unmap().IsLoopback() {
		return false
	}
	host := lowerASCII(r.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
		if strings.Contains(h, ":") {
			host = "[" + h + "]"
		}
	}
	switch host {
	case "localhost", "127.0.0.1", "[::1]":
	default:
		return false
	}
	if _, ok := r.Header["X-Forwarded-For"]; ok {
		return false
	}
	for k := range r.Header {
		if strings.HasPrefix(k, "Tailscale-User-") {
			return false
		}
	}
	return true
}

func (g *Gate) authenticate(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if cl, ok := g.validSession(r); ok {
		noteAuth(r, cl.User, "session")
		g.renew(w, r, cl)
		next.ServeHTTP(w, r.WithContext(withTermAuth(r.Context(), termAuth{
			method: cl.Method, user: cl.User, authAt: cl.AuthAt, now: g.now,
			recheck: func() string { return g.refuseClaims(cl, true) },
		})))
		return
	}
	if !isLocal(r) {
		if _, ok := r.Header["Authorization"]; ok {
			g.invalid.note("auth basic refused", clientAddr(r), "basic_not_local")
		}
		g.needLogin(w, http.StatusUnauthorized)
		return
	}
	switch out, wait := g.basic.check(r); out {
	case outcomeOK:
		noteAuth(r, g.basic.User(), "basic")
		next.ServeHTTP(w, r.WithContext(withTermAuth(r.Context(), termAuth{
			method: "basic", user: g.basic.User(), now: g.now, recheck: func() string { return "" },
		})))
	case outcomeBlocked:
		w.Header().Set("Retry-After", retryAfter(wait))
		g.needLogin(w, http.StatusTooManyRequests)
	default:
		g.needLogin(w, http.StatusUnauthorized)
	}
}

// needLogin répond sans WWW-Authenticate, que le navigateur transformerait en fenêtre de mot de
// passe : la page va se connecter d'elle-même.
func (g *Gate) needLogin(w http.ResponseWriter, code int) {
	if g.loginPath != "" {
		w.Header().Set("X-Chef-Login", g.loginPath)
	}
	msg := "connexion requise"
	if code == http.StatusTooManyRequests {
		msg = "trop d'essais, réessaie plus tard"
	}
	http.Error(w, msg, code)
}

// basicTag lie une session basic au hash bcrypt courant.
func (g *Gate) basicTag() string {
	m := hmac.New(sha256.New, g.pwKey)
	m.Write(g.basic.hash)
	return b64.EncodeToString(m.Sum(nil)[:8])
}

// validSession rend la session du cookie si elle est valide avec la clé de page. Un cookie refusé
// est journalisé avec sa raison ; l'absence de cookie ne l'est pas.
func (g *Gate) validSession(r *http.Request) (sessionClaims, bool) {
	c, err := r.Cookie(sessionCookieName(r))
	if err != nil {
		return sessionClaims{}, false
	}
	cl, reason := g.codec.open(c.Value)
	if reason == "" {
		reason = g.refuse(r, cl)
	}
	if reason != "" {
		attrs := []any{}
		if cl.User != "" {
			attrs = append(attrs, "user", cl.User, "age", g.age(cl))
		}
		g.invalid.note("auth session invalid", clientAddr(r), reason, attrs...)
		return sessionClaims{}, false
	}
	return cl, true
}

func (g *Gate) age(cl sessionClaims) time.Duration {
	return g.now().Sub(time.Unix(cl.LoginAt, 0)).Round(time.Second)
}

// refuse rend la raison pour laquelle une session signée ne passe pas, ou "".
func (g *Gate) refuse(r *http.Request, cl sessionClaims) string {
	if reason := g.refuseClaims(cl, isLocal(r)); reason != "" {
		return reason
	}
	key := r.Header.Get("X-Chef-Key")
	if key == "" {
		key = r.URL.Query().Get("k")
	}
	switch {
	case key == "":
		return "key_missing"
	case !keyMatches(cl.KeyHash, key):
		return "key_mismatch"
	}
	return ""
}

// refuseClaims : ce qui ne dépend que du contenu de la session (et, pour basic, de l'endroit d'où
// elle est présentée). Le terminal ouvert le rejoue chaque minute.
func (g *Gate) refuseClaims(cl sessionClaims, local bool) string {
	now := g.now()
	switch {
	case now.Unix() > cl.EXP:
		return "expired"
	case now.After(time.Unix(cl.LoginAt, 0).Add(sessionMaxAge)):
		return "max_age"
	}
	switch cl.Method {
	case "oidc":
		if !slices.Contains(g.users, cl.User) {
			return "user_not_allowed"
		}
	case "basic":
		if !local {
			return "basic_not_local"
		}
		if cl.User != g.basic.User() || !hmac.Equal([]byte(cl.PW), []byte(g.basicTag())) {
			return "user_not_allowed"
		}
	default:
		return "malformed"
	}
	return ""
}

// renew réémet le cookie d'une session émise il y a plus de 24 h, sans changer la clé de page.
func (g *Gate) renew(w http.ResponseWriter, r *http.Request, cl sessionClaims) {
	now := g.now()
	if now.Sub(time.Unix(cl.IAT, 0)) <= sessionRenewAge {
		return
	}
	cl.IAT = now.Unix()
	cl.EXP = min(now.Add(sessionLifetime).Unix(), time.Unix(cl.LoginAt, 0).Add(sessionMaxAge).Unix())
	g.setCookie(w, r, cl)
	slog.Info("auth session renewed", "user", cl.User, "method", cl.Method, "age", g.age(cl), "fin", time.Unix(cl.EXP, 0).UTC(), "adresse", clientAddr(r))
}

func (g *Gate) setCookie(w http.ResponseWriter, r *http.Request, cl sessionClaims) {
	setHostCookie(w, sessionCookieName(r), g.codec.seal(cl), int(time.Unix(cl.EXP, 0).Sub(g.now()).Seconds()))
}

// clientAddr est l'adresse du client pour le journal : derrière tailscale serve, l'adresse distante
// est toujours 127.0.0.1, et X-Forwarded-For donne celle du client du tailnet.
func clientAddr(r *http.Request) string {
	addr := hostOf(r.RemoteAddr)
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return addr + " via " + xff
	}
	return addr
}

// basicLogin demande la basic auth (seule route à envoyer WWW-Authenticate en mode session),
// ouvre une session method=basic et rend la page de retour. Réservé au local : un mot de passe
// seul n'ouvre pas de session depuis le réseau.
func (g *Gate) basicLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "méthode refusée", http.StatusMethodNotAllowed)
		return
	}
	if !isLocal(r) {
		http.Error(w, "connexion par mot de passe réservée à la machine du serveur", http.StatusForbidden)
		return
	}
	out, wait := g.basic.check(r)
	switch out {
	case outcomeOK:
	case outcomeBlocked:
		g.basic.tooMany(w, wait)
		return
	default:
		g.basic.challenge(w)
		return
	}
	g.openSession(w, r, sessionClaims{
		User: g.basic.User(), Sub: g.basic.User(), Method: "basic", PW: g.basicTag(),
	}, cleanNext(r.URL.Query().Get("next")))
}

// openSession ouvre la session décrite par cl (utilisateur, sujet, méthode, et PW pour basic) :
// tire la clé de page, pose le cookie et rend la page de retour, qui range la clé puis va à next.
func (g *Gate) openSession(w http.ResponseWriter, r *http.Request, cl sessionClaims, next string) {
	key, hash, err := newPageKey()
	if err != nil {
		slog.Error("clé de page impossible à tirer", "erreur", err)
		http.Error(w, "erreur interne", http.StatusInternalServerError)
		return
	}
	now := g.now()
	cl.V, cl.LoginAt, cl.IAT, cl.EXP, cl.KeyHash = sessionVersion, now.Unix(), now.Unix(), now.Add(sessionLifetime).Unix(), hash
	g.setCookie(w, r, cl)
	noteAuth(r, cl.User, cl.Method)
	attrs := []any{"user", cl.User, "sub", cl.Sub, "method", cl.Method, "fin", time.Unix(cl.EXP, 0).UTC(), "adresse", clientAddr(r)}
	if cl.AuthAt != 0 {
		attrs = append(attrs, "auth_age", now.Sub(time.Unix(cl.AuthAt, 0)).Round(time.Second))
	}
	slog.Info("auth login ok", attrs...)
	renderReturn(w, returnData{Key: key, Next: next})
}

// cleanNext ne laisse passer qu'un chemin du serveur : tout le reste devient /. Les navigateurs
// retirent tabulations et sauts de ligne d'une URL (« /<TAB>/evil.com » deviendrait
// « //evil.com ») : url.Parse refuse tout octet de contrôle, ce qui les écarte.
func cleanNext(next string) string {
	if len(next) > maxNextLen || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, `\`) {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return "/"
	}
	return next
}

type returnData struct {
	Key  string `json:"key"`
	Next string `json:"next"`
}

// La clé et next passent dans un script JSON lu par JSON.parse, jamais concaténés dans du code :
// html/template les échappe pour ce contexte. "chef_key" est la clé de localStorage de la page.
var returnTemplate = template.Must(template.New("retour").Parse(`<!doctype html>
<html lang="fr">
<meta charset="utf-8">
<title>Connexion</title>
<script type="application/json" id="data">{{.}}</script>
<script src="/return.js"></script>
<noscript>JavaScript est nécessaire pour terminer la connexion.</noscript>
</html>
`))

func renderReturn(w http.ResponseWriter, d returnData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := returnTemplate.Execute(w, d); err != nil {
		slog.Warn("page de retour interrompue", "erreur", err)
	}
}
