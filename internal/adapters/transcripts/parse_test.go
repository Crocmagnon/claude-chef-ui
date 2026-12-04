package transcripts

import (
	"bufio"
	"os"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

func TestParseLineCases(t *testing.T) {
	f, err := os.Open("testdata/transcript.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var lines [][]byte
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, append([]byte(nil), sc.Bytes()...))
	}

	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	tests := []struct {
		name string
		want sessions.Event // Kind vide : ligne ignorée
	}{
		{"system", sessions.Event{}},
		{"api-request", sessions.Event{}},
		{"isMeta", sessions.Event{}},
		{"visible dans le transcript seulement", sessions.Event{}},
		{"résumé de compactage", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:02Z"), Text: "— conversation compactée —"}},
		{"user chaîne", sessions.Event{Kind: "user", At: at("2026-01-02T10:00:03Z"), Text: "bonjour"}},
		{"user blocs text", sessions.Event{Kind: "user", At: at("2026-01-02T10:00:04Z"), Text: "première partie\nseconde partie"}},
		{"user tool_result", sessions.Event{}},
		{"assistant text", sessions.Event{Kind: "assistant", At: at("2026-01-02T10:00:06Z"), Text: "voici la réponse"}},
		{"assistant tool_use", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:07Z"), Text: "→ Read\n→ Grep"}},
		{"assistant thinking", sessions.Event{}},
		{"assistant text et tool_use", sessions.Event{Kind: "assistant", At: at("2026-01-02T10:00:09Z"), Text: "je regarde\n→ Bash"}},
		{"content illisible (user)", sessions.Event{Kind: "unknown", At: at("2026-01-02T10:00:10Z")}},
		{"content illisible (assistant)", sessions.Event{Kind: "unknown", At: at("2026-01-02T10:00:11Z")}},
		{"content null", sessions.Event{Kind: "unknown", At: at("2026-01-02T10:00:12Z")}},
		{"assistant avec isCompactSummary", sessions.Event{Kind: "assistant", At: at("2026-01-02T10:00:13Z"), Text: "un vrai message"}},
		{"assistant text vide et tool_use", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:14Z"), Text: "→ Bash"}},
		{"JSON invalide", sessions.Event{Kind: "unknown"}},
		{"thinking affiché (updates)", sessions.Event{Kind: "assistant", At: at("2026-01-02T10:00:15Z"), Text: "je vérifie le flux"}},
		{"thinking vide (updates)", sessions.Event{}},
		{"thinking masqué (omitted)", sessions.Event{}},
		{"message en file, chaîne", sessions.Event{Kind: "user", At: at("2026-01-02T10:00:18Z"), Text: "message tapé pendant un tour"}},
		{"message en file, blocs", sessions.Event{Kind: "user", At: at("2026-01-02T10:00:19Z"), Text: "[Image #1] avec image"}},
		{"message en file d'une autre session", sessions.Event{}},
		{"notification de tâche en file", sessions.Event{}},
		{"autre pièce jointe", sessions.Event{}},
		{"message en file, prompt null", sessions.Event{Kind: "unknown", At: at("2026-01-02T10:00:23Z")}},
		{"message en file, image seule", sessions.Event{}},
		{"message en file, prompt absent", sessions.Event{Kind: "unknown", At: at("2026-01-02T10:00:25Z")}},
		{"user avec attachment d'un autre format", sessions.Event{Kind: "user", At: at("2026-01-02T10:00:26Z"), Text: "attachment d'un autre format"}},
		{"user avec thinking", sessions.Event{}},
		{"pièce jointe qui n'est pas un objet", sessions.Event{}},
		{"notification de tâche", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:29Z"), Text: "Tâche d'exemple terminée"}},
		{"notification de tâche sans summary", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:30Z"), Text: "— tâche terminée —"}},
		{"commande !", sessions.Event{Kind: "command", At: at("2026-01-02T10:00:31Z"), Text: "! ls -la"}},
		{"sortie de commande ! avec erreurs et ANSI", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:32Z"), Text: "sortie\nerreur"}},
		{"sortie de commande ! sans erreurs", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:33Z"), Text: "sortie seule"}},
		{"sortie de commande ! vide", sessions.Event{}},
		{"commande /", sessions.Event{Kind: "command", At: at("2026-01-02T10:00:35Z"), Text: "/clear un argument"}},
		{"commande / sans arguments", sessions.Event{Kind: "command", At: at("2026-01-02T10:00:36Z"), Text: "/clear"}},
		{"sortie de commande locale avec ANSI", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:37Z"), Text: "résultat"}},
		{"sortie de commande locale vide", sessions.Event{}},
		{"balise inconnue", sessions.Event{Kind: "user", At: at("2026-01-02T10:00:39Z"), Text: "<pasted_content id=1>texte collé</pasted_content>"}},
		{"balise sans fermeture", sessions.Event{Kind: "user", At: at("2026-01-02T10:00:40Z"), Text: "<bash-input>sans fermeture"}},
		{"commande ! en blocs text", sessions.Event{Kind: "command", At: at("2026-01-02T10:00:41Z"), Text: "! ls"}},
		{"sortie ! qui cite des balises", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:42Z"), Text: "avant </bash-stdout><bash-stderr>cité</bash-stderr> après\nvraie erreur"}},
		{"sortie ! sans fermeture de stderr", sessions.Event{Kind: "user", At: at("2026-01-02T10:00:43Z"), Text: "<bash-stdout>sortie</bash-stdout><bash-stderr>erreur sans fermeture"}},
		{"commande / dont les args citent des balises", sessions.Event{Kind: "command", At: at("2026-01-02T10:00:44Z"), Text: "/compact cite <command-args>x</command-args> puis fin"}},
		{"commande / sans command-args", sessions.Event{Kind: "user", At: at("2026-01-02T10:00:45Z"), Text: "<command-name>/clear</command-name>\n <command-message>clear</command-message>"}},
		{"notification dont result cite un summary", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:46Z"), Text: "vrai résumé"}},
		{"notification à summary vide", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:47Z"), Text: "— tâche terminée —"}},
		{"sortie avec hyperlien OSC 8 (BEL)", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:48Z"), Text: "lien fin"}},
		{"sortie avec hyperlien OSC 8 (ST)", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:49Z"), Text: "lien fin"}},
		{"sortie avec ESC isolé", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:50Z"), Text: "ab"}},
		{"summary avec ANSI", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:51Z"), Text: "résumé"}},
		{"commande ! avec ANSI", sessions.Event{Kind: "command", At: at("2026-01-02T10:00:52Z"), Text: "! echo x"}},
		{"commande / avec ANSI et OSC", sessions.Event{Kind: "command", At: at("2026-01-02T10:00:53Z"), Text: "/cmd arg"}},
		{"notification en file", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:54Z"), Text: "Agent d'exemple terminé"}},
		{"notification en file, blocs", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:55Z"), Text: "Tâche en blocs"}},
		{"notification en file sans summary", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:56Z"), Text: "— tâche terminée —"}},
		{"notification en file sans fermeture", sessions.Event{}},
		{"notification en file d'un pair", sessions.Event{}},
		{"notification en file avec ANSI", sessions.Event{Kind: "tool", At: at("2026-01-02T10:00:59Z"), Text: "résumé en file"}},
		{"sortie avec échappements à deux caractères", sessions.Event{Kind: "tool", At: at("2026-01-02T10:01:00Z"), Text: "ABCDEF"}},
		{"sortie avec séquences nF et Fp", sessions.Event{Kind: "tool", At: at("2026-01-02T10:01:01Z"), Text: "abcdefg"}},
		{"sortie avec OSC non terminé", sessions.Event{Kind: "tool", At: at("2026-01-02T10:01:02Z"), Text: "avant"}},
		{"sortie avec OSC coupé par un autre ESC", sessions.Event{Kind: "tool", At: at("2026-01-02T10:01:03Z"), Text: "ab"}},
		{"notification en file qui n'en est pas une", sessions.Event{}},
		{"commande ! entourée d'espaces", sessions.Event{Kind: "command", At: at("2026-01-02T10:01:05Z"), Text: "! ls"}},
		{"sortie avec OSC non terminé sur plusieurs lignes", sessions.Event{Kind: "tool", At: at("2026-01-02T10:01:06Z"), Text: "x\nligne2\nligne3"}},
		{"sortie avec ESC isolé devant un CSI", sessions.Event{Kind: "tool", At: at("2026-01-02T10:01:07Z"), Text: "a b"}},
	}
	if len(lines) != len(tests) {
		t.Fatalf("fixture : %d lignes, %d cas", len(lines), len(tests))
	}
	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseLine(lines[i], 1234)
			if tc.want.Kind == "" {
				if ok {
					t.Fatalf("ligne ignorée attendue, reçu %+v", got)
				}
				return
			}
			if !ok {
				t.Fatal("événement attendu, ligne ignorée")
			}
			tc.want.Offset = 1234
			if !got.At.Equal(tc.want.At) {
				t.Fatalf("At reçu %v, attendu %v", got.At, tc.want.At)
			}
			got.At, tc.want.At = time.Time{}, time.Time{}
			if got != tc.want {
				t.Fatalf("reçu %+v, attendu %+v", got, tc.want)
			}
		})
	}
}
