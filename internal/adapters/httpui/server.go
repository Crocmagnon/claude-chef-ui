// Package httpui sert la page, sa police et l'API (liste des sessions, flux SSE des transcripts,
// tableau du chef en direct).
package httpui

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/usage"
)

//go:embed page/index.html
var page []byte

//go:embed page/app.js
var appJS []byte

//go:embed page/return.js
var returnJS []byte

//go:embed page/favicon.svg
var favicon []byte

//go:embed fonts/InterVariable.woff2
var interFont []byte

//go:embed fonts/LICENSE.txt
var interLicense []byte

// xterm.js et son module d'ajustement : versions exactes, dans le nom des fichiers.
//
//go:embed vendor/xterm-5.5.0.js
var xtermJS []byte

//go:embed vendor/xterm-5.5.0.css
var xtermCSS []byte

//go:embed vendor/xterm-addon-fit-0.10.0.js
var xtermFitJS []byte

//go:embed vendor/xterm-LICENSE.txt
var xtermLicense []byte

const pingInterval = 15 * time.Second

var securityHeaders = map[string]string{
	"Content-Security-Policy": "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'",
	"X-Frame-Options":         "DENY",
	"Cache-Control":           "no-store",
	"Referrer-Policy":         "no-referrer",
	"X-Content-Type-Options":  "nosniff",
}

type server struct {
	lister      sessions.Lister
	transcripts sessions.Transcripts
	usage       usage.Reader
	subagents   sessions.Subagents
	backlog     int
	board       BoardSource
	items       ItemWriter
	points      PointWriter
	forge       board.Forge
	chef        *ChefConfig
	chefName    string
	term        *terminalState
	// authMaxAge : âge maximal de la connexion Authelia pour une écriture sensible.
	authMaxAge time.Duration
	boards     *broadcaster
	// contradictions : le dernier calcul des contradictions, poussé sur le flux du tableau.
	contradictions *broadcaster
	recheck        chan struct{}
	// Les blocages (blockers.go) : blockers nil, pas de vérification.
	blockers        BlockerWriter
	rest            sessions.RestReader
	blockersDelay   time.Duration
	recheckBlockers chan struct{}
	blockersState   blockersState
	// forceContradictions : le prochain calcul publie même sans changement (un abonné arrive).
	forceContradictions atomic.Bool

	mu              sync.Mutex
	subagentsFailed map[sessions.SessionID]bool // sessions dont l'échec de Running est déjà journalisé
	// La dernière vue de claude agents lue avec succès, servie à la page quand une lecture échoue.
	lastView     []sessions.Session
	lastViewAt   time.Time
	servingStale bool // une vue périmée a été servie depuis la dernière lecture réussie
}

// Deps sont les sources que New sert ; Board et Subagents sont facultatifs.
type Deps struct {
	Lister      sessions.Lister
	Transcripts sessions.Transcripts
	Usage       usage.Reader
	// Subagents nil : listes de sous-agents vides.
	Subagents sessions.Subagents
	// Board nil : pas de routes du tableau (404).
	Board BoardSource
	// Protect authentifie les requêtes, après le refus d'une origine étrangère et avant les routes.
	// Nil : tests seulement.
	Protect func(http.Handler) http.Handler
	// Items nil, ou Board nil : pas de routes d'écriture des cartes (404).
	Items ItemWriter
	// Points nil, ou Board nil : pas de route de réponse aux points (404).
	Points PointWriter
	// Forge nil : aucune contradiction tirée des PR.
	Forge board.Forge
	// ContradictionsEvery : rythme de relecture des contradictions ; zéro : 30 s.
	ContradictionsEvery time.Duration
	// Chef nil : pas de relève du chef (ni bloc « Chef » actif, ni route de lancement).
	Chef *ChefConfig
	// AuthMaxAge : âge maximal de la connexion Authelia pour une écriture sensible ; zéro : celui du
	// terminal, sinon le défaut.
	AuthMaxAge time.Duration
	// Backlog : au plus autant d'événements déjà écrits envoyés à l'ouverture d'un transcript.
	Backlog int
	// Terminal nil : pas de terminal (404). Il exige Protect : sans porte, refus à chaque ouverture.
	Terminal *TerminalConfig
	// ChefName : le nom de la session du chef (-chef-name), qui sert à la reconnaître ; vide : chef.
	ChefName string
	// Blockers nil, ou Board nil : pas de vérification des blocages.
	Blockers BlockerWriter
	// Rest nil : le chef vivant est tenu au repos depuis le démarrage de sa session.
	Rest sessions.RestReader
	// BlockersEvery : rythme de vérification des blocages ; zéro : 10 s.
	BlockersEvery time.Duration
	// BlockersDelay : délai avant qu'un blocage réveille le chef, écrit dans sa ligne ; zéro :
	// board.BlockerDelay.
	BlockersDelay time.Duration
}

// New rend le gestionnaire HTTP, origine vérifiée puis authentifié par Deps.Protect : la page, la police, la liste des sessions, les quotas d'usage,
// le flux d'un transcript et le tableau du chef, suivi jusqu'à la fin de ctx.
func New(ctx context.Context, d Deps) http.Handler {
	s := &server{lister: d.Lister, transcripts: d.Transcripts, usage: d.Usage, subagents: d.Subagents, backlog: d.Backlog, board: d.Board, items: d.Items, points: d.Points, forge: d.Forge, chef: d.Chef, chefName: d.ChefName, authMaxAge: authMaxAge(d.AuthMaxAge, d.Terminal)}
	if s.chef != nil && s.board != nil {
		verdict := &dueCache{}
		if s.chef.Due != nil {
			go verdict.refresh(ctx, s.chef.Due)
		}
		s.board = withHandover{BoardSource: s.board, ctrl: s.chef.Control, name: s.chef.Name, due: s.chef.Due, cfg: s.chef.DueConfig, verdict: verdict}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.page)
	mux.HandleFunc("GET /api/sessions", s.sessions)
	mux.HandleFunc("GET /api/usage", s.usageHandler)
	mux.HandleFunc("GET /api/sessions/{id}/transcript", s.transcript)
	if d.Terminal != nil {
		s.term = &terminalState{cfg: d.Terminal.withDefaults()}
		mux.HandleFunc("GET /api/sessions/{id}/terminal", s.terminal)
		if d.Terminal.Images != nil {
			mux.HandleFunc("POST /api/terminal/images", s.terminalImage)
		}
	}
	mux.HandleFunc("GET /app.js", script(appJS))
	mux.HandleFunc("GET /return.js", script(returnJS))
	mux.HandleFunc("GET /favicon.svg", faviconHandler)
	mux.HandleFunc("GET /fonts/inter.woff2", static("font/woff2", interFont))
	mux.HandleFunc("GET /fonts/LICENSE.txt", static("text/plain; charset=utf-8", interLicense))
	mux.HandleFunc("GET /vendor/xterm-5.5.0.js", static("text/javascript; charset=utf-8", xtermJS))
	mux.HandleFunc("GET /vendor/xterm-addon-fit-0.10.0.js", static("text/javascript; charset=utf-8", xtermFitJS))
	mux.HandleFunc("GET /vendor/xterm-5.5.0.css", static("text/css; charset=utf-8", xtermCSS))
	mux.HandleFunc("GET /vendor/xterm-LICENSE.txt", static("text/plain; charset=utf-8", xtermLicense))
	if s.board != nil {
		s.boards = newBroadcaster()
		s.contradictions = newBroadcaster()
		s.contradictions.stateless = true
		every := cmp.Or(d.ContradictionsEvery, defaultContradictionsEvery)
		s.recheck = make(chan struct{}, 1)
		after := s.kickContradictions
		if d.Blockers != nil {
			var blockersEvery time.Duration
			blockersEvery, s.blockersDelay = blockersConfig(d)
			s.blockers, s.rest = d.Blockers, d.Rest
			s.recheckBlockers = make(chan struct{}, 1)
			after = func() { s.kickContradictions(); s.kickBlockers() }
			go s.watchBlockers(ctx, blockersEvery)
		}
		go s.boards.run(ctx, s.board, after)
		go s.watchContradictions(ctx, every)
		mux.HandleFunc("GET /api/board", s.boardSnapshot)
		mux.HandleFunc("GET /api/board/stream", s.boardStream)
		if s.points != nil {
			mux.HandleFunc("POST /api/board/points/{id}/reply", s.pointReply)
		}
		if s.items != nil {
			mux.HandleFunc("POST /api/board/items", s.itemAdd)
			mux.HandleFunc("POST /api/board/items/{id}/move", s.itemMove)
			mux.HandleFunc("POST /api/board/items/{id}/rank", s.itemRank)
			mux.HandleFunc("POST /api/board/items/{id}/edit", s.itemEdit)
			mux.HandleFunc("POST /api/board/items/{id}/read", s.itemRead)
			mux.HandleFunc("POST /api/board/projects", s.projectAdd)
			mux.HandleFunc("POST /api/board/pause", s.pauseSet)
			mux.HandleFunc("POST /api/board/session-limit", s.sessionLimitSet)
			if s.chef != nil {
				mux.HandleFunc("POST /api/chef/launch", s.chefLaunch)
				mux.HandleFunc("POST /api/chef/handover", s.chefHandover)
				mux.HandleFunc("POST /api/chef/restart", s.chefRestart)
			}
		}
	}
	if d.Protect == nil {
		return guard(mux)
	}
	return guard(d.Protect(mux))
}

// static sert un fichier embarqué, qui ne change qu'avec le binaire.
func static(contentType string, body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(body)
	}
}

// script sert un script embarqué sans cache (celui de guard) : il change avec le binaire et doit
// rester celui de la page servie en même temps.
func script(body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(body)
	}
}

// faviconHandler sert l'icône, avec une pastille quand ?n= donne un nombre de points ouverts
// positif (9+ au-delà de 9).
func faviconHandler(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.URL.Query().Get("n"))
	if err != nil || n <= 0 {
		static("image/svg+xml", favicon)(w, r)
		return
	}
	static("image/svg+xml", faviconWithBadge(n))(w, r)
}

// faviconWithBadge pose la pastille en haut à droite, cernée de la couleur du fond pour se
// détacher de la toque.
func faviconWithBadge(n int) []byte {
	label, size := strconv.Itoa(n), 15
	if n > 9 {
		label, size = "9+", 12
	}
	badge := fmt.Sprintf(`<circle cx="22" cy="10" r="9.5" fill="#e5484d" stroke="#1d1f24" stroke-width="2"/>`+
		`<text x="22" y="10" dy="0.35em" text-anchor="middle" font-family="system-ui,sans-serif" font-weight="700" font-size="%d" fill="#fff">%s</text>`, size, label)
	body := bytes.TrimSuffix(bytes.TrimSpace(favicon), []byte("</svg>"))
	return slices.Concat(body, []byte(badge), []byte("</svg>"))
}

// guard pose les en-têtes de sécurité sur toute réponse et refuse les requêtes d'une autre
// origine (pas de CORS).
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range securityHeaders {
			w.Header().Set(k, v)
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if origin == "null" || err != nil || lowerASCII(u.Host) != lowerASCII(r.Host) {
				http.Error(w, "origine refusée", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) page(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(page)
}

type sessionJSON struct {
	SessionID  string `json:"sessionId"`
	ShortID    string `json:"shortId"`
	Name       string `json:"name"`
	Cwd        string `json:"cwd"`
	Kind       string `json:"kind"`
	State      string `json:"state"`
	Status     string `json:"status"`
	WaitingFor string `json:"waitingFor"`
	StartedAt  string `json:"startedAt"`
	Live       bool   `json:"live"`
	// Terminal : la page peut ouvrir le terminal de cette session (le serveur l'a activé, la
	// session est vivante, d'arrière-plan, avec son id court).
	Terminal  bool           `json:"terminal"`
	Subagents []subagentJSON `json:"subagents"`
}

type subagentJSON struct {
	Description string `json:"description"`
	Type        string `json:"type"`
	StartedAt   string `json:"startedAt"`
	Unknown     bool   `json:"unknown"`
}

// runningSubagents rend les sous-agents d'une session vivante, triés par début ; jamais nil.
// Un échec donne une liste vide, journalisé seulement s'il ne l'était pas à la requête précédente
// (failed se remplit pour la suivante).
func (s *server) runningSubagents(ctx context.Context, x sessions.Session, failed map[sessions.SessionID]bool) []subagentJSON {
	out := []subagentJSON{}
	if s.subagents == nil || !x.Live() {
		return out
	}
	list, err := s.subagents.Running(ctx, x.ID)
	if err != nil {
		if ctx.Err() != nil {
			return out
		}
		failed[x.ID] = true
		s.mu.Lock()
		known := s.subagentsFailed[x.ID]
		s.mu.Unlock()
		if !known {
			slog.Warn("sous-agents illisibles", "session", x.ID, "erreur", err)
		}
		return out
	}
	slices.SortStableFunc(list, func(a, b sessions.Subagent) int { return a.StartedAt.Compare(b.StartedAt) })
	for _, a := range list {
		out = append(out, subagentJSON{Description: a.Description, Type: a.Type, StartedAt: a.StartedAt.Format(time.RFC3339), Unknown: a.Unknown})
	}
	return out
}

type windowJSON struct {
	UsedPercent float64 `json:"usedPercent"`
	ResetsAt    string  `json:"resetsAt"`
}

type usageJSON struct {
	FiveHour  *windowJSON `json:"fiveHour"`
	SevenDay  *windowJSON `json:"sevenDay"`
	WrittenAt string      `json:"writtenAt"`
}

func (s *server) usageHandler(w http.ResponseWriter, r *http.Request) {
	snap, err := s.usage.Read(r.Context())
	if errors.Is(err, usage.ErrNoUsage) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		slog.Warn("lecture des quotas impossible", "erreur", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "quotas illisibles"})
		return
	}
	writeJSON(w, http.StatusOK, usageJSON{
		FiveHour:  toWindowJSON(snap.FiveHour),
		SevenDay:  toWindowJSON(snap.SevenDay),
		WrittenAt: snap.WrittenAt.Format(time.RFC3339),
	})
}

func toWindowJSON(w *usage.Window) *windowJSON {
	if w == nil {
		return nil
	}
	return &windowJSON{UsedPercent: w.UsedPercent, ResetsAt: w.ResetsAt.Format(time.RFC3339)}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("réponse JSON interrompue", "erreur", err)
	}
}

// kindMissing est propre à la page : le flux se termine sans transcript.
const kindMissing sessions.EventKind = "missing"

type eventJSON struct {
	Kind     string     `json:"kind"`
	At       string     `json:"at,omitempty"`
	Text     string     `json:"text,omitempty"`
	Skipped  int        `json:"skipped,omitempty"`
	Peer     string     `json:"peer,omitempty"`
	Handback bool       `json:"handback,omitempty"`
	Summary  string     `json:"summary,omitempty"`
	Notes    []string   `json:"notes,omitempty"`
	Model    string     `json:"model,omitempty"`
	Effort   string     `json:"effort,omitempty"`
	Tools    []toolJSON `json:"tools,omitempty"`
}

type toolJSON struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Detail  string `json:"detail"`
}

func (s *server) transcript(w http.ResponseWriter, r *http.Request) {
	id, err := sessions.ParseSessionID(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	from, err := resumeOffset(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	if err := rc.Flush(); err != nil {
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	st := &stream{w: w, rc: rc}
	// Un commentaire tout de suite : le client voit le flux ouvert sans attendre le premier
	// événement ni le premier ping.
	if err := st.write(": ouvert\n\n"); err != nil {
		return
	}
	pinger := st.pingEvery(ctx, cancel, pingInterval)
	err = s.transcripts.Follow(ctx, id, sessions.FollowOptions{From: from, Backlog: s.backlog}, st.event)
	cancel()
	pinger.Wait()

	switch {
	case errors.Is(err, sessions.ErrNoTranscript):
		_ = st.event(sessions.Event{Kind: kindMissing})
	case err != nil && r.Context().Err() == nil:
		slog.Warn("flux de transcript interrompu", "session", id, "erreur", err)
	}
}

// resumeOffset : le paramètre from l'emporte sur l'en-tête Last-Event-ID ; sans les deux, 0.
func resumeOffset(r *http.Request) (int64, error) {
	raw, name := r.URL.Query().Get("from"), "from"
	if !r.URL.Query().Has("from") {
		raw, name = r.Header.Get("Last-Event-ID"), "Last-Event-ID"
		if raw == "" {
			return 0, nil
		}
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s invalide : %q", name, raw)
	}
	return n, nil
}

// stream sérialise les écritures du flux SSE : les événements et les pings viennent de deux
// goroutines.
type stream struct {
	mu sync.Mutex
	w  io.Writer
	rc *http.ResponseController
}

func (s *stream) write(chunk string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := io.WriteString(s.w, chunk); err != nil {
		return err
	}
	return s.rc.Flush()
}

func (s *stream) event(ev sessions.Event) error {
	j := eventJSON{Kind: string(ev.Kind), Text: ev.Text, Skipped: ev.Skipped, Peer: ev.Peer, Handback: ev.Handback, Summary: ev.Summary, Notes: ev.Notes, Model: ev.Model, Effort: ev.Effort}
	for _, c := range ev.Tools {
		j.Tools = append(j.Tools, toolJSON{Name: c.Name, Summary: c.Summary, Detail: c.Detail})
	}
	if !ev.At.IsZero() {
		j.At = ev.At.Format(time.RFC3339)
	}
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	var chunk string
	if ev.Offset != 0 {
		chunk = fmt.Sprintf("id: %d\n", ev.Offset)
	}
	return s.write(chunk + "data: " + string(data) + "\n\n")
}

// pingEvery garde la connexion vivante à travers Caddy ; un ping qui échoue (client parti)
// annule le flux.
func (s *stream) pingEvery(ctx context.Context, cancel context.CancelFunc, d time.Duration) *sync.WaitGroup {
	var wg sync.WaitGroup
	wg.Go(func() {
		t := time.NewTicker(d)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := s.write(": ping\n\n"); err != nil {
					cancel()
					return
				}
			}
		}
	})
	return &wg
}

// lowerASCII met A–Z en minuscules et laisse le reste : le repli Unicode de strings.ToLower ou
// EqualFold ferait passer « localhoſt » ou le signe Kelvin pour « localhost » et « k ».
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
