package board_test

import (
	"context"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestSetSessionRoleIsKeptByOtherPatches(t *testing.T) {
	s, m, _ := newService(t)
	ctx := context.Background()
	role, now := "reviewer", "Relit"
	if err := s.SetSession(ctx, "w", board.SessionPatch{Role: &role}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSession(ctx, "w", board.SessionPatch{Now: &now}); err != nil {
		t.Fatal(err)
	}
	if got := m.d.sessions["w"].Role; got != "reviewer" {
		t.Errorf("role = %q, want reviewer", got)
	}
	none := ""
	if err := s.SetSession(ctx, "w", board.SessionPatch{Role: &none}); err != nil {
		t.Fatal(err)
	}
	if got := m.d.sessions["w"].Role; got != "" {
		t.Errorf("role effacé = %q, want vide", got)
	}
}
