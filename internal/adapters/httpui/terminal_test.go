package httpui

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/ptyterm"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/terminal"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/usage"
)

const (
	termSessionID = "11111111-1111-4111-8111-111111111111"
	termShortID   = "11111111"
)

// fakeAttach : un faux `claude` qui écrit ses arguments, sa taille et son pid, rend chaque ligne
// reçue et écrit la taille à chaque SIGWINCH.
const fakeAttach = `#!/bin/bash
echo "args:$*"
echo "pid:$$"
trap 'echo "winch:$(stty size)"' WINCH
echo "size:$(stty size)"
while true; do
  if read -r -t 0.2 line; then echo "got:$line"; fi
done
`

// listerFn : liste de sessions qui change pendant l'essai.
type listerFn func(call int) []sessions.Session

type changingLister struct {
	fn    listerFn
	calls atomic.Int32
}

func (l *changingLister) List(context.Context) ([]sessions.Session, error) {
	return l.fn(int(l.calls.Add(1))), nil
}

func liveSession() sessions.Session {
	return sessions.Session{ID: termSessionID, ShortID: termShortID, Name: "essai", Kind: "background", Status: "idle"}
}

type termFixture struct {
	*oidcFixture
	srv     *httptest.Server
	client  *http.Client
	lister  *changingLister
	key     string
	claude  string
	config  TerminalConfig
	spawner *recordingSpawner
}

// recordingSpawner compte les processus lancés et ceux encore ouverts, par fixture : le journal
// global, lui, reçoit aussi les fermetures tardives des tests précédents.
type recordingSpawner struct {
	inner   *ptyterm.Spawner
	mu      sync.Mutex
	n, live int
}

func (r *recordingSpawner) Start(id sessions.ShortID, size terminal.Size) (terminal.Process, error) {
	r.mu.Lock()
	r.n++
	r.mu.Unlock()
	p, err := r.inner.Start(id, size)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.live++
	r.mu.Unlock()
	return &recordedProcess{Process: p, r: r}, nil
}

// open : processus lancés et pas encore fermés.
func (r *recordingSpawner) open() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.live
}

type recordedProcess struct {
	terminal.Process
	r    *recordingSpawner
	once sync.Once
}

func (p *recordedProcess) Close() error {
	err := p.Process.Close()
	p.once.Do(func() {
		p.r.mu.Lock()
		p.r.live--
		p.r.mu.Unlock()
	})
	return err
}

func (r *recordingSpawner) started() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.n
}

func newTermFixture(t *testing.T, cfg TerminalConfig, tweak ...func(*fakeAuthelia)) *termFixture {
	t.Helper()
	script := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(script, []byte(fakeAttach), 0o755); err != nil {
		t.Fatal(err)
	}
	if len(tweak) == 0 {
		tweak = []func(*fakeAuthelia){claimsWith(ago(time.Second), []string{"pwd", "mfa"}, "")}
	}
	o := newOIDCFixture(t, tweak...)
	f := &termFixture{oidcFixture: o, claude: script}
	f.lister = &changingLister{fn: func(int) []sessions.Session { return []sessions.Session{liveSession()} }}
	f.spawner = &recordingSpawner{inner: ptyterm.New(script, t.TempDir())}
	cfg.Spawner = f.spawner
	f.config = cfg
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h := New(ctx, Deps{
		Lister: f.lister, Transcripts: &fakeTranscripts{}, Usage: &fakeUsage{err: usage.ErrNoUsage},
		Protect: o.gate.Protect, Terminal: &cfg,
	})
	f.srv = httptest.NewTLSServer(AccessLog(h))
	t.Cleanup(f.srv.Close)
	jar, _ := cookiejar.New(nil)
	tr := f.srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // serveur d'essai local
	f.client = &http.Client{Jar: jar, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return f
}

// login ouvre une session OIDC par le serveur d'essai réel et garde la clé de page.
func (f *termFixture) login(t *testing.T, query string) {
	t.Helper()
	resp, err := f.client.Get(f.srv.URL + "/auth/login?next=%2F" + query)
	if err != nil || resp.StatusCode != http.StatusFound {
		t.Fatalf("/auth/login : %v %v", resp, err)
	}
	_ = resp.Body.Close()
	back := f.idp.authorize(resp.Header.Get("Location"))
	resp, err = f.client.Get(f.srv.URL + "/auth/callback?" + back.Encode())
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("/auth/callback : %v %v", resp, err)
	}
	buf := make([]byte, 8192)
	n, _ := resp.Body.Read(buf)
	_ = resp.Body.Close()
	f.key = returnPage(t, string(buf[:n])).Key
}

func (f *termFixture) wsURL(id string, query string) string {
	u := "wss" + strings.TrimPrefix(f.srv.URL, "https") + "/api/sessions/" + id + "/terminal?k=" + url.QueryEscape(f.key)
	return u + query
}

func (f *termFixture) dial(t *testing.T, query string, opts ...func(*websocket.DialOptions)) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	d := &websocket.DialOptions{HTTPClient: f.client}
	for _, o := range opts {
		o(d)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, f.wsURL(termSessionID, query), d)
	if conn != nil {
		t.Cleanup(func() { _ = conn.CloseNow() })
	}
	return conn, resp, err
}

func (f *termFixture) mustDial(t *testing.T, query string) *websocket.Conn {
	t.Helper()
	conn, resp, err := f.dial(t, query)
	if err != nil {
		t.Fatalf("WebSocket : %v %v", err, resp)
	}
	return conn
}

// readUntilWS lit les messages binaires jusqu'à voir want.
func readUntilWS(t *testing.T, c *websocket.Conn, want string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := readWS(ctx, c, want)
	if err != nil {
		t.Fatalf("« %s » jamais vu (%v), lu : %q", want, err, got)
	}
	return got
}

func readWS(ctx context.Context, c *websocket.Conn, want string) (string, error) {
	var got strings.Builder
	for !strings.Contains(got.String(), want) {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return got.String(), err
		}
		if typ == websocket.MessageBinary {
			got.Write(data)
		}
	}
	return got.String(), nil
}

// wantClose lit jusqu'à la fermeture et vérifie son code et sa raison.
func wantClose(t *testing.T, c *websocket.Conn, code websocket.StatusCode, reason string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			if got := websocket.CloseStatus(err); got != code {
				t.Fatalf("fermeture %d (%v), %d attendu", got, err, code)
			}
			if reason != "" && !strings.Contains(err.Error(), reason) {
				t.Fatalf("raison : %v, %q attendu", err, reason)
			}
			return
		}
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("jamais vrai : %s", what)
}

// Le groupe Running est ce que main attend à l'arrêt : il compte un terminal ouvert, de son
// lancement à la mort de son processus.
func TestTerminalRunningGroupCountsTheOpenTerminal(t *testing.T) {
	var running sync.WaitGroup
	f := newTermFixture(t, TerminalConfig{Running: &running})
	f.login(t, "")
	conn := f.mustDial(t, "&cols=80&rows=24")
	readUntilWS(t, conn, "size:")
	done := make(chan struct{})
	go func() { running.Wait(); close(done) }()
	select {
	case <-done:
		t.Fatal("Running est libre alors qu'un terminal est ouvert")
	case <-time.After(200 * time.Millisecond):
	}
	_ = conn.Close(websocket.StatusNormalClosure, "")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Running n'est pas libéré par la fermeture du terminal")
	}
}

// Une fermeture normale par la page (quitter la vue) n'est pas une erreur de la page.
func TestTerminalCleanCloseByThePageIsNotLoggedAsAnError(t *testing.T) {
	f := newTermFixture(t, TerminalConfig{})
	f.login(t, "")
	conn := f.mustDial(t, "&cols=80&rows=24")
	readUntilWS(t, conn, "size:")
	_ = conn.Close(websocket.StatusNormalClosure, "")
	eventually(t, "fermeture journalisée", func() bool { return strings.Contains(f.logs.String(), "terminal fermé") })
	logs := f.logs.String()
	if !strings.Contains(logs, "fermé par la page") || strings.Contains(logs, "code=4009") {
		t.Errorf("journal :\n%s", logs)
	}
}

func TestTerminalTypesIntoTheFakeClaudeThroughTheGate(t *testing.T) {
	f := newTermFixture(t, TerminalConfig{})
	f.login(t, "")
	c := f.mustDial(t, "&cols=100&rows=30")
	readUntilWS(t, c, "args:attach "+termShortID)
	readUntilWS(t, c, "size:30 100")
	ctx := context.Background()
	if err := c.Write(ctx, websocket.MessageBinary, []byte("bonjour\n")); err != nil {
		t.Fatal(err)
	}
	readUntilWS(t, c, "got:bonjour")
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"resize":{"cols":50,"rows":20}}`)); err != nil {
		t.Fatal(err)
	}
	readUntilWS(t, c, "winch:20 50")
	logs := f.logs.String()
	for _, want := range []string{"terminal ouvert", "user=" + testUser, "methode=oidc", "id_court=" + termShortID, "ouverts=1", "cols=100"} {
		if !strings.Contains(logs, want) {
			t.Errorf("journal d'ouverture sans %q :\n%s", want, logs)
		}
	}
	if strings.Contains(logs, "bonjour") {
		t.Errorf("le contenu tapé figure dans le journal :\n%s", logs)
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
	eventually(t, "terminal fermé journalisé", func() bool { return strings.Contains(f.logs.String(), "terminal fermé") })
	for _, want := range []string{"octets_recus=", "octets_envoyes=", "sortie="} {
		if !strings.Contains(f.logs.String(), want) {
			t.Errorf("journal de fermeture sans %q", want)
		}
	}
}

func TestTerminalRefusals(t *testing.T) {
	for _, c := range []struct {
		name   string
		sess   func() []sessions.Session
		query  string
		tweak  func(*fakeAuthelia)
		login  string
		code   websocket.StatusCode
		reason string
	}{
		{name: "session inconnue", sess: func() []sessions.Session { return nil }, code: CloseUnknownSession},
		{name: "session arrêtée", sess: func() []sessions.Session {
			s := liveSession()
			s.Status = ""
			return []sessions.Session{s}
		}, code: CloseStoppedSession},
		{name: "session interactive", sess: func() []sessions.Session {
			s := liveSession()
			s.Kind, s.ShortID = "interactive", ""
			return []sessions.Session{s}
		}, code: CloseInteractive, reason: "pas une session d'arrière-plan"},
		{name: "sans kind", sess: func() []sessions.Session {
			s := liveSession()
			s.Kind = ""
			return []sessions.Session{s}
		}, code: CloseInteractive, reason: "pas une session d'arrière-plan"},
		{name: "sans id court", sess: func() []sessions.Session {
			s := liveSession()
			s.ShortID = ""
			return []sessions.Session{s}
		}, code: CloseUnknownSession},
		{name: "authentification trop ancienne", tweak: claimsWith(ago(13*time.Hour), []string{"mfa"}, ""), code: CloseReauthRequired},
		{name: "sans auth_time", tweak: claimsWith(nil, []string{"mfa"}, ""), code: CloseReauthRequired},
		{name: "sans second facteur", tweak: claimsWith(ago(time.Second), []string{"pwd"}, ""), login: "&terminal=1", code: CloseReauthRequired},
		{name: "colonnes nulles", query: "&cols=0&rows=24", code: ClosePageError},
		{name: "lignes absentes", query: "&cols=80", code: ClosePageError},
		{name: "taille trop grande", query: "&cols=1001&rows=24", code: ClosePageError},
		{name: "taille non entière", query: "&cols=8.5&rows=24", code: ClosePageError},
		{name: "taille négative", query: "&cols=-1&rows=24", code: ClosePageError},
		{name: "taille avec signe", query: "&cols=%2B80&rows=24", code: ClosePageError},
	} {
		t.Run(c.name, func(t *testing.T) {
			var tweaks []func(*fakeAuthelia)
			if c.tweak != nil {
				tweaks = append(tweaks, c.tweak)
			}
			f := newTermFixture(t, TerminalConfig{}, tweaks...)
			if c.sess != nil {
				f.lister.fn = func(int) []sessions.Session { return c.sess() }
			}
			f.login(t, c.login)
			q := c.query
			if q == "" {
				q = "&cols=80&rows=24"
			}
			conn := f.mustDial(t, q)
			wantClose(t, conn, c.code, c.reason)
			if got := f.spawner.started(); got != 0 {
				t.Errorf("%d processus lancés pour un refus", got)
			}
			if !strings.Contains(f.logs.String(), "terminal refusé") {
				t.Errorf("refus non journalisé :\n%s", f.logs.String())
			}
		})
	}
}

func TestTerminalHTTPRefusalsBeforeTheHandshake(t *testing.T) {
	f := newTermFixture(t, TerminalConfig{})
	f.login(t, "")
	good := "&cols=80&rows=24"
	for _, c := range []struct {
		name   string
		mod    func(*websocket.DialOptions)
		mutate func()
		want   int
	}{
		{name: "Origin d'un autre hôte", mod: func(d *websocket.DialOptions) { d.HTTPHeader = http.Header{"Origin": {"https://evil.example"}} }, want: 403},
	} {
		_, resp, err := f.dial(t, good, c.mod)
		if err == nil || resp == nil || resp.StatusCode != c.want {
			t.Errorf("%s : %v %v, %d attendu", c.name, resp, err, c.want)
		}
	}
	// Clé fausse, clé absente : la porte refuse en 401.
	wrong := "x"
	if f.key[:1] == wrong { // la clé tirée peut commencer par x : sans cela, la « fausse » serait la bonne
		wrong = "y"
	}
	f.key = wrong + f.key[1:]
	if _, resp, err := f.dial(t, good); err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("clé fausse : %v %v", resp, err)
	}
	// Sans cookie de session.
	f.client.Jar, _ = cookiejar.New(nil)
	if _, resp, err := f.dial(t, good); err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("sans session : %v %v", resp, err)
	}
	// Identifiant mal formé.
	f.login(t, "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, f.wsURL("pas-un-uuid", good), &websocket.DialOptions{HTTPClient: f.client})
	if err == nil || resp == nil || resp.StatusCode != http.StatusBadRequest {
		t.Errorf("identifiant invalide : %v %v", resp, err)
	}
}

func TestTerminalBadControlMessagesCloseWithPageError(t *testing.T) {
	for name, msg := range map[string]string{
		"JSON mal formé":      `{"resize":`,
		"champ inconnu":       `{"resize":{"cols":80,"rows":24},"x":1}`,
		"colonnes nulles":     `{"resize":{"cols":0,"rows":24}}`,
		"lignes trop grandes": `{"resize":{"cols":80,"rows":5000}}`,
		"non entier":          `{"resize":{"cols":80.5,"rows":24}}`,
		"resize absent":       `{}`,
		"deux messages":       `{"resize":{"cols":80,"rows":24}}{}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newTermFixture(t, TerminalConfig{})
			f.login(t, "")
			c := f.mustDial(t, "&cols=80&rows=24")
			readUntilWS(t, c, "size:")
			if err := c.Write(context.Background(), websocket.MessageText, []byte(msg)); err != nil {
				t.Fatal(err)
			}
			wantClose(t, c, ClosePageError, "")
		})
	}
}

func TestTerminalOversizedMessageClosesTheConnection(t *testing.T) {
	f := newTermFixture(t, TerminalConfig{})
	f.login(t, "")
	c := f.mustDial(t, "&cols=80&rows=24")
	readUntilWS(t, c, "size:")
	c.SetReadLimit(-1)
	_ = c.Write(context.Background(), websocket.MessageBinary, make([]byte, maxControlMessage+1))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			if websocket.CloseStatus(err) != websocket.StatusMessageTooBig {
				t.Fatalf("fermeture %d (%v), 1009 attendu", websocket.CloseStatus(err), err)
			}
			break
		}
	}
	eventually(t, "processus fermé", func() bool { return f.spawner.open() == 0 })
}

// dialWhenFree ouvre un terminal dès qu'une place se libère. Le serveur rend sa place après avoir
// fermé le processus et journalisé la fermeture : rien de ce que le test voit ne la précède, d'où
// les essais répétés tant qu'il refuse pour « trop de terminaux ».
func (f *termFixture) dialWhenFree(t *testing.T, query string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		c := f.mustDial(t, query)
		got, err := readWS(ctx, c, "size:")
		if err == nil {
			return c
		}
		if websocket.CloseStatus(err) != CloseTooMany || ctx.Err() != nil {
			t.Fatalf("« size: » jamais vu (%v), lu : %q", err, got)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestTerminalCapAndFreedByMissedPing(t *testing.T) {
	f := newTermFixture(t, TerminalConfig{MaxOpen: 1, PingEvery: 100 * time.Millisecond, IdleTimeout: 300 * time.Millisecond})
	f.login(t, "")
	first := f.mustDial(t, "&cols=80&rows=24")
	// Le premier client ne lit plus : il ne répond pas aux pings.
	second := f.mustDial(t, "&cols=80&rows=24")
	wantClose(t, second, CloseTooMany, "")
	_ = first
	eventually(t, "ping manqué journalisé", func() bool {
		return strings.Contains(f.logs.String(), "ping manqué") || func() bool { t.Log(f.logs.String()); return false }()
	})
	f.dialWhenFree(t, "&cols=80&rows=24")
}

func TestTerminalClosedProcessIsKilledAndReaped(t *testing.T) {
	f := newTermFixture(t, TerminalConfig{})
	f.login(t, "")
	c := f.mustDial(t, "&cols=80&rows=24")
	out := readUntilWS(t, c, "size:") // la ligne du pid précède celle de la taille
	_, after, _ := strings.Cut(out, "pid:")
	pid, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(after, "\n", 2)[0]))
	if err != nil {
		t.Fatalf("pid illisible dans %q", out)
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
	eventually(t, "processus disparu", func() bool { return syscall.Kill(pid, 0) == syscall.ESRCH })
	eventually(t, "processus fermé par le serveur", func() bool { return f.spawner.open() == 0 })
}

func TestTerminalEndOfAttach(t *testing.T) {
	for _, c := range []struct {
		name string
		live bool
		code websocket.StatusCode
	}{
		{"la session continue", true, CloseTerminalClosed},
		{"la session est finie", false, CloseSessionEnded},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newTermFixture(t, TerminalConfig{})
			script := filepath.Join(t.TempDir(), "claude")
			if err := os.WriteFile(script, []byte("#!/bin/sh\necho bye\nexit 0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			f.spawner.inner = ptyterm.New(script, t.TempDir())
			f.lister.fn = func(call int) []sessions.Session {
				s := liveSession()
				if call > 1 && !c.live { // le premier appel est celui de l'ouverture
					s.Status = ""
				}
				return []sessions.Session{s}
			}
			f.login(t, "")
			conn := f.mustDial(t, "&cols=80&rows=24")
			wantClose(t, conn, c.code, "")
		})
	}
}

func TestTerminalCutAtLockExpiry(t *testing.T) {
	// Plafond de 2 s, authentification vieille de 1 s : le verrou expire dans environ 1 s (auth_at
	// est à la seconde).
	f := newTermFixture(t, TerminalConfig{AuthMaxAge: 2 * time.Second}, claimsWith(ago(time.Second), []string{"mfa"}, ""))
	f.login(t, "")
	c := f.mustDial(t, "&cols=80&rows=24")
	start := time.Now()
	wantClose(t, c, CloseReauthRequired, "reconnexion Authelia requise")
	if d := time.Since(start); d < 500*time.Millisecond || d > 4*time.Second {
		t.Errorf("coupé après %v : autour de 1 s attendu", d)
	}
	if !strings.Contains(f.logs.String(), "verrou d'authentification a expiré") {
		t.Errorf("coupure non journalisée :\n%s", f.logs.String())
	}
}

func TestTerminalCutByTheClockEvenIfTheTimerHasNotFired(t *testing.T) {
	// Le timer de l'expiration ne compte pas la veille de la machine : la revérification relit l'horloge.
	f := newTermFixture(t, TerminalConfig{RecheckEvery: 100 * time.Millisecond})
	f.login(t, "")
	c := f.mustDial(t, "&cols=80&rows=24")
	readUntilWS(t, c, "size:")
	f.advance(13 * time.Hour)
	wantClose(t, c, CloseReauthRequired, "reconnexion Authelia requise")
}

func TestTerminalCutWhenThePageSessionStopsBeingValid(t *testing.T) {
	// Verrou d'âge très long : seule la session de page expirée doit couper ici.
	f := newTermFixture(t, TerminalConfig{RecheckEvery: 100 * time.Millisecond, AuthMaxAge: 1000 * 24 * time.Hour})
	f.login(t, "")
	c := f.mustDial(t, "&cols=80&rows=24")
	readUntilWS(t, c, "size:")
	f.advance(sessionLifetime + time.Hour) // le cookie a expiré
	wantClose(t, c, ClosePageSessionGone, "session de page plus valide")
}

func TestTerminalBasicSessionSkipsTheLock(t *testing.T) {
	f := newTermFixture(t, TerminalConfig{}, claimsWith(ago(48*time.Hour), []string{"pwd"}, ""))
	// Sans connexion OIDC : le lien de secours, depuis la machine, ouvre sans verrou.
	f.key = ""
	conn, resp, err := f.dial(t, "&cols=80&rows=24", func(d *websocket.DialOptions) {
		d.HTTPHeader = http.Header{"Authorization": {"Basic " + basicAuth("gabriel", testPassword)}}
	})
	if err != nil {
		t.Fatalf("WebSocket basic : %v %v", err, resp)
	}
	readUntilWS(t, conn, "size:")
	if !strings.Contains(f.logs.String(), "methode=basic") {
		t.Errorf("journal sans methode=basic :\n%s", f.logs.String())
	}
}

func TestTerminalRouteAbsentWithoutConfig(t *testing.T) {
	t.Parallel()
	h := New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Usage: &fakeUsage{err: usage.ErrNoUsage}, Backlog: 300})
	rec := get(t, h, "/api/sessions/"+termSessionID+"/terminal", nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("code %d, 404 attendu : le terminal est désactivé par défaut", rec.Code)
	}
}

func TestTerminalWithoutGateRefusesEveryOpening(t *testing.T) {
	t.Parallel()
	// Sans porte d'authentification, aucune session de page n'a été validée : refus.
	script := filepath.Join(t.TempDir(), "claude")
	_ = os.WriteFile(script, []byte(fakeAttach), 0o755)
	cfg := TerminalConfig{Spawner: ptyterm.New(script, t.TempDir())}
	h := New(t.Context(), Deps{Lister: &fakeLister{sessions: []sessions.Session{liveSession()}}, Transcripts: &fakeTranscripts{}, Usage: &fakeUsage{err: usage.ErrNoUsage}, Terminal: &cfg})
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/sessions/"+termSessionID+"/terminal?cols=80&rows=24", nil)
	if err != nil {
		t.Fatal(err)
	}
	wantClose(t, c, ClosePageSessionGone, "")
}

func basicAuth(user, pass string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
}
