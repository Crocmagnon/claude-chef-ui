package cli_test

import (
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
)

func TestParseItemCommands(t *testing.T) {
	c, err := cli.Parse([]string{"item", "move", "p-a", "build", "--as", "chef", "--assignee", "w", "--note", "n"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Object != "item" || c.Verb != "move" || c.ID != "p-a" || c.State != "build" || c.As != "chef" ||
		c.Values["assignee"] != "w" || c.Values["note"] != "n" {
		t.Errorf("item move : %+v", c)
	}
	if c, err = cli.Parse([]string{"item", "pr", "add", "p-a", "https://x.test/1", "--as", "w"}); err != nil ||
		c.Verb != "pr add" || c.URL != "https://x.test/1" || c.ID != "p-a" {
		t.Errorf("item pr add : %+v, %v", c, err)
	}
	if c, err = cli.Parse([]string{"item", "rank", "p-a", "3", "--as", "w"}); err != nil || c.Rank != 3 {
		t.Errorf("item rank : %+v, %v", c, err)
	}
	if c, err = cli.Parse([]string{"list", "items", "--project", "p", "--state", "ready", "--json"}); err != nil ||
		c.Values["project"] != "p" || c.Values["state"] != "ready" || !c.JSON {
		t.Errorf("list items : %+v, %v", c, err)
	}
	if c, err = cli.Parse([]string{"item", "set", "p-a", "--text", "-", "--as", "chef"}); err != nil || c.Stdin != "text" {
		t.Errorf("item set --text - : %+v, %v", c, err)
	}
}

func TestParseItemMorePRs(t *testing.T) {
	c, err := cli.Parse([]string{"item", "set", "p-a", "--more-prs", "false", "--as", "w"})
	if err != nil || c.Values["more-prs"] != "false" {
		t.Errorf("item set --more-prs : %+v, %v", c, err)
	}
	if c, err = cli.Parse([]string{"item", "set", "p-a", "--more-prs=true", "--as", "w"}); err != nil || c.Values["more-prs"] != "true" {
		t.Errorf("item set --more-prs=true : %+v, %v", c, err)
	}
}

func TestParseItemAddRequested(t *testing.T) {
	c, err := cli.Parse([]string{"item", "add", "p-a", "--project", "p", "--title", "T", "--requested", "chat du 6/12", "--as", "chef"})
	if err != nil || c.Values["requested"] != "chat du 6/12" {
		t.Errorf("item add --requested : %+v, %v", c, err)
	}
}

func TestParseItemStatus(t *testing.T) {
	c, err := cli.Parse([]string{"item", "status", "p-a", "--text", "Ligne 1", "--as", "w"})
	if err != nil || c.Object != "item" || c.Verb != "status" || c.ID != "p-a" || c.Values["text"] != "Ligne 1" || c.As != "w" {
		t.Errorf("item status : %+v, %v", c, err)
	}
	if c, err = cli.Parse([]string{"item", "status", "p-a", "--text", "-", "--as", "w"}); err != nil || c.Stdin != "text" {
		t.Errorf("item status --text - : %+v, %v", c, err)
	}
	if c, err = cli.Parse([]string{"item", "status", "p-a", "--text", "", "--as", "w"}); err != nil {
		t.Errorf("item status --text \"\" (efface) : %v", err)
	}
	for want, args := range map[string][]string{
		"--text manquante": {"item", "status", "p-a", "--as", "w"},
		"--as manquante":   {"item", "status", "p-a", "--text", "x"},
	} {
		if _, err := cli.Parse(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v : %v, want %q", args, err, want)
		}
	}
}

func TestParseItemCommandsRefuse(t *testing.T) {
	for want, args := range map[string][]string{
		"--as manquante":                  {"item", "add", "p-a", "--project", "p", "--title", "T"},
		"--project manquante":             {"item", "add", "p-a", "--title", "T", "--as", "w"},
		"argument <état> manquant":        {"item", "move", "p-a", "--as", "w"},
		"argument <URL> manquant":         {"item", "pr", "add", "p-a", "--as", "w"},
		"rang invalide":                   {"item", "rank", "p-a", "x", "--as", "w"},
		"commande incomplète":             {"item", "pr", "--as", "w"},
		"option inconnue : --assignee":    {"item", "add", "p-a", "--project", "p", "--title", "T", "--as", "w", "--assignee", "w"},
		"argument en trop":                {"item", "rm", "p-a", "extra", "--as", "chef"},
		"--state : état invalide":         {"list", "items", "--state", "fini"},
		"--project ne vaut que pour list": {"list", "notes", "--project", "p"},
		"ne se lit pas sur l'entrée":      {"item", "move", "p-a", "ready", "--as", "w", "--assignee", "-"},
	} {
		if _, err := cli.Parse(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v : %v, want %q", args, err, want)
		}
	}
}
