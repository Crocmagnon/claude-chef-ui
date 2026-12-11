package httpui

import (
	"bufio"
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
)

// AccessLog journalise une ligne par requête à sa fin, et une ligne à l'ouverture d'un flux long
// (SSE, ou connexion détournée pour un WebSocket) dont la ligne de fin n'arrive qu'à sa fermeture.
// Elle porte l'utilisateur et la voie d'authentification (session, basic, ou vide) que Protect
// y inscrit. Les interrogations de routine de la page, GET /api/sessions rendu en 200 en moins de slow
// (une toutes les 3 s par page ouverte), passent au niveau debug : elles faisaient un tiers du journal.
// Une erreur, un refus ou une réponse plus lente que slow reste au niveau info. Ni l'en-tête Authorization ni la requête de l'URL n'y figurent. Tailscale-User-Login, que
// `tailscale serve` ajoute, est indicatif : un compte local peut l'écrire lui-même.
func AccessLog(next http.Handler, slow time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		who := &authInfo{}
		r = r.WithContext(context.WithValue(r.Context(), authInfoKey{}, who))
		rec := &statusRecorder{ResponseWriter: w, r: r}
		defer func() {
			status := rec.status
			if status == 0 {
				status = http.StatusOK
			}
			if rec.hijacked {
				status = http.StatusSwitchingProtocols
			}
			d := time.Since(start)
			level := slog.LevelInfo
			if r.Method == http.MethodGet && r.URL.Path == "/api/sessions" && status == http.StatusOK && d < slow {
				level = slog.LevelDebug
			}
			slog.Log(r.Context(), level, "requête", requestAttrs(r, status, d)...)
		}()
		next.ServeHTTP(rec, r)
	})
}

// authInfo est rempli par l'authentification, en aval d'AccessLog, dans la goroutine de la requête.
type authInfo struct{ user, method string }

type authInfoKey struct{}

// noteAuth dit à AccessLog qui s'est authentifié et comment ; sans AccessLog en amont, rien.
func noteAuth(r *http.Request, user, method string) {
	if who, ok := r.Context().Value(authInfoKey{}).(*authInfo); ok {
		who.user, who.method = user, method
	}
}

func requestAttrs(r *http.Request, status int, d time.Duration) []any {
	attrs := []any{
		"methode", r.Method, "chemin", r.URL.Path, "statut", status, "duree", d.Round(time.Millisecond),
		"adresse", r.RemoteAddr, "hote", r.Host,
	}
	if u := r.Header.Get("Tailscale-User-Login"); u != "" {
		attrs = append(attrs, "tailscale", u)
	}
	who, _ := r.Context().Value(authInfoKey{}).(*authInfo)
	if who == nil {
		who = &authInfo{}
	}
	return append(attrs, "user", who.user, "auth", who.method)
}

type statusRecorder struct {
	http.ResponseWriter
	r        *http.Request
	status   int
	hijacked bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 && code >= 200 {
		s.status = code
		if strings.HasPrefix(s.Header().Get("Content-Type"), "text/event-stream") {
			slog.Info("flux ouvert", requestAttrs(s.r, code, 0)...)
		}
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.WriteHeader(http.StatusOK)
	}
	return s.ResponseWriter.Write(b)
}

// Hijack laisse passer un WebSocket (HTTP/1.1) ; en HTTP/2 le serveur répond ErrNotSupported.
func (s *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(s.ResponseWriter).Hijack()
	if err == nil {
		s.hijacked = true
		slog.Info("flux ouvert", requestAttrs(s.r, http.StatusSwitchingProtocols, 0)...)
	}
	return conn, rw, err
}

// Unwrap laisse http.ResponseController atteindre Flush et les délais du vrai écrit.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }
