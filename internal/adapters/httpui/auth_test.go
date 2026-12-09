package httpui

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const testPassword = "bon-mot-de-passe"

var testHashOnce = sync.OnceValues(func() ([]byte, error) {
	return bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
})

func testHash(t *testing.T) []byte {
	t.Helper()
	h, err := testHashOnce()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

type authFixture struct {
	auth  *Auth
	h     http.Handler
	clock atomic.Pointer[time.Time]
	calls atomic.Int32 // appels à bcrypt
}

func newAuthFixture(t *testing.T, max int) *authFixture {
	t.Helper()
	hash := testHash(t)
	var err error
	f := &authFixture{}
	start := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	f.clock.Store(&start)
	f.auth, err = NewAuth(AuthConfig{User: "gabriel", Hash: hash, MaxFailures: max, Now: func() time.Time { return *f.clock.Load() }, minCost: bcrypt.MinCost})
	if err != nil {
		t.Fatal(err)
	}
	real := f.auth.compare
	f.auth.compare = func(h, p []byte) error {
		f.calls.Add(1)
		return real(h, p)
	}
	f.h = f.auth.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	return f
}

func (f *authFixture) advance(d time.Duration) {
	n := f.clock.Load().Add(d)
	f.clock.Store(&n)
}

// do envoie une requête ; user vide : sans en-tête Authorization.
func (f *authFixture) do(user, pass string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if user != "" {
		r.SetBasicAuth(user, pass)
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

func TestAuthWithoutHeaderIs401AndNotCounted(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t, 2)
	for range 5 {
		w := f.do("", "")
		if w.Code != 401 || w.Header().Get("WWW-Authenticate") == "" {
			t.Fatalf("code %d, WWW-Authenticate %q", w.Code, w.Header().Get("WWW-Authenticate"))
		}
	}
	if w := f.do("gabriel", testPassword); w.Code != 200 {
		t.Fatalf("bon couple après 5 requêtes sans en-tête : %d", w.Code)
	}
	if f.calls.Load() != 1 {
		t.Fatalf("bcrypt appelé %d fois, 1 attendu", f.calls.Load())
	}
}

func TestAuthRefusesWrongPasswordAndWrongUser(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t, 10)
	for _, c := range [][2]string{{"gabriel", "mauvais"}, {"autre", testPassword}, {"gabriel", " "}} {
		w := f.do(c[0], c[1])
		if w.Code != 401 || w.Header().Get("WWW-Authenticate") == "" {
			t.Fatalf("%v : code %d", c, w.Code)
		}
	}
	if w := f.do("gabriel", testPassword); w.Code != 200 || w.Body.String() != "ok" {
		t.Fatalf("bon couple : %d %q", w.Code, w.Body.String())
	}
}

func TestAuthMalformedHeaderCounts(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t, 1)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Basic !!pas-du-base64!!")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("code %d", w.Code)
	}
	if w := f.do("gabriel", "mauvais"); w.Code != 429 {
		t.Fatalf("après un échec illisible avec seuil 1 : %d, 429 attendu", w.Code)
	}
}

func TestAuthBlocksAfterMaxFailuresThenRecovers(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t, 3)
	for i := range 3 {
		if w := f.do("gabriel", "mauvais"+strconv.Itoa(i)); w.Code != 401 {
			t.Fatalf("code %d", w.Code)
		}
	}
	before := f.calls.Load()
	w := f.do("gabriel", testPassword)
	if w.Code != 429 {
		t.Fatalf("pendant le blocage, un couple pas encore accepté : %d", w.Code)
	}
	if n, err := strconv.Atoi(w.Header().Get("Retry-After")); err != nil || n < 1 || n > 60 {
		t.Fatalf("Retry-After %q", w.Header().Get("Retry-After"))
	}
	if f.calls.Load() != before {
		t.Fatal("bcrypt calculé pendant le blocage")
	}
	f.advance(time.Minute)
	if w := f.do("gabriel", testPassword); w.Code != 200 {
		t.Fatalf("fenêtre finie : %d", w.Code)
	}
}

func TestAuthAcceptedPairPassesDuringBlock(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t, 2)
	if w := f.do("gabriel", testPassword); w.Code != 200 {
		t.Fatalf("code %d", w.Code)
	}
	f.do("gabriel", "x")
	f.do("gabriel", "y")
	if w := f.do("gabriel", "z"); w.Code != 429 {
		t.Fatalf("blocage attendu : %d", w.Code)
	}
	before := f.calls.Load()
	if w := f.do("gabriel", testPassword); w.Code != 200 {
		t.Fatalf("le couple accepté doit passer pendant le blocage : %d", w.Code)
	}
	if f.calls.Load() != before {
		t.Fatal("bcrypt recalculé pour un couple déjà accepté")
	}
}

func TestAuthOneBcryptAtATime(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t, 100)
	var running, peak atomic.Int32
	f.auth.compare = func(_, _ []byte) error {
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		running.Add(-1)
		return errors.New("refusé")
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() { f.do("gabriel", "x"+strconv.Itoa(i)) })
	}
	wg.Wait()
	if peak.Load() != 1 {
		t.Fatalf("%d bcrypt en parallèle", peak.Load())
	}
}

func TestAuthQueuedFailuresRecheckBlockAfterLock(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t, 2)
	var calls atomic.Int32
	f.auth.compare = func(_, _ []byte) error {
		calls.Add(1)
		time.Sleep(50 * time.Millisecond)
		return errors.New("refusé")
	}
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Go(func() { codes[i] = f.do("gabriel", "x"+strconv.Itoa(i)).Code })
	}
	wg.Wait()
	if calls.Load() != 2 {
		t.Fatalf("%d bcrypt pour un seuil de 2", calls.Load())
	}
	var n401, n429 int
	for _, c := range codes {
		switch c {
		case 401:
			n401++
		case 429:
			n429++
		}
	}
	if n401 != 2 || n429 != 6 {
		t.Fatalf("401 : %d, 429 : %d", n401, n429)
	}
}

func TestNewAuthRefusesInvalidHash(t *testing.T) {
	t.Parallel()
	good := string(testHash(t))
	cases := map[string]string{
		"vide":           "",
		"pas du bcrypt":  "motdepasse",
		"tronqué":        good[:59],
		"trop long":      good + "a",
		"sel non base64": good[:7] + "!" + good[8:],
	}
	for name, h := range cases {
		if _, err := NewAuth(AuthConfig{User: "gabriel", Hash: []byte(h), minCost: bcrypt.MinCost}); err == nil {
			t.Errorf("%s : hash accepté", name)
		}
	}
	if _, err := NewAuth(AuthConfig{User: "gabriel", Hash: []byte(good), minCost: bcrypt.MinCost}); err != nil {
		t.Errorf("bon hash refusé : %v", err)
	}
}

// Le contrôle d'utilisabilité compare le hash au mot de passe « x » : un hash de « x » le passe
// sans erreur, et le refus doit dire pourquoi plutôt qu'afficher une erreur nulle.
func TestNewAuthRefusesHashOfProbePassword(t *testing.T) {
	t.Parallel()
	h, err := bcrypt.GenerateFromPassword([]byte("x"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewAuth(AuthConfig{User: "gabriel", Hash: h, minCost: bcrypt.MinCost})
	if err == nil {
		t.Fatal("hash de « x » accepté")
	}
	if msg := err.Error(); strings.Contains(msg, "%!") || !strings.Contains(msg, "« x »") {
		t.Errorf("message : %q, want le motif « x » sans erreur nulle", msg)
	}
}

// La configuration de production (minCost non renseigné) refuse un hash de coût inférieur à 10.
func TestNewAuthRefusesLowCostInProduction(t *testing.T) {
	t.Parallel()
	low, err := bcrypt.GenerateFromPassword([]byte(testPassword), minHashCost-1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewAuth(AuthConfig{User: "gabriel", Hash: low}); err == nil {
		t.Errorf("hash de coût %d accepté", minHashCost-1)
	}
}

func TestAuthQueuedSamePairRechecksAcceptedAfterLock(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t, 10)
	real := f.auth.compare
	var calls atomic.Int32
	f.auth.compare = func(h, p []byte) error {
		calls.Add(1)
		time.Sleep(50 * time.Millisecond)
		return real(h, p)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if w := f.do("gabriel", testPassword); w.Code != 200 {
				t.Errorf("code %d", w.Code)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("%d bcrypt pour un même couple demandé en parallèle", calls.Load())
	}
}

func TestAuthMalformedHeaderDuringBlockIs429(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t, 1)
	f.do("gabriel", "mauvais")
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer x")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 429 {
		t.Fatalf("code %d", w.Code)
	}
}

// Les en-têtes viennent de guard, au-dessus de l'authentification, y compris sur ses refus.
func TestAuthResponsesCarrySecurityHeaders(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t, 1)
	f.h = guard(f.h)
	for _, w := range []*httptest.ResponseRecorder{f.do("", ""), f.do("gabriel", "x"), f.do("gabriel", "y")} {
		if w.Header().Get("X-Frame-Options") != "DENY" || w.Header().Get("Content-Security-Policy") == "" {
			t.Fatalf("%d sans en-têtes de sécurité : %v", w.Code, w.Header())
		}
	}
}

func TestAuthRefusedPairsCountOnceWhileRecent(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t, 100)
	f.auth.compare = func(_, _ []byte) error {
		f.calls.Add(1)
		return errors.New("refusé")
	}
	for range 5 {
		f.do("gabriel", "périmé-a")
		f.do("gabriel", "périmé-b")
	}
	if f.calls.Load() != 2 {
		t.Fatalf("%d bcrypt pour deux couples faux qui alternent, 2 attendus", f.calls.Load())
	}
	f.auth.mu.Lock()
	failures := f.auth.failures
	f.auth.mu.Unlock()
	if failures != 2 {
		t.Fatalf("%d échecs comptés, 2 attendus", failures)
	}
}

func TestAuthRefusedPairsAreBounded(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t, 100)
	f.auth.compare = func(_, _ []byte) error {
		f.calls.Add(1)
		return errors.New("refusé")
	}
	for i := range refusedKept + 1 {
		f.do("gabriel", "faux-"+strconv.Itoa(i))
	}
	before := f.calls.Load()
	f.do("gabriel", "faux-0") // le plus ancien est sorti de l'ensemble
	if f.calls.Load() != before+1 {
		t.Fatal("le plus ancien couple refusé est encore retenu")
	}
	f.do("gabriel", "faux-"+strconv.Itoa(refusedKept))
	if f.calls.Load() != before+1 {
		t.Fatal("un couple récent est recalculé")
	}
}
