package httpui

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	loginCookie    = "__Host-chef_login" // préfixe : cookieName ajoute le port
	loginLifetime  = 10 * time.Minute
	discoveryRetry = time.Minute
	callbackPath   = "/auth/callback"
)

// OIDCConfig règle la connexion par un fournisseur OpenID Connect (Authelia), en client public :
// ni secret, ni authentification au point de jeton ; PKCE protège l'échange du code.
type OIDCConfig struct {
	Issuer   string
	ClientID string
	// HTTPClient joint le fournisseur (découverte, JWKS, jeton, userinfo). Défaut : délai de 10 s.
	HTTPClient *http.Client
}

// oidcClient garde la découverte du fournisseur, retentée au plus une fois par minute.
type oidcClient struct {
	cfg   OIDCConfig
	now   func() time.Time
	login cipher.AEAD // chiffre le cookie de connexion

	mu       sync.Mutex
	provider *oidc.Provider
	issInRet bool // la découverte annonce authorization_response_iss_parameter_supported
	lastTry  time.Time
	lastErr  error
}

func newOIDCClient(c OIDCConfig, signingKey []byte, now func() time.Time) (*oidcClient, error) {
	if c.Issuer == "" || c.ClientID == "" {
		return nil, errors.New("OIDC : issuer et client_id obligatoires")
	}
	if c.HTTPClient == nil {
		c.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	block, err := aes.NewCipher(derive(signingKey, "login"))
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &oidcClient{cfg: c, now: now, login: aead}, nil
}

// discover rend le fournisseur, après la découverte au premier besoin. Un échec est gardé : il est
// rendu tel quel pendant une minute, sans nouvelle requête, pour que chaque visite n'attende pas
// le délai du client HTTP.
func (o *oidcClient) discover() (*oidc.Provider, bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.provider != nil {
		return o.provider, o.issInRet, nil
	}
	if o.lastErr != nil && o.now().Sub(o.lastTry) < discoveryRetry {
		return nil, false, o.lastErr
	}
	o.lastTry = o.now()
	start := time.Now()
	// Pas le contexte de la requête : go-oidc garde celui-ci pour ses lectures du JWKS.
	p, err := oidc.NewProvider(oidc.ClientContext(context.Background(), o.cfg.HTTPClient), o.cfg.Issuer)
	var meta struct {
		IssInResponse bool `json:"authorization_response_iss_parameter_supported"`
	}
	if err == nil {
		err = p.Claims(&meta)
	}
	if err != nil {
		o.lastErr = errors.New(withoutBody(err))
		slog.Warn("oidc discovery failed", "issuer", o.cfg.Issuer, "erreur", o.lastErr)
		return nil, false, o.lastErr
	}
	o.provider, o.issInRet, o.lastErr = p, meta.IssInResponse, nil
	slog.Info("oidc discovery", "issuer", o.cfg.Issuer, "duree", time.Since(start).Round(time.Millisecond))
	return p, o.issInRet, nil
}

// oauth2Config construit la configuration du flux pour une redirect_uri : celle de la requête, qui
// change avec l'hôte par lequel on atteint le serveur.
func (o *oidcClient) oauth2Config(p *oidc.Provider, redirectURI string) *oauth2.Config {
	ep := p.Endpoint()
	ep.AuthStyle = oauth2.AuthStyleInParams // client public : client_id dans le corps, sans secret
	return &oauth2.Config{
		ClientID:    o.cfg.ClientID,
		Endpoint:    ep,
		RedirectURL: redirectURI,
		Scopes:      []string{oidc.ScopeOpenID, "profile"},
	}
}

// loginState est le contenu du cookie de connexion.
type loginState struct {
	State       string `json:"state"`
	Nonce       string `json:"nonce"`
	Verifier    string `json:"verifier"`
	RedirectURI string `json:"redirect_uri"`
	Next        string `json:"next"`
	// Terminal : la connexion a été demandée par la voie du terminal (prompt=login).
	Terminal bool  `json:"terminal,omitempty"`
	EXP      int64 `json:"exp"`
}

// seal chiffre en AES-256-GCM : base64url(nonce GCM de 12 octets aléatoires || chiffré).
func (o *oidcClient) seal(ls loginState) string {
	// Sans échappement HTML : json.Marshal écrirait chaque « & » en six octets, et le cookie d'un
	// next de 1 Kio dépasserait les 4096 octets qu'un navigateur garde.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(ls); err != nil { // une structure de chaînes et d'un entier ne s'encode pas en échec
		panic(err)
	}
	raw := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	nonce := make([]byte, o.login.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err)
	}
	return b64.EncodeToString(o.login.Seal(nonce, nonce, raw, nil))
}

func (o *oidcClient) open(value string) (loginState, bool) {
	var ls loginState
	sealed, err := b64.DecodeString(value)
	if err != nil || len(sealed) < o.login.NonceSize() {
		return ls, false
	}
	nonce, data := sealed[:o.login.NonceSize()], sealed[o.login.NonceSize():]
	raw, err := o.login.Open(nil, nonce, data, nil)
	if err != nil || json.Unmarshal(raw, &ls) != nil {
		return loginState{}, false
	}
	return ls, true
}

// oidcLogin envoie le navigateur à Authelia, après avoir noté dans le cookie de connexion ce
// qu'il faudra au retour.
func (g *Gate) oidcLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "méthode refusée", http.StatusMethodNotAllowed)
		return
	}
	next := cleanNext(r.URL.Query().Get("next"))
	p, _, err := g.oidc.discover()
	if err != nil {
		g.loginRefused(w, r, next, refusal{reason: "authelia_unreachable", status: http.StatusBadGateway, msg: "Authelia ne répond pas depuis le serveur."})
		return
	}
	redirectURI := "https://" + r.Host + callbackPath
	// terminal=1 demande seulement la voie du terminal ; ce que le serveur envoie à Authelia ne
	// vient jamais de la requête (ni max_age, ni prompt).
	terminal := r.URL.Query().Get("terminal") == "1"
	ls := loginState{
		State: oauth2.GenerateVerifier(), Nonce: oauth2.GenerateVerifier(), Verifier: oauth2.GenerateVerifier(),
		RedirectURI: redirectURI, Next: next, Terminal: terminal, EXP: g.now().Add(loginLifetime).Unix(),
	}
	setHostCookie(w, cookieName(loginCookie, r), g.oidc.seal(ls), int(loginLifetime.Seconds()))
	slog.Info("auth login start", "hote", r.Host, "redirect_uri", redirectURI, "next", next, "terminal", terminal, "adresse", clientAddr(r))
	opts := []oauth2.AuthCodeOption{oidc.Nonce(ls.Nonce), oauth2.S256ChallengeOption(ls.Verifier)}
	if terminal {
		// max_age=0 a échoué chez Authelia (mesure du 06/12) : prompt=login est ce qui marche.
		opts = append(opts, oauth2.SetAuthURLParam("prompt", "login"))
	}
	authURL := g.oidc.oauth2Config(p, redirectURI).AuthCodeURL(ls.State, opts...)
	http.Redirect(w, r, authURL, http.StatusFound)
}

// refusal dit pourquoi une connexion est refusée : reason pour le journal, msg pour la page.
type refusal struct {
	reason string
	msg    string
	status int
	attrs  []any
}

// oidcCallback termine la connexion : le cookie de connexion est effacé quelle que soit l'issue.
func (g *Gate) oidcCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "méthode refusée", http.StatusMethodNotAllowed)
		return
	}
	name := cookieName(loginCookie, r)
	var ls loginState
	var found bool
	if c, err := r.Cookie(name); err == nil {
		ls, found = g.oidc.open(c.Value)
		found = found && g.now().Unix() <= ls.EXP
	}
	setHostCookie(w, name, "", -1)
	if !found {
		g.loginRefused(w, r, "/", refusal{reason: "login_cookie_missing", status: http.StatusBadRequest, msg: "La connexion a expiré ou n'a pas commencé ici."})
		return
	}
	res, ref := g.oidc.exchange(r, ls)
	if ref == nil && !slices.Contains(g.users, res.user) {
		ref = &refusal{reason: "user_not_allowed", status: http.StatusForbidden, msg: "Ce compte n'a pas accès à cette page.", attrs: []any{"user", res.user}}
	}
	if ref != nil {
		g.loginRefused(w, r, ls.Next, *ref)
		return
	}
	authAt := g.authAt(res, ls.Terminal)
	g.openSession(w, r, sessionClaims{User: res.user, Sub: res.sub, Method: "oidc", AuthAt: authAt}, cleanNext(ls.Next))
}

// exchange vérifie le retour d'Authelia, échange le code et rend l'utilisateur de userinfo et le
// sujet de l'id_token. Aucun message ne cite le code, un jeton ni le corps d'une réponse.
func (o *oidcClient) exchange(r *http.Request, ls loginState) (res oidcResult, ref *refusal) {
	q := r.URL.Query()
	fail := func(reason string, attrs ...any) (oidcResult, *refusal) {
		return oidcResult{}, &refusal{reason: reason, status: http.StatusBadRequest, msg: "La réponse d'Authelia n'a pas pu être vérifiée.", attrs: attrs}
	}
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(ls.State)) != 1 {
		return fail("state_mismatch")
	}
	p, issInRet, err := o.discover()
	if err != nil {
		return oidcResult{}, &refusal{reason: "authelia_unreachable", status: http.StatusBadGateway, msg: "Authelia ne répond pas depuis le serveur."}
	}
	// RFC 9207 : l'iss vaut aussi pour une réponse d'erreur.
	if iss, present := q["iss"]; (present && (len(iss) != 1 || iss[0] != o.cfg.Issuer)) || (!present && issInRet) {
		return fail("iss_mismatch")
	}
	if e := q.Get("error"); e != "" {
		return fail("authelia_error", "erreur", truncate(e, 64))
	}
	ctx := oidc.ClientContext(r.Context(), o.cfg.HTTPClient)
	tok, err := o.oauth2Config(p, ls.RedirectURI).Exchange(ctx, q.Get("code"), oauth2.VerifierOption(ls.Verifier))
	if rerr := (*oauth2.RetrieveError)(nil); errors.As(err, &rerr) {
		return fail("token_exchange", "statut", rerr.Response.StatusCode, "erreur", truncate(rerr.ErrorCode, 64))
	}
	if err != nil {
		return fail("token_exchange", "erreur", withoutBody(err))
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		return fail("id_token", "erreur", "absent de la réponse")
	}
	verifier := p.Verifier(&oidc.Config{ClientID: o.cfg.ClientID, SupportedSigningAlgs: []string{oidc.RS256, oidc.ES256}, Now: o.now})
	idToken, err := verifier.Verify(ctx, raw)
	if err != nil {
		return fail("id_token", "erreur", withoutBody(err))
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(ls.Nonce)) != 1 {
		return fail("nonce_mismatch")
	}
	info, err := p.UserInfo(ctx, oauth2.StaticTokenSource(tok))
	if err != nil {
		return fail("userinfo", "erreur", withoutBody(err))
	}
	if info.Subject != idToken.Subject {
		return fail("sub_mismatch")
	}
	var claims struct {
		PreferredUsername string `json:"preferred_username"`
	}
	if err := info.Claims(&claims); err != nil || claims.PreferredUsername == "" {
		return fail("userinfo", "erreur", "preferred_username absent")
	}
	var proof struct {
		AuthTime *int64   `json:"auth_time"`
		AMR      []string `json:"amr"`
		ACR      string   `json:"acr"`
	}
	// Une preuve illisible (amr qui n'est pas une liste de chaînes…) ne vaut pas « absente » : le
	// verrou du terminal reste fermé.
	proofErr := idToken.Claims(&proof)
	res = oidcResult{user: claims.PreferredUsername, sub: idToken.Subject, amr: proof.AMR, acr: proof.ACR, unreadable: proofErr != nil}
	if proof.AuthTime != nil {
		res.authTime = time.Unix(*proof.AuthTime, 0)
	}
	return res, nil
}

// oidcResult est ce que le retour d'Authelia apporte : l'utilisateur et la preuve d'authentification.
type oidcResult struct {
	user, sub  string
	authTime   time.Time // zéro : le claim auth_time est absent
	amr        []string
	acr        string
	unreadable bool // auth_time, amr ou acr n'ont pas pu être lus
}

// secondFactorAMR : la valeur d'amr qui dit qu'un second facteur a eu lieu (mesure du 06/12).
const secondFactorAMR = "mfa"

// authAt rend l'heure d'authentification qui ouvre le verrou du terminal, ou 0 : jamais « maintenant »
// pour une connexion ordinaire (un retour silencieux d'Authelia ne prouve rien), sauf quand
// Authelia ne rend pas auth_time et que la voie du terminal a imposé prompt=login.
func (g *Gate) authAt(res oidcResult, terminalRoute bool) int64 {
	now := g.now()
	log := func(msg string, attrs ...any) {
		slog.Warn("auth_at non posé : "+msg, append([]any{"user", res.user, "terminal", terminalRoute}, attrs...)...)
	}
	if res.unreadable {
		log("auth_time, amr ou acr illisibles")
		return 0
	}
	proof := len(res.amr) > 0 || res.acr != ""
	if proof && !slices.Contains(res.amr, secondFactorAMR) {
		log("pas de second facteur dans amr/acr", "amr", res.amr, "acr", res.acr)
		return 0
	}
	if !proof {
		slog.Info("Authelia ne rend ni amr ni acr : second facteur non prouvé", "user", res.user)
	}
	if res.authTime.IsZero() {
		if terminalRoute {
			return now.Unix()
		}
		log("auth_time absent")
		return 0
	}
	if res.authTime.After(now.Add(authTimeSkew)) {
		log("auth_time dans le futur", "auth_time", res.authTime.UTC())
		return 0
	}
	at := min(res.authTime.Unix(), now.Unix())
	if terminalRoute && g.terminalMaxAge > 0 && now.Sub(res.authTime) > g.terminalMaxAge {
		slog.Warn("retour de la voie du terminal trop ancien : le terminal refusera", "user", res.user, "age_auth_time", now.Sub(res.authTime).Round(time.Second))
	}
	return at
}

// authTimeSkew : décalage d'horloge toléré pour un auth_time dans le futur.
const authTimeSkew = time.Minute

// withoutBody retire d'un message de go-oidc ou d'oauth2 le corps de la réponse d'Authelia, qu'il
// cite après le statut : « 401 Unauthorized: <corps> » pour la découverte et userinfo,
// « get keys failed: 500 Internal Server Error <corps> » et « failed to decode keys: … <corps> »
// pour le JWKS. Le statut reste.
func withoutBody(err error) string {
	msg := err.Error()
	if status, _, found := strings.Cut(msg, ": "); found && msg[0] >= '0' && msg[0] <= '9' {
		return status
	}
	if _, rest, found := strings.Cut(msg, "get keys failed: "); found {
		if len(rest) >= 3 {
			if code, err := strconv.Atoi(rest[:3]); err == nil {
				return fmt.Sprintf("get keys failed: %d %s", code, http.StatusText(code))
			}
		}
		return "get keys failed"
	}
	if strings.Contains(msg, "failed to decode keys") {
		return "failed to decode keys"
	}
	return msg
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// loginRefused journalise le refus et rend la page d'erreur de connexion, avec le moyen de
// recommencer et le repli par mot de passe (utile en local seulement).
func (g *Gate) loginRefused(w http.ResponseWriter, r *http.Request, next string, ref refusal) {
	attrs := append([]any{"reason", ref.reason, "adresse", clientAddr(r)}, ref.attrs...)
	slog.Warn("auth login refused", attrs...)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(ref.status)
	q := "?next=" + url.QueryEscape(next)
	data := struct{ Msg, Retry, Basic string }{ref.msg, "/auth/login" + q, "/auth/basic" + q}
	if err := loginErrorTemplate.Execute(w, data); err != nil {
		slog.Warn("page d'erreur de connexion interrompue", "erreur", err)
	}
}

var loginErrorTemplate = template.Must(template.New("erreur").Parse(`<!doctype html>
<html lang="fr">
<meta charset="utf-8">
<title>Connexion refusée</title>
<h1>Connexion refusée</h1>
<p>{{.Msg}}</p>
<p><a href="{{.Retry}}">Se reconnecter</a></p>
<p>Depuis la machine du serveur seulement : <a href="{{.Basic}}">connexion par mot de passe</a>.</p>
</html>
`))
