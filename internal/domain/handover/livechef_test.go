package handover_test

import (
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/handover"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

func TestLiveChef(t *testing.T) {
	t.Parallel()
	bg := func(id sessions.ShortID, name string, status sessions.Status) sessions.Session {
		return sessions.Session{ShortID: id, Name: name, Kind: sessions.BackgroundSession, Status: status}
	}
	term := sessions.Session{ShortID: "tt", Name: "chef", Kind: "interactive", Status: "idle"}
	for _, c := range []struct {
		name string
		list []sessions.Session
		skip map[sessions.ShortID]bool
		want sessions.ShortID // "" : aucun
	}{
		{"aucune session", nil, nil, ""},
		{"autre nom", []sessions.Session{bg("aa", "autre", "busy")}, nil, ""},
		{"chef arrêté", []sessions.Session{bg("aa", "chef", "")}, nil, ""},
		{"chef en arrière-plan", []sessions.Session{bg("aa", "chef", "idle")}, nil, "aa"},
		{"le premier vivant, même dans un terminal", []sessions.Session{bg("aa", "chef", ""), term, bg("bb", "chef", "busy")}, nil, "tt"},
		{"hors skip", []sessions.Session{bg("aa", "chef", "busy"), bg("bb", "chef", "idle")}, map[sessions.ShortID]bool{"aa": true}, "bb"},
		{"tous dans skip", []sessions.Session{bg("aa", "chef", "busy")}, map[sessions.ShortID]bool{"aa": true}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, ok := handover.LiveChef(c.list, "chef", c.skip)
			if ok != (c.want != "") || s.ShortID != c.want {
				t.Errorf("LiveChef = %q, %v ; veut %q", s.ShortID, ok, c.want)
			}
		})
	}
}
