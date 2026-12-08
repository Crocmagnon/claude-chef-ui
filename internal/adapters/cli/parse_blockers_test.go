package cli_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
)

func TestParseBlockerCommands(t *testing.T) {
	c, err := cli.Parse([]string{"blocker", "done", "3,5", "--as", "chef"})
	if err != nil || !reflect.DeepEqual(c.BlockerIDs, []int64{3, 5}) || c.Listed || c.As != "chef" {
		t.Errorf("blocker done : %+v, %v", c, err)
	}
	if c, err = cli.Parse([]string{"blocker", "done", "4", "--listed", "--as", "chef"}); err != nil || !c.Listed {
		t.Errorf("--listed : %+v, %v", c, err)
	}
	for _, id := range []string{"3,x", "0", "-1", "3,", ",3", "1.5"} {
		_, err := cli.Parse([]string{"blocker", "done", id, "--as", "chef"})
		if err == nil || !strings.Contains(err.Error(), "des identifiants entiers à partir de 1, séparés par des virgules") {
			t.Errorf("blocker done %q : %v, want refus", id, err)
		}
	}
	if _, err := cli.Parse([]string{"blocker", "done", "3"}); err == nil {
		t.Error("blocker done sans --as accepté")
	}
	c, err = cli.Parse([]string{"blocker", "note", "3", "--text", "-", "--as", "chef"})
	if err != nil || !reflect.DeepEqual(c.BlockerIDs, []int64{3}) || c.Stdin != "text" {
		t.Errorf("blocker note : %+v, %v", c, err)
	}
	if _, err := cli.Parse([]string{"blocker", "note", "3,4", "--text", "x", "--as", "chef"}); err == nil {
		t.Error("blocker note sur deux épisodes accepté")
	}
	if _, err := cli.Parse([]string{"blocker", "note", "3", "--as", "chef"}); err == nil {
		t.Error("blocker note sans --text accepté")
	}
}

func TestParseListBlockers(t *testing.T) {
	c, err := cli.Parse([]string{"list", "blockers", "--open", "--json"})
	if err != nil || c.Collection != "blockers" || !c.Open || !c.JSON {
		t.Errorf("list blockers : %+v, %v", c, err)
	}
	if _, err := cli.Parse([]string{"list", "notes", "--open"}); err == nil {
		t.Error("--open sur notes accepté")
	}
}
