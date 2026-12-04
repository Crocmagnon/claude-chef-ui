package cli_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
)

func TestParsePointOpen(t *testing.T) {
	c, err := cli.Parse([]string{"point", "open", "w-sujet", "--as", "chef", "--kind", "question",
		"--title", "Un titre", "--context", "deux\nlignes", "--where", "ici", "--session-id", "0123abcd",
		"--session", "w"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Object != "point" || c.Verb != "open" || c.ID != "w-sujet" || c.As != "chef" {
		t.Errorf("commande : %+v", c)
	}
	want := map[string]string{"kind": "question", "title": "Un titre", "context": "deux\nlignes",
		"where": "ici", "session-id": "0123abcd", "session": "w"}
	if !maps.Equal(c.Values, want) {
		t.Errorf("valeurs : %v, attendu %v", c.Values, want)
	}
}

func TestParseRejectsUnknownFlag(t *testing.T) {
	_, err := cli.Parse([]string{"session", "set", "w", "--etat", "run"})
	if err == nil || !strings.Contains(err.Error(), "--etat") {
		t.Fatalf("erreur : %v", err)
	}
}

func TestParseRejectsMissingID(t *testing.T) {
	for _, args := range [][]string{
		{"point", "close", "--as", "w", "--outcome", "fait"},
		{"note", "rm"},
		{"get", "points"},
	} {
		if _, err := cli.Parse(args); err == nil || !strings.Contains(err.Error(), "identifiant manquant") {
			t.Errorf("%v : erreur %v", args, err)
		}
	}
}

func TestParseQueueSplitsCommas(t *testing.T) {
	c, err := cli.Parse([]string{"resource", "set", "port", "--queue", "a,b"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Queue == nil || !slices.Equal(*c.Queue, []string{"a", "b"}) {
		t.Fatalf("file : %v", c.Queue)
	}
}

func TestParseStdinDash(t *testing.T) {
	c, err := cli.Parse([]string{"point", "edit", "p", "--as", "w", "--context", "-"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Stdin != "context" {
		t.Errorf("champ lu sur l'entrée standard : %q", c.Stdin)
	}
	if _, err := cli.Parse([]string{"point", "edit", "p", "--as", "w", "--context", "-", "--where", "-"}); err == nil {
		t.Error("deux champs sur l'entrée standard acceptés")
	}
}

func TestParseWordEmptyClears(t *testing.T) {
	c, err := cli.Parse([]string{"chef", "set", "--word", ""})
	if err != nil {
		t.Fatal(err)
	}
	if w, ok := c.Values["word"]; !ok || w != "" {
		t.Errorf("--word \"\" : %q, %v", w, ok)
	}
	c, err = cli.Parse([]string{"chef", "set", "--checked"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Values["word"]; ok || !c.Checked {
		t.Errorf("sans --word : %+v", c)
	}
}

func TestParseStdinOnlyForText(t *testing.T) {
	for _, args := range [][]string{
		{"point", "close", "p", "--as", "-", "--outcome", "fait"},
		{"session", "set", "w", "--state", "-"},
		{"session", "set", "w", "--session-id", "-"},
		{"later", "add", "l", "--kind", "idea", "--title", "T", "--due", "-"},
		{"done", "add", "d", "--title", "T", "--at", "-"},
	} {
		if _, err := cli.Parse(args); err == nil || !strings.Contains(err.Error(), "entrée standard") {
			t.Errorf("%v : erreur %v", args, err)
		}
	}
	if _, err := cli.Parse([]string{"point", "edit", "p", "--as", "w", "--title", "-"}); err != nil {
		t.Errorf("--title - : %v", err)
	}
}

func TestParseRejectsJoinedCommand(t *testing.T) {
	_, err := cli.Parse([]string{"point open", "p", "--as", "w", "--kind", "pr", "--title", "T", "--context", "C"})
	if err == nil || !strings.Contains(err.Error(), "commande inconnue") {
		t.Fatalf("erreur : %v", err)
	}
}

func TestParseValueDoesNotSwallowOption(t *testing.T) {
	for _, args := range [][]string{
		{"chef", "set", "--word", "--checked"},
		{"done", "add", "d", "--title", "--text"},
		{"session", "set", "s", "--now", "--state", "run"},
	} {
		if _, err := cli.Parse(args); err == nil || !strings.Contains(err.Error(), "=") {
			t.Errorf("%v : erreur %v", args, err)
		}
	}
	c, err := cli.Parse([]string{"chef", "set", "--word=--checked"})
	if err != nil || c.Values["word"] != "--checked" || c.Checked {
		t.Errorf("--word=--checked : %+v, %v", c, err)
	}
}

func TestParseDbAfterCommand(t *testing.T) {
	_, err := cli.Parse([]string{"list", "points", "-db", "/tmp/x.db"})
	if err == nil || !strings.Contains(err.Error(), "avant la commande") {
		t.Fatalf("erreur : %v", err)
	}
}

func TestParseImportMissingFileInFrench(t *testing.T) {
	_, err := cli.Parse([]string{"import"})
	if err == nil || !strings.Contains(err.Error(), "argument <fichier> manquant") {
		t.Fatalf("erreur : %v", err)
	}
}

func TestParseProjectSet(t *testing.T) {
	c, err := cli.Parse([]string{"project", "set", "vue-web", "--title", "Vue web", "--repo", "claude-chef-ui",
		"--phase", "-", "--next", "2.10b"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"title": "Vue web", "repo": "claude-chef-ui", "phase": "-", "next": "2.10b"}
	if c.Object != "project" || c.Verb != "set" || c.ID != "vue-web" || !maps.Equal(c.Values, want) ||
		c.Stdin != "phase" {
		t.Errorf("commande : %+v", c)
	}
	for _, opt := range []string{"--progress", "--done-text", "--left"} {
		for _, args := range [][]string{{opt, "3/7"}, {opt + "=x"}, {opt}} {
			_, err := cli.Parse(append([]string{"project", "set", "p"}, args...))
			if err == nil || !strings.Contains(err.Error(), opt+" retirée : utilise project step") {
				t.Errorf("%v : erreur %v", args, err)
			}
		}
	}
	if c, err := cli.Parse([]string{"project", "rm", "p"}); err != nil || c.ID != "p" {
		t.Errorf("project rm : %+v, %v", c, err)
	}
	for _, args := range [][]string{{"list", "projects"}, {"get", "projects", "p"}} {
		if _, err := cli.Parse(args); err != nil {
			t.Errorf("%v : %v", args, err)
		}
	}
}

func TestParseProjectStep(t *testing.T) {
	c, err := cli.Parse([]string{"project", "step", "add", "vue-web", "e1", "--title", "La base", "--done"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Object != "project" || c.Verb != "step add" || c.ID != "vue-web" || c.Step != "e1" || !c.Done ||
		!maps.Equal(c.Values, map[string]string{"title": "La base"}) {
		t.Errorf("commande : %+v", c)
	}
	for _, verb := range []string{"done", "undo", "rm"} {
		c, err := cli.Parse([]string{"project", "step", verb, "vue-web", "e1"})
		if err != nil || c.Verb != "step "+verb || c.ID != "vue-web" || c.Step != "e1" {
			t.Errorf("step %s : %+v, %v", verb, c, err)
		}
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"project", "step"}, "incomplète"},
		{[]string{"project", "step", "--title", "x"}, "incomplète"},
		{[]string{"project", "step", "coche", "p", "e1"}, "commande inconnue"},
		{[]string{"project", "step", "add", "p", "--title", "x"}, "argument <étape> manquant"},
		{[]string{"project", "step", "add", "p", "e1"}, "--title manquante"},
		{[]string{"project", "step", "done", "p", "e1", "--done"}, "option inconnue"},
		{[]string{"project", "step", "rm", "p", "e1", "e2"}, "argument en trop"},
	} {
		if _, err := cli.Parse(tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v : erreur %v, attendu %q", tc.args, err, tc.want)
		}
	}
	if u := cli.Usage(); !strings.Contains(u, "project step add <projet> <étape> --title … [--done]") {
		t.Errorf("usage sans project step add : %s", u)
	}
}