package cli

import (
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// list items --json et get items servent newAt, comme /api/board : la page et le chef lisent la
// même nouveauté.
func TestItemEntriesServeNewAt(t *testing.T) {
	at := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	snap := board.Snapshot{Items: []board.Item{
		{ID: "p-a", Project: "p", State: board.ItemValidate, StatusAt: at.Add(-time.Minute), WaitingAt: at},
	}}
	es := entries(snap, nil, "items", false)
	if len(es) != 1 {
		t.Fatalf("entrées : %d", len(es))
	}
	if got, _ := es[0].lookup("newAt").(time.Time); !got.Equal(at) {
		t.Errorf("newAt = %v, want %v", es[0].lookup("newAt"), at)
	}
}
