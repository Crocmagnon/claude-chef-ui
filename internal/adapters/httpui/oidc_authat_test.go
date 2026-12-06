package httpui

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// loginVia joue la connexion (voie du terminal ou non) et rend le cookie de session posé.
func (o *oidcFixture) loginVia(t *testing.T, query string) *http.Cookie {
	t.Helper()
	w := o.do("/auth/login?next=%2F" + query)
	login := cookieNamed(w, "__Host-chef_login-")
	if w.Code != http.StatusFound || login == nil {
		t.Fatalf("/auth/login : %d", w.Code)
	}
	w = o.callback(o.idp.authorize(w.Header().Get("Location")), login)
	if w.Code != 200 {
		t.Fatalf("/auth/callback : %d\n%s", w.Code, w.Body.String())
	}
	return sessionCookieOf(t, w)
}

func claimsWith(authTime func(now time.Time) any, amr []string, acr string) func(*fakeAuthelia) {
	return func(f *fakeAuthelia) {
		f.claims = func(m map[string]any) {
			if authTime != nil {
				if v := authTime(f.now()); v != nil {
					m["auth_time"] = v
				}
			}
			if amr != nil {
				m["amr"] = amr
			}
			if acr != "" {
				m["acr"] = acr
			}
		}
	}
}

func ago(d time.Duration) func(time.Time) any {
	return func(now time.Time) any { return now.Add(-d).Unix() }
}

func TestAuthAtFromAuthTime(t *testing.T) {
	for _, c := range []struct {
		name     string
		tweak    func(*fakeAuthelia)
		query    string
		wantAge  time.Duration // auth_at attendu : maintenant − wantAge ; ignoré si wantZero
		wantZero bool
	}{
		{"auth_time ancien, connexion ordinaire", claimsWith(ago(5*time.Hour), []string{"pwd", "mfa"}, ""), "", 5 * time.Hour, false},
		{"auth_time frais, voie du terminal", claimsWith(ago(2*time.Second), []string{"pwd", "mfa"}, ""), "&terminal=1", 2 * time.Second, false},
		{"auth_time absent, connexion ordinaire : jamais maintenant", claimsWith(nil, []string{"mfa"}, ""), "", 0, true},
		{"auth_time absent, voie du terminal : l'heure du retour", claimsWith(nil, []string{"mfa"}, ""), "&terminal=1", 0, false},
		{"auth_time dans le futur", claimsWith(func(n time.Time) any { return n.Add(10 * time.Minute).Unix() }, []string{"mfa"}, ""), "", 0, true},
		{"dans la tolérance d'horloge, borné à maintenant", claimsWith(func(n time.Time) any { return n.Add(30 * time.Second).Unix() }, []string{"mfa"}, ""), "", 0, false},
		{"amr sans second facteur", claimsWith(ago(time.Second), []string{"pwd"}, ""), "&terminal=1", 0, true},
		{"acr sans amr : pas de preuve lisible", claimsWith(ago(time.Second), nil, "urn:x:1fa"), "", 0, true},
		{"ni amr ni acr : Authelia ne rend pas la preuve", claimsWith(ago(time.Second), nil, ""), "", time.Second, false},
		{"amr illisible (une chaîne) : pas de preuve, pas de verrou ouvert", func(f *fakeAuthelia) {
			f.claims = func(m map[string]any) { m["auth_time"] = f.now().Add(-time.Second).Unix(); m["amr"] = "mfa" }
		}, "&terminal=1", 0, true},
		{"auth_time non entier : ignoré", claimsWith(func(time.Time) any { return "hier" }, []string{"mfa"}, ""), "", 0, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := newOIDCFixture(t, c.tweak)
			cl := claimsOf(t, o.gateFixture, o.loginVia(t, c.query))
			now := o.now()
			switch {
			case c.wantZero && cl.AuthAt != 0:
				t.Fatalf("auth_at %d, 0 attendu", cl.AuthAt)
			case !c.wantZero && cl.AuthAt != now.Add(-c.wantAge).Unix():
				t.Fatalf("auth_at %d, %d attendu", cl.AuthAt, now.Add(-c.wantAge).Unix())
			}
			if cl.Method != "oidc" {
				t.Fatalf("la page doit s'ouvrir quand même : %+v", cl)
			}
		})
	}
}

func TestLoginRequestsAreNeverForwardedToAuthelia(t *testing.T) {
	o := newOIDCFixture(t)
	location := func(query string) url.Values {
		w := o.do("/auth/login?next=%2F" + query)
		u, err := url.Parse(w.Header().Get("Location"))
		if err != nil || w.Code != http.StatusFound {
			t.Fatalf("/auth/login : %d %v", w.Code, err)
		}
		return u.Query()
	}
	if q := location(""); q.Has("prompt") || q.Has("max_age") {
		t.Errorf("connexion ordinaire : %v", q)
	}
	if q := location("&terminal=1"); q.Get("prompt") != "login" || q.Has("max_age") {
		t.Errorf("voie du terminal : %v", q)
	}
	// max_age et prompt de la requête ne passent jamais ; terminal autre que « 1 » non plus.
	if q := location("&max_age=0&prompt=none"); q.Has("prompt") || q.Has("max_age") {
		t.Errorf("paramètres de la requête relayés : %v", q)
	}
	if q := location("&terminal=1&max_age=99999999&prompt=none"); q.Get("prompt") != "login" || q.Has("max_age") {
		t.Errorf("voie du terminal avec paramètres de la requête : %v", q)
	}
	if q := location("&terminal=yes"); q.Has("prompt") {
		t.Errorf("terminal=yes : %v", q)
	}
}

func TestAuthAtLogsWhy(t *testing.T) {
	o := newOIDCFixture(t, claimsWith(ago(time.Second), []string{"pwd"}, ""))
	o.loginVia(t, "&terminal=1")
	if !strings.Contains(o.logs.String(), "auth_at non posé") || !strings.Contains(o.logs.String(), "pas de second facteur") {
		t.Errorf("journal sans la raison :\n%s", o.logs.String())
	}
}
