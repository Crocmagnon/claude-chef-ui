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
	Message                   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type block struct {
	Type string `json:"type"`
	Text string `json:"text"`
	Name string `json:"name"`
}

// parseLine rend ok=false pour une ligne qui ne s'affiche pas. offset est l'octet qui suit la ligne.
func parseLine(line []byte, offset int64) (ev sessions.Event, ok bool) {
	var raw rawLine
	if err := json.Unmarshal(line, &raw); err != nil {
		return sessions.Event{Kind: "unknown", Offset: offset}, true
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

	var blocks []block
	var s string
	if string(raw.Message.Content) == "null" {
		return sessions.Event{Kind: "unknown", At: at, Offset: offset}, true
	}
	if json.Unmarshal(raw.Message.Content, &s) == nil {
		blocks = []block{{Type: "text", Text: s}}
	} else if json.Unmarshal(raw.Message.Content, &blocks) != nil {
		return sessions.Event{Kind: "unknown", At: at, Offset: offset}, true
	}

	var parts []string
	hasText, hasTool := false, false
	for _, b := range blocks {
		switch {
		case b.Type == "text" && b.Text != "":
			hasText = true
			parts = append(parts, b.Text)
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
