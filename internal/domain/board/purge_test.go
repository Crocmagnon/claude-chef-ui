package board_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// Le Service décide de la rétention : il purge ce qui est plus vieux que Retention à son horloge.
func TestServicePurge(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	m.purgeCounts = board.PurgeCounts{Points: 2, Done: 1}
	got, err := s.Purge(ctx)
	if err != nil || got != m.purgeCounts {
		t.Fatalf("Purge = %+v, %v", got, err)
	}
	if want := c.now.Add(-board.Retention); len(m.purgedBefore) != 1 || !m.purgedBefore[0].Equal(want) {
		t.Fatalf("purgé avant %v, attendu %v", m.purgedBefore, want)
	}
	if board.Retention != 30*24*time.Hour {
		t.Fatalf("Retention = %v, attendu 30 jours", board.Retention)
	}
}

func TestServicePurgeError(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	m.purgeErr = errors.New("base occupée")
	if _, err := s.Purge(ctx); !errors.Is(err, m.purgeErr) {
		t.Fatalf("erreur %v", err)
	}
}
