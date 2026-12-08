package cli_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
)

func TestParseWaitBoard(t *testing.T) {
	c, err := cli.Parse([]string{"wait", "board", "--quiet", "2s", "--interval", "1s"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Object != "wait" || c.Verb != "board" || c.Quiet != 2*time.Second || c.Interval != time.Second {
		t.Errorf("commande : %+v", c)
	}
	if c, err = cli.Parse([]string{"wait", "board"}); err != nil || c.Quiet != 0 || c.Interval != 0 {
		t.Errorf("sans option : %+v, %v", c, err)
	}
	if _, err = cli.Parse([]string{"wait", "board", "--blockers"}); err == nil || !strings.Contains(err.Error(), "--blockers retirée : les blocages sont toujours rendus") {
		t.Errorf("--blockers : %v", err)
	}
	for _, q := range []string{"0s", "-5s", "abc"} {
		if _, err := cli.Parse([]string{"wait", "board", "--quiet", q}); err == nil || !strings.Contains(err.Error(), "--quiet") {
			t.Errorf("--quiet %s : %v, want refus", q, err)
		}
	}
	for _, args := range [][]string{
		{"wait", "board", "--interval", "vite"},
		{"wait", "board", "--interval", "1ms"},
		{"wait", "board", "--interval", "0s"},
		{"wait", "board", "extra"},
	} {
		if _, err := cli.Parse(args); err == nil {
			t.Errorf("%v accepté", args)
		}
	}
}

func TestParseGestureCommands(t *testing.T) {
	c, err := cli.Parse([]string{"gesture", "done", "--upto", "3", "--as", "chef"})
	if err != nil || c.Object != "gesture" || c.Verb != "done" || c.Upto != 3 || c.As != "chef" {
		t.Errorf("done : %+v, %v", c, err)
	}
	if _, err := cli.Parse([]string{"gesture", "done", "--as", "chef"}); err == nil || !strings.Contains(err.Error(), "--upto") {
		t.Errorf("done sans --upto : %v", err)
	}
	for _, verb := range []string{"hold", "release"} {
		c, err := cli.Parse([]string{"gesture", verb, "4", "--as", "chef"})
		if err != nil || c.ID != "4" || c.Verb != verb {
			t.Errorf("%s : %+v, %v", verb, c, err)
		}
		if _, err := cli.Parse([]string{"gesture", verb, "--as", "chef"}); err == nil {
			t.Errorf("%s sans id", verb)
		}
	}
}

func TestParseListGestures(t *testing.T) {
	c, err := cli.Parse([]string{"list", "gestures", "--pending", "--json"})
	if err != nil || c.Collection != "gestures" || !c.Pending || !c.JSON {
		t.Errorf("list gestures : %+v, %v", c, err)
	}
	if _, err := cli.Parse([]string{"list", "points", "--pending"}); err == nil || !strings.Contains(err.Error(), "--pending") {
		t.Errorf("--pending sur une autre collection : %v", err)
	}
}
