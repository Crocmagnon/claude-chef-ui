package transcripts

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/tokens"
)

// TokenSource lit l'usage de tokens des transcripts de projectsDir (…/<projet>/<id>.jsonl et leurs
// sous-agents …/<projet>/<id>/subagents/agent-*.jsonl).
type TokenSource struct{ projectsDir string }

// NewTokenSource crée la source.
func NewTokenSource(projectsDir string) TokenSource { return TokenSource{projectsDir} }

var _ tokens.Source = TokenSource{}

// Sessions rend les sessions dont un fichier a été modifié depuis since ; le tri des requêtes par
// date est laissé à tokens.Build.
func (s TokenSource) Sessions(ctx context.Context, since time.Time) ([]tokens.Session, error) {
	projects, err := os.ReadDir(s.projectsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []tokens.Session
	for _, p := range projects {
		files, err := os.ReadDir(filepath.Join(s.projectsDir, p.Name()))
		if err != nil {
			continue
		}
		for _, f := range files {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			id, ok := strings.CutSuffix(f.Name(), ".jsonl")
			if !ok || f.IsDir() {
				continue
			}
			dir := filepath.Join(s.projectsDir, p.Name())
			sess, ok, err := readSession(filepath.Join(dir, f.Name()), filepath.Join(dir, id, "subagents"), id, since)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, sess)
			}
		}
	}
	return out, nil
}

func readSession(path, subDir, id string, since time.Time) (tokens.Session, bool, error) {
	sess := tokens.Session{ID: id}
	var active bool
	name, reqs, err := readUsage(path, since)
	if err != nil {
		return sess, false, err
	}
	sess.Name, sess.Main.Requests = name, reqs
	active = len(reqs) > 0
	entries, _ := os.ReadDir(subDir) // pas de sous-agents : dossier absent
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "agent-") || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		_, reqs, err := readUsage(filepath.Join(subDir, e.Name()), since)
		if err != nil {
			return sess, false, err
		}
		if len(reqs) == 0 {
			continue
		}
		active = true
		sess.Subagents = append(sess.Subagents, tokens.Transcript{
			Description: subagentDescription(filepath.Join(subDir, strings.TrimSuffix(e.Name(), ".jsonl")+".meta.json")),
			Requests:    reqs,
		})
	}
	return sess, active, nil
}

func subagentDescription(metaPath string) string {
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return ""
	}
	var m struct {
		Description string `json:"description"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	return m.Description
}

type usageLine struct {
	Type      string    `json:"type"`
	AgentName string    `json:"agentName"`
	Timestamp time.Time `json:"timestamp"`
	Message   struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage struct {
			Input         int64 `json:"input_tokens"`
			Output        int64 `json:"output_tokens"`
			CacheCreation int64 `json:"cache_creation_input_tokens"`
			CacheRead     int64 `json:"cache_read_input_tokens"`
			Creation      struct {
				W5m int64 `json:"ephemeral_5m_input_tokens"`
				W1h int64 `json:"ephemeral_1h_input_tokens"`
			} `json:"cache_creation"`
		} `json:"usage"`
	} `json:"message"`
}

// readUsage rend le nom de la session (dernier « agent-name ») et ses requêtes, toutes dates ; un
// fichier non modifié depuis since est sauté (nom compris : le relevé ne l'utilise pas).
// Une réponse écrite en plusieurs lignes (un bloc par ligne) partage son message.id : on garde
// une requête par id, avec le plus grand de chaque compteur, car les premières lignes portent
// parfois un compte de sortie partiel.
func readUsage(path string, since time.Time) (string, []tokens.Request, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err == nil && info.ModTime().Before(since) {
		return "", nil, nil // rien n'y a été écrit depuis since
	}
	var name string
	index := map[string]int{}
	var reqs []tokens.Request
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		raw := sc.Bytes()
		isAgent := bytes.Contains(raw, []byte(`"type":"agent-name"`))
		if !isAgent && !bytes.Contains(raw, []byte(`"usage"`)) {
			continue
		}
		var l usageLine
		if json.Unmarshal(raw, &l) != nil {
			continue
		}
		if isAgent && l.Type == "agent-name" {
			name = l.AgentName
			continue
		}
		if l.Type != "assistant" || l.Message.Model == "" || strings.HasPrefix(l.Message.Model, "<") {
			continue
		}
		u := l.Message.Usage
		usage := tokens.Usage{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead,
			CacheWrite5m: u.Creation.W5m, CacheWrite1h: u.Creation.W1h}
		if usage.CacheWrite5m+usage.CacheWrite1h == 0 {
			usage.CacheWrite5m = u.CacheCreation
		}
		r := tokens.Request{Model: l.Message.Model, At: l.Timestamp, Usage: usage}
		i, dup := index[l.Message.ID]
		if l.Message.ID == "" || !dup {
			if l.Message.ID != "" {
				index[l.Message.ID] = len(reqs)
			}
			reqs = append(reqs, r)
			continue
		}
		reqs[i].Usage = maxUsage(reqs[i].Usage, usage)
	}
	return name, reqs, sc.Err()
}

func maxUsage(a, b tokens.Usage) tokens.Usage {
	return tokens.Usage{Input: max(a.Input, b.Input), Output: max(a.Output, b.Output),
		CacheWrite5m: max(a.CacheWrite5m, b.CacheWrite5m), CacheWrite1h: max(a.CacheWrite1h, b.CacheWrite1h),
		CacheRead: max(a.CacheRead, b.CacheRead)}
}
