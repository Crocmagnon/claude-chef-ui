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
type TokenSource struct {
	projectsDir string
	maxLine     int // taille de ligne au-delà de laquelle un fichier est sauté ; les tests la réduisent
}

// NewTokenSource crée la source.
func NewTokenSource(projectsDir string) TokenSource {
	return TokenSource{projectsDir: projectsDir, maxLine: 64 << 20}
}

var _ tokens.Source = TokenSource{}

// Sessions rend les sessions dont un fichier a été modifié depuis since, avec toutes les requêtes
// de ces fichiers : tokens.Build garde celles d'après since. Un fichier illisible (supprimé
// pendant la lecture, ligne trop longue) est sauté et rendu dans skipped, avec la cause.
func (s TokenSource) Sessions(ctx context.Context, since time.Time) (sessions []tokens.Session, skipped []string, err error) {
	seen := map[string]bool{}
	projects, err := os.ReadDir(s.projectsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, p := range projects {
		dir := filepath.Join(s.projectsDir, p.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, f := range files {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			id, ok := strings.CutSuffix(f.Name(), ".jsonl")
			if !ok || f.IsDir() {
				continue
			}
			sess, active, skips := s.readSession(filepath.Join(dir, f.Name()), filepath.Join(dir, id, "subagents"), id, since, seen)
			skipped = append(skipped, skips...)
			if active {
				sessions = append(sessions, sess)
			}
		}
	}
	return sessions, skipped, nil
}

// readSession lit la session et ses sous-agents ; un fichier illisible est sauté, les autres comptent.
func (s TokenSource) readSession(path, subDir, id string, since time.Time, seen map[string]bool) (sess tokens.Session, active bool, skipped []string) {
	sess = tokens.Session{ID: id}
	name, reqs, err := s.readUsage(path, since, seen)
	if err != nil {
		skipped = append(skipped, path+" : "+err.Error())
	}
	sess.Name, sess.Main.Requests = name, reqs
	active = len(reqs) > 0
	entries, _ := os.ReadDir(subDir) // pas de sous-agents : dossier absent
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "agent-") || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		subPath := filepath.Join(subDir, e.Name())
		_, reqs, err := s.readUsage(subPath, since, seen)
		if err != nil {
			skipped = append(skipped, subPath+" : "+err.Error())
		}
		if len(reqs) == 0 {
			continue
		}
		active = true
		sess.Subagents = append(sess.Subagents, tokens.Transcript{
			Description: subagentDescription(filepath.Join(subDir, strings.TrimSuffix(e.Name(), ".jsonl")+metaSuffix)),
			Requests:    reqs,
		})
	}
	return sess, active, skipped
}

func subagentDescription(metaPath string) string {
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return ""
	}
	var m subagentMeta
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
			Input         int64  `json:"input_tokens"`
			Output        int64  `json:"output_tokens"`
			CacheCreation int64  `json:"cache_creation_input_tokens"`
			CacheRead     int64  `json:"cache_read_input_tokens"`
			Speed         string `json:"speed"`
			Creation      struct {
				W5m int64 `json:"ephemeral_5m_input_tokens"`
				W1h int64 `json:"ephemeral_1h_input_tokens"`
			} `json:"cache_creation"`
		} `json:"usage"`
	} `json:"message"`
}

// readUsage rend le nom de la session (dernier « agent-name ») et ses requêtes, toutes dates ; un
// fichier non modifié depuis since est sauté.
// Une réponse écrite en plusieurs lignes (un bloc par ligne) partage son message.id : on garde
// une requête par id, avec le plus grand de chaque compteur, car les premières lignes portent
// parfois un compte de sortie partiel. Une session reprise recopie l'historique de l'autre dans
// son fichier : les id déjà dans seen (lus dans un fichier précédent) sont ignorés, et ceux de ce
// fichier y sont ajoutés. La copie va donc au premier fichier lu, dans l'ordre des noms.
func (s TokenSource) readUsage(path string, since time.Time, seen map[string]bool) (string, []tokens.Request, error) {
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
	sc.Buffer(make([]byte, 0, 1<<20), s.maxLine)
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
		// Un compteur négatif (JSON corrompu) fausserait les sommes : borné à 0.
		usage := tokens.Usage{Input: max(u.Input, 0), Output: max(u.Output, 0), CacheRead: max(u.CacheRead, 0),
			CacheWrite5m: max(u.Creation.W5m, 0), CacheWrite1h: max(u.Creation.W1h, 0)}
		if usage.CacheWrite5m+usage.CacheWrite1h == 0 {
			usage.CacheWrite5m = max(u.CacheCreation, 0)
		}
		r := tokens.Request{Model: l.Message.Model, At: l.Timestamp, Usage: usage, Fast: u.Speed == "fast"}
		i, dup := index[l.Message.ID]
		if l.Message.ID == "" || !dup {
			if seen[l.Message.ID] {
				continue
			}
			if l.Message.ID != "" {
				index[l.Message.ID] = len(reqs)
			}
			reqs = append(reqs, r)
			continue
		}
		reqs[i].Usage = maxUsage(reqs[i].Usage, usage)
	}
	if err := sc.Err(); err != nil {
		return "", nil, err // un relevé partiel du fichier tromperait : il est sauté en entier
	}
	for id := range index {
		seen[id] = true
	}
	return name, reqs, nil
}

func maxUsage(a, b tokens.Usage) tokens.Usage {
	return tokens.Usage{Input: max(a.Input, b.Input), Output: max(a.Output, b.Output),
		CacheWrite5m: max(a.CacheWrite5m, b.CacheWrite5m), CacheWrite1h: max(a.CacheWrite1h, b.CacheWrite1h),
		CacheRead: max(a.CacheRead, b.CacheRead)}
}
