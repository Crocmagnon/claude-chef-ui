package httpui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/terminal"
)

// Codes de fermeture que la page distingue (applicatifs, 4xxx).
const (
	CloseSessionEnded    websocket.StatusCode = 4001 // la session est terminée
	CloseTerminalClosed  websocket.StatusCode = 4002 // claude attach s'est fermé, la session continue
	CloseUnknownSession  websocket.StatusCode = 4003
	CloseStoppedSession  websocket.StatusCode = 4004
	CloseInteractive     websocket.StatusCode = 4005 // pas une session d'arrière-plan (interactive, ou sans kind connu)
	CloseReauthRequired  websocket.StatusCode = 4006 // reconnexion Authelia requise
	ClosePageSessionGone websocket.StatusCode = 4007 // session de page plus valide
	CloseTooMany         websocket.StatusCode = 4008
	ClosePageError       websocket.StatusCode = 4009
	CloseServerError     websocket.StatusCode = 4010
)

const (
	maxControlMessage         = 64 << 10
	writeTimeout              = 10 * time.Second
	defaultPingEvery          = 30 * time.Second
	defaultIdleTimeout        = 60 * time.Second
	defaultRecheckEvery       = time.Minute
	defaultMaxTerminals       = 4
	DefaultTerminalAuthMaxAge = 12 * time.Hour
)

// TerminalConfig active le terminal des sessions. Les durées à zéro prennent leur valeur par défaut.
type TerminalConfig struct {
	Spawner terminal.Spawner
	// AuthMaxAge : âge maximal de l'authentification Authelia (auth_at) d'une session oidc.
	AuthMaxAge time.Duration
	// MaxOpen : terminaux ouverts en même temps sur tout le serveur.
	MaxOpen int
	// PingEvery, IdleTimeout : un client muet IdleTimeout est fermé. RecheckEvery : revérification
	// de la session de page.
	PingEvery, IdleTimeout, RecheckEvery time.Duration
	// Running, s'il est posé, compte les terminaux ouverts : srv.Shutdown ne suit pas les
	// connexions détournées, le serveur y attend la fermeture des claude attach à l'arrêt.
	Running *sync.WaitGroup
}

func (c TerminalConfig) withDefaults() TerminalConfig {
	if c.AuthMaxAge == 0 {
		c.AuthMaxAge = DefaultTerminalAuthMaxAge
	}
	if c.MaxOpen == 0 {
		c.MaxOpen = defaultMaxTerminals
	}
	if c.PingEvery == 0 {
		c.PingEvery = defaultPingEvery
	}
	if c.IdleTimeout == 0 {
		c.IdleTimeout = defaultIdleTimeout
	}
	if c.RecheckEvery == 0 {
		c.RecheckEvery = defaultRecheckEvery
	}
	return c
}

// termAuth est ce que la porte d'authentification apprend de la requête et passe au terminal par
// le contexte : le verrou des 12 h et la revérification vivent dans le gestionnaire du terminal.
type termAuth struct {
	method, user string
	authAt       int64
	now          func() time.Time
	// recheck rend la raison pour laquelle la session de page ne passe plus, ou "".
	recheck func() string
}

type termAuthKey struct{}

func withTermAuth(ctx context.Context, a termAuth) context.Context {
	return context.WithValue(ctx, termAuthKey{}, a)
}

// terminalState : ce qui vit entre deux terminaux (le compte des ouverts).
type terminalState struct {
	cfg  TerminalConfig
	open atomic.Int32
}

// acquire prend une place sous le plafond.
func (t *terminalState) acquire() bool {
	for {
		n := t.open.Load()
		if int(n) >= t.cfg.MaxOpen {
			return false
		}
		if t.open.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

func (t *terminalState) release() { t.open.Add(-1) }

// terminal sert GET /api/sessions/{id}/terminal : un WebSocket relié à `claude attach` de la
// session. Tous les refus après la poignée de main sont des fermetures avec un code applicatif :
// un refus HTTP n'arriverait à la page que comme une fermeture 1006.
func (s *server) terminal(w http.ResponseWriter, r *http.Request) {
	id, err := sessions.ParseSessionID(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return // Accept a répondu (Origin refusée, pas un WebSocket…)
	}
	conn.SetReadLimit(maxControlMessage)
	t := &termRun{s: s, id: id, conn: conn, r: r, started: time.Now()}
	t.run()
}

// termRun est un terminal ouvert, de la poignée de main à la fermeture.
type termRun struct {
	// connCtx sert à toutes les opérations sur la connexion : il n'est pas annulé par finish, car
	// coder/websocket ferme la connexion sans poignée de fermeture quand le contexte d'une lecture,
	// d'une écriture ou d'un ping est annulé, et la page perdrait le code de fermeture.
	connCtx context.Context
	s       *server
	id      sessions.SessionID
	conn    *websocket.Conn
	r       *http.Request
	started time.Time

	auth    termAuth
	session sessions.Session
	proc    terminal.Process

	once   sync.Once
	code   websocket.StatusCode
	reason string // pour le journal et pour la page
	// clientGone : le client ne répond plus, la poignée de fermeture (5 s d'attente) est inutile.
	clientGone bool
	cancel     context.CancelFunc

	in, out atomic.Int64
}

func (t *termRun) attrs() []any {
	return []any{
		"user", t.auth.user, "methode", t.auth.method, "session", t.session.Name, "id_court", t.session.ShortID,
		"adresse", clientAddr(t.r), "ouverts", t.s.term.open.Load(),
	}
}

// refuse ferme avant tout lancement.
func (t *termRun) refuse(code websocket.StatusCode, why string, extra ...any) {
	slog.Info("terminal refusé", append([]any{"raison", why, "code", int(code), "id", t.id, "adresse", clientAddr(t.r)}, extra...)...)
	_ = t.conn.Close(code, why)
}

func (t *termRun) run() {
	ctx := t.r.Context()
	auth, ok := ctx.Value(termAuthKey{}).(termAuth)
	if !ok {
		t.refuse(ClosePageSessionGone, "session de page plus valide")
		return
	}
	t.auth = auth
	size, err := sizeFromQuery(t.r)
	if err != nil {
		t.refuse(ClosePageError, "taille de terminal invalide")
		return
	}
	if auth.method == "oidc" {
		age := time.Duration(0)
		if auth.authAt != 0 {
			age = auth.now().Sub(time.Unix(auth.authAt, 0))
		}
		if auth.authAt == 0 || age > t.s.term.cfg.AuthMaxAge {
			t.refuse(CloseReauthRequired, "reconnexion Authelia requise", "user", auth.user, "age_auth", age.Round(time.Second))
			return
		}
	}
	list, err := t.s.lister.List(ctx)
	if err != nil {
		slog.Warn("terminal : liste des sessions indisponible", "erreur", err)
		t.refuse(CloseServerError, "liste des sessions indisponible")
		return
	}
	sess, found := findSession(list, t.id)
	switch {
	case !found:
		t.refuse(CloseUnknownSession, "session inconnue")
		return
	case sess.Kind != "background":
		t.refuse(CloseInteractive, "pas une session d'arrière-plan : pas de terminal", "session", sess.Name)
		return
	case !sess.Live():
		t.refuse(CloseStoppedSession, "session arrêtée", "session", sess.Name)
		return
	case sess.ShortID == "":
		t.refuse(CloseUnknownSession, "session sans identifiant court", "session", sess.Name)
		return
	}
	t.session = sess
	if !t.s.term.acquire() {
		t.refuse(CloseTooMany, "trop de terminaux ouverts", "session", sess.Name, "ouverts", t.s.term.open.Load())
		return
	}
	defer t.s.term.release()
	if wg := t.s.term.cfg.Running; wg != nil {
		wg.Add(1)
		defer wg.Done()
	}
	proc, err := t.s.term.cfg.Spawner.Start(sess.ShortID, size)
	if err != nil {
		slog.Error("terminal : lancement impossible", "erreur", err, "session", sess.Name)
		t.refuse(CloseServerError, "lancement impossible")
		return
	}
	t.proc = proc
	slog.Info("terminal ouvert", append(t.attrs(), "age_auth", authAge(auth), "cols", size.Cols(), "rows", size.Rows())...)
	t.serve(ctx)
}

func authAge(a termAuth) any {
	if a.authAt == 0 {
		return "sans objet"
	}
	return a.now().Sub(time.Unix(a.authAt, 0)).Round(time.Second)
}

func findSession(list []sessions.Session, id sessions.SessionID) (sessions.Session, bool) {
	for _, s := range list {
		if s.ID == id {
			return s, true
		}
	}
	return sessions.Session{}, false
}

// finish note la première raison de fermer ; les suivantes n'ont aucun effet.
func (t *termRun) finish(code websocket.StatusCode, reason string) {
	t.finishWith(code, reason, false)
}

// finishWith : clientGone dit que le client est parti ou muet.
func (t *termRun) finishWith(code websocket.StatusCode, reason string, clientGone bool) {
	t.once.Do(func() {
		t.code, t.reason, t.clientGone = code, reason, clientGone
		t.cancel()
	})
}

func (t *termRun) serve(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	t.cancel = cancel
	defer cancel()
	t.connCtx = context.WithoutCancel(parent)
	cfg := t.s.term.cfg

	var wg sync.WaitGroup
	wg.Go(func() { t.pumpOut(ctx) })
	wg.Go(func() { t.pumpIn() })
	wg.Go(func() { t.ping(ctx, cfg) })
	wg.Go(func() { t.watch(ctx, cfg) })

	<-ctx.Done()
	t.once.Do(func() { // le contexte parent est fini : arrêt du serveur
		t.code, t.reason = CloseServerError, "arrêt du serveur"
	})
	_ = t.proc.Close()
	exit, _ := t.proc.Wait()
	if t.clientGone {
		_ = t.conn.CloseNow()
	} else {
		_ = t.conn.Close(t.code, t.reason)
	}
	wg.Wait()
	slog.Info("terminal fermé", append(t.attrs(), "duree", time.Since(t.started).Round(time.Second),
		"octets_recus", t.in.Load(), "octets_envoyes", t.out.Load(), "raison", t.reason, "code", int(t.code), "sortie", exit)...)
}

// pumpOut envoie à la page ce que claude attach écrit. Sa fin est celle du processus : la session
// est alors relue pour dire si elle continue.
func (t *termRun) pumpOut(ctx context.Context) {
	buf := make([]byte, 32<<10)
	for {
		n, err := t.proc.Read(buf)
		if n > 0 {
			wctx, cancel := context.WithTimeout(t.connCtx, writeTimeout)
			werr := t.conn.Write(wctx, websocket.MessageBinary, buf[:n])
			cancel()
			if werr != nil {
				t.finishWith(CloseServerError, "client parti", true)
				return
			}
			t.out.Add(int64(n))
		}
		if err != nil {
			if ctx.Err() == nil {
				t.processEnded()
			}
			return
		}
	}
}

// processEnded : claude attach s'est terminé de lui-même (Ctrl+Z, fin de la session…).
func (t *termRun) processEnded() {
	_, _ = t.proc.Wait()
	lctx, cancel := context.WithTimeout(t.connCtx, 5*time.Second)
	defer cancel()
	list, err := t.s.lister.List(lctx)
	if sess, found := findSession(list, t.id); err == nil && found && sess.Live() {
		t.finish(CloseTerminalClosed, "terminal fermé, la session continue")
		return
	}
	t.finish(CloseSessionEnded, "la session s'est terminée")
}

type controlMessage struct {
	Resize *struct {
		Cols *int `json:"cols"`
		Rows *int `json:"rows"`
	} `json:"resize"`
}

// pumpIn tape dans la session ce que la page envoie (binaire) et applique ses messages de contrôle (texte).
func (t *termRun) pumpIn() {
	for {
		typ, data, err := t.conn.Read(t.connCtx)
		if err != nil {
			if st := websocket.CloseStatus(err); st == websocket.StatusNormalClosure || st == websocket.StatusGoingAway {
				t.finishWith(st, "fermé par la page", true)
			} else {
				t.finishWith(ClosePageError, "client parti", true)
			}
			return
		}
		switch typ {
		case websocket.MessageBinary:
			t.in.Add(int64(len(data)))
			if _, err := t.proc.Write(data); err != nil {
				return // la fin du processus le dira
			}
		case websocket.MessageText:
			if err := t.control(data); err != nil {
				slog.Info("terminal : message de contrôle refusé", "erreur", err, "id_court", t.session.ShortID, "adresse", clientAddr(t.r))
				t.finish(ClosePageError, "message de contrôle invalide")
				return
			}
		}
	}
}

func (t *termRun) control(data []byte) error {
	var m controlMessage
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("données après le message")
	}
	if m.Resize == nil || m.Resize.Cols == nil || m.Resize.Rows == nil {
		return errors.New("resize attendu avec cols et rows")
	}
	size, err := terminal.NewSize(*m.Resize.Cols, *m.Resize.Rows)
	if err != nil {
		return err
	}
	return t.proc.Resize(size)
}

// ping ferme le client qui ne répond plus (téléphone en veille sans fermeture propre).
func (t *termRun) ping(ctx context.Context, cfg TerminalConfig) {
	tick := time.NewTicker(cfg.PingEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		pctx, cancel := context.WithTimeout(t.connCtx, max(cfg.IdleTimeout-cfg.PingEvery, time.Millisecond))
		err := t.conn.Ping(pctx)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				t.finishWith(ClosePageError, "ping manqué", true)
			}
			return
		}
	}
}

// watch ferme le terminal quand la session de page ne passe plus (revérifiée chaque minute) et
// à l'heure exacte où le verrou des 12 h expire (un timer, doublé par la relecture de l'horloge
// à chaque revérification).
func (t *termRun) watch(ctx context.Context, cfg TerminalConfig) {
	tick := time.NewTicker(cfg.RecheckEvery)
	defer tick.Stop()
	var expiry <-chan time.Time
	if t.auth.method == "oidc" {
		left := time.Unix(t.auth.authAt, 0).Add(cfg.AuthMaxAge).Sub(t.auth.now())
		timer := time.NewTimer(left)
		defer timer.Stop()
		expiry = timer.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-expiry:
			slog.Info("terminal coupé : le verrou d'authentification a expiré", t.attrs()...)
			t.finish(CloseReauthRequired, "reconnexion Authelia requise")
			return
		case <-tick.C:
			// L'âge se relit à l'horloge à chaque minute : le timer ne compte pas la veille de la machine.
			if t.auth.method == "oidc" && t.auth.now().Sub(time.Unix(t.auth.authAt, 0)) > cfg.AuthMaxAge {
				slog.Info("terminal coupé : le verrou d'authentification a expiré", t.attrs()...)
				t.finish(CloseReauthRequired, "reconnexion Authelia requise")
				return
			}
			if why := t.auth.recheck(); why != "" {
				slog.Info("terminal coupé : session de page plus valide", append(t.attrs(), "raison_session", why)...)
				t.finish(ClosePageSessionGone, "session de page plus valide")
				return
			}
		}
	}
}

// sizeFromQuery lit cols et rows : des entiers décimaux de 1 à terminal.MaxDimension.
func sizeFromQuery(r *http.Request) (terminal.Size, error) {
	q := r.URL.Query()
	cols, err1 := strictInt(q.Get("cols"))
	rows, err2 := strictInt(q.Get("rows"))
	if err := errors.Join(err1, err2); err != nil {
		return terminal.Size{}, err
	}
	return terminal.NewSize(cols, rows)
}

// strictInt n'admet que des chiffres décimaux (ni signe, ni espace, ni zéro de tête superflu).
func strictInt(s string) (int, error) {
	if s == "" || len(s) > 4 || (len(s) > 1 && s[0] == '0') {
		return 0, errors.New("entier attendu")
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, errors.New("entier attendu")
		}
	}
	return strconv.Atoi(s)
}
