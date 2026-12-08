package transcripts

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

func TestSummarize(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("z", 200)
	tests := []struct {
		name, input string
		want        sessions.ToolCall
	}{
		{"Bash", `{"command":"go test ./...\ngo vet ./...","description":"Lance les tests"}`,
			sessions.ToolCall{Name: "Bash", Summary: "Lance les tests", Detail: "go test ./...\ngo vet ./..."}},
		{"Bash", `{"command":"  ls -la\nwc -l x"}`,
			sessions.ToolCall{Name: "Bash", Summary: "ls -la", Detail: "  ls -la\nwc -l x"}},
		{"Bash", `{"command":"echo ` + long + `"}`,
			sessions.ToolCall{Name: "Bash", Summary: "echo " + strings.Repeat("z", 154) + "…", Detail: "echo " + long}},
		{"Read", `{"file_path":"/src/main.go","limit":10}`,
			sessions.ToolCall{Name: "Read", Summary: "/src/main.go", Detail: "{\n  \"file_path\": \"/src/main.go\",\n  \"limit\": 10\n}"}},
		{"Write", `{"file_path":"/src/a.go","content":"package a"}`,
			sessions.ToolCall{Name: "Write", Summary: "/src/a.go", Detail: "{\n  \"file_path\": \"/src/a.go\",\n  \"content\": \"package a\"\n}"}},
		{"Edit", `{"file_path":"/src/b.go","old_string":"x","new_string":"y"}`,
			sessions.ToolCall{Name: "Edit", Summary: "/src/b.go", Detail: "{\n  \"file_path\": \"/src/b.go\",\n  \"old_string\": \"x\",\n  \"new_string\": \"y\"\n}"}},
		{"NotebookEdit", `{"file_path":"/n.ipynb"}`,
			sessions.ToolCall{Name: "NotebookEdit", Summary: "/n.ipynb", Detail: "{\n  \"file_path\": \"/n.ipynb\"\n}"}},
		{"Grep", `{"pattern":"func main","path":"/src"}`,
			sessions.ToolCall{Name: "Grep", Summary: "func main dans /src", Detail: "{\n  \"pattern\": \"func main\",\n  \"path\": \"/src\"\n}"}},
		{"Glob", `{"pattern":"**/*.go"}`,
			sessions.ToolCall{Name: "Glob", Summary: "**/*.go", Detail: "{\n  \"pattern\": \"**/*.go\"\n}"}},
		{"WebFetch", `{"url":"https://example.org/doc","prompt":"résume"}`,
			sessions.ToolCall{Name: "WebFetch", Summary: "https://example.org/doc", Detail: "{\n  \"url\": \"https://example.org/doc\",\n  \"prompt\": \"résume\"\n}"}},
		{"WebSearch", `{"query":"go generics"}`,
			sessions.ToolCall{Name: "WebSearch", Summary: "go generics", Detail: "{\n  \"query\": \"go generics\"\n}"}},
		{"Agent", `{"description":"Cherche les appels","subagent_type":"Explore","prompt":"…"}`,
			sessions.ToolCall{Name: "Agent", Summary: "Cherche les appels (Explore)", Detail: "{\n  \"description\": \"Cherche les appels\",\n  \"subagent_type\": \"Explore\",\n  \"prompt\": \"…\"\n}"}},
		{"Task", `{"description":"Relis le code"}`,
			sessions.ToolCall{Name: "Task", Summary: "Relis le code", Detail: "{\n  \"description\": \"Relis le code\"\n}"}},
		{"Skill", `{"skill":"exemple:revue"}`,
			sessions.ToolCall{Name: "Skill", Summary: "exemple:revue", Detail: "{\n  \"skill\": \"exemple:revue\"\n}"}},
		{"ToolSearch", `{"query":"select:Read","max_results":3}`,
			sessions.ToolCall{Name: "ToolSearch", Summary: "select:Read", Detail: "{\n  \"query\": \"select:Read\",\n  \"max_results\": 3\n}"}},
		{"mcp__demo_srv__list_items", `{"filter":{"a":1},"owner":"alice","limit":5,"draft":false,"extra":"x","tail":"y"}`,
			sessions.ToolCall{Name: "demo_srv · list_items", Summary: "owner=alice limit=5 draft=false",
				Detail: "{\n  \"filter\": {\n    \"a\": 1\n  },\n  \"owner\": \"alice\",\n  \"limit\": 5,\n  \"draft\": false,\n  \"extra\": \"x\",\n  \"tail\": \"y\"\n}"}},
		{"mcp__demo__get", `{"id":"` + long + `"}`,
			sessions.ToolCall{Name: "demo · get", Summary: "id=" + strings.Repeat("z", 39) + "…", Detail: "{\n  \"id\": \"" + long + "\"\n}"}},
		{"Inconnu", `{"count":3,"label":"premier texte\nsuite","other":"second"}`,
			sessions.ToolCall{Name: "Inconnu", Summary: "premier texte", Detail: "{\n  \"count\": 3,\n  \"label\": \"premier texte\\nsuite\",\n  \"other\": \"second\"\n}"}},
		{"Inconnu", `{"count":3}`,
			sessions.ToolCall{Name: "Inconnu", Summary: "", Detail: "{\n  \"count\": 3\n}"}},
		{"Read", ``, sessions.ToolCall{Name: "Read"}},
		{"B", `{"x":"0\r0"}`, sessions.ToolCall{Name: "B", Summary: "0", Detail: "{\n  \"x\": \"0\\r0\"\n}"}},
		{"B", "{\"x\":\"a\u2028b\u2029c\u0085d\"}", sessions.ToolCall{Name: "B", Summary: "a", Detail: "{\n  \"x\": \"a\u2028b\u2029c\u0085d\"\n}"}},
		{"Bash", `{"command":"make","description":"   "}`,
			sessions.ToolCall{Name: "Bash", Summary: "make", Detail: "make"}},
		{"Agent", `{"description":"Relis\nle code","subagent_type":"Explore"}`,
			sessions.ToolCall{Name: "Agent", Summary: "Relis (Explore)", Detail: "{\n  \"description\": \"Relis\\nle code\",\n  \"subagent_type\": \"Explore\"\n}"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := summarize(tc.name, json.RawMessage(tc.input)); got != tc.want {
				t.Fatalf("reçu   %#v\nattendu %#v", got, tc.want)
			}
		})
	}
}

func TestSummarizeDetailTruncated(t *testing.T) {
	t.Parallel()
	cmd := strings.Repeat("é", 3000) // 6000 octets
	got := summarize("Bash", json.RawMessage(`{"command":"`+cmd+`"}`))
	if !strings.HasSuffix(got.Detail, "… (tronqué)") {
		t.Fatalf("pas de marque de troncature : …%q", got.Detail[len(got.Detail)-20:])
	}
	body := strings.TrimSuffix(got.Detail, "… (tronqué)")
	if len(body) > 4096 || len(body) < 4094 || !utf8.ValidString(body) || !strings.HasPrefix(cmd, body) {
		t.Fatalf("détail coupé à %d octets, valide %v", len(body), utf8.ValidString(body))
	}

	in := `{"content":"` + strings.Repeat("x", 5000) + `"}`
	got = summarize("Write", json.RawMessage(in))
	if !strings.HasSuffix(got.Detail, "… (tronqué)") || len(got.Detail) > 4096+len("… (tronqué)") {
		t.Fatalf("détail JSON de %d octets", len(got.Detail))
	}
}

func TestSummarizeBashMasksCredentials(t *testing.T) {
	t.Parallel()
	tests := []struct{ command, want string }{
		{`curl -H "Authorization: Bearer abc.def-123" https://x`, `curl -H "Authorization: [masqué]" https://x`},
		{`curl -H 'authorization: Basic dXNlcjpwdw==' https://x`, `curl -H 'authorization: [masqué]' https://x`},
		{`curl -H "Authorization: Token s3cr3t" https://x`, `curl -H "Authorization: [masqué]" https://x`},
		{`curl -H "Authorization: Negotiate abc" https://x`, `curl -H "Authorization: [masqué]" https://x`},
		{`curl -H "Authorization: AWS4-HMAC-SHA256 Credential=a, Signature=b" https://x`, `curl -H "Authorization: [masqué]" https://x`},
		{`curl -H"Authorization:Bearer abc" https://x`, `curl -H"Authorization:[masqué]" https://x`},
		{`curl -H "Proxy-Authorization: Basic S3cr3t" https://x`, `curl -H "Proxy-Authorization: [masqué]" https://x`},
		{`curl -H "X-Authorization: Basic S3cr3t" https://x`, `curl -H "X-Authorization: [masqué]" https://x`},
		{`printf 'a\r\nAuthorization: Basic S3cr3t\r\n'`, `printf 'a\r\nAuthorization: [masqué]'`},
		{"cat <<EOF\nAuthorization: Basic S3cr3t\nEOF", "cat <<EOF\nAuthorization: [masqué]\nEOF"},
		{`wget --header=Authorization:\ Bearer\ abc https://x`, `wget --header=Authorization:[masqué]`},
		{`echo Bearer`, `echo Bearer`},
		{`go test ./...`, `go test ./...`},
	}
	for _, tt := range tests {
		in, _ := json.Marshal(map[string]string{"command": tt.command})
		got := summarize("Bash", in)
		if got.Detail != tt.want || got.Summary != firstLine(tt.want) {
			t.Errorf("%q : détail %q, résumé %q ; attendu %q", tt.command, got.Detail, got.Summary, tt.want)
		}
	}

	// Le secret est masqué avant la coupe : coupé d'abord, il ne lui resterait que « S3cr », trop
	// court pour que le masquage le reconnaisse.
	cmd := strings.Repeat("x ", (detailMax-12)/2) + " Bearer " + strings.Repeat("S3cr3t", 7) + strings.Repeat(" y", 100)
	in, _ := json.Marshal(map[string]string{"command": cmd})
	if got := summarize("Bash", in); strings.Contains(got.Detail, "S3cr") || !strings.HasSuffix(got.Detail, detailMark) {
		t.Errorf("jeton visible ou détail non coupé : …%q", got.Detail[len(got.Detail)-30:])
	}
}

func TestSummarizeMasksCredentialsInEveryTool(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, input string }{
		{"WebFetch", `{"url":"https://bob:S3cr3tPass@host/x","prompt":"envoie Authorization: Bearer S3cr3tS3cr3t"}`},
		{"Write", `{"file_path":"/a.sh","content":"curl -H 'Authorization: Basic S3cr3tS3cr3t' x"}`},
		{"Edit", `{"file_path":"/a.sh","old_string":"x","new_string":"export API_TOKEN=S3cr3tS3cr3t"}`},
		{"mcp__demo__get", `{"headers":{"Authorization":"Bearer S3cr3tS3cr3t"}}`},
		{"Agent", `{"description":"Authorization: Bearer S3cr3tS3cr3t","prompt":"x"}`},
		{"Skill", `{"skill":"s","args":"password=S3cr3tS3cr3t"}`},
	}
	for _, tt := range tests {
		got := summarize(tt.name, json.RawMessage(tt.input))
		if strings.Contains(got.Detail+got.Summary, "S3cr3t") {
			t.Errorf("%s : secret visible, détail %q, résumé %q", tt.name, got.Detail, got.Summary)
		}
	}

	// Masqué avant la coupe, comme pour Bash.
	in, _ := json.Marshal(map[string]string{"content": strings.Repeat("x ", 1000) + "Authorization: Bearer " + strings.Repeat("S3cr3t", 7)})
	if got := summarize("Write", in); strings.Contains(got.Detail, "S3cr3t") {
		t.Errorf("secret visible dans un détail Write")
	}
}

// Les valeurs d'un JSON d'entrée sont masquées une fois décodées : un guillemet y est écrit \" et
// une tabulation \t, ce que les expressions de redact ne lisent pas.
func TestSummarizeMasksDecodedValues(t *testing.T) {
	t.Parallel()
	values := []string{
		`PASSWORD="S3cr3t"`,
		`export API_TOKEN="S3cr3t"`,
		"password: \"S3cr3t\"\nname: x",
		`var token = "S3cr3t"`,
		`{"client_secret": "S3cr3t"}`,
		`{"password": "S3cr3t"}`,
		`Authorization: Bearer "S3cr3t"`,
		"Bearer\tS3cr3tS3cr3t",
		"x\nBearer S3cr3tS3cr3t",
		"x\nKEY=S3cr3t",
		"x\npwd=S3cr3t",
		"x\npass=S3cr3t",
		`curl -d "{\"password\": \"S3cr3t\"}" https://x`,
		`curl -H "Authorization: Bearer \"S3cr3tS3cr3t\"" https://x`,
		`echo Bearer \"S3cr3tS3cr3t\"`,
	}
	for _, v := range values {
		for _, tool := range []string{"Write", "Edit", "WebFetch", "mcp__demo__post", "Bash", "Skill"} {
			field := map[string]string{"Write": "content", "Edit": "new_string", "WebFetch": "prompt", "mcp__demo__post": "body", "Bash": "command", "Skill": "args"}[tool]
			in, _ := json.Marshal(map[string]string{field: v})
			got := summarize(tool, in)
			if strings.Contains(got.Detail+got.Summary, "S3cr3t") {
				t.Errorf("%s %q : secret visible, détail %q", tool, v, got.Detail)
			}
		}
	}
}

// Le nom de la clé fait partie du contexte : le secret peut n'être que dans la valeur.
func TestSummarizeMasksSecretCarriedByKey(t *testing.T) {
	t.Parallel()
	inputs := []string{
		`{"password":"S3cr3t"}`,
		`{"api_key":"S3cr3t"}`,
		`{"token":"S3cr3t"}`,
		`{"client_secret":"S3cr3t"}`,
		`{"env":{"GITHUB_TOKEN":"S3cr3t"}}`,
		`{"headers":{"Authorization":"Basic S3cr3t"}}`,
		`{"headers":[{"Authorization":"Basic S3cr3t"}]}`,
	}
	for _, in := range inputs {
		for _, tool := range []string{"Write", "WebFetch", "mcp__demo__post"} {
			got := summarize(tool, json.RawMessage(in))
			if strings.Contains(got.Detail+got.Summary, "S3cr3t") {
				t.Errorf("%s %s : secret visible, détail %q", tool, in, got.Detail)
			}
		}
	}
	got := summarize("mcp__demo__post", json.RawMessage(`{"note":"ok","password":"S3cr3t","count":3}`))
	if want := "{\n  \"note\": \"ok\",\n  \"password\": \"[masqué]\",\n  \"count\": 3\n}"; got.Detail != want {
		t.Errorf("détail %q, attendu %q", got.Detail, want)
	}
}

// Un outil dont les arguments sont des tableaux ou des objets n'a pas de résumé vide.
func TestSummarizeStructuredArgs(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, input, want string }{
		{"AskUserQuestion", `{"questions":[{"question":"Quel mode ?\nsuite","header":"Mode","options":[{"label":"a","description":"b"}],"multiSelect":false},{"question":"Autre ?"}]}`,
			"Quel mode ? (+1)"},
		{"AskUserQuestion", `{"questions":[{"question":"Seule ?"}]}`, "Seule ?"},
		{"AskUserQuestion", `{"questions":[]}`, ""},
		{"mcp__demo__batch", `{"batch":[{"a":1},{"a":2}],"container":{"kind":"p"},"ids":[]}`, "batch[2] container{} ids[0]"},
		{"mcp__demo__batch", `{"a":[1],"b":[2],"c":[3],"d":[4]}`, "a[1] b[1] c[1]"},
		{"mcp__demo__mixte", `{"owner":"alice","items":[1]}`, "owner=alice"},
		{"Inconnu", `{"items":["x"]}`, "items[1]"},
	}
	for _, tc := range tests {
		t.Run(tc.name+" "+tc.input, func(t *testing.T) {
			t.Parallel()
			if got := summarize(tc.name, json.RawMessage(tc.input)).Summary; got != tc.want {
				t.Fatalf("résumé %q, attendu %q", got, tc.want)
			}
		})
	}
}
