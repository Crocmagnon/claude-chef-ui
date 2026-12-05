package transcripts

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

func TestSummarize(t *testing.T) {
	long := strings.Repeat("a", 200)
	tests := []struct {
		name, input string
		want        sessions.ToolCall
	}{
		{"Bash", `{"command":"go test ./...\ngo vet ./...","description":"Lance les tests"}`,
			sessions.ToolCall{Name: "Bash", Summary: "Lance les tests", Detail: "go test ./...\ngo vet ./..."}},
		{"Bash", `{"command":"  ls -la\nwc -l x"}`,
			sessions.ToolCall{Name: "Bash", Summary: "ls -la", Detail: "  ls -la\nwc -l x"}},
		{"Bash", `{"command":"echo ` + long + `"}`,
			sessions.ToolCall{Name: "Bash", Summary: "echo " + strings.Repeat("a", 154) + "…", Detail: "echo " + long}},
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
			sessions.ToolCall{Name: "demo · get", Summary: "id=" + strings.Repeat("a", 39) + "…", Detail: "{\n  \"id\": \"" + long + "\"\n}"}},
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
			if got := summarize(tc.name, json.RawMessage(tc.input)); got != tc.want {
				t.Fatalf("reçu   %#v\nattendu %#v", got, tc.want)
			}
		})
	}
}

func TestSummarizeDetailTruncated(t *testing.T) {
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
	tests := []struct{ command, want string }{
		{`curl -H "Authorization: Bearer abc.def-123" https://x`, `curl -H "Authorization: ***" https://x`},
		{`curl -H 'authorization: Basic dXNlcjpwdw==' https://x`, `curl -H 'authorization: ***' https://x`},
		{`curl -H "Authorization: Token s3cr3t" https://x`, `curl -H "Authorization: ***" https://x`},
		{`curl -H Authorization:abc https://x`, `curl -H Authorization:*** https://x`},
		{`curl -H "X-Auth: Bearer abc123" https://x`, `curl -H "X-Auth: Bearer ***" https://x`},
		{`export TOKEN="Bearer abc123"`, `export TOKEN="Bearer ***"`},
		{`echo bearer abc123 | wc`, `echo bearer *** | wc`},
		{`curl -H "Authorization: Negotiate abc" https://x`, `curl -H "Authorization: ***" https://x`},
		{`curl -H "Authorization: AWS4-HMAC-SHA256 Credential=a, Signature=b" https://x`, `curl -H "Authorization: ***" https://x`},
		{`curl -H"Authorization:Bearer abc" https://x`, `curl -H"Authorization:***" https://x`},
		{`wget --header=Authorization:\ Bearer\ abc https://x`, `wget --header=Authorization:*** https://x`},
		{`http example.org Authorization:"Basic S3cr3t"`, `http example.org Authorization:"***"`},
		{`http example.org Authorization:'Token S3cr3t'`, `http example.org Authorization:'***'`},
		{`curl -H "Proxy-Authorization: Basic S3cr3t" https://x`, `curl -H "Proxy-Authorization: *** ***" https://x`},
		{`printf 'a\r\nAuthorization: Basic S3cr3t\r\n'`, `printf 'a\r\nAuthorization: *** ***'`},
		{`curl -d '{"Authorization": "Basic S3cr3t"}' https://x`, `curl -d '{"Authorization": "***"}' https://x`},
		{`curl -H 'Authorization: Bearer "S3cr3t"' https://x`, `curl -H 'Authorization: ***' https://x`},
		{`echo Bearer "S3cr3t"`, `echo Bearer "***"`},
		{`echo Bearer`, `echo Bearer`},
		{`go test ./...`, `go test ./...`},
	}
	for _, tt := range tests {
		in, _ := json.Marshal(map[string]string{"command": tt.command})
		got := summarize("Bash", in)
		if got.Detail != tt.want || got.Summary != tt.want {
			t.Errorf("%q : détail %q, résumé %q ; attendu %q", tt.command, got.Detail, got.Summary, tt.want)
		}
	}

	// Le secret est masqué avant la coupe : un jeton à cheval sur la limite ne reste pas à moitié.
	cmd := strings.Repeat("x", detailMax-20) + " Bearer " + strings.Repeat("s", 40)
	in, _ := json.Marshal(map[string]string{"command": cmd})
	if got := summarize("Bash", in); strings.Contains(got.Detail, "sss") {
		t.Errorf("jeton visible après la coupe : …%q", got.Detail[len(got.Detail)-30:])
	}
}
