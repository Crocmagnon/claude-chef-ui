package transcripts

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

const (
	compactedText = "— conversation compactée —"
	taskDoneText  = "— tâche terminée —"
)

var ansiCSI = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)

type rawLine struct {
	Type                      string `json:"type"`
	Timestamp                 string `json:"timestamp"`
	IsMeta                    bool   `json:"isMeta"`
	IsCompactSummary          bool   `json:"isCompactSummary"`
	IsVisibleInTranscriptOnly bool   `json:"isVisibleInTranscriptOnly"`
	ThinkingDisplay           string `json:"thinkingDisplay"`
	Message                   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	// Décodé seulement pour type == "attachment" : un autre format ne fait pas échouer la ligne.
	Attachment json.RawMessage `json:"attachment"`
}

type queuedCommand struct {
	Type   string          `json:"type"`
	Prompt json.RawMessage `json:"prompt"`
	Origin struct {
		Kind string `json:"kind"`
	} `json:"origin"`
}

type block struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Thinking string `json:"thinking"`
	Name     string `json:"name"`
}

// parseLine rend ok=false pour une ligne qui ne s'affiche pas. offset est l'octet qui suit la ligne.
func parseLine(line []byte, offset int64) (ev sessions.Event, ok bool) {
	var raw rawLine
	if err := json.Unmarshal(line, &raw); err != nil {
		return sessions.Event{Kind: "unknown", Offset: offset}, true
	}
	if raw.Type == "attachment" {
		return parseQueuedPrompt(raw, offset)
	}
	if raw.Type != "user" && raw.Type != "assistant" {
		return sessions.Event{}, false
	}
	if raw.Type == "user" && (raw.IsMeta || raw.IsVisibleInTranscriptOnly) {
		return sessions.Event{}, false
	}
	at, _ := time.Parse(time.RFC3339, raw.Timestamp)
	if raw.Type == "user" && raw.IsCompactSummary {
		return sessions.Event{Kind: "tool", At: at, Text: compactedText, Offset: offset}, true
	}

	blocks, ok := decodeContent(raw.Message.Content)
	if !ok {
		return sessions.Event{Kind: "unknown", At: at, Offset: offset}, true
	}

	var parts []string
	hasText, hasTool := false, false
	for _, b := range blocks {
		switch {
		case b.Type == "text" && b.Text != "":
			hasText = true
			parts = append(parts, b.Text)
		// En mode "updates", le terminal affiche le texte des blocs thinking comme un message.
		case b.Type == "thinking" && raw.Type == "assistant" && b.Thinking != "" && raw.ThinkingDisplay == "updates":
			hasText = true
			parts = append(parts, b.Thinking)
		case b.Type == "tool_use" && raw.Type == "assistant":
			hasTool = true
			parts = append(parts, "→ "+b.Name)
		}
	}
	text := strings.Join(parts, "\n")
	if raw.Type == "user" && hasText {
		if kind, t, tagged := parseTagged(text); tagged {
			if kind == "" {
				return sessions.Event{}, false
			}
			return sessions.Event{Kind: sessions.EventKind(kind), At: at, Text: t, Offset: offset}, true
		}
	}
	switch {
	case hasText:
		return sessions.Event{Kind: sessions.EventKind(raw.Type), At: at, Text: text, Offset: offset}, true
	case hasTool:
		return sessions.Event{Kind: "tool", At: at, Text: text, Offset: offset}, true
	}
	return sessions.Event{}, false
}

// tagContent rend le contenu de la première balise <tag>…</tag> de text ; ok=false sans ouverture
// ou sans fermeture.
func tagContent(text, tag string) (string, bool) {
	_, after, found := strings.Cut(text, "<"+tag+">")
	if !found {
		return "", false
	}
	content, _, found := strings.Cut(after, "</"+tag+">")
	return content, found
}

// parseTagged reconnaît les lignes user que Claude Code écrit sous forme de balises. tagged=false :
// ce n'est pas une ligne à balises connue, elle reste un message user. tagged avec kind vide :
// la ligne ne s'affiche pas.
func parseTagged(text string) (kind, out string, tagged bool) {
	clean := func(s string) string { return strings.TrimSpace(ansiCSI.ReplaceAllString(s, "")) }
	switch {
	case strings.HasPrefix(text, "<task-notification>"):
		if _, ok := tagContent(text, "task-notification"); !ok {
			return "", "", false
		}
		if summary, ok := tagContent(text, "summary"); ok {
			return "tool", strings.TrimSpace(summary), true
		}
		return "tool", taskDoneText, true
	case strings.HasPrefix(text, "<bash-input>"):
		cmd, ok := tagContent(text, "bash-input")
		if !ok {
			return "", "", false
		}
		return "user", "! " + cmd, true
	case strings.HasPrefix(text, "<bash-stdout>"):
		stdout, ok := tagContent(text, "bash-stdout")
		if !ok {
			return "", "", false
		}
		stderr, _ := tagContent(text, "bash-stderr")
		var parts []string
		for _, p := range []string{clean(stdout), clean(stderr)} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		if len(parts) == 0 {
			return "", "", true
		}
		return "tool", strings.Join(parts, "\n"), true
	case strings.HasPrefix(text, "<command-name>"):
		name, ok := tagContent(text, "command-name")
		if !ok {
			return "", "", false
		}
		args, _ := tagContent(text, "command-args")
		return "user", strings.TrimSpace(name + " " + args), true
	case strings.HasPrefix(text, "<local-command-stdout>"):
		stdout, ok := tagContent(text, "local-command-stdout")
		if !ok {
			return "", "", false
		}
		if stdout = clean(stdout); stdout == "" {
			return "", "", true
		}
		return "tool", stdout, true
	}
	return "", "", false
}

// decodeContent lit un contenu de message : une chaîne ou une liste de blocs.
func decodeContent(content json.RawMessage) ([]block, bool) {
	if string(content) == "null" {
		return nil, false
	}
	var s string
	if json.Unmarshal(content, &s) == nil {
		return []block{{Type: "text", Text: s}}, true
	}
	var blocks []block
	if json.Unmarshal(content, &blocks) != nil {
		return nil, false
	}
	return blocks, true
}

// parseQueuedPrompt rend un message que l'utilisateur a tapé pendant un tour : Claude Code
// l'enregistre comme pièce jointe queued_command, sans ligne user.
func parseQueuedPrompt(raw rawLine, offset int64) (sessions.Event, bool) {
	var a queuedCommand
	if json.Unmarshal(raw.Attachment, &a) != nil || a.Type != "queued_command" || a.Origin.Kind != "human" {
		return sessions.Event{}, false
	}
	at, _ := time.Parse(time.RFC3339, raw.Timestamp)
	blocks, ok := decodeContent(a.Prompt)
	if !ok {
		return sessions.Event{Kind: "unknown", At: at, Offset: offset}, true
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	if len(parts) == 0 {
		return sessions.Event{}, false
	}
	return sessions.Event{Kind: "user", At: at, Text: strings.Join(parts, "\n"), Offset: offset}, true
}
