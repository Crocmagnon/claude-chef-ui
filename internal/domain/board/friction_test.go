package board_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestAddFrictionDatesAndRemoves(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	ctx := context.Background()
	if err := s.AddFriction(ctx, board.Friction{ID: "f1", Author: "atelier", Text: "Le hook relance tout"}); err != nil {
		t.Fatal(err)
	}
	want := board.Friction{ID: "f1", At: t0, Author: "atelier", Text: "Le hook relance tout", CreatedAt: t0, UpdatedAt: t0}
	if got := m.d.frictions["f1"]; got != want {
		t.Errorf("friction = %+v\nwant %+v", got, want)
	}
	c.tick()
	at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.FixedZone("CET", 3600))
	if err := s.AddFriction(ctx, board.Friction{ID: "f2", At: at, Author: "jardin", Text: "Datée"}); err != nil {
		t.Fatal(err)
	}
	if got := m.d.frictions["f2"]; !got.At.Equal(at) || got.At.Location() != time.UTC || !got.CreatedAt.Equal(c.now) {
		t.Errorf("friction datée = %+v", got)
	}
	if err := s.AddFriction(ctx, board.Friction{ID: "f1", Author: "atelier", Text: "Autre"}); !errors.Is(err, board.ErrExists) {
		t.Errorf("même id : got %v, want ErrExists", err)
	}
	if err := s.RemoveFriction(ctx, "f1"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveFriction(ctx, "f1"); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("seconde suppression : got %v, want ErrNotFound", err)
	}
}

func TestAddFrictionValidates(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	for name, f := range map[string]board.Friction{
		"id vide":            {Author: "a", Text: "T"},
		"auteur vide":        {ID: "f", Text: "T"},
		"auteur deux lignes": {ID: "f", Author: "a\nb", Text: "T"},
		"texte vide":         {ID: "f", Author: "a"},
		"texte deux lignes":  {ID: "f", Author: "a", Text: "a\rb"},
	} {
		if err := s.AddFriction(ctx, f); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
	if len(m.d.frictions) != 0 {
		t.Errorf("écrit malgré le refus : %+v", m.d.frictions)
	}
}
