package httpui

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// authMaxAge rend l'âge maximal de la connexion Authelia pour une action sensible : celui qui est
// posé (-terminal-auth-max-age, même sans -terminal), sinon celui du terminal, sinon le défaut.
func authMaxAge(set time.Duration, t *TerminalConfig) time.Duration {
	switch {
	case set > 0:
		return set
	case t == nil:
		return DefaultTerminalAuthMaxAge
	}
	return t.withDefaults().AuthMaxAge
}

// freshAuth dit si l'authentification de la requête suffit pour une action sensible : basic (que
// la barrière ne pose que pour une requête locale) ou oidc connectée depuis moins de maxAge. Elle
// rend aussi l'âge de la connexion oidc (0 sans auth_at).
func freshAuth(ctx context.Context, maxAge time.Duration) (termAuth, time.Duration, bool) {
	auth, ok := ctx.Value(termAuthKey{}).(termAuth)
	if !ok {
		return termAuth{}, 0, false
	}
	if auth.method != "oidc" {
		return auth, 0, auth.method == "basic"
	}
	if auth.authAt == 0 {
		return auth, 0, false
	}
	age := auth.now().Sub(time.Unix(auth.authAt, 0))
	return auth, age, age <= maxAge
}

// requireFreshAuth répond 403 `reauth` quand freshAuth refuse, et journalise comme le terminal.
func (s *server) requireFreshAuth(w http.ResponseWriter, r *http.Request) (termAuth, bool) {
	auth, age, ok := freshAuth(r.Context(), s.authMaxAge)
	if ok {
		return auth, true
	}
	if _, has := r.Context().Value(termAuthKey{}).(termAuth); !has {
		// Sans OIDC, la barrière ne date que la basic locale : se reconnecter n'y changerait rien.
		slog.Info("écriture refusée : sans connexion datable, réservée à la machine locale", "adresse", clientAddr(r))
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "lancement réservé à la machine locale (sans connexion Authelia)"})
		return auth, false
	}
	slog.Info("écriture refusée : reconnexion Authelia requise", "user", auth.user, "age_auth", age.Round(time.Second), "adresse", clientAddr(r))
	writeJSON(w, http.StatusForbidden, map[string]any{"error": "reconnexion Authelia requise", "reauth": true})
	return auth, false
}
