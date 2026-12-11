package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/httpui"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestResolveListen(t *testing.T) {
	t.Parallel()
	cases := []struct {
		listens []string
		want    []string
		wantErr bool
	}{
		{nil, []string{"127.0.0.1:8743"}, false},
		{[]string{"10.0.0.5:9000"}, []string{"10.0.0.5:9000"}, false},
		{[]string{"10.0.0.5:21761", "127.0.0.1:21761"}, []string{"10.0.0.5:21761", "127.0.0.1:21761"}, false},
		{[]string{":8743"}, []string{":8743"}, false},
		{[]string{"[::1]:8743"}, []string{"[::1]:8743"}, false},
		{[]string{"127.0.0.1:8743", "127.0.0.1:8743"}, nil, true},
		{[]string{"127.0.0.1"}, nil, true},
		{[]string{"127.0.0.1:abc"}, nil, true},
		{[]string{"127.0.0.1:0"}, nil, true},
		{[]string{"127.0.0.1:70000"}, nil, true},
	}
	for _, c := range cases {
		got, err := resolveListen(c.listens)
		if (err != nil) != c.wantErr || !slices.Equal(got, c.want) {
			t.Errorf("%q : %q, %v", c.listens, got, err)
		}
	}
}

func TestParseOIDC(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                    string
		issuer, clientID, users string
		wantErr                 string
		wantUsers               []string
	}{
		{name: "désactivé"},
		{name: "complet", issuer: "https://auth.example", clientID: "c", users: "gaugendre", wantUsers: []string{"gaugendre"}},
		{name: "plusieurs utilisateurs", issuer: "https://auth.example", clientID: "c", users: " a, b ,,", wantUsers: []string{"a", "b"}},
		{name: "issuer en http", issuer: "http://auth.example", clientID: "c", users: "a", wantErr: "https://"},
		{name: "issuer sans schéma", issuer: "auth.example", clientID: "c", users: "a", wantErr: "https://"},
		{name: "issuer sans hôte", issuer: "https://", clientID: "c", users: "a", wantErr: "https://"},
		{name: "sans client", issuer: "https://auth.example", users: "a", wantErr: "-oidc-client-id"},
		{name: "sans utilisateurs", issuer: "https://auth.example", clientID: "c", users: " , ", wantErr: "-oidc-users"},
		{name: "client sans issuer", clientID: "c", wantErr: "-oidc-issuer"},
		{name: "utilisateurs sans issuer", users: "a", wantErr: "-oidc-issuer"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseOIDC(c.issuer, c.clientID, c.users)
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
		name string
		on   bool
		oidc bool
		age  time.Duration
		max  int
		want string
	}{
		{"désactivé par défaut", false, false, 12 * time.Hour, 4, ""},
		{"activé", true, true, 12 * time.Hour, 4, ""},
		{"refusé sans OIDC", true, false, time.Hour, 4, "-oidc-issuer"},
		{"âge nul", true, true, 0, 4, "-terminal-auth-max-age"},
		{"âge négatif", true, true, -time.Hour, 4, "-terminal-auth-max-age"},
		{"aucun terminal permis", true, true, time.Hour, 0, "-terminal-max"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			err := checkTerminal(c.on, c.oidc, c.age, c.max)
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("erreur %v, %q attendu", err, c.want)
			}
		})
	}
}

func TestParseConfigDefaults(t *testing.T) {
	t.Parallel()
	env := func(k string) string { return map[string]string{hashEnv: "$2a$10$abc"}[k] }
	cfg, err := parseConfig("claude-chef-ui", nil, env, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := config{
		addrs: []string{defaultListen}, maxFailures: 10, terminalAuthMaxAge: httpui.DefaultTerminalAuthMaxAge,
		terminalMax: 4, blockersDelay: board.BlockerDelay, slowRequest: time.Second, hash: []byte("$2a$10$abc"), handoverDue: board.DefaultHandoverDue(),
		handover: handoverOptions{env: defaultHandoverEnv, name: "chef", agent: "chef", scope: true},
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("config %+v\nattendu  %+v", cfg, want)
	}
}

func TestParseConfigReadsEveryFlag(t *testing.T) {
	t.Parallel()
	env := func(k string) string { return map[string]string{hashEnv: "h"}[k] }
	cfg, err := parseConfig("claude-chef-ui", []string{
		"-listen", "127.0.0.1:1", "-listen", "[::1]:2", "-tls-name", "x.lan", "-oidc-issuer", "https://auth.lan",
		"-oidc-client-id", "ui", "-oidc-users", "g, h", "-max-auth-failures", "3", "-db", "/b.db", "-terminal",
		"-terminal-auth-max-age", "1h", "-terminal-max", "2", "-chef-dir", "/board", "-handover-env", "PATH",
		"-chef-name", "c", "-chef-agent", "a", "-handover-scope=false", "-blockers-delay", "5s", "-slow-request", "250ms",
	}, env, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := config{
		addrs: []string{"127.0.0.1:1", "[::1]:2"}, tlsNames: []string{"x.lan"},
		oidc: oidcOptions{issuer: "https://auth.lan", clientID: "ui", users: []string{"g", "h"}}, maxFailures: 3,
		db: "/b.db", terminal: true, terminalAuthMaxAge: time.Hour, terminalMax: 2, blockersDelay: 5 * time.Second, slowRequest: 250 * time.Millisecond,
		handover: handoverOptions{dir: "/board", env: "PATH", name: "c", agent: "a"}, hash: []byte("h"), handoverDue: board.DefaultHandoverDue(),
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("config %+v\nattendu  %+v", cfg, want)
	}
}

func TestParseConfigRefuses(t *testing.T) {
	t.Parallel()
	withHash := func(k string) string { return map[string]string{hashEnv: "h"}[k] }
	for _, c := range []struct {
		args []string
		env  func(string) string
		want string
	}{
		{[]string{"-terminal"}, withHash, "-terminal exige -oidc-issuer"},
		{[]string{"-listen", "x"}, withHash, `-listen "x"`},
		{[]string{"-oidc-users", "g"}, withHash, "exigent -oidc-issuer"},
		{[]string{"-max-auth-failures", "0"}, withHash, "-max-auth-failures doit valoir au moins 1"},
		{[]string{"-slow-request", "0s"}, withHash, "-slow-request doit être une durée positive"},
		{[]string{"-blockers-delay", "0s"}, withHash, "-blockers-delay doit être une durée positive"},
		{nil, func(string) string { return "" }, hashEnv + " est vide"},
		{nil, func(k string) string {
			return map[string]string{hashEnv: "h", "CHEF_BOARD_HANDOVER_CONTEXT_CEILING": "100"}[k]
		}, "plafond de contexte"},
	} {
		if _, err := parseConfig("claude-chef-ui", c.args, c.env, io.Discard); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v : erreur %v, attendu %q", c.args, err, c.want)
		}
	}
}

func TestParseConfigFlagErrors(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	if _, err := parseConfig("claude-chef-ui", []string{"-socket", "x"}, nil, &out); !errors.Is(err, errUsage) {
		t.Errorf("option inconnue : %v", err)
	}
	if !strings.Contains(out.String(), "flag provided but not defined: -socket") || !strings.Contains(out.String(), "Usage of claude-chef-ui") {
		t.Errorf("sortie : %q", out.String())
	}
	if _, err := parseConfig("claude-chef-ui", []string{"-h"}, nil, io.Discard); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("-h : %v", err)
	}
}

func TestStateHome(t *testing.T) {
	t.Parallel()
	for xdg, want := range map[string]string{"": "/home/g/.local/state", "/state": "/state", "relatif": "/home/g/.local/state"} {
		getenv := func(k string) string {
			if k != "XDG_STATE_HOME" {
				t.Errorf("variable %q lue", k)
			}
			return xdg
		}
		if got := stateHome("/home/g", getenv); got != want {
			t.Errorf("XDG_STATE_HOME=%q : %q, attendu %q", xdg, got, want)
		}
	}
	if got := usagePath("/home/g", func(string) string { return "/state" }); got != "/state/claude-usage/rate-limits.json" {
		t.Errorf("usagePath : %q", got)
	}
}

// TestServeShutsDownWhenAListenerFails : l'échec d'une écoute passe par l'arrêt normal. Les autres
// écoutes ferment, le contexte des requêtes et des terminaux est annulé, et les terminaux sont
// attendus avant de rendre l'erreur.
func TestServeShutsDownWhenAListenerFails(t *testing.T) {
	t.Parallel()
	certs, err := httpui.NewCertStore(filepath.Join(t.TempDir(), "tls"), []string{"127.0.0.1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	lns, err := listenAll([]string{"127.0.0.1:0", "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	_ = lns[0].Close() // son Serve échoue tout de suite
	srv := &http.Server{
		Handler:   http.NotFoundHandler(),
		TLSConfig: &tls.Config{GetCertificate: certs.GetCertificate, MinVersion: tls.VersionTLS12},
	}
	t.Cleanup(func() { _ = srv.Close() })
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var terminals sync.WaitGroup
	terminalClosed := make(chan struct{})
	terminals.Go(func() {
		<-ctx.Done()
		close(terminalClosed)
	})
	done := make(chan error, 1)
	go func() { done <- serve(ctx, stop, srv, lns, &terminals) }()
	select {
	case err = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("serve ne rend pas la main")
	}
	if err == nil {
		t.Fatal("l'échec de l'écoute n'est pas rendu")
	}
	select {
	case <-terminalClosed:
	default:
		t.Error("serve a rendu la main avant la fermeture des terminaux")
	}
	// Pas de Dial : le port libéré peut déjà servir à une autre écoute, d'un autre test.
	if err := lns[1].(*net.TCPListener).SetDeadline(time.Now()); !errors.Is(err, net.ErrClosed) {
		t.Errorf("l'autre écoute n'est pas fermée : %v", err)
	}
}
