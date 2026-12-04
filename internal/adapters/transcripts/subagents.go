package transcripts

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

var _ sessions.Subagents = (*Store)(nil)

const metaSuffix = ".meta.json"

type subagentMeta struct {
	AgentType   string `json:"agentType"`
	Description string `json:"description"`
}

// finished : champ finished présent (quelle que soit sa valeur) ou stoppedByUser vrai. Lu avant
// les autres champs, pour qu'un sous-agent fini dont le format a changé ne passe pas pour inconnu.
func finished(fields map[string]json.RawMessage) bool {
	if _, ok := fields["finished"]; ok {
		return true
	}
	var stopped bool
	return json.Unmarshal(fields["stoppedByUser"], &stopped) == nil && stopped
}

// Running cherche projectsDir/*/<id>/subagents/agent-*.meta.json. En cours : ni finished ni
// stoppedByUser, et agent-<id>.jsonl modifié depuis moins de subagentFresh (un sous-agent tué
// garde un meta.json sans finished). Seul le dossier de la session demandée est lu.
func (s *Store) Running(ctx context.Context, id sessions.SessionID) ([]sessions.Subagent, error) {
	if _, err := sessions.ParseSessionID(string(id)); err != nil {
		return nil, err
	}
	projects, err := os.ReadDir(s.projectsDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []sessions.Subagent
	for _, p := range projects {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !p.IsDir() {
			continue
		}
		dir := filepath.Join(s.projectsDir, p.Name(), string(id), "subagents")
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		for _, e := range entries {
			name := e.Name()
			if !strings.HasPrefix(name, "agent-") || !strings.HasSuffix(name, metaSuffix) {
				continue
			}
			if a, ok := s.subagent(filepath.Join(dir, name)); ok {
				out = append(out, a)
			}
		}
	}
	return out, nil
}

// subagent lit un meta.json ; ok faux si le sous-agent n'est pas en cours.
func (s *Store) subagent(metaPath string) (sessions.Subagent, bool) {
	jsonl := strings.TrimSuffix(metaPath, metaSuffix) + ".jsonl"
	info, err := os.Stat(jsonl)
	if err != nil || time.Since(info.ModTime()) >= s.subagentFresh {
		return sessions.Subagent{}, false
	}
	var a sessions.Subagent
	var fields map[string]json.RawMessage
	raw, err := os.ReadFile(metaPath)
	if err == nil {
		err = json.Unmarshal(raw, &fields)
	}
	if err == nil && finished(fields) {
		return sessions.Subagent{}, false
	}
	var meta subagentMeta
	if err == nil {
		err = json.Unmarshal(raw, &meta)
	}
	switch {
	case err != nil:
		a.Unknown = true
		s.warnUnknownMeta(metaPath, err)
	case meta.AgentType == "" && meta.Description == "":
		a.Unknown = true
		s.warnUnknownMeta(metaPath, nil)
	default:
		a.Description, a.Type = meta.Description, meta.AgentType
	}
	a.StartedAt = firstTimestamp(jsonl)
	if a.StartedAt.IsZero() {
		if mi, err := os.Stat(metaPath); err == nil {
			a.StartedAt = mi.ModTime()
		}
	}
	return a, true
}

func (s *Store) warnUnknownMeta(path string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unknownMeta[path] {
		return
	}
	if s.unknownMeta == nil {
		s.unknownMeta = map[string]bool{}
	}
	s.unknownMeta[path] = true
	attrs := []any{"fichier", path}
	if err != nil {
		attrs = append(attrs, "erreur", err)
	}
	slog.Warn("meta.json de sous-agent au format inconnu", attrs...)
}

// firstTimestamp rend l'horodatage de la première ligne du jsonl, ou zéro.
func firstTimestamp(path string) time.Time {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}
	}
	defer func() { _ = f.Close() }()
	line, err := bufio.NewReaderSize(f, 64<<10).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return time.Time{}
	}
	var head struct {
		Timestamp time.Time `json:"timestamp"`
	}
	if json.Unmarshal(line, &head) != nil {
		return time.Time{}
	}
	return head.Timestamp
}
