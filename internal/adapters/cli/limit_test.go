package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestParseSessionLimit(t *testing.T) {
	c, err := Parse([]string{"chef", "set", "--session-limit", "4"})
	if err != nil {
		t.Fatal(err)
	}
	if c.SessionLimit == nil || *c.SessionLimit != 4 {
		t.Fatalf("SessionLimit = %v, want 4", c.SessionLimit)
	}
	if c, err = Parse([]string{"chef", "set", "--checked"}); err != nil || c.SessionLimit != nil {
		t.Fatalf("sans --session-limit : %v, %v", c.SessionLimit, err)
	}
	if _, err := Parse([]string{"chef", "set", "--session-limit", "x"}); err == nil || !strings.Contains(err.Error(), "--session-limit") {
		t.Fatalf("--session-limit x : %v", err)
	}
}

// get chef sert la limite (le défaut quand elle n'est pas posée) et les sessions qu'elle compte,
// même sans ligne chef : le chef les lit avant de lancer une session.
func TestChefEntriesServeSessionLimit(t *testing.T) {
	snap := board.Snapshot{
		Sessions: []board.SessionLine{{Name: "w1", State: "run"}, {Name: "w2", State: "done"}, {Name: "w3", State: "hold"}},
	}
	fs := chefFields(snap)
	if got := fs.lookup("sessionLimit"); got != 3 {
		t.Errorf("sessionLimit = %v, want 3", got)
	}
	if got, _ := fs.lookup("sessionsActive").([]string); !slices.Equal(got, []string{"w1", "w3"}) {
		t.Errorf("sessionsActive = %v, want [w1 w3]", fs.lookup("sessionsActive"))
	}
	snap.Chef.SessionLimit = 5
	if got := chefFields(snap).lookup("sessionLimit"); got != 5 {
		t.Errorf("sessionLimit = %v, want 5", got)
	}
}
