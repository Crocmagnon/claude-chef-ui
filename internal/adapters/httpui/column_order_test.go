package httpui

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// L'ordre d'une colonne s'écrit deux fois, en Go (list items du chef) et en JS (la page) : ce jeu
// d'essai, lu aussi par page_test.mjs, les tient ensemble.
func TestColumnOrderSharedWithPage(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("page/testdata/column-order.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Items []struct {
			ID, Waiting, Due string
			Rank             int
			CreatedAt        time.Time
		}
		Want []string
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	var items []board.Item
	for _, it := range fixture.Items {
		items = append(items, board.Item{ID: board.ID(it.ID), Rank: it.Rank, Waiting: board.Line(it.Waiting),
			Due: board.Due(it.Due), CreatedAt: it.CreatedAt})
	}
	slices.SortStableFunc(items, board.CompareItemsInColumn)
	var got []string
	for _, it := range items {
		got = append(got, string(it.ID))
	}
	if !slices.Equal(got, fixture.Want) {
		t.Errorf("ordre : %v, want %v", got, fixture.Want)
	}
}
