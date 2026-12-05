package httpui

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
)

const (
	testClientID = "claude-chef-ui-test"
	testUser     = "gaugendre"
	bodyMarker   = "CORPS-SECRET-D-AUTHELIA"
)

var (
	signKeyOnce  sync.Once
	signKeys     [2]*rsa.PrivateKey
	signKeyError error
)

// testKeys rend deux clés RSA, générées une fois pour tous les tests.
func testKeys(t *testing.T) (*rsa.PrivateKey, *rsa.PrivateKey) {
	t.Helper()
	signKeyOnce.Do(func() {
		for i := range signKeys {
			signKeys[i], signKeyError = rsa.GenerateKey(rand.Reader, 2048)
			if signKeyError != nil {
				return
			}
		}
	})
	if signKeyError != nil {
		t.Fatal(signKeyError)
	}
	return signKeys[0], signKeys[1]
}

type codeRequest struct {
	redirectURI, challenge, nonce string
}

// fakeAuthelia est un fournisseur OpenID Connect en TLS qui signe ses id_token en RS256. Ses
// réglages se changent par set : les gestionnaires tournent dans d'autres goroutines.
type fakeAuthelia struct {
	t   *testing.T
	srv *httptest.Server
	now func() time.Time

	mu              sync.Mutex
	key, signKey    *rsa.PrivateKey // le JWKS publie key ; les jetons sont signés par signKey
	kid, signKid    string
	issuer          string // vide : l'adresse du serveur
	announceIss     bool
	discoveryStatus int
	jwksStatus      int
	tokenStatus     int
	userinfoStatus  int
	claims          func(map[string]any)
	userinfoSub     string
	codes           map[string]codeRequest
	discoveryCalls  int
	lastCode        string
	lastIDToken     string
	lastAccess      string
	lastVerifier    string
}

func newFakeAuthelia(t *testing.T, now func() time.Time) *fakeAuthelia {
	t.Helper()
	key, _ := testKeys(t)
	f := &fakeAuthelia{t: t, now: now, key: key, signKey: key, kid: "k1", signKid: "k1", codes: map[string]codeRequest{}, announceIss: true, userinfoSub: "u-1"}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", f.discovery)
	mux.HandleFunc("GET /jwks", f.jwks)
	mux.HandleFunc("POST /token", f.token)
	mux.HandleFunc("GET /userinfo", f.userinfo)
	f.srv = httptest.NewTLSServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAuthelia) set(mut func(*fakeAuthelia)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	mut(f)
}

func (f *fakeAuthelia) issuerURL() string { return f.srv.URL }

func (f *fakeAuthelia) discovery(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.discoveryCalls++
	if f.discoveryStatus != 0 {
		http.Error(w, bodyMarker, f.discoveryStatus)
		return
	}
	iss := f.srv.URL
	if f.issuer != "" {
		iss = f.issuer
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"issuer":                                iss,
		"authorization_endpoint":                f.srv.URL + "/authorize",
		"token_endpoint":                        f.srv.URL + "/token",
		"userinfo_endpoint":                     f.srv.URL + "/userinfo",
		"jwks_uri":                              f.srv.URL + "/jwks",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"authorization_response_iss_parameter_supported": f.announceIss,
	})
}

func (f *fakeAuthelia) jwks(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.jwksStatus != 0 {
		http.Error(w, bodyMarker, f.jwksStatus)
		return
	}
	set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &f.key.PublicKey, KeyID: f.kid, Algorithm: "RS256", Use: "sig"}}}
	_ = json.NewEncoder(w).Encode(set)
}

// authorize joue le navigateur chez Authelia : il contrôle la requête d'autorisation reçue dans
// location, mémorise ce que le point de jeton devra retrouver, et rend la requête de retour.
func (f *fakeAuthelia) authorize(location string) url.Values {
	f.t.Helper()
	u, err := url.Parse(location)
	if err != nil || u.Scheme+"://"+u.Host != f.srv.URL || u.Path != "/authorize" {
		f.t.Fatalf("redirection vers %q, %s/authorize attendu", location, f.srv.URL)
	}
	q := u.Query()
	for k, want := range map[string]string{"response_type": "code", "client_id": testClientID, "code_challenge_method": "S256"} {
		if q.Get(k) != want {
			f.t.Fatalf("%s=%q, %q attendu", k, q.Get(k), want)
		}
	}
	if !strings.Contains(" "+q.Get("scope")+" ", " openid ") || q.Get("state") == "" || q.Get("nonce") == "" || q.Get("code_challenge") == "" || q.Get("redirect_uri") == "" {
		f.t.Fatalf("requête d'autorisation incomplète : %v", q)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	code := fmt.Sprintf("code-%d", len(f.codes)+1)
	f.codes[code] = codeRequest{redirectURI: q.Get("redirect_uri"), challenge: q.Get("code_challenge"), nonce: q.Get("nonce")}
	f.lastCode = code
	back := url.Values{"code": {code}, "state": {q.Get("state")}}
	if f.announceIss {
		back.Set("iss", f.issuerLocked())
	}
	return back
}

func (f *fakeAuthelia) issuerLocked() string {
	if f.issuer != "" {
		return f.issuer
	}
	return f.srv.URL
}

func oauthError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": bodyMarker})
}

func (f *fakeAuthelia) token(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tokenStatus != 0 {
		oauthError(w, f.tokenStatus, "invalid_grant")
		return
	}
	if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "authorization_code" {
		oauthError(w, 400, "invalid_request")
		return
	}
	// Client public : l'identité est dans le corps, aucune authentification.
	if r.Form.Get("client_id") != testClientID || r.Header.Get("Authorization") != "" || r.Form.Get("client_secret") != "" {
		oauthError(w, 401, "invalid_client")
		return
	}
	req, ok := f.codes[r.Form.Get("code")]
	delete(f.codes, r.Form.Get("code")) // un code ne sert qu'une fois
	verifier := r.Form.Get("code_verifier")
	sum := sha256.Sum256([]byte(verifier))
	if !ok || len(verifier) < 43 || subtle.ConstantTimeCompare([]byte(b64.EncodeToString(sum[:])), []byte(req.challenge)) != 1 {
		oauthError(w, 400, "invalid_grant")
		return
	}
	if r.Form.Get("redirect_uri") != req.redirectURI {
		oauthError(w, 400, "invalid_grant")
		return
	}
	f.lastVerifier = verifier
	now := f.now()
	claims := map[string]any{
		"iss": f.issuerLocked(), "sub": "u-1", "aud": testClientID, "nonce": req.nonce,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
	if f.claims != nil {
		f.claims(claims)
	}
	payload, _ := json.Marshal(claims)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: f.signKey, KeyID: f.signKid}}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		f.t.Errorf("signature : %v", err)
		return
	}
	obj, err := signer.Sign(payload)
	if err != nil {
		f.t.Errorf("signature : %v", err)
		return
	}
	f.lastIDToken, _ = obj.CompactSerialize()
	f.lastAccess = "access-" + r.Form.Get("code")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"access_token": f.lastAccess, "token_type": "bearer", "expires_in": 3600, "id_token": f.lastIDToken})
}

func (f *fakeAuthelia) userinfo(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.userinfoStatus != 0 {
		http.Error(w, bodyMarker, f.userinfoStatus)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+f.lastAccess {
		http.Error(w, "jeton inconnu", http.StatusUnauthorized)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"sub": f.userinfoSub, "preferred_username": testUser})
}

type oidcFixture struct {
	*gateFixture
	idp  *fakeAuthelia
	logs *lockedBuffer
}

func newOIDCFixture(t *testing.T, tweak ...func(*fakeAuthelia)) *oidcFixture {
	t.Helper()
	logs := captureLogs(t)
	clock := &atomic.Pointer[time.Time]{}
	start := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock.Store(&start)
	idp := newFakeAuthelia(t, func() time.Time { return *clock.Load() })
	for _, tw := range tweak {
		tw(idp)
	}
	f := newGateFixture(t, gateOpts{
		clock: clock,
		users: []string{testUser},
		oidc:  &OIDCConfig{Issuer: idp.issuerURL(), ClientID: testClientID, HTTPClient: idp.srv.Client()},
	})
	return &oidcFixture{gateFixture: f, idp: idp, logs: logs}
}

func cookieNamed(w *httptest.ResponseRecorder, prefix string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if strings.HasPrefix(c.Name, prefix) {
			return c
		}
	}
	return nil
}

// start joue GET /auth/login et rend la réponse et le cookie de connexion.
func (o *oidcFixture) start(next string, mods ...func(*http.Request)) (*httptest.ResponseRecorder, *http.Cookie) {
	w := o.do("/auth/login?next="+url.QueryEscape(next), mods...)
	return w, cookieNamed(w, "__Host-chef_login-")
}

func (o *oidcFixture) callback(q url.Values, login *http.Cookie, mods ...func(*http.Request)) *httptest.ResponseRecorder {
	if login != nil {
		mods = append(mods, func(r *http.Request) { r.AddCookie(&http.Cookie{Name: login.Name, Value: login.Value}) })
	}
	return o.do("/auth/callback?"+q.Encode(), mods...)
}

// connect joue la connexion entière jusqu'à la réponse de /auth/callback.
func (o *oidcFixture) connect(t *testing.T, next string) *httptest.ResponseRecorder {
	t.Helper()
	w, login := o.start(next)
	if w.Code != http.StatusFound || login == nil {
		t.Fatalf("/auth/login : %d %v\n%s", w.Code, w.Header(), w.Body.String())
	}
	return o.callback(o.idp.authorize(w.Header().Get("Location")), login)
}

func (o *oidcFixture) wantRefused(t *testing.T, w *httptest.ResponseRecorder, status int, reason string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("code %d, %d attendu\n%s", w.Code, status, w.Body.String())
	}
	if c := cookieNamed(w, "__Host-chef_session-"); c != nil {
		t.Fatalf("session posée : %+v", c)
	}
	if c := cookieNamed(w, "__Host-chef_login-"); c == nil || c.MaxAge >= 0 {
		t.Fatalf("cookie de connexion non effacé : %+v", c)
	}
	if !strings.Contains(w.Body.String(), "/auth/basic") || !strings.Contains(w.Body.String(), "/auth/login") {
		t.Fatalf("page d'erreur sans les liens :\n%s", w.Body.String())
	}
	if !strings.Contains(o.logs.String(), "auth login refused") || !strings.Contains(o.logs.String(), "reason="+reason) {
		t.Fatalf("journal sans refus %q :\n%s", reason, o.logs.String())
	}
}

func TestOIDCFullFlow(t *testing.T) {
	o := newOIDCFixture(t)
	w, login := o.start("/#tableau")
	if w.Code != http.StatusFound {
		t.Fatalf("/auth/login : %d", w.Code)
	}
	if login.Name != "__Host-chef_login-8743" || !login.Secure || !login.HttpOnly || login.SameSite != http.SameSiteLaxMode ||
		login.Path != "/" || login.Domain != "" || login.MaxAge != 600 {
		t.Fatalf("cookie de connexion : %+v", login)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control %q", w.Header().Get("Cache-Control"))
	}
	loc, _ := url.Parse(w.Header().Get("Location"))
	if got := loc.Query().Get("redirect_uri"); got != "https://localhost:8743/auth/callback" {
		t.Fatalf("redirect_uri %q", got)
	}
	back := o.idp.authorize(w.Header().Get("Location"))

	w = o.callback(back, login)
	if w.Code != 200 {
		t.Fatalf("/auth/callback : %d\n%s", w.Code, w.Body.String())
	}
	page := returnPage(t, w.Body.String())
	if page.Next != "/#tableau" || len(page.Key) != 43 {
		t.Fatalf("page de retour : %+v", page)
	}
	session := sessionCookieOf(t, w)
	if session.Name != "__Host-chef_session-8743" || !session.Secure || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode ||
		session.Path != "/" || session.Domain != "" || session.MaxAge != int((30*day).Seconds()) {
		t.Fatalf("cookie de session : %+v", session)
	}
	cl := claimsOf(t, o.gateFixture, session)
	if cl.Method != "oidc" || cl.User != testUser || cl.Sub != "u-1" || cl.KeyHash != keyHash(page.Key) || cl.PW != "" {
		t.Fatalf("session : %+v", cl)
	}
	if c := cookieNamed(w, "__Host-chef_login-"); c == nil || c.MaxAge >= 0 || c.Value != "" {
		t.Fatalf("cookie de connexion non effacé : %+v", c)
	}
	if w := o.do("/api/sessions", withHost("desktop-gab.taila7a600.ts.net"), withAddr("203.0.113.5:1"), withCookie(session), withKey(page.Key)); w.Code != 200 {
		t.Fatalf("la session OIDC ne passe pas depuis le tailnet : %d", w.Code)
	}
	for _, want := range []string{"auth login start", "redirect_uri=https://localhost:8743/auth/callback", "auth login ok", "method=oidc", "user=" + testUser, "sub=u-1", "oidc discovery"} {
		if !strings.Contains(o.logs.String(), want) {
			t.Errorf("journal sans %q :\n%s", want, o.logs.String())
		}
	}
}

func TestOIDCRedirectURIFollowsRequestHost(t *testing.T) {
	o := newOIDCFixture(t)
	w, login := o.start("/", withHost("sdev.g4b.ovh:21761"))
	loc, _ := url.Parse(w.Header().Get("Location"))
	if login.Name != "__Host-chef_login-21761" || loc.Query().Get("redirect_uri") != "https://sdev.g4b.ovh:21761/auth/callback" {
		t.Fatalf("%s, %v", login.Name, loc.Query())
	}
	w = o.callback(o.idp.authorize(w.Header().Get("Location")), login, withHost("sdev.g4b.ovh:21761"))
	if w.Code != 200 {
		t.Fatalf("connexion au bureau : %d\n%s", w.Code, w.Body.String())
	}
}

func TestOIDCLoginAndCallbackAreGetOnly(t *testing.T) {
	o := newOIDCFixture(t)
	for _, p := range []string{"/auth/login", "/auth/callback"} {
		for _, m := range []string{"HEAD", "POST"} {
			w := o.do(p, func(r *http.Request) { r.Method = m })
			if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Set-Cookie") != "" {
				t.Errorf("%s %s : %d %v", m, p, w.Code, w.Header())
			}
		}
	}
}

func TestOIDCLoginSanitisesNextInLoginCookie(t *testing.T) {
	o := newOIDCFixture(t)
	_, login := o.start("//evil.example/x")
	ls, ok := o.gate.oidc.open(login.Value)
	if !ok || ls.Next != "/" {
		t.Fatalf("next du cookie de connexion : %+v", ls)
	}
}

func TestOIDCCallbackSanitisesNextOfLoginCookie(t *testing.T) {
	o := newOIDCFixture(t)
	w, login := o.start("/")
	back := o.idp.authorize(w.Header().Get("Location"))
	ls, ok := o.gate.oidc.open(login.Value)
	if !ok {
		t.Fatal("cookie de connexion illisible")
	}
	ls.Next = "//evil.example/x"
	forged := &http.Cookie{Name: login.Name, Value: o.gate.oidc.seal(ls)}
	got := o.callback(back, forged)
	if got.Code != 200 {
		t.Fatalf("%d\n%s", got.Code, got.Body.String())
	}
	if next := returnPage(t, got.Body.String()).Next; next != "/" {
		t.Fatalf("next hostile : %q", next)
	}
}

func TestOIDCTokenEndpointRefusals(t *testing.T) {
	cases := map[string]func(*fakeAuthelia){
		"non 200 du point de jeton":        func(f *fakeAuthelia) { f.tokenStatus = 400 },
		"erreur serveur du point de jeton": func(f *fakeAuthelia) { f.tokenStatus = 500 },
	}
	for name, tweak := range cases {
		t.Run(name, func(t *testing.T) {
			o := newOIDCFixture(t, tweak)
			o.wantRefused(t, o.connect(t, "/"), 400, "token_exchange")
			if !strings.Contains(o.logs.String(), "statut=") || !strings.Contains(o.logs.String(), "erreur=invalid_grant") {
				t.Fatalf("journal sans statut ni code d'erreur :\n%s", o.logs.String())
			}
			if strings.Contains(o.logs.String(), bodyMarker) {
				t.Fatalf("corps de la réponse d'Authelia dans le journal :\n%s", o.logs.String())
			}
		})
	}
}

func TestOIDCUserinfoFailure(t *testing.T) {
	o := newOIDCFixture(t, func(f *fakeAuthelia) { f.userinfoStatus = 500 })
	o.wantRefused(t, o.connect(t, "/"), 400, "userinfo")
	if !strings.Contains(o.logs.String(), "500") || strings.Contains(o.logs.String(), bodyMarker) {
		t.Fatalf("journal :\n%s", o.logs.String())
	}
}

func TestOIDCIDTokenRefusals(t *testing.T) {
	_, other := testKeys(t)
	cases := []struct {
		name   string
		reason string
		tweak  func(*fakeAuthelia)
	}{
		{"signé par une autre clé", "id_token", func(f *fakeAuthelia) { f.signKey = other }},
		{"kid inconnu", "id_token", func(f *fakeAuthelia) { f.signKid = "inconnu" }},
		{"nonce faux", "nonce_mismatch", func(f *fakeAuthelia) { f.claims = func(m map[string]any) { m["nonce"] = "autre" } }},
		{"nonce absent", "nonce_mismatch", func(f *fakeAuthelia) { f.claims = func(m map[string]any) { delete(m, "nonce") } }},
		{"aud faux (chaîne)", "id_token", func(f *fakeAuthelia) { f.claims = func(m map[string]any) { m["aud"] = "autre" } }},
		{"aud faux (tableau)", "id_token", func(f *fakeAuthelia) { f.claims = func(m map[string]any) { m["aud"] = []string{"a", "b"} } }},
		{"aud absent", "id_token", func(f *fakeAuthelia) { f.claims = func(m map[string]any) { delete(m, "aud") } }},
		{"iss faux", "id_token", func(f *fakeAuthelia) { f.claims = func(m map[string]any) { m["iss"] = "https://autre.example" } }},
		{"iss absent", "id_token", func(f *fakeAuthelia) { f.claims = func(m map[string]any) { delete(m, "iss") } }},
		{"exp dépassé", "id_token", func(f *fakeAuthelia) {
			f.claims = func(m map[string]any) { m["exp"] = f.now().Add(-time.Minute).Unix() }
		}},
		{"exp absent", "id_token", func(f *fakeAuthelia) { f.claims = func(m map[string]any) { delete(m, "exp") } }},
		{"sub de userinfo différent", "sub_mismatch", func(f *fakeAuthelia) { f.userinfoSub = "u-2" }},
		{"JWKS en erreur", "id_token", func(f *fakeAuthelia) { f.jwksStatus = 500 }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := newOIDCFixture(t, c.tweak)
			o.wantRefused(t, o.connect(t, "/"), 400, c.reason)
			if strings.Contains(o.logs.String(), bodyMarker) {
				t.Fatalf("corps d'une réponse d'Authelia dans le journal :\n%s", o.logs.String())
			}
		})
	}
}

func TestOIDCJWKSFailureKeepsStatusButNotBody(t *testing.T) {
	o := newOIDCFixture(t, func(f *fakeAuthelia) { f.jwksStatus = 500 })
	o.wantRefused(t, o.connect(t, "/"), 400, "id_token")
	if !strings.Contains(o.logs.String(), "get keys failed: 500 Internal Server Error") || strings.Contains(o.logs.String(), bodyMarker) {
		t.Fatalf("journal :\n%s", o.logs.String())
	}
}

func TestOIDCAudienceAsArrayContainingClientIsAccepted(t *testing.T) {
	o := newOIDCFixture(t, func(f *fakeAuthelia) {
		f.claims = func(m map[string]any) { m["aud"] = []string{"autre", testClientID} }
	})
	if w := o.connect(t, "/"); w.Code != 200 {
		t.Fatalf("%d\n%s", w.Code, w.Body.String())
	}
}

func TestOIDCIssuerOfDiscoveryMustMatch(t *testing.T) {
	o := newOIDCFixture(t, func(f *fakeAuthelia) { f.issuer = "https://autre.example" })
	w, _ := o.start("/")
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "/auth/basic") || cookieNamed(w, "__Host-chef_login-") != nil {
		t.Fatalf("%d %v\n%s", w.Code, w.Header(), w.Body.String())
	}
	if !strings.Contains(o.logs.String(), "oidc discovery failed") {
		t.Fatalf("journal :\n%s", o.logs.String())
	}
}

func TestOIDCCallbackIssParameter(t *testing.T) {
	cases := []struct {
		name     string
		announce bool
		mutate   func(q url.Values, issuer string)
		ok       bool
	}{
		{"iss juste, annoncé", true, func(url.Values, string) {}, true},
		{"iss faux, annoncé", true, func(q url.Values, _ string) { q.Set("iss", "https://autre.example") }, false},
		{"iss faux, non annoncé", false, func(q url.Values, _ string) { q.Set("iss", "https://autre.example") }, false},
		{"iss absent, annoncé", true, func(q url.Values, _ string) { q.Del("iss") }, false},
		{"iss absent, non annoncé", false, func(url.Values, string) {}, true},
		{"iss juste, non annoncé", false, func(q url.Values, issuer string) { q.Set("iss", issuer) }, true},
		{"iss répété", true, func(q url.Values, _ string) { q.Add("iss", q.Get("iss")) }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := newOIDCFixture(t, func(f *fakeAuthelia) { f.announceIss = c.announce })
			w, login := o.start("/")
			back := o.idp.authorize(w.Header().Get("Location"))
			c.mutate(back, o.idp.issuerURL())
			got := o.callback(back, login)
			if c.ok {
				if got.Code != 200 {
					t.Fatalf("%d\n%s", got.Code, got.Body.String())
				}
				return
			}
			o.wantRefused(t, got, 400, "iss_mismatch")
		})
	}
}

func TestOIDCStateMismatchAndAutheliaError(t *testing.T) {
	o := newOIDCFixture(t)
	w, login := o.start("/")
	back := o.idp.authorize(w.Header().Get("Location"))
	back.Set("state", "autre")
	o.wantRefused(t, o.callback(back, login), 400, "state_mismatch")

	w, login = o.start("/")
	back = o.idp.authorize(w.Header().Get("Location"))
	o.wantRefused(t, o.callback(url.Values{"state": {back.Get("state")}, "error": {"access_denied"}, "error_description": {bodyMarker}, "iss": {back.Get("iss")}}, login), 400, "authelia_error")
	if !strings.Contains(o.logs.String(), "erreur=access_denied") {
		t.Fatalf("code d'erreur absent :\n%s", o.logs.String())
	}

	// RFC 9207 : l'iss d'une réponse d'erreur est contrôlé aussi.
	w, login = o.start("/")
	back = o.idp.authorize(w.Header().Get("Location"))
	o.wantRefused(t, o.callback(url.Values{"state": {back.Get("state")}, "error": {"access_denied"}, "iss": {"https://autre.example"}}, login), 400, "iss_mismatch")
}

func TestOIDCAcceptsOnlyUsersOfTheList(t *testing.T) {
	o := newOIDCFixture(t)
	o.gate.users = []string{"autre"}
	w := o.connect(t, "/")
	o.wantRefused(t, w, 403, "user_not_allowed")
	if !strings.Contains(o.logs.String(), "user="+testUser) {
		t.Fatalf("nom refusé absent du journal :\n%s", o.logs.String())
	}
}

func TestOIDCUserRemovedAfterLoginIsRefused(t *testing.T) {
	o := newOIDCFixture(t)
	w := o.connect(t, "/")
	session, key := sessionCookieOf(t, w), returnPage(t, w.Body.String()).Key
	if r := o.do("/api/sessions", withCookie(session), withKey(key)); r.Code != 200 {
		t.Fatalf("%d", r.Code)
	}
	o.gate.users = nil
	wantRefusedWithLogin(t, o.do("/api/sessions", withCookie(session), withKey(key)), 401)
}

func TestOIDCLoginCookie(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		o := newOIDCFixture(t)
		w, _ := o.start("/")
		back := o.idp.authorize(w.Header().Get("Location"))
		o.wantRefused(t, o.callback(back, nil), 400, "login_cookie_missing")
	})
	t.Run("expiré", func(t *testing.T) {
		o := newOIDCFixture(t)
		w, login := o.start("/")
		back := o.idp.authorize(w.Header().Get("Location"))
		o.advance(10*time.Minute + time.Second)
		o.wantRefused(t, o.callback(back, login), 400, "login_cookie_missing")
	})
	t.Run("encore valable à 10 minutes", func(t *testing.T) {
		o := newOIDCFixture(t)
		w, login := o.start("/")
		back := o.idp.authorize(w.Header().Get("Location"))
		o.advance(10 * time.Minute)
		if got := o.callback(back, login); got.Code != 200 {
			t.Fatalf("%d", got.Code)
		}
	})
	t.Run("altéré d'un octet", func(t *testing.T) {
		o := newOIDCFixture(t)
		w, login := o.start("/")
		back := o.idp.authorize(w.Header().Get("Location"))
		v := []byte(login.Value)
		v[len(v)/2] ^= 1
		o.wantRefused(t, o.callback(back, &http.Cookie{Name: login.Name, Value: string(v)}), 400, "login_cookie_missing")
	})
	t.Run("cookie de session présenté comme cookie de connexion", func(t *testing.T) {
		o := newOIDCFixture(t)
		w, _ := o.start("/")
		back := o.idp.authorize(w.Header().Get("Location"))
		session, _ := o.sealed(nil)
		o.wantRefused(t, o.callback(back, &http.Cookie{Name: "__Host-chef_login-8743", Value: session.Value}), 400, "login_cookie_missing")
	})
	t.Run("cookie de connexion présenté comme cookie de session", func(t *testing.T) {
		o := newOIDCFixture(t)
		_, login := o.start("/")
		key := strings.Repeat("p", 43)
		w := o.do("/api/sessions", withCookie(login), withKey(key))
		wantRefusedWithLogin(t, w, 401)
		if !strings.Contains(o.logs.String(), "reason=malformed") && !strings.Contains(o.logs.String(), "reason=bad_signature") {
			t.Fatalf("journal :\n%s", o.logs.String())
		}
	})
	t.Run("illisible en clair, nonce aléatoire", func(t *testing.T) {
		o := newOIDCFixture(t)
		w, login := o.start("/prive")
		loc, _ := url.Parse(w.Header().Get("Location"))
		raw, err := b64.DecodeString(login.Value)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{loc.Query().Get("state"), loc.Query().Get("nonce"), "/prive", "verifier", "redirect_uri"} {
			if strings.Contains(login.Value, secret) || strings.Contains(string(raw), secret) {
				t.Fatalf("%q lisible dans le cookie de connexion", secret)
			}
		}
		ls := loginState{State: "s", EXP: 1}
		if a, b := o.gate.oidc.seal(ls), o.gate.oidc.seal(ls); a == b {
			t.Fatal("deux chiffrements du même contenu identiques : nonce GCM fixe")
		}
	})
	t.Run("effacé après un retour en échec", func(t *testing.T) {
		o := newOIDCFixture(t, func(f *fakeAuthelia) { f.tokenStatus = 400 })
		w := o.connect(t, "/")
		if c := cookieNamed(w, "__Host-chef_login-"); c == nil || c.MaxAge >= 0 {
			t.Fatalf("%+v", c)
		}
	})
}

func TestOIDCAutheliaUnreachableRetriesAtMostOncePerMinute(t *testing.T) {
	o := newOIDCFixture(t, func(f *fakeAuthelia) { f.discoveryStatus = 503 })
	calls := func() int {
		o.idp.mu.Lock()
		defer o.idp.mu.Unlock()
		return o.idp.discoveryCalls
	}
	for range 3 {
		w, _ := o.start("/")
		if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "/auth/basic") {
			t.Fatalf("%d\n%s", w.Code, w.Body.String())
		}
	}
	if calls() != 1 {
		t.Fatalf("%d découvertes en une minute, 1 attendue", calls())
	}
	o.advance(59 * time.Second)
	o.start("/")
	if calls() != 1 {
		t.Fatalf("%d découvertes à 59 s", calls())
	}
	o.advance(2 * time.Second)
	o.start("/")
	if calls() != 2 {
		t.Fatalf("%d découvertes après une minute, 2 attendues", calls())
	}
	if n := strings.Count(o.logs.String(), "oidc discovery failed"); n != 2 {
		t.Fatalf("%d lignes d'échec :\n%s", n, o.logs.String())
	}
	if strings.Contains(o.logs.String(), bodyMarker) {
		t.Fatalf("corps de la réponse dans le journal :\n%s", o.logs.String())
	}

	o.idp.set(func(f *fakeAuthelia) { f.discoveryStatus = 0 })
	o.advance(time.Minute)
	if w := o.connect(t, "/"); w.Code != 200 {
		t.Fatalf("connexion une fois Authelia revenu : %d\n%s", w.Code, w.Body.String())
	}
}

func TestOIDCCallbackWhenAutheliaIsDown(t *testing.T) {
	o := newOIDCFixture(t)
	w, login := o.start("/")
	back := o.idp.authorize(w.Header().Get("Location"))
	o.gate.oidc.mu.Lock()
	o.gate.oidc.provider, o.gate.oidc.lastErr, o.gate.oidc.lastTry = nil, nil, time.Time{}
	o.gate.oidc.mu.Unlock()
	o.idp.set(func(f *fakeAuthelia) { f.discoveryStatus = 503 })
	o.wantRefused(t, o.callback(back, login), 502, "authelia_unreachable")
}

func TestOIDCSessionShellStaysPublicAndAPIAsksForLogin(t *testing.T) {
	o := newOIDCFixture(t)
	if w := o.do("/"); w.Code != 200 {
		t.Fatalf("coquille : %d", w.Code)
	}
	wantRefusedWithLogin(t, o.do("/api/sessions"), 401)
}

func TestOIDCLogsNeverCarrySecrets(t *testing.T) {
	o := newOIDCFixture(t)
	w := o.connect(t, "/")
	session, page := sessionCookieOf(t, w), returnPage(t, w.Body.String())
	o.do("/api/sessions?k="+url.QueryEscape(page.Key), withCookie(session))
	w2, login := o.start("/")
	back := o.idp.authorize(w2.Header().Get("Location"))
	o.idp.set(func(f *fakeAuthelia) { f.tokenStatus = 400 })
	o.callback(back, login)

	o.idp.mu.Lock()
	secrets := []string{o.idp.lastCode, "code-1", o.idp.lastIDToken, o.idp.lastAccess, o.idp.lastVerifier, page.Key, session.Value, login.Value, back.Get("state"), string(o.key), bodyMarker}
	o.idp.mu.Unlock()
	out := o.logs.String()
	for _, s := range secrets {
		if s != "" && strings.Contains(out, s) {
			t.Errorf("journal contient %q :\n%s", s, out)
		}
	}
}

// sealWithKey chiffre ls comme le cookie de connexion, avec la clé dérivée de purpose.
func sealWithKey(t *testing.T, signingKey []byte, purpose string, ls loginState) string {
	t.Helper()
	o, err := newOIDCClient(OIDCConfig{Issuer: "https://x", ClientID: "c"}, signingKey, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(derive(signingKey, purpose))
	if err != nil {
		t.Fatal(err)
	}
	o.login, err = cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	return o.seal(ls)
}

func TestKeysDerivedPerUseSeparateLoginAndSessionCookies(t *testing.T) {
	o := newOIDCFixture(t)
	ls := loginState{State: "s", Nonce: "n", Verifier: "v", RedirectURI: "https://localhost:8743/auth/callback", Next: "/", EXP: o.now().Add(time.Minute).Unix()}
	if _, ok := o.gate.oidc.open(sealWithKey(t, o.key, "login", ls)); !ok {
		t.Fatal("le témoin chiffré avec la clé « login » est refusé : le test ne prouve rien")
	}
	if _, ok := o.gate.oidc.open(sealWithKey(t, o.key, "session", ls)); ok {
		t.Fatal("un cookie de connexion chiffré avec la clé « session » est lu")
	}

	claims := sessionClaims{V: sessionVersion, User: testUser, Method: "oidc", LoginAt: o.now().Unix(), IAT: o.now().Unix(), EXP: o.now().Add(day).Unix()}
	if _, reason := newSessionCodec(o.key).open(newSessionCodec(o.key).seal(claims)); reason != "" {
		t.Fatalf("témoin refusé : %s", reason)
	}
	foreign := &sessionCodec{key: derive(o.key, "login")}
	if _, reason := newSessionCodec(o.key).open(foreign.seal(claims)); reason != "bad_signature" {
		t.Fatalf("session signée avec la clé « login » : %q", reason)
	}
}

// json.Marshal écrit « & », « < » et « > » en six octets : un next de 1 Kio plein d'esperluettes
// ferait dépasser au cookie de connexion les 4096 octets qu'un navigateur garde.
func TestOIDCLoginCookieFitsInBrowserLimitWithLongNext(t *testing.T) {
	o := newOIDCFixture(t)
	next := "/" + strings.Repeat("&", maxNextLen-1)
	if cleanNext(next) != next {
		t.Fatal("le next de taille maximale est refusé : le test ne prouve rien")
	}
	w, login := o.start(next)
	if w.Code != http.StatusFound || login == nil {
		t.Fatalf("/auth/login : %d", w.Code)
	}
	if n := len(cookieHeader(w, login.Name)); n > 4096 {
		t.Fatalf("cookie de connexion de %d octets, 4096 au plus", n)
	}
	got := o.callback(o.idp.authorize(w.Header().Get("Location")), login)
	if got.Code != 200 || returnPage(t, got.Body.String()).Next != next {
		t.Fatalf("retour : %d\n%.200s", got.Code, got.Body.String())
	}
}

// cookieHeader rend la ligne Set-Cookie complète (nom, valeur, attributs) du cookie name.
func cookieHeader(w *httptest.ResponseRecorder, name string) string {
	for _, h := range w.Result().Header.Values("Set-Cookie") {
		if strings.HasPrefix(h, name+"=") {
			return h
		}
	}
	return ""
}
