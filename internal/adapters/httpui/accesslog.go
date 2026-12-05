package httpui

import (
	"bufio"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
)

// AccessLog journalise une ligne par requête à sa fin, et une ligne à l'ouverture d'un flux long
// (SSE, ou connexion détournée pour un WebSocket) dont la ligne de fin n'arrive qu'à sa fermeture.
// Ni l'en-tête Authorization ni la requête de l'URL n'y figurent. Tailscale-User-Login, que
// `tailscale serve` ajoute, est indicatif : un compte local peut l'écrire lui-même.
func AccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, r: r}
		defer func() {
			status := rec.status
			if status == 0 {
				status = http.StatusOK
			}
			if rec.hijacked {
				status = http.StatusSwitchingProtocols
			}
			slog.Info("requête", requestAttrs(r, status, time.Since(start))...)
		}()
		next.ServeHTTP(rec, r)
	})
}

func requestAttrs(r *http.Request, status int, d time.Duration) []any {
	attrs := []any{
		"methode", r.Method, "chemin", r.URL.Path, "statut", status, "duree", d.Round(time.Millisecond),
		"adresse", r.RemoteAddr, "hote", r.Host,
	}
	if u := r.Header.Get("Tailscale-User-Login"); u != "" {
		attrs = append(attrs, "tailscale", u)
	}
	return attrs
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
