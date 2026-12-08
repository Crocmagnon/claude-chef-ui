package board_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestSetSessionRoleIsKeptByOtherPatches(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	role, now := board.Role("reviewer"), "Relit"
	if err := s.SetSession(ctx, "w", board.SessionPatch{Role: &role}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSession(ctx, "w", board.SessionPatch{Now: &now}); err != nil {
		t.Fatal(err)
	}
	if got := m.d.sessions["w"].Role; got != "reviewer" {
		t.Errorf("role = %q, want reviewer", got)
	}
	none := board.Role("")
	if err := s.SetSession(ctx, "w", board.SessionPatch{Role: &none}); err != nil {
		t.Fatal(err)
	}
	if got := m.d.sessions["w"].Role; got != "" {
		t.Errorf("role effacé = %q, want vide", got)
	}
}

func TestParseRole(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"", "worker", "reviewer", "project-lead", "a1", strings.Repeat("a", 32)} {
		if _, err := board.ParseRole(ok); err != nil {
			t.Errorf("%q refusé : %v", ok, err)
		}
	}
	for _, bad := range []string{"Worker", "deux mots", "a\nb", "é", "-", strings.Repeat("a", 33), "a/b"} {
		if _, err := board.ParseRole(bad); err == nil {
			t.Errorf("%q accepté", bad)
		}
	}
}

func TestSetSessionRefusesBadRole(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	bad := board.Role("Deux mots")
	if err := s.SetSession(context.Background(), "w", board.SessionPatch{Role: &bad}); err == nil {
		t.Error("rôle invalide accepté")
	}
	if _, found := m.d.sessions["w"]; found {
		t.Error("une écriture refusée a créé la ligne")
	}
}
