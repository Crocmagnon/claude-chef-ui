package board_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestAddRefusesFutureDate(t *testing.T) {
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
			s, _, _ := newService(t)
			if err := add(s, t0.Add(time.Second)); !errors.Is(err, board.ErrFuture) {
				t.Errorf("une seconde dans le futur : got %v, want ErrFuture", err)
			}
			// Heure de Paris (UTC+1) écrite avec un Z : une heure dans le futur.
			if err := add(s, t0.Add(time.Hour)); !errors.Is(err, board.ErrFuture) {
				t.Errorf("une heure dans le futur : got %v, want ErrFuture", err)
			}
			if err := add(s, t0); err != nil {
				t.Errorf("maintenant : %v", err)
			}
		})
	}
}
