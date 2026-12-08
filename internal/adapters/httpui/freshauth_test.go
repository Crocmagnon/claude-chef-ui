package httpui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func authCtx(a termAuth) context.Context { return withTermAuth(context.Background(), a) }

func oidcAuth(now time.Time, age time.Duration) termAuth {
	return termAuth{method: "oidc", user: "u", authAt: now.Add(-age).Unix(), now: func() time.Time { return now }}
}

func TestFreshAuthBasicLocal(t *testing.T) {
	t.Parallel()
	a := termAuth{method: "basic", user: "u", now: time.Now}
	if _, _, ok := freshAuth(authCtx(a), 12*time.Hour); !ok {
		t.Fatal("basic local refusé")
	}
}

func TestFreshAuthOIDCYoung(t *testing.T) {
	t.Parallel()
	now := time.Now().Truncate(time.Second)
	if _, _, ok := freshAuth(authCtx(oidcAuth(now, 11*time.Hour)), 12*time.Hour); !ok {
		t.Fatal("oidc de 11 h refusé")
	}
}

func TestFreshAuthOIDCOld(t *testing.T) {
	t.Parallel()
	now := time.Now().Truncate(time.Second)
	_, age, ok := freshAuth(authCtx(oidcAuth(now, 13*time.Hour)), 12*time.Hour)
	if ok || age != 13*time.Hour {
		t.Fatalf("ok=%v age=%v, attendu refus à 13 h", ok, age)
	}
}

func TestFreshAuthOIDCNoAuthAt(t *testing.T) {
	t.Parallel()
	a := termAuth{method: "oidc", user: "u", now: time.Now}
	if _, age, ok := freshAuth(authCtx(a), 12*time.Hour); ok || age != 0 {
		t.Fatalf("oidc sans auth_at : ok=%v age=%v, refus à l'âge 0 attendu", ok, age)
	}
}

func TestFreshAuthMissing(t *testing.T) {
	t.Parallel()
	if _, _, ok := freshAuth(context.Background(), 12*time.Hour); ok {
		t.Fatal("contexte sans auth accepté")
	}
}

func TestFreshAuthMaxAgeWithoutTerminal(t *testing.T) {
	t.Parallel()
	if got := authMaxAge(0, nil); got != 12*time.Hour {
		t.Fatalf("sans -terminal : %v", got)
	}
	if got := authMaxAge(0, &TerminalConfig{AuthMaxAge: time.Hour}); got != time.Hour {
		t.Fatalf("avec -terminal : %v", got)
	}
	if got := authMaxAge(2*time.Hour, nil); got != 2*time.Hour {
		t.Fatalf("-terminal-auth-max-age sans -terminal : %v", got)
	}
}

func TestRequireFreshAuthRefuses(t *testing.T) {
	t.Parallel()
	now := time.Now().Truncate(time.Second)
	s := &server{authMaxAge: 12 * time.Hour}
	r := httptest.NewRequest(http.MethodPost, "/x", nil).WithContext(authCtx(oidcAuth(now, 13*time.Hour)))
	w := httptest.NewRecorder()
	if _, ok := s.requireFreshAuth(w, r); ok {
		t.Fatal("accepté")
	}
	body := w.Body.String()
	if w.Code != http.StatusForbidden || !strings.Contains(body, `"reauth":true`) || !strings.Contains(body, "reconnexion Authelia requise") {
		t.Fatalf("%d %s", w.Code, body)
	}
}
