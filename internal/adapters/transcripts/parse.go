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

var (
	// Un OSC non terminé, ou coupé par un autre ESC, s'arrête là, comme dans un terminal.
	ansiOSC = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)?`)
	ansiCSI = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	// Séquences nF (intermédiaires puis finale : tput sgr0 donne ESC ( B), puis Fp et Fe (ESC =,
	// ESC 7, ST orphelin ESC \…) ; CSI et OSC sont déjà retirés. Fs (ESC suivi d'une minuscule)
	// est exclu : un ESC isolé devant une minuscule ne la mange pas. Devant une espace ou une
	// ponctuation de 0x20 à 0x2F, il forme une séquence nF et mange le caractère suivant, comme
	// dans un terminal.
	ansiTwo = regexp.MustCompile(`\x1b(?:[ -/]+[0-~]|[0-_])`)
	ansiESC = regexp.MustCompile(`\x1b`)
)

// stripEscapes retire les séquences OSC (hyperliens…), CSI (couleurs…), nF, Fp et Fe, puis tout ESC
// restant (isolé ou malformé).
func stripEscapes(s string) string {
	s = ansiOSC.ReplaceAllString(s, "")
	s = ansiCSI.ReplaceAllString(s, "")
	s = ansiTwo.ReplaceAllString(s, "")
	return ansiESC.ReplaceAllString(s, "")
}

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
		return sessions.Event{Kind: sessions.KindUnknown, Offset: offset}, true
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
		return sessions.Event{Kind: sessions.KindTool, At: at, Text: compactedText, Offset: offset}, true
	}

	blocks, ok := decodeContent(raw.Message.Content)
	if !ok {
		return sessions.Event{Kind: sessions.KindUnknown, At: at, Offset: offset}, true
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
			return sessions.Event{Kind: kind, At: at, Text: t, Offset: offset}, true
		}
	}
	switch {
	case hasText && raw.Type == "assistant":
		return sessions.Event{Kind: sessions.KindAssistant, At: at, Text: text, Offset: offset}, true
	case hasText:
		return sessions.Event{Kind: sessions.KindUser, At: at, Text: text, Offset: offset}, true
	case hasTool:
		return sessions.Event{Kind: sessions.KindTool, At: at, Text: text, Offset: offset}, true
	}
	return sessions.Event{}, false
}

// wrapped rend le contenu de text entre ouvrante et fermante ; la fermante est cherchée à la fin :
// le contenu peut citer lui-même ces balises.
func wrapped(text, open, closing string) (string, bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, open) || !strings.HasSuffix(text, closing) || len(text) < len(open)+len(closing) {
		return "", false
	}
	return text[len(open) : len(text)-len(closing)], true
}

// parseTagged reconnaît les lignes user que Claude Code écrit sous forme de balises. tagged=false :
// ce n'est pas une ligne à balises connue et complète, elle reste un message user. tagged avec kind
// vide : la ligne ne s'affiche pas.
func parseTagged(text string) (kind sessions.EventKind, out string, tagged bool) {
	clean := func(s string) string { return strings.TrimSpace(stripEscapes(s)) }
	switch {
	case strings.HasPrefix(text, "<task-notification>"):
		body, ok := wrapped(text, "<task-notification>", "</task-notification>")
		if !ok {
			return "", "", false
		}
		// <note> et <result> citent du texte libre : le résumé se cherche avant eux.
		head := body
		for _, tag := range []string{"<note>", "<result>"} {
			head, _, _ = strings.Cut(head, tag)
		}
		_, after, found := strings.Cut(head, "<summary>")
		if !found {
			return sessions.KindTool, taskDoneText, true
		}
		summary, _, closed := strings.Cut(after, "</summary>")
		if !closed {
			return "", "", false
		}
		if summary = clean(summary); summary == "" {
			summary = taskDoneText
		}
		return sessions.KindTool, summary, true
	case strings.HasPrefix(text, "<bash-input>"):
		cmd, ok := wrapped(text, "<bash-input>", "</bash-input>")
		if !ok {
			return "", "", false
		}
		return sessions.KindCommand, "! " + clean(cmd), true
	case strings.HasPrefix(text, "<bash-stdout>"):
		body, ok := wrapped(text, "<bash-stdout>", "</bash-stderr>")
		if !ok {
			return "", "", false
		}
		stdout, stderr, ok := cutLast(body, "</bash-stdout><bash-stderr>")
		if !ok {
			return "", "", false
		}
		var parts []string
		for _, p := range []string{clean(stdout), clean(stderr)} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		if len(parts) == 0 {
			return "", "", true
		}
		return sessions.KindTool, strings.Join(parts, "\n"), true
	case strings.HasPrefix(text, "<command-name>"):
		body, ok := wrapped(text, "<command-name>", "</command-args>")
		if !ok {
			return "", "", false
		}
		name, rest, ok := strings.Cut(body, "</command-name>")
		if !ok {
			return "", "", false
		}
		_, args, ok := strings.Cut(rest, "<command-args>")
		if !ok {
			return "", "", false
		}
		return sessions.KindCommand, clean(name + " " + args), true
	case strings.HasPrefix(text, "<local-command-stdout>"):
		stdout, ok := wrapped(text, "<local-command-stdout>", "</local-command-stdout>")
		if !ok {
			return "", "", false
		}
		if stdout = clean(stdout); stdout == "" {
			return "", "", true
		}
		return sessions.KindTool, stdout, true
	}
	return "", "", false
}

func cutLast(s, sep string) (before, after string, ok bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return "", "", false
	}
	return s[:i], s[i+len(sep):], true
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

// parseQueuedPrompt rend un message que l'utilisateur a tapé pendant un tour, ou une notification de
// tâche terminée : Claude Code les enregistre comme pièce jointe queued_command, sans ligne user.
func parseQueuedPrompt(raw rawLine, offset int64) (sessions.Event, bool) {
	var a queuedCommand
	if json.Unmarshal(raw.Attachment, &a) != nil || a.Type != "queued_command" || (a.Origin.Kind != "human" && a.Origin.Kind != "task-notification") {
		return sessions.Event{}, false
	}
	at, _ := time.Parse(time.RFC3339, raw.Timestamp)
	blocks, ok := decodeContent(a.Prompt)
	if !ok {
		return sessions.Event{Kind: sessions.KindUnknown, At: at, Offset: offset}, true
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
	text := strings.Join(parts, "\n")
	if a.Origin.Kind == "task-notification" {
		if !strings.HasPrefix(text, "<task-notification>") {
			return sessions.Event{}, false
		}
		kind, t, tagged := parseTagged(text)
		if !tagged {
			return sessions.Event{}, false
		}
		return sessions.Event{Kind: kind, At: at, Text: t, Offset: offset}, true
	}
	return sessions.Event{Kind: sessions.KindUser, At: at, Text: text, Offset: offset}, true
}
