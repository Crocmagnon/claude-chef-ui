package main

import (
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/httpui"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestWithoutWritesCutsCardsAndPointReplies(t *testing.T) {
	t.Parallel()
	svc := board.New(nil, time.Now)
	deps := withoutWrites(httpui.Deps{Items: svc, Points: svc, Backlog: 300})
	if deps.Items != nil || deps.Points != nil {
		t.Errorf("Items=%v Points=%v : les écritures de la page doivent être coupées", deps.Items, deps.Points)
	}
	if deps.Backlog != 300 {
		t.Errorf("Backlog = %d, le reste des dépendances ne doit pas changer", deps.Backlog)
	}
}
