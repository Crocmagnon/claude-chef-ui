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

// ansiEscape reconnaît en une passe, de gauche à droite, chaque séquence d'échappement :
//   - OSC (hyperliens…) ; non terminé, ou coupé par un ESC ou un saut de ligne, il s'arrête là ;
//   - CSI (couleurs…) ;
//   - nF (intermédiaires puis finale : tput sgr0 donne ESC ( B), Fp et Fe (ESC =, ESC 7, ST
//     orphelin ESC \…). Un ESC devant une espace ou une ponctuation de 0x20 à 0x2F forme une
//     séquence nF et mange le caractère suivant, comme dans un terminal ; Fs (ESC suivi d'un
//     caractère de 0x60 à 0x7E, dont les minuscules) est exclu : ce caractère reste ;
//   - tout autre ESC, isolé, seul (un CSI malformé perd ESC [ par la branche Fe).
var ansiEscape = regexp.MustCompile(`\x1b(?:\][^\x07\x1b\n]*(?:\x07|\x1b\\)?|\[[0-?]*[ -/]*[@-~]|[ -/]+[0-~]|[0-_])?`)

func stripEscapes(s string) string {
	return ansiEscape.ReplaceAllString(s, "")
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
	// Décodés seulement quand ils servent : un autre format ne fait pas échouer la ligne.
	Attachment json.RawMessage `json:"attachment"`
	Origin     json.RawMessage `json:"origin"`
}

type queuedCommand struct {
	Type   string          `json:"type"`
	Prompt json.RawMessage `json:"prompt"`
	Origin origin          `json:"origin"`
}

// origin dit d'où vient un message que Claude Code insère dans la conversation.
type origin struct {
	Kind string `json:"kind"`
	// Pour un message d'une autre session (kind "peer") :
	Name     string          `json:"name"`
	From     string          `json:"from"`
	Body     string          `json:"body"`
	Handback json.RawMessage `json:"handback"` // présent pour le retour d'un sous-agent
}

type block struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Thinking string          `json:"thinking"`
	Name     string          `json:"name"`
	Input    json.RawMessage `json:"input"`
}

// parseLine rend les événements d'une ligne, aucun pour une ligne qui ne s'affiche pas. offset est
// l'octet qui suit la ligne : seul le dernier événement le porte, il sert d'id de reprise.
func parseLine(line []byte, offset int64) []sessions.Event {
	evs := parseEvents(line)
	if len(evs) > 0 {
		evs[len(evs)-1].Offset = offset
	}
	return evs
}

func parseEvents(line []byte) []sessions.Event {
	var raw rawLine
	if err := json.Unmarshal(line, &raw); err != nil {
		return []sessions.Event{{Kind: sessions.KindUnknown}}
	}
	if raw.Type == "attachment" {
		return parseQueuedPrompt(raw)
	}
	if raw.Type != "user" && raw.Type != "assistant" {
		return nil
	}
	at, _ := time.Parse(time.RFC3339, raw.Timestamp)
	if raw.Type == "user" && raw.IsMeta {
		var o origin
		if len(raw.Origin) == 0 || json.Unmarshal(raw.Origin, &o) != nil {
			return nil
		}
		blocks, _ := decodeContent(raw.Message.Content)
		return peerIn(o, joinText(blocks), at)
	}
	if raw.Type == "user" && raw.IsVisibleInTranscriptOnly {
		return nil
	}
	if raw.Type == "user" && raw.IsCompactSummary {
		return []sessions.Event{{Kind: sessions.KindTool, At: at, Text: compactedText}}
	}

	blocks, ok := decodeContent(raw.Message.Content)
	if !ok {
		return []sessions.Event{{Kind: sessions.KindUnknown, At: at}}
	}
	if raw.Type == "assistant" {
		return assistantEvents(blocks, raw.ThinkingDisplay == "updates", at)
	}

	text := joinText(blocks)
	if text == "" {
		return nil
	}
	if kind, t, tagged := parseTagged(text); tagged {
		if kind == "" {
			return nil
		}
		return []sessions.Event{{Kind: kind, At: at, Text: t}}
	}
	return []sessions.Event{{Kind: sessions.KindUser, At: at, Text: text}}
}

// joinText rend le texte des blocs text, séparés par un saut de ligne.
func joinText(blocks []block) string {
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// assistantEvents suit l'ordre des blocs : un événement assistant par suite de textes, un tool par
// suite d'appels, un peer-out par SendMessage.
func assistantEvents(blocks []block, showThinking bool, at time.Time) []sessions.Event {
	var evs []sessions.Event
	var text []string
	var tools []sessions.ToolCall
	flush := func() {
		if len(text) > 0 {
			evs = append(evs, sessions.Event{Kind: sessions.KindAssistant, At: at, Text: strings.Join(text, "\n")})
			text = nil
		}
		if len(tools) > 0 {
			evs = append(evs, sessions.Event{Kind: sessions.KindTool, At: at, Tools: tools})
			tools = nil
		}
	}
	for _, b := range blocks {
		switch {
		case b.Type == "text" && b.Text != "":
			if len(tools) > 0 {
				flush()
			}
			text = append(text, b.Text)
		// En mode "updates", le terminal affiche le texte des blocs thinking comme un message.
		case b.Type == "thinking" && b.Thinking != "" && showThinking:
			if len(tools) > 0 {
				flush()
			}
			text = append(text, b.Thinking)
		case b.Type == "tool_use":
			var msg struct{ To, Message, Summary string }
			if b.Name == "SendMessage" && json.Unmarshal(b.Input, &msg) == nil && msg.Message != "" {
				flush()
				summary := oneLine(msg.Summary)
				if summary == "" {
					summary = oneLine(msg.Message)
				}
				evs = append(evs, sessions.Event{Kind: sessions.KindPeerOut, At: at, Peer: msg.To, Text: msg.Message, Summary: summary})
				continue
			}
			if len(text) > 0 {
				flush()
			}
			tools = append(tools, summarize(b.Name, b.Input))
		}
	}
	flush()
	return evs
}

// peerTags : balises qui entourent un message d'une autre session, derrière une phrase d'introduction.
var peerTags = []string{"cross-session-message", "agent-message"}

// peerIn rend le message d'une autre session (ou le retour d'un sous-agent), rien pour une autre
// origine ou un message sans texte sûr.
func peerIn(o origin, text string, at time.Time) []sessions.Event {
	if o.Kind != "peer" {
		return nil
	}
	h := string(o.Handback)
	handback := h != "" && h != "null" && h != "false"
	body := o.Body
	if strings.TrimSpace(body) == "" {
		body = taggedBody(text)
	}
	body, notes := peerBody(body, handback)
	if body == "" {
		return nil
	}
	peer := o.Name
	if peer == "" {
		peer = o.From
	}
	return []sessions.Event{{
		Kind: sessions.KindPeerIn, At: at, Peer: peer, Text: body, Summary: oneLine(body),
		Handback: handback, Notes: notes,
	}}
}

// taggedBody rend le contenu de la première balise de peerTags trouvée dans text ; la fermante est
// cherchée à la fin : le message peut citer lui-même la balise.
func taggedBody(text string) string {
	for _, tag := range peerTags {
		_, rest, ok := strings.Cut(text, "<"+tag)
		if !ok {
			continue
		}
		_, rest, ok = strings.Cut(rest, ">")
		if !ok {
			continue
		}
		if inner, _, ok := cutLast(rest, "</"+tag+">"); ok {
			return strings.TrimSpace(inner)
		}
	}
	return ""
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

// parseQueuedPrompt rend un message que l'utilisateur a tapé pendant un tour, une notification de
// tâche terminée ou un message d'une autre session : Claude Code les enregistre comme pièce jointe
// queued_command, sans ligne user.
func parseQueuedPrompt(raw rawLine) []sessions.Event {
	var a queuedCommand
	if json.Unmarshal(raw.Attachment, &a) != nil || a.Type != "queued_command" {
		return nil
	}
	switch a.Origin.Kind {
	case "human", "task-notification", "peer":
	default:
		return nil
	}
	at, _ := time.Parse(time.RFC3339, raw.Timestamp)
	blocks, ok := decodeContent(a.Prompt)
	if a.Origin.Kind == "peer" {
		return peerIn(a.Origin, joinText(blocks), at)
	}
	if !ok {
		return []sessions.Event{{Kind: sessions.KindUnknown, At: at}}
	}
	text := joinText(blocks)
	if a.Origin.Kind == "task-notification" {
		if !strings.HasPrefix(text, "<task-notification>") {
			return nil
		}
		kind, t, tagged := parseTagged(text)
		if !tagged || kind == "" {
			return nil
		}
		return []sessions.Event{{Kind: kind, At: at, Text: t}}
	}
	if text == "" {
		return nil
	}
	return []sessions.Event{{Kind: sessions.KindUser, At: at, Text: text}}
}
