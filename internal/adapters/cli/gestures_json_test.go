package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// `wait board` et `list gestures` servent un geste en attente sous la même forme : le chef lit
// l'une ou l'autre.
func TestWaitAndListServeTheSameGesture(t *testing.T) {
	t.Parallel()
	g := board.Gesture{ID: 7, At: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC), Kind: board.GestureHandover,
		Item: "carte", Note: "mot", PauseFrom: board.PauseNone, PauseTo: board.PauseFull, Handover: 3}
	snap := board.Snapshot{
		Items:          []board.Item{{ID: "carte", Title: "Titre"}},
		Gestures:       []board.Gesture{g},
		HandoverStates: map[board.HandoverID]board.HandoverState{3: board.HandoverRequested},
	}
	wait, err := json.Marshal(gesturesOut(snap, snap.Gestures))
	if err != nil {
		t.Fatal(err)
	}
	listed := entries(snap, "gestures", false)
	list, err := json.Marshal([]json.RawMessage{listed[0].json()})
	if err != nil {
		t.Fatal(err)
	}
	if string(wait) != string(list) {
		t.Errorf("wait board :\n%s\nlist gestures :\n%s", wait, list)
	}
	for _, key := range []string{`"itemTitle":"Titre"`, `"handoverState":"` + string(board.HandoverRequested) + `"`,
		`"pauseTo":"` + string(board.PauseFull) + `"`} {
		if !strings.Contains(string(wait), key) {
			t.Errorf("geste sans %s : %s", key, wait)
		}
	}
}
