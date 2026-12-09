package transcripts

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// Store implémente sessions.Transcripts sur les fichiers de Claude Code.
type Store struct {
	projectsDir   string
	poll          time.Duration
	subagentFresh time.Duration
	chefMaxLine   int // taille de ligne de ReadChef (0 : chefMaxLine) ; les tests la réduisent

	mu     sync.Mutex
	warned map[string]bool // chemins déjà signalés (meta.json inconnu, dossier illisible)

	restMu    sync.Mutex
	restCache restCache // le repos de la dernière session lue (le chef)
}

var (
	_ sessions.Transcripts = (*Store)(nil)
	_ sessions.RestReader  = (*Store)(nil)
)

const defaultPoll = 250 * time.Millisecond

// New cherche les transcripts sous projectsDir (~/.claude/projects en production) et relit
// la fin du fichier toutes les poll (250 ms si poll <= 0). Un sous-agent dont le jsonl n'a pas
// bougé depuis subagentFresh n'est plus en cours.
func New(projectsDir string, poll, subagentFresh time.Duration) *Store {
	return &Store{projectsDir: projectsDir, poll: poll, subagentFresh: subagentFresh}
}

func (s *Store) Follow(ctx context.Context, id sessions.SessionID, opt sessions.FollowOptions, emit func(sessions.Event) error) error { //nolint:gocognit // rotation, troncature et attente du fichier sont liées : les séparer disperserait la boucle
	path, err := findTranscript(s.projectsDir, id)
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}

	from := opt.From
	if from > info.Size() {
		if err := emit(sessions.Event{Kind: sessions.KindReset}); err != nil {
			return err
		}
		from = 0
	}
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return err
	}

	start := time.Now()
	t := &tail{r: bufio.NewReaderSize(f, 1<<20), pos: from, id: id}
	slog.Info("suivi ouvert", "session", id, "offset", from)
	defer func() {
		slog.Info("suivi fermé", "session", id, "offset", t.pos, "durée", time.Since(start))
	}()

	if err := t.backlog(ctx, opt.Backlog, emit); err != nil {
		return cancelledIsNil(ctx, err)
	}
	if err := t.emitModel(emit); err != nil {
		return err
	}
	poll := s.poll
	if poll <= 0 {
		poll = defaultPoll
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	reopenWarned := false
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if reason := rotation(path, info, t); reason != "" {
				nf, ninfo, err := reopen(path)
				if err != nil {
					if !errors.Is(err, fs.ErrNotExist) && !reopenWarned {
						slog.Warn("réouverture du transcript impossible, nouvel essai au prochain tick", "session", id, "err", err)
						reopenWarned = true
					}
					continue
				}
				reopenWarned = false
				slog.Warn("transcript tronqué ou remplacé, relecture depuis le début", "session", id, "raison", reason)
				if err := emit(sessions.Event{Kind: sessions.KindReset}); err != nil {
					_ = nf.Close()
					return err
				}
				_ = f.Close()
				f, info = nf, ninfo
				t = &tail{r: bufio.NewReaderSize(f, 1<<20), id: id}
				if err := t.backlog(ctx, opt.Backlog, emit); err != nil {
					return cancelledIsNil(ctx, err)
				}
				if err := t.emitModel(emit); err != nil {
					return err
				}
				continue
			}
			if err := t.lines(ctx, emit); err != nil {
				return cancelledIsNil(ctx, err)
			}
			if err := t.emitModel(emit); err != nil {
				return err
			}
		}
	}
}

// reopen ouvre path ; en cas d'erreur, aucun descripteur ne reste ouvert.
func reopen(path string) (*os.File, os.FileInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

// rotation dit pourquoi le fichier n'est plus celui que t lit ("" s'il l'est encore). Un chemin
// momentanément absent n'en est pas une raison : le prochain tick regardera de nouveau.
// Détection au mieux : un fichier tronqué puis regrandi au-delà de t.pos dans un même tick passe
// inaperçu, les lignes non lues d'un fichier remplacé sont perdues, et un chemin supprimé laisse
// le suivi sur l'ancien fichier.
func rotation(path string, opened os.FileInfo, t *tail) string {
	cur, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if !os.SameFile(opened, cur) {
		return "remplacé"
	}
	if cur.Size() < t.pos+int64(len(t.partial)) {
		return "tronqué"
	}
	return ""
}

// cancelledIsNil : l'annulation de ctx, vue pendant une lecture, n'est pas une erreur de Follow.
func cancelledIsNil(ctx context.Context, err error) error {
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return nil
	}
	return err
}

// tail lit un fichier par lignes complètes en tenant l'offset à la main.
type tail struct {
	r       *bufio.Reader
	pos     int64  // octet qui suit la dernière ligne complète lue
	partial []byte // début de la ligne en cours d'écriture
	warned  bool
	id      sessions.SessionID

	// Modèle et effort de la dernière réponse lue, et ce qui en a déjà été émis.
	current, sent modelState
}

type modelState struct{ model, effort string }

// emitModel émet le modèle actuel s'il a changé depuis le dernier envoi. Le backlog ne garde que
// les derniers événements : le modèle d'une réponse plus ancienne n'y serait plus. Une reprise à
// From > 0 ne relit pas le début : rien n'est émis avant la prochaine réponse, le client garde
// le modèle qu'il a déjà.
func (t *tail) emitModel(emit func(sessions.Event) error) error {
	if t.current == t.sent || t.current.model == "" {
		return nil
	}
	t.sent = t.current
	return emit(sessions.Event{Kind: sessions.KindModel, Model: t.current.model, Effort: t.current.effort})
}

// observeModel retient le modèle et l'effort d'une ligne de réponse ; les réponses synthétiques
// de Claude Code (« <synthetic> ») ne comptent pas.
func (t *tail) observeModel(line []byte) {
	if !bytes.Contains(line, []byte(`"type":"assistant"`)) {
		return
	}
	var l struct {
		Type          string `json:"type"`
		Effort        string `json:"effort"`
		PerTurnEffort string `json:"perTurnEffort"`
		Message       struct {
			Model string `json:"model"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &l) != nil || l.Type != "assistant" || l.Message.Model == "" || strings.HasPrefix(l.Message.Model, "<") {
		return
	}
	// Certaines lignes n'ont que perTurnEffort.
	t.current = modelState{model: l.Message.Model, effort: cmp.Or(l.Effort, l.PerTurnEffort)}
}

// lines appelle fn pour chaque ligne complète disponible, jusqu'à la fin du fichier.
func (t *tail) lines(ctx context.Context, fn func(ev sessions.Event) error) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		chunk, err := t.r.ReadBytes('\n')
		t.partial = append(t.partial, chunk...)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		line := t.partial
		t.partial = nil
		t.pos += int64(len(line))
		t.observeModel(line)
		for _, ev := range parseLine(bytes.TrimRight(line, "\r\n"), t.pos) {
			if ev.Kind == sessions.KindUnknown {
				t.warnUnknown(line)
			}
			if err := fn(ev); err != nil {
				return err
			}
		}
	}
}

func (t *tail) warnUnknown(line []byte) {
	if t.warned {
		return
	}
	t.warned = true
	var head struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(line, &head)
	slog.Warn("ligne de transcript illisible", "session", t.id, "type", head.Type)
}

// backlog lit jusqu'à la fin et n'émet que les n derniers événements, précédés de truncated si
// des plus anciens sont sautés. Un tampon circulaire borne la mémoire.
func (t *tail) backlog(ctx context.Context, n int, emit func(sessions.Event) error) error {
	n = max(n, 0)
	ring := make([]sessions.Event, 0, n)
	next, total := 0, 0
	err := t.lines(ctx, func(ev sessions.Event) error {
		total++
		switch {
		case n == 0:
		case len(ring) < n:
			ring = append(ring, ev)
		default:
			ring[next] = ev
			next = (next + 1) % n
		}
		return nil
	})
	if err != nil {
		return err
	}
	if total > len(ring) {
		if err := emit(sessions.Event{Kind: sessions.KindTruncated, Skipped: total - len(ring)}); err != nil {
			return err
		}
	}
	for i := range ring {
		if err := emit(ring[(next+i)%len(ring)]); err != nil {
			return err
		}
	}
	return nil
}
