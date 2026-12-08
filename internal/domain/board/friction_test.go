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

func TestImportFrictionsOnlyIntoEmptyCollection(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	day := time.Date(2026, 12, 2, 11, 0, 0, 0, time.UTC)
	fs := []board.Friction{
		{ID: "fm-2026-12-02-01", At: day, Author: "gabriel", Text: "Une"},
		{ID: "fm-2026-12-02-02", At: day, Author: "gabriel", Text: "(soir) Deux"},
	}
	// Le reste du tableau peut être rempli : seule la collection des frictions compte.
	m.d.notes["n"] = board.Note{ID: "n", Title: "Déjà là"}
	if err := s.ImportFrictions(ctx, fs); err != nil {
		t.Fatal(err)
	}
	want := board.Friction{ID: "fm-2026-12-02-02", At: day, Author: "gabriel", Text: "(soir) Deux", CreatedAt: t0, UpdatedAt: t0}
	if len(m.d.frictions) != 2 || m.d.frictions["fm-2026-12-02-02"] != want {
		t.Errorf("frictions importées : %+v", m.d.frictions)
	}
	err := s.ImportFrictions(ctx, []board.Friction{{ID: "x", At: day, Author: "g", Text: "T"}})
	if !errors.Is(err, board.ErrFrictionsNotEmpty) {
		t.Errorf("second import : got %v, want ErrFrictionsNotEmpty", err)
	}
	if len(m.d.frictions) != 2 {
		t.Errorf("écrit malgré le refus : %+v", m.d.frictions)
	}
}

func TestImportFrictionsIsAllOrNothing(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	day := time.Date(2026, 12, 2, 11, 0, 0, 0, time.UTC)
	for name, fs := range map[string][]board.Friction{
		"texte vide":   {{ID: "a", At: day, Author: "g", Text: "Bonne"}, {ID: "b", At: day, Author: "g"}},
		"sans date":    {{ID: "a", Author: "g", Text: "T"}},
		"id en double": {{ID: "a", At: day, Author: "g", Text: "T"}, {ID: "a", At: day, Author: "g", Text: "U"}},
	} {
		if err := s.ImportFrictions(ctx, fs); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
	if len(m.d.frictions) != 0 {
		t.Errorf("écrit malgré le refus : %+v", m.d.frictions)
	}
}

func TestImportSnapshotCarriesFrictions(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	f := board.Friction{ID: "f", At: t0, Author: "g", Text: "T", CreatedAt: t0, UpdatedAt: t0}
	if err := s.Import(ctx, board.Snapshot{Frictions: []board.Friction{f}}); err != nil {
		t.Fatal(err)
	}
	if got := m.d.frictions["f"]; got != f {
		t.Fatalf("friction importée : %+v", got)
	}
	err := s.Import(ctx, board.Snapshot{Notes: []board.Note{{ID: "n", Title: "T"}}})
	if !errors.Is(err, board.ErrNotEmpty) {
		t.Fatalf("base avec une seule friction : got %v, want ErrNotEmpty", err)
	}
	for name, snap := range map[string]board.Snapshot{
		"texte sur deux lignes": {Frictions: []board.Friction{{ID: "f", At: t0, Author: "g", Text: "a\nb"}}},
		"sans date":             {Frictions: []board.Friction{{ID: "f", Author: "g", Text: "T"}}},
	} {
		s, _, _ := newService(t)
		if err := s.Import(ctx, snap); err == nil {
			t.Errorf("import d'une friction %s : accepté", name)
		}
	}
}
