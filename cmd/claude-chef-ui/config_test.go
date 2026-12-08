package main

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/httpui"
)

func TestResolveListen(t *testing.T) {
	t.Parallel()
	cases := []struct {
		listens []string
		socket  string
		want    []string
		wantErr bool
	}{
		{nil, "", []string{"127.0.0.1:8743"}, false},
		{[]string{"10.0.0.5:9000"}, "", []string{"10.0.0.5:9000"}, false},
		{[]string{"10.0.0.5:21761", "127.0.0.1:21761"}, "", []string{"10.0.0.5:21761", "127.0.0.1:21761"}, false},
		{[]string{":8743"}, "", []string{":8743"}, false},
		{[]string{"[::1]:8743"}, "", []string{"[::1]:8743"}, false},
		{nil, "/run/ui.sock", nil, false},
		{[]string{"127.0.0.1:8743"}, "/run/ui.sock", nil, true},
		{[]string{"127.0.0.1:8743", "127.0.0.1:8743"}, "", nil, true},
		{[]string{"127.0.0.1"}, "", nil, true},
		{[]string{"127.0.0.1:abc"}, "", nil, true},
		{[]string{"127.0.0.1:0"}, "", nil, true},
		{[]string{"127.0.0.1:70000"}, "", nil, true},
	}
	for _, c := range cases {
		got, err := resolveListen(c.listens, c.socket)
		if (err != nil) != c.wantErr || !slices.Equal(got, c.want) {
			t.Errorf("(%q, %q) : %q, %v", c.listens, c.socket, got, err)
		}
	}
}

func TestParseOIDC(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                          string
		issuer, clientID, users, sock string
		wantErr                       string
		wantUsers                     []string
	}{
		{name: "désactivé"},
		{name: "complet", issuer: "https://auth.example", clientID: "c", users: "gaugendre", wantUsers: []string{"gaugendre"}},
		{name: "plusieurs utilisateurs", issuer: "https://auth.example", clientID: "c", users: " a, b ,,", wantUsers: []string{"a", "b"}},
		{name: "issuer en http", issuer: "http://auth.example", clientID: "c", users: "a", wantErr: "https://"},
		{name: "issuer sans schéma", issuer: "auth.example", clientID: "c", users: "a", wantErr: "https://"},
		{name: "issuer sans hôte", issuer: "https://", clientID: "c", users: "a", wantErr: "https://"},
		{name: "sans client", issuer: "https://auth.example", users: "a", wantErr: "-oidc-client-id"},
		{name: "sans utilisateurs", issuer: "https://auth.example", clientID: "c", users: " , ", wantErr: "-oidc-users"},
		{name: "avec socket", issuer: "https://auth.example", clientID: "c", users: "a", sock: "/run/ui.sock", wantErr: "-socket"},
		{name: "client sans issuer", clientID: "c", wantErr: "-oidc-issuer"},
		{name: "utilisateurs sans issuer", users: "a", wantErr: "-oidc-issuer"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseOIDC(c.issuer, c.clientID, c.users, c.sock)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("erreur %v, %q attendu", err, c.wantErr)
				}
				return
			}
			if err != nil || got.issuer != c.issuer || !slices.Equal(got.users, c.wantUsers) {
				t.Fatalf("%+v, %v", got, err)
			}
		})
	}
}

func TestServeListenersAnswersOnEveryAddress(t *testing.T) {
	t.Parallel()
	certs, err := httpui.NewCertStore(filepath.Join(t.TempDir(), "tls"), []string{"localhost", "127.0.0.1", "127.0.0.2"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	lns, err := listenAll([]string{"127.0.0.1:0", "127.0.0.2:0"})
	if err != nil {
		t.Skipf("127.0.0.2 indisponible : %v", err)
	}
	srv := &http.Server{
		Handler:   http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok " + r.Host)) }),
		TLSConfig: &tls.Config{GetCertificate: certs.GetCertificate, MinVersion: tls.VersionTLS12},
	}
	served := serveListeners(srv, lns)
	t.Cleanup(func() { _ = srv.Close() })
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	for _, ln := range lns {
		resp, err := client.Get("https://" + ln.Addr().String() + "/")
		if err != nil {
			t.Fatalf("%s : %v", ln.Addr(), err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s : %d", ln.Addr(), resp.StatusCode)
		}
	}
	_ = srv.Close()
	for range lns {
		if err := <-served; !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("arrêt : %v", err)
		}
	}
}

func TestListenAllClosesOpenedListenersOnFailure(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	free := probe.Addr().String()
	_ = probe.Close()
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taken.Close() }()

	if lns, err := listenAll([]string{free, taken.Addr().String()}); err == nil {
		for _, ln := range lns {
			_ = ln.Close()
		}
		t.Fatal("adresse déjà prise acceptée")
	}
	again, err := net.Listen("tcp", free)
	if err != nil {
		t.Fatalf("la première écoute n'a pas été refermée : %v", err)
	}
	_ = again.Close()
}

func TestHashFromEnv(t *testing.T) {
	t.Parallel()
	env := func(v string) func(string) string {
		return func(k string) string {
			if k != "CLAUDE_CHEF_UI_HASH" {
				t.Errorf("variable %q lue", k)
			}
			return v
		}
	}
	if _, err := hashFromEnv(env("")); err == nil || !strings.Contains(err.Error(), "CLAUDE_CHEF_UI_HASH") {
		t.Fatalf("hash absent accepté ou erreur sans le nom de la variable : %v", err)
	}
	if _, err := hashFromEnv(env(" \n")); err == nil {
		t.Fatal("hash blanc accepté")
	}
	got, err := hashFromEnv(env("$2a$14$abc\n"))
	if err != nil || string(got) != "$2a$14$abc" {
		t.Fatalf("%q, %v", got, err)
	}
}

func TestTLSDir(t *testing.T) {
	t.Parallel()
	none := func(string) string { return "" }
	if got := tlsDir("/home/g", none); got != "/home/g/.local/state/claude-chef-ui/tls" {
		t.Errorf("sans XDG_STATE_HOME : %q", got)
	}
	xdg := func(string) string { return "/state" }
	if got := tlsDir("/home/g", xdg); got != "/state/claude-chef-ui/tls" {
		t.Errorf("avec XDG_STATE_HOME : %q", got)
	}
}

func TestCheckTerminal(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		on     bool
		socket string
		oidc   bool
		age    time.Duration
		max    int
		want   string
	}{
		{"désactivé par défaut", false, "", false, 12 * time.Hour, 4, ""},
		{"activé", true, "", true, 12 * time.Hour, 4, ""},
		{"refusé avec -socket", true, "/run/x.sock", true, 12 * time.Hour, 4, "-socket"},
		{"refusé sans OIDC", true, "", false, time.Hour, 4, "-oidc-issuer"},
		{"âge nul", true, "", true, 0, 4, "-terminal-auth-max-age"},
		{"âge négatif", true, "", true, -time.Hour, 4, "-terminal-auth-max-age"},
		{"aucun terminal permis", true, "", true, time.Hour, 0, "-terminal-max"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			err := checkTerminal(c.on, c.socket, c.oidc, c.age, c.max)
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("erreur %v, %q attendu", err, c.want)
			}
		})
	}
}
