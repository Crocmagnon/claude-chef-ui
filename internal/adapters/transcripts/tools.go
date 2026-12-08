package transcripts

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	redactMax   = 16 * detailMax // octets masqués avant la coupe : une entrée géante ne coûte pas plus
)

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

	call := sessions.ToolCall{Name: name, Detail: cutBytes(maskedInput(input), detailMax, detailMark)}
	var summary string
	switch name {
	case "Bash":
		command := str("command")
		summary = firstLine(str("description"))
		if summary == "" {
			summary = command
		}
		call.Detail = maskedDetail(command)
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
	case "AskUserQuestion":
		summary = firstQuestion(fields)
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
		if summary == "" {
			summary = shapeArgs(fields)
		}
	}
	call.Summary = cutRunes(firstLine(redact(cutBytes(summary, redactMax, ""))), summaryMax)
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

// shapeArgs rend jusqu'à trois arguments tableau ou objet sous la forme « clé[n] » ou « clé{} » :
// à défaut de scalaire, le résumé dit au moins ce que l'appel porte.
func shapeArgs(fields []field) string {
	var parts []string
	for _, f := range fields {
		if len(parts) == mcpArgsMax {
			break
		}
		var list []json.RawMessage
		var obj map[string]json.RawMessage
		switch {
		case json.Unmarshal(f.value, &list) == nil && list != nil:
			parts = append(parts, fmt.Sprintf("%s[%d]", f.key, len(list)))
		case json.Unmarshal(f.value, &obj) == nil && obj != nil:
			parts = append(parts, f.key+"{}")
		}
	}
	return strings.Join(parts, " ")
}

// firstQuestion rend la première question d'AskUserQuestion, suivie de « (+N) » pour les autres.
func firstQuestion(fields []field) string {
	for _, f := range fields {
		if f.key != "questions" {
			continue
		}
		var qs []struct {
			Question string `json:"question"`
		}
		if json.Unmarshal(f.value, &qs) != nil || len(qs) == 0 {
			return ""
		}
		q := firstLine(qs[0].Question)
		if q != "" && len(qs) > 1 {
			q += fmt.Sprintf(" (+%d)", len(qs)-1)
		}
		return q
	}
	return ""
}

// maskedDetail masque les identifiants avant de couper à detailMax : un jeton à cheval sur la
// coupe ne reste pas à moitié visible.
func maskedDetail(s string) string {
	return cutBytes(redact(cutBytes(s, redactMax, "")), detailMax, detailMark)
}

// maskedInput rend l'entrée en JSON indenté, entière, dont chaque texte est masqué une fois
// décodé (un guillemet y est écrit \" dans le JSON, ce que les expressions de redact ne lisent
// pas) ; l'ordre des champs est gardé. La coupe vient après le masquage.
func maskedInput(input json.RawMessage) string {
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.UseNumber()
	var compact bytes.Buffer
	if len(input) == 0 || !maskValue(dec, &compact, "") || dec.More() {
		return redact(cutBytes(string(input), redactMax, ""))
	}
	var b bytes.Buffer
	if json.Indent(&b, compact.Bytes(), "", "  ") != nil {
		return redact(cutBytes(string(input), redactMax, ""))
	}
	return b.String()
}

// redactUnderKey masque un texte avec le nom de sa clé pour contexte : le secret peut n'être que
// dans la valeur (`"password": "x"`). Sans clé, ou si le masquage touche à la clé, le texte seul.
func redactUnderKey(key, value string) string {
	if key == "" {
		return redact(value)
	}
	prefix := key + ": "
	if masked := redact(prefix + value); strings.HasPrefix(masked, prefix) {
		return strings.TrimPrefix(masked, prefix)
	}
	return redact(value)
}

// maskValue recopie la prochaine valeur JSON de dec dans out, ses textes masqués ; faux si le JSON
// est invalide.
func maskValue(dec *json.Decoder, out *bytes.Buffer, key string) bool {
	tok, err := dec.Token()
	if err != nil {
		return false
	}
	switch t := tok.(type) {
	case json.Delim:
		closing := byte('}')
		if t == '[' {
			closing = ']'
		}
		out.WriteByte(byte(t))
		for first := true; dec.More(); first = false {
			if !first {
				out.WriteByte(',')
			}
			childKey := key
			if t == '{' {
				k, err := dec.Token()
				if err != nil {
					return false
				}
				s, ok := k.(string)
				if !ok {
					return false
				}
				childKey = s
				writeJSONString(out, childKey)
				out.WriteByte(':')
			}
			if !maskValue(dec, out, childKey) {
				return false
			}
		}
		if _, err := dec.Token(); err != nil {
			return false
		}
		out.WriteByte(closing)
	case string:
		writeJSONString(out, redactUnderKey(key, cutBytes(t, redactMax, "")))
	case json.Number:
		out.WriteString(t.String())
	case bool:
		fmt.Fprint(out, t)
	default:
		out.WriteString("null")
	}
	return true
}

// writeJSONString écrit s en JSON sans échapper « < », « > », « & », U+2028 ni U+2029, comme
// json.Indent le fait pour un texte qu'il recopie.
func writeJSONString(out *bytes.Buffer, s string) {
	out.WriteByte('"')
	for _, part := range strings.SplitAfter(s, "\u2028") {
		for i, sub := range strings.Split(part, "\u2029") {
			if i > 0 {
				out.WriteString("\u2029")
			}
			var b bytes.Buffer
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			enc.Encode(strings.TrimSuffix(sub, "\u2028")) //nolint:errcheck // un texte s'encode toujours
			out.Write(b.Bytes()[1 : b.Len()-2])
			if strings.HasSuffix(sub, "\u2028") {
				out.WriteString("\u2028")
			}
		}
	}
	out.WriteByte('"')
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
