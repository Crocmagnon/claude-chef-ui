package cli_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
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
	if c.Queue == nil || !slices.Equal(*c.Queue, []board.ID{"a", "b"}) {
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
		{"item", "add", "i", "--project", "p", "--title", "T", "--due", "-", "--as", "w"},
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

func TestParseImportCommandsRemoved(t *testing.T) {
	for _, args := range [][]string{
		{"import"}, {"import", "export.json"}, {"friction", "import", "FRICTIONS.md", "--as", "gabriel"},
		{"chef", "handover", "seed", "--text", "t", "--as", "chef"},
	} {
		_, err := cli.Parse(args)
		if err == nil || !strings.Contains(err.Error(), "retirés") || !strings.Contains(err.Error(), "v0.15.0") {
			t.Errorf("%v : %v", args, err)
		}
	}
}

func TestParseProjectSet(t *testing.T) {
	c, err := cli.Parse([]string{"project", "set", "vue-web", "--title", "Vue web", "--repo", "claude-chef-ui",
		"--phase", "-"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"title": "Vue web", "repo": "claude-chef-ui", "phase": "-"}
	if c.Object != "project" || c.Verb != "set" || c.ID != "vue-web" || !maps.Equal(c.Values, want) ||
		c.Stdin != "phase" {
		t.Errorf("commande : %+v", c)
	}
	for _, opt := range []string{"--progress", "--done-text", "--left", "--next"} {
		for _, args := range [][]string{{opt, "3/7"}, {opt + "=x"}, {opt}} {
			_, err := cli.Parse(append([]string{"project", "set", "p"}, args...))
			if err == nil || !strings.Contains(err.Error(), opt+" retirée : les cartes du backlog les remplacent : chef-board item") {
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

func TestParseProjectStepRemoved(t *testing.T) {
	for _, args := range [][]string{
		{"project", "step"},
		{"project", "step", "add", "vue-web", "e1", "--title", "La base"},
		{"project", "step", "done", "vue-web", "e1"},
		{"project", "step", "undo", "vue-web", "e1"},
		{"project", "step", "rm", "vue-web", "e1"},
		{"project", "step", "set", "vue-web", "e1", "--title", "x"},
	} {
		_, err := cli.Parse(args)
		if err == nil || !strings.Contains(err.Error(), "project step est retiré") ||
			!strings.Contains(err.Error(), "chef-board item add|move|set|rm") {
			t.Errorf("%v : erreur %v", args, err)
		}
	}
	if u := cli.Usage(); strings.Contains(u, "project step") || strings.Contains(u, "--next") {
		t.Errorf("usage avec une commande retirée : %s", u)
	}
}

func TestParseChefPause(t *testing.T) {
	for _, args := range [][]string{{"chef", "set", "--pause", "start"}, {"chef", "set", "--pause=full"}, {"chef", "set", "--resume"}} {
		if _, err := cli.Parse(args); err != nil {
			t.Errorf("%v : %v", args, err)
		}
	}
	if _, err := cli.Parse([]string{"chef", "set", "--pause", "start", "--resume"}); err == nil || !strings.Contains(err.Error(), "s'excluent") {
		t.Errorf("--pause et --resume : %v", err)
	}
	for _, v := range []string{"", "stop"} {
		_, err := cli.Parse([]string{"chef", "set", "--pause", v})
		if err == nil || !strings.Contains(err.Error(), "--resume") {
			t.Errorf("--pause %q : %v", v, err)
		}
	}
}

func TestParseLaterRemoved(t *testing.T) {
	for _, args := range [][]string{
		{"later"},
		{"later", "add", "l", "--kind", "idea", "--title", "T"},
		{"later", "edit", "l", "--title", "T"},
		{"later", "rm", "l"},
		{"list", "later"},
		{"get", "later", "l"},
	} {
		_, err := cli.Parse(args)
		if err == nil || !strings.Contains(err.Error(), "« Plus tard » est retiré") ||
			!strings.Contains(err.Error(), "chef-board item add|set <id> --waiting … --due AAAA-MM-JJ") {
			t.Errorf("%v : erreur %v", args, err)
		}
	}
	if u := cli.Usage(); strings.Contains(u, "later") {
		t.Errorf("usage avec une commande retirée : %s", u)
	}
}
