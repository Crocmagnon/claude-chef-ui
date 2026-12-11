package httpui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAccessLogSkipsRoutineSessionPolls(t *testing.T) {
	for _, c := range []struct {
		name, method, path string
		status             int
		took               time.Duration
		logged             bool
	}{
		{"GET /api/sessions 200 rapide : coupé", "GET", "/api/sessions", 200, 0, false},
		{"GET /api/sessions 200 lent : gardé", "GET", "/api/sessions", 200, 300 * time.Millisecond, true},
		{"GET /api/sessions 500 : gardé", "GET", "/api/sessions", 500, 0, true},
		{"GET /api/sessions 401 : gardé", "GET", "/api/sessions", 401, 0, true},
		{"autre chemin 200 rapide : gardé", "GET", "/api/usage", 200, 0, true},
		{"autre méthode : gardé", "POST", "/api/sessions", 200, 0, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			logs := captureLogs(t)
			// Le journal capturé est en niveau debug : seule la règle de coupe peut l'empêcher d'écrire,
			// donc la coupe doit passer par le niveau, pas par l'absence d'appel.
			h := AccessLog(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				time.Sleep(c.took)
				w.WriteHeader(c.status)
			}), 150*time.Millisecond)
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(c.method, c.path, nil))
			got := strings.Contains(logs.String(), "level=INFO msg=requête")
			if got != c.logged {
				t.Fatalf("journalisée = %v, attendu %v :\n%s", got, c.logged, logs.String())
			}
		})
	}
}
