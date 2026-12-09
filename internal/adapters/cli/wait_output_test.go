package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// La sortie de `wait board` : des listes toujours présentes, le titre des cartes et l'heure des
// épisodes en RFC 3339 (UTC).
func TestWakeOutput(t *testing.T) {
	t.Parallel()
	paris := time.FixedZone("Paris", 3600)
	start := time.Date(2026, 12, 9, 10, 0, 0, 0, paris)
	snap := board.Snapshot{Items: []board.Item{{ID: "p-a", Title: "Ma carte"}}}
	empty := string(marshal(wakeOutput(snap, board.Wake{})))
	if want := `{"replies":[],"gestures":[],"gesturesUpto":0,"blockers":[]}`; empty != want {
		t.Errorf("sans rien :\n%s\nveut\n%s", empty, want)
	}

	at := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	p := board.Point{ID: "w-q", Session: "w", SessionID: "aaaaaaaa", Kind: "question", Title: "Quel port ?",
		Item: "p-a", Open: true, CreatedAt: at, Replies: []board.Reply{{At: at, Text: "8080"}}}
	wake := board.Wake{
		Replies:      []board.PendingReply{{Point: p, Replies: p.Replies}},
		Gestures:     []board.Gesture{{ID: 4, At: at, Kind: board.GestureSendback, Item: "p-a", Note: "ne répond pas"}},
		GesturesUpto: 4,
		Blockers: []board.Blocker{{ID: 1, Rule: board.BlockerUnattended, Subject: "p-a", Item: "p-a",
			Situation: board.SituationHold, StartedAt: start}},
	}
	var out struct {
		Replies []struct {
			Point, Item string
			Upto        int
		}
		Gestures []struct {
			ID                    int
			Kind, Item, ItemTitle string
			Note                  string
		}
		GesturesUpto int
		Blockers     []struct {
			ID                                        int
			Rule, Subject, Item, ItemTitle, Situation string
			StartedAt                                 string
		}
	}
	raw := marshal(wakeOutput(snap, wake))
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Replies) != 1 || out.Replies[0].Point != "w-q" || out.Replies[0].Item != "p-a" || out.Replies[0].Upto != 1 {
		t.Errorf("réponses : %s", raw)
	}
	if len(out.Gestures) != 1 || out.Gestures[0].ID != 4 || out.Gestures[0].Kind != "sendback" ||
		out.Gestures[0].ItemTitle != "Ma carte" || out.Gestures[0].Note != "ne répond pas" || out.GesturesUpto != 4 {
		t.Errorf("gestes : %s", raw)
	}
	if len(out.Blockers) != 1 {
		t.Fatalf("épisodes : %s", raw)
	}
	if b := out.Blockers[0]; b.ID != 1 || b.Rule != "unattended" || b.Subject != "p-a" || b.Item != "p-a" ||
		b.ItemTitle != "Ma carte" || b.Situation != board.SituationHold || b.StartedAt != "2026-12-09T09:00:00Z" {
		t.Errorf("épisode : %+v", b)
	}
	if strings.Contains(string(raw), "\n") {
		t.Errorf("sur plusieurs lignes : %s", raw)
	}
}

// Un geste handover sort avec l'état de sa relève que porte le Wake.
func TestWakeOutputHandoverState(t *testing.T) {
	t.Parallel()
	wake := board.Wake{
		Gestures:       []board.Gesture{{ID: 5, Kind: board.GestureHandover, Handover: 9}},
		GesturesUpto:   5,
		HandoverStates: map[board.HandoverID]board.HandoverState{9: board.HandoverRequested},
	}
	raw := string(marshal(wakeOutput(board.Snapshot{}, wake)))
	if !strings.Contains(raw, `"handover":9,"handoverState":"requested"`) {
		t.Errorf("geste handover sans son état : %s", raw)
	}
}
