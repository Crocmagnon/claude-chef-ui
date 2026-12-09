package main

import (
	"context"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/sqlitestore"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// Une base d'avant le retrait de chef handover seed garde sa ligne seed (done) : elle s'ouvre, la
// ligne reste la dernière passation, aucune relève n'est ouverte, et une relève se demande.
func TestSeedRowFromOlderBase(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.ok("note", "set", "n", "--title", "Crée la base")
	st, err := sqlitestore.Open(t.Context(), b.db)
	if err != nil {
		t.Fatal(err)
	}
	at := b.now.Add(-time.Hour)
	err = st.Update(context.Background(), func(tx board.Tx) error {
		_, err := tx.AddHandover(board.Handover{Trigger: board.TriggerSeed, State: board.HandoverDone,
			Text: "ancienne passation", TextAt: at, CreatedAt: at, UpdatedAt: at})
		return err
	})
	if cerr := st.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}

	if out := b.ok("chef", "handover", "status"); out != "aucune relève ouverte\n" {
		t.Errorf("status : %q", out)
	}
	if out := b.ok("get", "handover"); out != "relève 1, passation du 2026-12-04T08:00:00Z\n\nancienne passation\n" {
		t.Errorf("get handover : %q", out)
	}
	if _, err := b.asPage(nil).RequestHandover(context.Background(), board.Gabriel); err != nil {
		t.Fatal(err)
	}
	if out := b.ok("chef", "handover", "ready", "--text", "nouvelle", "--as", "chef"); out != "relève 2 : prête\n" {
		t.Errorf("ready : %q", out)
	}
}
