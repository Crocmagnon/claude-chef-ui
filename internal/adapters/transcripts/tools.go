package transcripts

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

const (
	summaryMax  = 160  // caractères
	mcpValueMax = 40   // caractères
	mcpArgsMax  = 3    // arguments
	detailMax   = 4096 // octets
	cutMark     = "…"
	detailMark  = "… (tronqué)"
)

var (
	authHeader  = regexp.MustCompile(`(?i)(\bauthorization\s*[:=]\s*)(?:(?:bearer|basic|token|digest)\s+)?[^\s'"]+`)
	bearerToken = regexp.MustCompile(`(?i)(\bbearer\s+)[^\s'"]+`)
)

// maskCredentials cache la valeur d'un en-tête Authorization et tout jeton après « Bearer » dans
// une commande, que la page affiche à qui ouvre le transcript.
func maskCredentials(command string) string {
	command = authHeader.ReplaceAllString(command, "${1}***")
	return bearerToken.ReplaceAllString(command, "${1}***")
}

// field est un argument d'outil ; l'ordre de l'entrée JSON est gardé.
type field struct {
	key   string
	value json.RawMessage
}

// summarize rend la ligne de résumé d'un appel d'outil, comme le terminal, et son détail complet.
func summarize(name string, input json.RawMessage) sessions.ToolCall {
	fields := inputFields(input)
	str := func(key string) string {
		for _, f := range fields {
			if f.key == key {
				var s string
				if json.Unmarshal(f.value, &s) == nil {
					return s
				}
			}
		}
		return ""
	}
	join := func(head, sep, v, end string) string {
		if v == "" {
			return head
		}
		return head + sep + v + end
	}

	call := sessions.ToolCall{Name: name, Detail: indented(input)}
	var summary string
	switch name {
	case "Bash":
		command := maskCredentials(str("command"))
		summary = firstLine(str("description"))
		if summary == "" {
			summary = command
		}
		call.Detail = cutBytes(command, detailMax, detailMark)
	case "Read", "Write", "Edit", "NotebookEdit":
		summary = str("file_path")
		if summary == "" {
			summary = str("notebook_path")
		}
	case "Grep", "Glob":
		summary = join(str("pattern"), " dans ", str("path"), "")
	case "WebFetch":
		summary = str("url")
	case "WebSearch", "ToolSearch":
		summary = str("query")
	case "Agent", "Task":
		summary = join(firstLine(str("description")), " (", firstLine(str("subagent_type")), ")")
	case "Skill":
		summary = str("skill")
	default:
		if server, tool, ok := strings.Cut(strings.TrimPrefix(name, "mcp__"), "__"); ok && strings.HasPrefix(name, "mcp__") {
			call.Name = server + " · " + tool
			summary = scalarArgs(fields)
		} else {
			for _, f := range fields {
				if s := str(f.key); s != "" {
					summary = s
					break
				}
			}
		}
	}
	call.Summary = cutRunes(firstLine(summary), summaryMax)
	return call
}

// inputFields rend les arguments d'un objet JSON dans leur ordre ; rien pour une autre valeur.
func inputFields(input json.RawMessage) []field {
	dec := json.NewDecoder(bytes.NewReader(input))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	var fields []field
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return fields
		}
		key, _ := tok.(string)
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			return fields
		}
		fields = append(fields, field{key, v})
	}
	return fields
}

// scalarArgs rend jusqu'à trois arguments scalaires (texte, nombre, booléen) en clé=valeur.
func scalarArgs(fields []field) string {
	var parts []string
	for _, f := range fields {
		if len(parts) == mcpArgsMax {
			break
		}
		var v any
		if json.Unmarshal(f.value, &v) != nil {
			continue
		}
		var s string
		switch x := v.(type) {
		case string:
			s = firstLine(x)
		case float64, bool:
			s = string(f.value)
		default:
			continue
		}
		parts = append(parts, f.key+"="+cutRunes(s, mcpValueMax))
	}
	return strings.Join(parts, " ")
}

func indented(input json.RawMessage) string {
	var b bytes.Buffer
	if len(input) == 0 || json.Indent(&b, input, "", "  ") != nil {
		return cutBytes(string(input), detailMax, detailMark)
	}
	return cutBytes(b.String(), detailMax, detailMark)
}

// firstLine rend la première ligne non vide de s ; une fin de ligne est \r, \n, U+0085, U+2028
// ou U+2029.
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n\u0085  "); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// cutRunes coupe s à n caractères, « … » compris.
func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + cutMark
}

// cutBytes coupe s à n octets au plus, sur une frontière de caractère, puis ajoute mark.
func cutBytes(s string, n int, mark string) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + mark
}
