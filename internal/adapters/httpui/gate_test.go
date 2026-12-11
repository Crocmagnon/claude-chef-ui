package httpui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const day = 24 * time.Hour

type gateOpts struct {
	noSession   bool
	hash        []byte
	key         []byte
	maxFailures int
	users       []string
	oidc        *OIDCConfig
	clock       *atomic.Pointer[time.Time]
}

type gateFixture struct {
	gate  *Gate
	auth  *Auth
	chain http.Handler
	clock *atomic.Pointer[time.Time]
	calls atomic.Int32 // appels à bcrypt
	key   []byte
}

func newGateFixture(t *testing.T, o gateOpts) *gateFixture {
	t.Helper()
	f := &gateFixture{clock: o.clock, key: o.key}
	if f.clock == nil {
		f.clock = &atomic.Pointer[time.Time]{}
		start := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
		f.clock.Store(&start)
	}
	if o.hash == nil {
		o.hash = testHash(t)
	}
	if f.key == nil {
		f.key = []byte(strings.Repeat("k", 32))
	}
	if o.maxFailures == 0 {
		o.maxFailures = 10
	}
	now := func() time.Time { return *f.clock.Load() }
	var err error
	f.auth, err = NewAuth(AuthConfig{User: "gabriel", Hash: o.hash, MaxFailures: o.maxFailures, Now: now, minCost: bcrypt.MinCost})
	if err != nil {
		t.Fatal(err)
	}
	// Le vrai bcrypt est vérifié par auth_test.go : ici, un faux compte les appels.
	f.auth.compare = func(_, p []byte) error {
		f.calls.Add(1)
		if string(p) != testPassword {
			return bcrypt.ErrMismatchedHashAndPassword
		}
		return nil
	}
	cfg := GateConfig{Basic: f.auth, Now: now}
	if !o.noSession {
		cfg.SigningKey = f.key
		cfg.OIDCUsers = o.users
		cfg.OIDC = o.oidc
		cfg.LoginPath = "/auth/login"
	}
	f.gate, err = NewGate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	final := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	f.chain = AccessLog(guard(f.gate.Protect(final)), time.Second)
	return f
}

func (f *gateFixture) advance(d time.Duration) {
	n := f.clock.Load().Add(d)
	f.clock.Store(&n)
}

func (f *gateFixture) now() time.Time { return *f.clock.Load() }

// do envoie une requête depuis le bouclage vers localhost, comme un navigateur local ; mods
// l'altère.
func (f *gateFixture) do(target string, mods ...func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, target, nil)
	r.RemoteAddr, r.Host = "127.0.0.1:50000", "localhost:8743"
	for _, m := range mods {
		m(r)
	}
	w := httptest.NewRecorder()
	f.chain.ServeHTTP(w, r)
	return w
}

func withBasic(user, pass string) func(*http.Request) {
	return func(r *http.Request) { r.SetBasicAuth(user, pass) }
}

// withCookie envoie le cookie sous le nom que le navigateur lui donnerait pour le port de la requête.
func withCookie(c *http.Cookie) func(*http.Request) {
	return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: sessionCookieName(r), Value: c.Value}) }
}

func withKey(k string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("X-Chef-Key", k) }
}

func withHeader(k, v string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set(k, v) }
}

func withAddr(a string) func(*http.Request) {
	return func(r *http.Request) { r.RemoteAddr = a }
}

func withHost(h string) func(*http.Request) {
	return func(r *http.Request) { r.Host = h }
}

var jsonScript = regexp.MustCompile(`(?s)<script type="application/json"[^>]*>(.*?)</script>`)

type returned struct {
	Key  string `json:"key"`
	Next string `json:"next"`
}

// returnPage lit la clé et le next que la page de retour confie à son script.
func returnPage(t *testing.T, body string) returned {
	t.Helper()
	m := jsonScript.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("pas de script JSON dans la page de retour :\n%s", body)
	}
	var d returned
	if err := json.Unmarshal([]byte(m[1]), &d); err != nil {
		t.Fatalf("JSON de la page de retour : %v\n%s", err, m[1])
	}
	return d
}

func sessionCookieOf(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if strings.HasPrefix(c.Name, "__Host-chef_session-") {
			return c
		}
	}
	t.Fatalf("pas de cookie de session : %v", w.Header())
	return nil
}

// login passe par /auth/basic et rend le cookie et la clé de page.
func (f *gateFixture) login(t *testing.T, mods ...func(*http.Request)) (*http.Cookie, string) {
	t.Helper()
	w := f.do("/auth/basic", append(mods, withBasic("gabriel", testPassword))...)
	if w.Code != 200 {
		t.Fatalf("/auth/basic : %d %s", w.Code, w.Body.String())
	}
	return sessionCookieOf(t, w), returnPage(t, w.Body.String()).Key
}

// sealed fabrique une session valide, que mut peut altérer, avec sa clé de page.
func (f *gateFixture) sealed(mut func(*sessionClaims)) (*http.Cookie, string) {
	key := strings.Repeat("p", 43)
	now := f.now()
	c := sessionClaims{
		V: 1, User: "gabriel", Sub: "gabriel", Method: "basic",
		LoginAt: now.Unix(), IAT: now.Unix(), EXP: now.Add(30 * day).Unix(),
		KeyHash: keyHash(key), PW: f.gate.basicTag(),
	}
	if mut != nil {
		mut(&c)
	}
	return &http.Cookie{Name: "__Host-chef_session-8743", Value: f.gate.codec.seal(c)}, key
}

func claimsOf(t *testing.T, f *gateFixture, c *http.Cookie) sessionClaims {
	t.Helper()
	got, reason := f.gate.codec.open(c.Value)
	if reason != "" {
		t.Fatalf("cookie illisible : %s", reason)
	}
	return got
}

func wantRefusedWithLogin(t *testing.T, w *httptest.ResponseRecorder, code int) {
	t.Helper()
	if w.Code != code {
		t.Fatalf("code %d, %d attendu", w.Code, code)
	}
	if w.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("WWW-Authenticate %q : la fenêtre de basic auth surgirait", w.Header().Get("WWW-Authenticate"))
	}
	if w.Header().Get("X-Chef-Login") != "/auth/login" {
		t.Fatalf("X-Chef-Login %q", w.Header().Get("X-Chef-Login"))
	}
}

func TestSessionCookieAttributes(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{})
	cookie, _ := f.login(t)
	if cookie.Name != "__Host-chef_session-8743" || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode ||
		cookie.Path != "/" || cookie.Domain != "" || cookie.MaxAge != int((30*day).Seconds()) {
		t.Fatalf("attributs : %+v", cookie)
	}
	raw := f.do("/auth/basic", withBasic("gabriel", testPassword)).Header().Get("Set-Cookie")
	if strings.Contains(strings.ToLower(raw), "domain") {
		t.Fatalf("Domain dans %q", raw)
	}
}

func TestSessionAcceptedWithKeyInHeaderAndInQuery(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{})
	cookie, key := f.login(t)
	if w := f.do("/api/sessions", withCookie(cookie), withKey(key)); w.Code != 200 || w.Body.String() != "ok" {
		t.Fatalf("clé en en-tête : %d", w.Code)
	}
	sse := "/api/sessions/" + validID + "/transcript?from=3&k=" + url.QueryEscape(key)
	if w := f.do(sse, withCookie(cookie)); w.Code != 200 {
		t.Fatalf("clé en paramètre k : %d", w.Code)
	}
}

func TestSessionRefusals(t *testing.T) {
	cases := map[string]struct {
		reason string
		build  func(f *gateFixture) (*http.Cookie, string) // cookie et clé envoyée
	}{
		"sans clé": {"key_missing", func(f *gateFixture) (*http.Cookie, string) {
			c, _ := f.sealed(nil)
			return c, ""
		}},
		"mauvaise clé": {"key_mismatch", func(f *gateFixture) (*http.Cookie, string) {
			c, _ := f.sealed(nil)
			return c, strings.Repeat("x", 43)
		}},
		"expiré": {"expired", func(f *gateFixture) (*http.Cookie, string) {
			return f.sealed(func(c *sessionClaims) { c.EXP = f.now().Add(-time.Second).Unix() })
		}},
		"au-delà de 90 jours": {"max_age", func(f *gateFixture) (*http.Cookie, string) {
			return f.sealed(func(c *sessionClaims) {
				c.LoginAt = f.now().Add(-90*day - time.Second).Unix()
				c.IAT = f.now().Add(-time.Hour).Unix()
				c.EXP = f.now().Add(day).Unix()
			})
		}},
		"mal signé": {"bad_signature", func(f *gateFixture) (*http.Cookie, string) {
			c, k := f.sealed(nil)
			// Le dernier caractère de la signature porte des bits de bourrage : on altère le premier.
			i := strings.Index(c.Value, ".") + 1
			flipped := byte('A')
			if c.Value[i] == 'A' {
				flipped = 'B'
			}
			c.Value = c.Value[:i] + string(flipped) + c.Value[i+1:]
			return c, k
		}},
		"signé par une autre clé": {"bad_signature", func(f *gateFixture) (*http.Cookie, string) {
			other := newSessionCodec([]byte(strings.Repeat("z", 32)))
			c, k := f.sealed(nil)
			good, _ := f.gate.codec.open(c.Value)
			c.Value = other.seal(good)
			return c, k
		}},
		"illisible": {"malformed", func(*gateFixture) (*http.Cookie, string) {
			return &http.Cookie{Name: "__Host-chef_session-8743", Value: "n'importe quoi"}, "k"
		}},
		"utilisateur basic changé": {"user_not_allowed", func(f *gateFixture) (*http.Cookie, string) {
			return f.sealed(func(c *sessionClaims) { c.User = "autre" })
		}},
		"oidc hors de la liste": {"user_not_allowed", func(f *gateFixture) (*http.Cookie, string) {
			return f.sealed(func(c *sessionClaims) { c.Method, c.User, c.PW = "oidc", "intrus", "" })
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			logs := captureLogs(t)
			f := newGateFixture(t, gateOpts{users: []string{"gaugendre"}})
			cookie, key := tc.build(f)
			var mods []func(*http.Request)
			mods = append(mods, withCookie(cookie))
			if key != "" {
				mods = append(mods, withKey(key))
			}
			wantRefusedWithLogin(t, f.do("/api/sessions", mods...), 401)
			if out := logs.String(); !strings.Contains(out, "auth session invalid") || !strings.Contains(out, "reason="+tc.reason) {
				t.Fatalf("journal sans la raison %s :\n%s", tc.reason, out)
			}
		})
	}
}

func TestSessionOIDCUserInListIsAccepted(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{users: []string{"autre", "gaugendre"}})
	cookie, key := f.sealed(func(c *sessionClaims) { c.Method, c.User, c.Sub, c.PW = "oidc", "gaugendre", "uuid-1", "" })
	if w := f.do("/api/sessions", withCookie(cookie), withKey(key)); w.Code != 200 {
		t.Fatalf("code %d", w.Code)
	}
}

func TestSessionBasicRefusedAfterPasswordChange(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{})
	cookie, key := f.login(t)
	other, err := bcrypt.GenerateFromPassword([]byte("autre-mot-de-passe"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	f2 := newGateFixture(t, gateOpts{hash: other, key: f.key, clock: f.clock})
	wantRefusedWithLogin(t, f2.do("/api/sessions", withCookie(cookie), withKey(key)), 401)
	if w := f.do("/api/sessions", withCookie(cookie), withKey(key)); w.Code != 200 {
		t.Fatalf("même hash : %d", w.Code)
	}
}

func TestSessionRenewedAfter24HoursCappedAt90Days(t *testing.T) {
	logs := captureLogs(t)
	f := newGateFixture(t, gateOpts{})
	cookie, key := f.login(t)
	first := claimsOf(t, f, cookie)

	f.advance(23 * time.Hour)
	w := f.do("/api/sessions", withCookie(cookie), withKey(key))
	if w.Code != 200 || len(w.Result().Cookies()) != 0 {
		t.Fatalf("avant 24 h : %d, cookies %v", w.Code, w.Result().Cookies())
	}

	f.advance(2 * time.Hour)
	w = f.do("/api/sessions", withCookie(cookie), withKey(key))
	renewed := sessionCookieOf(t, w)
	got := claimsOf(t, f, renewed)
	if got.LoginAt != first.LoginAt || got.KeyHash != first.KeyHash || got.IAT != f.now().Unix() || got.EXP != f.now().Add(30*day).Unix() {
		t.Fatalf("réémission : %+v pour %+v", got, first)
	}
	if renewed.MaxAge != int((30 * day).Seconds()) {
		t.Fatalf("Max-Age %d", renewed.MaxAge)
	}
	if w := f.do("/api/sessions", withCookie(renewed), withKey(key)); w.Code != 200 {
		t.Fatalf("cookie réémis : %d", w.Code)
	}
	if out := logs.String(); !strings.Contains(out, "auth session renewed") || !strings.Contains(out, "user=gabriel") {
		t.Fatalf("journal :\n%s", out)
	}

	// Connectée il y a 70 jours : la réémission s'arrête à login_at + 90 jours.
	old, oldKey := f.sealed(func(c *sessionClaims) {
		c.LoginAt = f.now().Add(-70 * day).Unix()
		c.IAT = f.now().Add(-2 * day).Unix()
		c.EXP = f.now().Add(5 * day).Unix()
	})
	w = f.do("/api/sessions", withCookie(old), withKey(oldKey))
	capped := sessionCookieOf(t, w)
	if want := f.now().Add(20 * day); claimsOf(t, f, capped).EXP != want.Unix() || capped.MaxAge != int((20*day).Seconds()) {
		t.Fatalf("plafond : %+v, Max-Age %d, %d attendu", claimsOf(t, f, capped), capped.MaxAge, want.Unix())
	}
}

func TestGatePublicShellAndProtectedAPI(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{})
	for _, p := range []string{"/", "/app.js", "/return.js", "/favicon.svg?n=3", "/fonts/inter.woff2", "/fonts/LICENSE.txt",
		"/vendor/xterm-5.5.0.js", "/vendor/xterm-addon-fit-0.10.0.js", "/vendor/xterm-5.5.0.css", "/vendor/xterm-LICENSE.txt"} {
		if w := f.do(p); w.Code != 200 {
			t.Errorf("%s public : %d", p, w.Code)
		}
	}
	for _, p := range []string{"/api/sessions", "/api/usage", "/api/board", "/api/board/stream", "/api/sessions/" + validID + "/transcript"} {
		wantRefusedWithLogin(t, f.do(p), 401)
	}
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	w := httptest.NewRecorder()
	f.chain.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Errorf("POST / : %d", w.Code)
	}
}

func TestGateWrongBasicCountsOnceAndBlocksWith429(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{maxFailures: 3})
	sse := "/api/sessions/" + validID + "/transcript"
	wantRefusedWithLogin(t, f.do(sse, withBasic("gabriel", "mauvais")), 401)
	for range 9 {
		wantRefusedWithLogin(t, f.do("/api/sessions", withBasic("gabriel", "mauvais")), 401)
	}
	if f.calls.Load() != 1 {
		t.Fatalf("%d bcrypt pour un même couple renvoyé en boucle", f.calls.Load())
	}
	wantRefusedWithLogin(t, f.do("/api/sessions", withBasic("gabriel", "autre-1")), 401)
	wantRefusedWithLogin(t, f.do("/api/sessions", withBasic("gabriel", "autre-2")), 401)
	w := f.do("/api/sessions", withBasic("gabriel", "autre-3"))
	wantRefusedWithLogin(t, w, 429)
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("429 sans Retry-After")
	}
	wantRefusedWithLogin(t, f.do("/api/sessions", withBasic("gabriel", "mauvais")), 429)
}

func TestGateValidSessionBeatsStaleBasic(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{maxFailures: 1})
	cookie, key := f.login(t)
	for range 3 {
		if w := f.do("/api/sessions", withCookie(cookie), withKey(key), withBasic("gabriel", "périmé")); w.Code != 200 {
			t.Fatalf("code %d", w.Code)
		}
	}
	if f.calls.Load() != 1 { // celui de /auth/basic
		t.Fatalf("%d bcrypt : le Basic périmé a été examiné", f.calls.Load())
	}
}

func TestGateBasicStillAcceptedInSessionMode(t *testing.T) {
	logs := captureLogs(t)
	f := newGateFixture(t, gateOpts{})
	if w := f.do("/api/sessions", withBasic("gabriel", testPassword)); w.Code != 200 {
		t.Fatalf("code %d", w.Code)
	}
	if out := logs.String(); !strings.Contains(out, "user=gabriel") || !strings.Contains(out, "auth=basic") {
		t.Fatalf("ligne d'accès :\n%s", out)
	}
}

func TestGateForeignOriginRefusedBeforeAuthentication(t *testing.T) {
	t.Parallel()
	for name, noSession := range map[string]bool{"mode session": false, "sans mode session": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newGateFixture(t, gateOpts{noSession: noSession})
			w := f.do("/api/sessions", withHeader("Origin", "https://autre.example"))
			if w.Code != 403 || w.Header().Get("WWW-Authenticate") != "" {
				t.Fatalf("Origin étrangère : %d %v", w.Code, w.Header())
			}
			if f.calls.Load() != 0 {
				t.Fatal("bcrypt calculé avant guard")
			}
		})
	}
}

func TestGateWithoutSessionModeBehavesLikeBasicOnly(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{noSession: true})
	for _, p := range []string{"/", "/api/sessions"} {
		w := f.do(p)
		if w.Code != 401 || w.Header().Get("WWW-Authenticate") == "" || w.Header().Get("X-Chef-Login") != "" {
			t.Fatalf("%s : %d %v", p, w.Code, w.Header())
		}
	}
	w := f.do("/api/sessions", withBasic("gabriel", "faux"))
	if w.Code != 401 || w.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("mauvais mot de passe : %d %v", w.Code, w.Header())
	}
	if w := f.do("/", withBasic("gabriel", testPassword)); w.Code != 200 {
		t.Fatalf("bon mot de passe : %d", w.Code)
	}
	if w := f.do("/auth/basic", withBasic("gabriel", testPassword)); w.Header().Get("Set-Cookie") != "" {
		t.Fatalf("cookie posé hors mode session : %v", w.Header())
	}
}

func TestAuthBasicRoute(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{})
	w := f.do("/auth/basic")
	if w.Code != 401 || !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Basic") {
		t.Fatalf("sans identifiants : %d %v", w.Code, w.Header())
	}
	w = f.do("/auth/basic", withBasic("gabriel", "faux"))
	if w.Code != 401 || !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Basic") || w.Header().Get("Set-Cookie") != "" {
		t.Fatalf("mauvais mot de passe : %d %v", w.Code, w.Header())
	}

	w = f.do("/auth/basic?next="+url.QueryEscape("/#tableau"), withBasic("gabriel", testPassword))
	d := returnPage(t, w.Body.String())
	if w.Code != 200 || d.Next != "/#tableau" || len(d.Key) != 43 {
		t.Fatalf("%d, page %+v", w.Code, d)
	}
	cookie := sessionCookieOf(t, w)
	got := claimsOf(t, f, cookie)
	if got.Method != "basic" || got.User != "gabriel" || got.KeyHash != keyHash(d.Key) || got.PW == "" {
		t.Fatalf("session : %+v", got)
	}
	if w := f.do("/api/sessions", withCookie(cookie), withKey(d.Key)); w.Code != 200 {
		t.Fatalf("la session posée ne passe pas : %d", w.Code)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control %q", w.Header().Get("Cache-Control"))
	}
}

func TestAuthBasicRouteIsGetOnly(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{})
	for _, method := range []string{"HEAD", "POST"} {
		w := f.do("/auth/basic", withBasic("gabriel", testPassword), func(r *http.Request) { r.Method = method })
		if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%s : %d %v", method, w.Code, w.Header())
		}
	}
}

func TestAuthBasicRouteReturnsFreshKeyEachTime(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{})
	_, a := f.login(t)
	_, b := f.login(t)
	if a == b {
		t.Fatal("deux connexions, une même clé de page")
	}
}

func TestNextIsSanitised(t *testing.T) {
	t.Parallel()
	hostile := map[string]string{
		"//x":                "//x",
		"/\\x":               "/\\x",
		"tabulation":         "/\t/x",
		"saut de ligne":      "/\n/x",
		"https://x":          "https://x",
		"octet de contrôle":  "/a\x01b",
		"DEL":                "/a\x7fb",
		"relatif":            "evil",
		"vide":               "",
		"plus de 1 Kio":      "/" + strings.Repeat("a", 1024),
		"schéma sans hôte":   "javascript:alert(1)",
		"barre oblique + @x": "/@x:y@evil.com/",
	}
	f := newGateFixture(t, gateOpts{})
	for name, next := range hostile {
		w := f.do("/auth/basic?next="+url.QueryEscape(next), withBasic("gabriel", testPassword))
		want := "/"
		if name == "barre oblique + @x" {
			want = next // un chemin comme un autre
		}
		if got := returnPage(t, w.Body.String()).Next; got != want {
			t.Errorf("%s : next %q, %q attendu", name, got, want)
		}
	}
	for _, ok := range []string{"/", "/a/b?c=d#e", "/" + strings.Repeat("a", 1023)} {
		w := f.do("/auth/basic?next="+url.QueryEscape(ok), withBasic("gabriel", testPassword))
		if got := returnPage(t, w.Body.String()).Next; got != ok {
			t.Errorf("%.20q refusé : %.20q", ok, got)
		}
	}
}

func TestReturnPageEscapesNext(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{})
	next := `/</script><script>alert(1)</script>"'&`
	w := f.do("/auth/basic?next="+url.QueryEscape(next), withBasic("gabriel", testPassword))
	body := w.Body.String()
	if strings.Contains(body, "<script>alert") || strings.Contains(body, "</script><script>") {
		t.Fatalf("next injecté dans la page :\n%s", body)
	}
	if got := returnPage(t, body).Next; got != next {
		t.Fatalf("next %q, %q attendu", got, next)
	}
}

func TestSessionInvalidLogsDeduplicatedPerAddress(t *testing.T) {
	logs := captureLogs(t)
	f := newGateFixture(t, gateOpts{})
	bad := &http.Cookie{Name: "__Host-chef_session-8743", Value: "bidon"}
	expired, key := f.sealed(func(c *sessionClaims) { c.EXP = f.now().Add(-time.Second).Unix() })
	count := func() int { return strings.Count(logs.String(), `level=INFO msg="auth session invalid"`) }

	for range 3 {
		f.do("/api/sessions", withCookie(bad), withAddr("192.0.2.1:1000"))
	}
	if count() != 1 {
		t.Fatalf("%d lignes pour une même raison répétée :\n%s", count(), logs.String())
	}
	f.do("/api/sessions", withCookie(expired), withKey(key), withAddr("192.0.2.1:2000"))
	if count() != 2 {
		t.Fatalf("changement de raison non journalisé :\n%s", logs.String())
	}
	f.do("/api/sessions", withCookie(bad), withAddr("192.0.2.9:1000"))
	if count() != 3 {
		t.Fatalf("autre adresse non journalisée :\n%s", logs.String())
	}
}

// Derrière tailscale serve, tous les clients arrivent de 127.0.0.1 : X-Forwarded-For les distingue.
func TestSessionInvalidLogsDistinguishClientsBehindProxy(t *testing.T) {
	logs := captureLogs(t)
	f := newGateFixture(t, gateOpts{})
	bad := &http.Cookie{Name: "__Host-chef_session-8743", Value: "bidon"}
	for _, xff := range []string{"100.64.0.1", "100.64.0.2", "100.64.0.1"} {
		f.do("/api/sessions", withCookie(bad), withHeader("X-Forwarded-For", xff), withHost("x.ts.net:8743"))
	}
	out := logs.String()
	if n := strings.Count(out, "level=INFO msg=\"auth session invalid\""); n != 2 {
		t.Fatalf("%d lignes Info, 2 attendues :\n%s", n, out)
	}
	if !strings.Contains(out, "100.64.0.1") || !strings.Contains(out, "100.64.0.2") {
		t.Fatalf("X-Forwarded-For absent du journal :\n%s", out)
	}
}

func TestAuthLoginOkAndAccessLogNeverCarrySecrets(t *testing.T) {
	logs := captureLogs(t)
	f := newGateFixture(t, gateOpts{})
	cookie, key := f.login(t)
	f.do("/api/sessions?k="+url.QueryEscape(key), withCookie(cookie))
	f.do("/api/sessions", withCookie(cookie), withKey(key))
	f.do("/api/sessions", withCookie(cookie), withKey("mauvaise"))
	f.advance(25 * time.Hour)
	f.do("/api/sessions", withCookie(cookie), withKey(key))

	out := logs.String()
	for _, want := range []string{"auth login ok", "method=basic", "auth=session", "auth=basic", "user=gabriel", "auth session renewed"} {
		if !strings.Contains(out, want) {
			t.Errorf("journal sans %q :\n%s", want, out)
		}
	}
	for _, bad := range []string{key, cookie.Value, testPassword, string(testHash(t)), "mauvaise", string(f.key), "k="} {
		if strings.Contains(out, bad) {
			t.Errorf("journal contient %q :\n%s", bad, out)
		}
	}
}

// Les requêtes qui ne sont pas locales : le mot de passe seul n'ouvre rien en mode session.
var notLocal = map[string][]func(*http.Request){
	"hôte ts.net":             {withHost("desktop-gab.taila7a600.ts.net")},
	"hôte du bureau":          {withHost("sdev.g4b.ovh:21761")},
	"Tailscale-User-Login":    {withHeader("Tailscale-User-Login", "gabriel@example.com")},
	"Tailscale-User-Name":     {withHeader("Tailscale-User-Name", "Gabriel")},
	"X-Forwarded-For":         {withHeader("X-Forwarded-For", "100.64.0.1")},
	"adresse non locale":      {withAddr("192.0.2.7:4000")},
	"adresse tailnet":         {withAddr("100.64.0.1:4000")},
	"adresse IPv6 non locale": {withAddr("[2001:db8::1]:4000")},
	"X-Forwarded-For vide":    {withHeader("X-Forwarded-For", "")},
	"localhost.":              {withHost("localhost.:8743")},
	"autre 127.x":             {withHost("127.0.0.2:8743")},
}

var local = map[string][]func(*http.Request){
	"localhost":           nil,
	"127.0.0.1":           {withHost("127.0.0.1:8743")},
	"localhost sans port": {withHost("localhost")},
	"IPv6":                {withAddr("[::1]:50000"), withHost("[::1]:8743")},
	"tunnel SSH":          {withAddr("127.0.0.1:41000"), withHost("localhost:8743")},
	"127.0.0.1 sans port": {withHost("127.0.0.1")},
	"IPv6 sans port":      {withAddr("[::1]:50000"), withHost("[::1]")},
	"hôte en majuscules":  {withHost("LOCALHOST:8743")},
	"IPv4 mappée en IPv6": {withAddr("[::ffff:127.0.0.1]:50000")},
}

func TestBasicAcceptedOnlyLocallyInSessionMode(t *testing.T) {
	for name, mods := range local {
		t.Run("local "+name, func(t *testing.T) {
			f := newGateFixture(t, gateOpts{})
			if w := f.do("/api/sessions", append(mods, withBasic("gabriel", testPassword))...); w.Code != 200 {
				t.Fatalf("Basic juste : %d", w.Code)
			}
		})
	}
	for name, mods := range notLocal {
		t.Run(name, func(t *testing.T) {
			logs := captureLogs(t)
			f := newGateFixture(t, gateOpts{maxFailures: 1})
			for range 3 {
				w := f.do("/api/sessions", append(mods, withBasic("gabriel", testPassword))...)
				wantRefusedWithLogin(t, w, 401)
			}
			if f.calls.Load() != 0 {
				t.Fatal("bcrypt calculé pour un Basic non local")
			}
			if out := logs.String(); !strings.Contains(out, "basic_not_local") {
				t.Fatalf("journal sans basic_not_local :\n%s", out)
			}
			// Rien n'a été compté : un Basic local passe toujours.
			if w := f.do("/api/sessions", withBasic("gabriel", testPassword)); w.Code != 200 {
				t.Fatalf("limite entamée par des Basic non locaux : %d", w.Code)
			}
		})
	}
}

func TestNonLocalBasicGets401NotTooManyDuringBlock(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{maxFailures: 1})
	wantRefusedWithLogin(t, f.do("/api/sessions", withBasic("gabriel", "faux")), 401)
	wantRefusedWithLogin(t, f.do("/api/sessions", withBasic("gabriel", "faux-2")), 429)
	for name, mods := range notLocal {
		w := f.do("/api/sessions", append(mods, withBasic("gabriel", testPassword))...)
		if w.Code != 401 || w.Header().Get("X-Chef-Login") == "" || w.Header().Get("WWW-Authenticate") != "" {
			t.Errorf("%s pendant le blocage : %d %v", name, w.Code, w.Header())
		}
	}
}

func TestAuthBasicRouteOnlyLocal(t *testing.T) {
	for name, mods := range local {
		t.Run("local "+name, func(t *testing.T) {
			f := newGateFixture(t, gateOpts{})
			w := f.do("/auth/basic", append(mods, withBasic("gabriel", testPassword))...)
			if w.Code != 200 || sessionCookieOf(t, w) == nil {
				t.Fatalf("%d", w.Code)
			}
		})
	}
	for name, mods := range notLocal {
		t.Run(name, func(t *testing.T) {
			f := newGateFixture(t, gateOpts{})
			for _, creds := range [][]func(*http.Request){nil, {withBasic("gabriel", testPassword)}} {
				w := f.do("/auth/basic", append(append([]func(*http.Request){}, mods...), creds...)...)
				if w.Code != 403 || w.Header().Get("WWW-Authenticate") != "" || w.Header().Get("Set-Cookie") != "" {
					t.Fatalf("%d %v", w.Code, w.Header())
				}
			}
			if f.calls.Load() != 0 {
				t.Fatal("bcrypt calculé")
			}
		})
	}
}

func TestBasicSessionCookieOnlyLocal(t *testing.T) {
	for name, mods := range local {
		t.Run("local "+name, func(t *testing.T) {
			f := newGateFixture(t, gateOpts{})
			cookie, key := f.sealed(nil)
			if w := f.do("/api/sessions", append(mods, withCookie(cookie), withKey(key))...); w.Code != 200 {
				t.Fatalf("%d", w.Code)
			}
		})
	}
	for name, mods := range notLocal {
		t.Run(name, func(t *testing.T) {
			logs := captureLogs(t)
			f := newGateFixture(t, gateOpts{})
			cookie, key := f.sealed(nil)
			w := f.do("/api/sessions", append(mods, withCookie(cookie), withKey(key))...)
			wantRefusedWithLogin(t, w, 401)
			if out := logs.String(); !strings.Contains(out, "reason=basic_not_local") {
				t.Fatalf("journal :\n%s", out)
			}
		})
	}
}

func TestOIDCSessionWorksFromAnywhere(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{users: []string{"gaugendre"}})
	cookie, key := f.sealed(func(c *sessionClaims) { c.Method, c.User, c.PW = "oidc", "gaugendre", "" })
	for name, mods := range notLocal {
		if w := f.do("/api/sessions", append(mods, withCookie(cookie), withKey(key))...); w.Code != 200 {
			t.Errorf("%s : %d", name, w.Code)
		}
	}
}

func TestBasicStillAcceptedFromTailnetWithoutSessionMode(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{noSession: true})
	w := f.do("/api/sessions", withHost("desktop-gab.taila7a600.ts.net"), withAddr("127.0.0.1:41000"),
		withHeader("Tailscale-User-Login", "gabriel@example.com"), withHeader("X-Forwarded-For", "100.64.0.1"),
		withBasic("gabriel", testPassword))
	if w.Code != 200 {
		t.Fatalf("code %d", w.Code)
	}
}

func TestSessionCookieNameFollowsPort(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{})
	on := func(host string) func(*http.Request) { return withHost(host) }
	c1, k1 := f.login(t, on("localhost:8743"))
	c2, k2 := f.login(t, on("localhost:21761"))
	c3, _ := f.login(t, on("localhost"))
	if c1.Name != "__Host-chef_session-8743" || c2.Name != "__Host-chef_session-21761" || c3.Name != "__Host-chef_session-443" {
		t.Fatalf("noms : %q %q %q", c1.Name, c2.Name, c3.Name)
	}
	// Un même jar renvoie les deux cookies à tout le nom d'hôte ; chaque port ne lit que le sien.
	both := func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: c1.Name, Value: c1.Value})
		r.AddCookie(&http.Cookie{Name: c2.Name, Value: c2.Value})
	}
	if w := f.do("/api/sessions", on("localhost:8743"), both, withKey(k1)); w.Code != 200 {
		t.Fatalf("session du port 8743 sur son port : %d", w.Code)
	}
	if w := f.do("/api/sessions", on("localhost:21761"), both, withKey(k2)); w.Code != 200 {
		t.Fatalf("session du port 21761 sur son port : %d", w.Code)
	}
	if w := f.do("/api/sessions", on("localhost:8743"), both, withKey(k2)); w.Code != 401 {
		t.Fatalf("clé de l'autre port : %d", w.Code)
	}
	only2 := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: c2.Name, Value: c2.Value}) }
	if w := f.do("/api/sessions", on("localhost:8743"), only2, withKey(k2)); w.Code != 401 {
		t.Fatalf("cookie de l'autre port accepté : %d", w.Code)
	}
}

func TestInvalidHostPortIs400WithoutCookie(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{})
	for _, host := range []string{"x:abc", "x:a;b=c", "x:0", "x:70000", "x:", "x:+80", "x:080", "x:00", "x:65536", "localhost:", "127.0.0.1:", "[::1]:", "localhost:abc", "localhost:-1", "localhost:0x50", "x:1:2", "sdev.g4b.ovh:21761:9", "::1", "[::1]:8743:1", "[::1"} {
		for _, p := range []string{"/", "/api/sessions", "/auth/basic"} {
			w := f.do(p, withHost(host), withBasic("gabriel", testPassword))
			if w.Code != 400 || w.Header().Get("Set-Cookie") != "" {
				t.Errorf("%s sur %s : %d %v", host, p, w.Code, w.Header())
			}
		}
	}
	if f.calls.Load() != 0 {
		t.Fatal("bcrypt calculé pour un hôte invalide")
	}
	for _, host := range []string{"x", "x:1", "x:65535", "x:8743", "[::1]"} {
		if w := f.do("/", withHost(host)); w.Code != 200 {
			t.Errorf("%s : %d", host, w.Code)
		}
	}
}

var (
	inlineScript = regexp.MustCompile(`(?is)<script(?:\s[^>]*)?>`)
	scriptType   = regexp.MustCompile(`(?i)\stype\s*=\s*["']?application/json`)
	scriptSrc    = regexp.MustCompile(`(?i)\ssrc\s*=`)
	eventHandler = regexp.MustCompile(`(?i)\son[a-z]+\s*=`)
)

// noInlineCode : la CSP n'admet que script-src 'self' ; un script sans src (hors JSON) ou un
// gestionnaire on…= resterait muet, donc la page ne marcherait plus.
func noInlineCode(t *testing.T, name, body string) {
	t.Helper()
	for _, tag := range inlineScript.FindAllString(body, -1) {
		if !scriptSrc.MatchString(tag) && !scriptType.MatchString(tag) {
			t.Errorf("%s : script en ligne %q", name, tag)
		}
	}
	if m := eventHandler.FindString(body); m != "" {
		t.Errorf("%s : gestionnaire d'événement en ligne %q", name, m)
	}
}

func TestPagesRunNoInlineCode(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{})
	noInlineCode(t, "index.html", string(page))
	w := f.do("/auth/basic?next=%2F", withBasic("gabriel", testPassword))
	noInlineCode(t, "page de retour", w.Body.String())
	if !strings.Contains(w.Body.String(), `src="/return.js"`) {
		t.Errorf("page de retour sans /return.js :\n%s", w.Body.String())
	}
}

// Sans OIDC, la basic auth locale est une authentification fraîche pour les actions sensibles.
func TestGateWithoutSessionModeLocalBasicIsFreshAuth(t *testing.T) {
	t.Parallel()
	f := newGateFixture(t, gateOpts{noSession: true})
	var got termAuth
	var seen bool
	probe := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got, seen = r.Context().Value(termAuthKey{}).(termAuth) })
	h := guard(f.gate.Protect(probe))
	req := func(local bool) {
		got, seen = termAuth{}, false
		r := httptest.NewRequest(http.MethodGet, "/api/sessions", nil)
		r.RemoteAddr, r.Host = "127.0.0.1:50000", "localhost:8743"
		if !local {
			r.Header.Set("Tailscale-User-Login", "x@example.com")
		}
		withBasic("gabriel", testPassword)(r)
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	req(true)
	if _, _, ok := freshAuth(withTermAuth(context.Background(), got), time.Hour); !seen || !ok {
		t.Fatalf("local : posé=%v frais=%v", seen, ok)
	}
	req(false)
	if seen {
		t.Fatal("une requête non locale ne doit pas être fraîche")
	}
}
