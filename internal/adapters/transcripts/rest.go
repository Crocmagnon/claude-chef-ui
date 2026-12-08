package transcripts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

const (
	restBlock = 64 << 10
	// restCap : au-delà, sans décision, la lecture de la queue abandonne (repli).
	restCap = 8 << 20
	// restPendingUser : un user resté sans réponse après une fin de tour tient la session au travail
	// ce temps au plus.
	restPendingUser = 30 * time.Second
)

type restKind int

const (
	restWorking restKind = iota
	restIdle
	restPending // un user sans réponse après une fin de tour : au travail 30 s, puis au repos depuis userAt + 30 s
	restFallback
)

// restRaw : le résultat d'une lecture, avant l'application de now.
type restRaw struct {
	kind   restKind
	since  time.Time
	userAt time.Time
}

func (r restRaw) at(now time.Time) sessions.Rest {
	switch r.kind {
	case restWorking:
		return sessions.Rest{}
	case restPending:
		if now.Sub(r.userAt) < restPendingUser {
			return sessions.Rest{}
		}
		// Le user a tenu la session au travail 30 s : le repos ne commence qu'après.
		return sessions.Rest{Idle: true, Since: r.userAt.Add(restPendingUser)}
	case restFallback:
		return sessions.Rest{Idle: true, Since: r.since, Fallback: true}
	case restIdle:
	}
	return sessions.Rest{Idle: true, Since: r.since}
}

type restCache struct {
	id         sessions.SessionID
	path       string
	size       int64
	mod        time.Time
	raw        restRaw
	hasContent bool
}

// Rest lit l'état du tour de la session dans la queue de son transcript. Le résultat de la lecture
// est gardé pour une seule session : sans changement du fichier (taille, heure de modification), il
// est servi sans relire.
func (s *Store) Rest(ctx context.Context, id sessions.SessionID, now time.Time) (sessions.Rest, error) {
	if err := ctx.Err(); err != nil {
		return sessions.Rest{}, err
	}
	s.restMu.Lock()
	defer s.restMu.Unlock()
	c := &s.restCache
	path := c.path
	var info fs.FileInfo
	var err error
	if c.id == id && path != "" {
		info, err = os.Stat(path)
	}
	if info == nil || err != nil {
		if path, err = findTranscript(s.projectsDir, id); err != nil {
			return sessions.Rest{}, err
		}
		if info, err = os.Stat(path); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return sessions.Rest{}, sessions.ErrNoTranscript
			}
			return sessions.Rest{}, err
		}
	}
	if c.id == id && c.path == path && c.hasContent && c.size == info.Size() && c.mod.Equal(info.ModTime()) {
		return c.raw.at(now), nil
	}
	raw, err := readRest(path, info)
	if err != nil {
		slog.Warn("repos du chef : lecture du transcript", "chemin", path, "erreur", err)
		return restRaw{kind: restFallback, since: info.ModTime()}.at(now), nil
	}
	*c = restCache{id: id, path: path, size: info.Size(), mod: info.ModTime(), raw: raw, hasContent: true}
	return raw.at(now), nil
}

type entryKind int

const (
	entryTool entryKind = iota // assistant en tool_use
	entryEnd                   // assistant en fin de tour
	entryInterrupt
	entryTurnDuration
	entryUser
)

type entry struct {
	kind entryKind
	at   time.Time
}

// restScan lit les entrées de la plus récente à la plus ancienne jusqu'à décider.
type restScan struct {
	state   int // 0 : première entrée ; 1 : remonte les user ; 2 : cherche l'heure de repos d'une marque
	userAt  time.Time
	markAt  time.Time
	pending bool
	res     restRaw
	done    bool
}

func (sc *restScan) decide(r restRaw) { sc.res, sc.done = r, true }

func (sc *restScan) idleSince(at time.Time) {
	if sc.pending {
		sc.decide(restRaw{kind: restPending, since: at, userAt: sc.userAt})
		return
	}
	sc.decide(restRaw{kind: restIdle, since: at})
}

func (sc *restScan) feed(e entry) {
	switch sc.state {
	case 0:
		switch e.kind {
		case entryTool:
			sc.decide(restRaw{kind: restWorking})
		case entryEnd, entryInterrupt:
			sc.idleSince(e.at)
		case entryTurnDuration:
			sc.markAt, sc.state = e.at, 2
		case entryUser:
			sc.userAt, sc.state = e.at, 1
		}
	case 1:
		switch e.kind {
		case entryTool:
			sc.decide(restRaw{kind: restWorking})
		case entryEnd, entryInterrupt:
			sc.pending = true
			sc.idleSince(e.at)
		case entryTurnDuration:
			sc.pending, sc.markAt, sc.state = true, e.at, 2
		case entryUser: // on remonte encore : userAt garde le plus récent
		}
	case 2:
		if e.kind != entryTurnDuration {
			sc.idleSince(e.at)
		}
	}
}

// eof : le début du fichier est atteint sans décision. ok faux : aucune entrée n'a compté.
func (sc *restScan) eof() (ok bool) {
	switch sc.state {
	case 1:
		sc.decide(restRaw{kind: restWorking})
	case 2:
		sc.idleSince(sc.markAt)
	default:
		return false
	}
	return true
}

func readRest(path string, info fs.FileInfo) (restRaw, error) {
	fallback := restRaw{kind: restFallback, since: info.ModTime()}
	f, err := os.Open(path)
	if err != nil {
		return restRaw{}, err
	}
	defer func() { _ = f.Close() }()
	var sc restScan
	complete, err := scanBackwards(f, info.Size(), &sc)
	if err != nil {
		return restRaw{}, err
	}
	switch {
	case sc.done:
		return sc.res, nil
	case complete && sc.eof():
		return sc.res, nil
	}
	return fallback, nil
}

// scanBackwards lit f par blocs depuis la fin et nourrit sc ligne par ligne, de la dernière à la
// première, jusqu'à ce qu'il décide. Une dernière ligne sans \n (en cours d'écriture) est ignorée.
// complete : le début du fichier a été atteint ; faux : plafond de lecture atteint.
func scanBackwards(f *os.File, size int64, sc *restScan) (complete bool, err error) {
	var tail [][]byte // morceaux de la ligne en cours, du dernier au premier
	skip := false     // la prochaine ligne complétée est la dernière, sans \n : à ignorer
	if size > 0 {
		var last [1]byte
		if _, err := f.ReadAt(last[:], size-1); err != nil {
			return false, err
		}
		skip = last[0] != '\n'
	}
	emit := func() {
		defer func() { tail = nil }()
		if skip {
			skip = false
			return
		}
		n := 0
		for _, c := range tail {
			n += len(c)
		}
		line := make([]byte, 0, n)
		for i := len(tail) - 1; i >= 0; i-- {
			line = append(line, tail[i]...)
		}
		if e, ok := parseRestEntry(line); ok {
			sc.feed(e)
		}
	}
	pos, read := size, int64(0)
	for pos > 0 && !sc.done {
		if read >= restCap {
			return false, nil
		}
		n := min(int64(restBlock), pos)
		pos -= n
		block := make([]byte, n)
		if _, err := f.ReadAt(block, pos); err != nil && !errors.Is(err, io.EOF) {
			return false, err
		}
		read += n
		rest := block
		for len(rest) > 0 && !sc.done {
			i := bytes.LastIndexByte(rest, '\n')
			if i < 0 {
				tail = append(tail, rest)
				break
			}
			tail = append(tail, rest[i+1:])
			emit()
			rest = rest[:i]
		}
	}
	if !sc.done && len(tail) > 0 {
		emit()
	}
	return pos == 0, nil
}

type restLine struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		StopReason string          `json:"stop_reason"`
		Content    json.RawMessage `json:"content"`
	} `json:"message"`
}

// parseRestEntry : l'entrée de la ligne si elle compte pour le repos (§ 1 de la conception).
func parseRestEntry(line []byte) (entry, bool) {
	var l restLine
	if len(bytes.TrimSpace(line)) == 0 || json.Unmarshal(line, &l) != nil {
		return entry{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if err != nil {
		return entry{}, false
	}
	switch l.Type {
	case "assistant":
		if l.Message.StopReason == "tool_use" {
			return entry{entryTool, at}, true
		}
		return entry{entryEnd, at}, true
	case "system":
		if l.Subtype == "turn_duration" {
			return entry{entryTurnDuration, at}, true
		}
	case "user":
		text := userText(l.Message.Content)
		switch {
		case strings.Contains(text, "<local-command-stdout>"), strings.Contains(text, "<local-command-caveat>"),
			strings.Contains(text, "<command-name>"):
			return entry{}, false
		case strings.HasPrefix(text, "[Request interrupted by user"):
			return entry{entryInterrupt, at}, true
		}
		return entry{entryUser, at}, true
	}
	return entry{}, false
}

// userText : le texte d'un message user, chaîne ou blocs text ; jamais un tool_result, qui peut
// citer n'importe quoi.
func userText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}
