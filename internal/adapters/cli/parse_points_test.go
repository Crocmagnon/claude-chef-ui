package cli_test

import (
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
)

func TestParsePointItemAndForwarded(t *testing.T) {
	c, err := cli.Parse([]string{"point", "open", "w-q", "--as", "w", "--kind", "question", "--title", "T", "--context", "c", "--item", "p-a"})
	if err != nil || c.Values["item"] != "p-a" {
		t.Errorf("point open --item : %+v, %v", c, err)
	}
	if c, err = cli.Parse([]string{"point", "edit", "w-q", "--as", "w", "--item", ""}); err != nil {
		t.Errorf("point edit --item \"\" : %v", err)
	} else if v, ok := c.Values["item"]; !ok || v != "" {
		t.Errorf("--item \"\" doit détacher : %+v", c.Values)
	}
	c, err = cli.Parse([]string{"point", "forwarded", "w-q", "--upto", "3", "--as", "chef"})
	if err != nil || c.Object != "point" || c.Verb != "forwarded" || c.ID != "w-q" || c.Upto != 3 || c.As != "chef" {
		t.Errorf("point forwarded : %+v, %v", c, err)
	}
	if c, err = cli.Parse([]string{"point", "forwarded", "w-q", "--upto", "0", "--as", "chef"}); err != nil || c.Upto != 0 {
		t.Errorf("--upto 0 : %+v, %v", c, err)
	}
	for want, args := range map[string][]string{
		"--upto manquante":         {"point", "forwarded", "w-q", "--as", "chef"},
		"--as manquante":           {"point", "forwarded", "w-q", "--upto", "1"},
		"entier à partir de 0":     {"point", "forwarded", "w-q", "--upto", "x", "--as", "chef"},
		"entier à partir de 0 att": {"point", "forwarded", "w-q", "--upto", "-1", "--as", "chef"},
	} {
		want, _, _ = strings.Cut(want, " att")
		if _, err := cli.Parse(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v : %v, want %q", args, err, want)
		}
	}
}

func TestParseWaitRepliesIsRemoved(t *testing.T) {
	for _, args := range [][]string{
		{"wait", "replies"},
		{"wait", "replies", "--interval", "500ms"},
		{"wait", "replies", "extra"},
	} {
		if _, err := cli.Parse(args); err == nil || !strings.Contains(err.Error(), "wait board") {
			t.Errorf("%v : %v, want une erreur qui renvoie à wait board", args, err)
		}
	}
	if _, err := cli.Parse([]string{"wait", "messages"}); err == nil {
		t.Error("wait messages accepté")
	}
}
