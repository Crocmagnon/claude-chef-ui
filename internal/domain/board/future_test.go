package board_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestAddRefusesFutureDate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, add := range map[string]func(*board.Service, time.Time) error{
		"fait": func(s *board.Service, at time.Time) error {
			return s.AddDone(ctx, board.DoneItem{ID: "d", Title: "T", At: at})
		},
		"friction": func(s *board.Service, at time.Time) error {
			return s.AddFriction(ctx, board.Friction{ID: "f", Author: "a", Text: "T", At: at})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, _, _ := newService(t)
			if err := add(s, t0.Add(3*time.Minute)); !errors.Is(err, board.ErrFuture) {
				t.Errorf("trois minutes dans le futur : got %v, want ErrFuture", err)
			}
			// Heure de Paris (UTC+1) écrite avec un Z : une heure dans le futur.
			if err := add(s, t0.Add(time.Hour)); !errors.Is(err, board.ErrFuture) {
				t.Errorf("une heure dans le futur : got %v, want ErrFuture", err)
			}
			// Une heure arrondie à la minute suivante passe, ramenée à maintenant.
			if err := add(s, t0.Add(time.Minute)); err != nil {
				t.Errorf("une minute dans le futur : %v", err)
			}
		})
	}
}
