package transcripts

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

const compactedText = "— conversation compactée —"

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
	switch {
	case hasText:
		return sessions.Event{Kind: sessions.EventKind(raw.Type), At: at, Text: text, Offset: offset}, true
	case hasTool:
		return sessions.Event{Kind: "tool", At: at, Text: text, Offset: offset}, true
	}
	return sessions.Event{}, false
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
