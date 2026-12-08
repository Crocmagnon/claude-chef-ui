package httpui

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

func newTestGate(t *testing.T) *Gate {
	t.Helper()
	a, err := NewAuth(AuthConfig{User: "gabriel", Hash: testHash(t), minCost: bcrypt.MinCost})
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewGate(GateConfig{Basic: a})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// secureServer sert la pile complète (journal, origine, authentification, page) en TLS ; build
// reçoit l'authentification à poser entre l'origine et les routes.
func secureServer(t *testing.T, build func(protect func(http.Handler) http.Handler) http.Handler, http2 bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(AccessLog(build(newTestGate(t).Protect)))
	srv.EnableHTTP2 = http2
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func fullHandler(t *testing.T) func(func(http.Handler) http.Handler) http.Handler {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return func(protect func(http.Handler) http.Handler) http.Handler {
		return New(ctx, Deps{
			Lister:      &fakeLister{},
			Transcripts: &fakeTranscripts{events: []sessions.Event{}, block: true},
			Backlog:     10,
			Protect:     protect,
		})
	}
}

func secureGet(t *testing.T, srv *httptest.Server, path string, auth bool, mod func(*http.Request)) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if auth {
		req.SetBasicAuth("gabriel", testPassword)
	}
	if mod != nil {
		mod(req)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestSecureServesPageOnlyWithPasswordOverHTTP2(t *testing.T) {
	t.Parallel()
	srv := secureServer(t, fullHandler(t), true)
	resp := secureGet(t, srv, "/", false, nil)
	if resp.StatusCode != http.StatusUnauthorized || resp.ProtoMajor != 2 {
		t.Fatalf("sans mot de passe : %d en HTTP/%d", resp.StatusCode, resp.ProtoMajor)
	}
	resp = secureGet(t, srv, "/", true, nil)
	if resp.StatusCode != http.StatusOK || resp.ProtoMajor != 2 {
		t.Fatalf("avec mot de passe : %d en HTTP/%d", resp.StatusCode, resp.ProtoMajor)
	}
	if resp.Header.Get("Content-Security-Policy") == "" || resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("en-têtes de sécurité absents : %v", resp.Header)
	}
}

func TestSecureTailscaleHostAndOrigin(t *testing.T) {
	t.Parallel()
	srv := secureServer(t, fullHandler(t), true)
	const host = "desktop-gab.taila7a600.ts.net"
	resp := secureGet(t, srv, "/api/sessions", true, func(r *http.Request) {
		r.Host = host
		r.Header.Set("Origin", "https://"+host)
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("hôte ts.net et même origine : %d", resp.StatusCode)
	}
	resp = secureGet(t, srv, "/api/sessions", false, func(r *http.Request) {
		r.Host = host
		r.Header.Set("Origin", "https://autre.example")
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("autre origine : %d, 403 attendu", resp.StatusCode)
	}
	resp = secureGet(t, srv, "/api/sessions", false, func(r *http.Request) { r.Host = host })
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("hôte ts.net sans mot de passe : %d", resp.StatusCode)
	}
}

func TestSecureSSEThroughAuth(t *testing.T) {
	t.Parallel()
	srv := secureServer(t, fullHandler(t), true)
	path := "/api/sessions/" + validID + "/transcript"
	if resp := secureGet(t, srv, path, false, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("flux sans mot de passe : %d", resp.StatusCode)
	}
	resp := secureGet(t, srv, path, true, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("flux : %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if err != nil || line != ": ouvert\n" {
		t.Fatalf("première ligne du flux %q, %v", line, err)
	}
}

// Un WebSocket passe par un Hijack en HTTP/1.1 : le journal et l'authentification ne doivent
// ni le bloquer ni le laisser passer sans mot de passe.
func TestSecureHijackThroughAuthAndLog(t *testing.T) {
	logs := captureLogs(t)
	upgrade := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("Hijack : %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\nbonjour")
		_ = rw.Flush()
	})
	srv := secureServer(t, func(protect func(http.Handler) http.Handler) http.Handler { return guard(protect(upgrade)) }, false)
	dial := func(authLine string) string {
		conn, err := tls.Dial("tcp", srv.Listener.Addr().String(), &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"http/1.1"}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		req := "GET /ws HTTP/1.1\r\nHost: localhost\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" + authLine + "\r\n"
		if _, err := conn.Write([]byte(req)); err != nil {
			t.Fatal(err)
		}
		br := bufio.NewReader(conn)
		status, _ := br.ReadString('\n')
		return status
	}
	if got := dial(""); !strings.Contains(got, "401") {
		t.Fatalf("sans mot de passe : %q", got)
	}
	// gabriel:bon-mot-de-passe
	if got := dial("Authorization: Basic Z2FicmllbDpib24tbW90LWRlLXBhc3Nl\r\n"); !strings.Contains(got, "101") {
		t.Fatalf("avec mot de passe : %q", got)
	}
	// La ligne de fin s'écrit quand le gestionnaire rend la main, après que le client a lu le 101.
	eventually(t, "lignes du détournement au journal", func() bool {
		out := logs.String()
		return strings.Contains(out, `msg="flux ouvert" methode=GET chemin=/ws statut=101`) &&
			strings.Contains(out, "msg=requête methode=GET chemin=/ws statut=101")
	})
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func captureLogs(t *testing.T) *lockedBuffer {
	t.Helper()
	buf := &lockedBuffer{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return buf
}

func TestAccessLogLinesNeverCarryCredentials(t *testing.T) {
	logs := captureLogs(t)
	srv := secureServer(t, fullHandler(t), true)
	// AccessLog écrit sa ligne quand le gestionnaire rend la main, après que le client a reçu les
	// en-têtes : en HTTP/2, seule la fin du corps garantit qu'elle est écrite.
	for _, resp := range []*http.Response{
		secureGet(t, srv, "/?secret=1", true, func(r *http.Request) { r.Header.Set("Tailscale-User-Login", "gabriel@example.com") }),
		secureGet(t, srv, "/", false, nil),
	} {
		if _, err := io.Copy(io.Discard, resp.Body); err != nil {
			t.Fatal(err)
		}
	}
	resp := secureGet(t, srv, "/api/sessions/"+validID+"/transcript", true, nil)
	_, _ = bufio.NewReader(resp.Body).ReadString('\n')

	// La ligne de fin d'un flux n'arrive qu'à sa fermeture : on ne l'attend pas ici.
	out := logs.String()
	for _, want := range []string{`methode=GET`, `chemin=/`, `statut=200`, `statut=401`, `tailscale=gabriel@example.com`, `flux ouvert`, `duree=`, `adresse=`, `hote=`} {
		if !strings.Contains(out, want) {
			t.Errorf("journal sans %q :\n%s", want, out)
		}
	}
	for _, bad := range []string{testPassword, "Authorization", "Basic ", "secret=1"} {
		if strings.Contains(out, bad) {
			t.Errorf("journal contient %q :\n%s", bad, out)
		}
	}
}

func TestAuthFailuresAreLogged(t *testing.T) {
	logs := captureLogs(t)
	f := newAuthFixture(t, 1)
	f.do("gabriel", "mauvais")
	f.do("gabriel", "mauvais")
	f.do("gabriel", "mauvais")
	out := logs.String()
	if !strings.Contains(out, "authentification refusée") || strings.Count(out, "trop d'échecs") != 1 {
		t.Fatalf("journal :\n%s", out)
	}
	if strings.Contains(out, "mauvais") {
		t.Fatalf("le mot de passe essayé est journalisé :\n%s", out)
	}
}
