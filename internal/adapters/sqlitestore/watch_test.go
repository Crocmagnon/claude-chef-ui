package sqlitestore

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

const testInterval = 20 * time.Millisecond

// signals rend un changed qui ne bloque jamais et le canal où ses appels arrivent.
func signals() (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	return ch, func() {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func waitChanged(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatalf("%s : changed pas appelé en une seconde", what)
	}
}

// runWatch lance watch jusqu'à la fin du test et vérifie qu'il rend nil.
func runWatch(t *testing.T, watch func(ctx context.Context) error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- watch(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Watch : %v", err)
		}
	})
}

func TestWatchSeesOtherConnection(t *testing.T) {
	path := tempPath(t)
	watched, other := open(t, path), open(t, path)
	ch, changed := signals()
	runWatch(t, func(ctx context.Context) error { return watched.Watch(ctx, testInterval, changed) })

	// Watch prend sa valeur de référence en démarrant : on écrit jusqu'au premier changement vu
	// pour savoir qu'il tourne.
	deadline := time.After(2 * time.Second)
	for i := 0; ; i++ {
		putNote(t, other, fmt.Sprintf("echauffement-%d", i))
		select {
		case <-ch:
		case <-time.After(10 * testInterval):
			continue
		case <-deadline:
			t.Fatal("Watch ne voit aucune écriture")
		}
		break
	}
	// Une écriture d'échauffement vue en retard ne doit pas valider les attentes suivantes.
	time.Sleep(2 * testInterval)
	select {
	case <-ch:
	default:
	}

	old := time.Now().AddDate(0, 0, -31)
	err := other.Update(context.Background(), func(tx board.Tx) error {
		return tx.PutDone(board.DoneItem{ID: "ancien", Title: "Ancien", At: old})
	})
	if err != nil {
		t.Fatal(err)
	}
	waitChanged(t, ch, "écriture par un autre Store")

	err = other.Update(context.Background(), func(tx board.Tx) error {
		return tx.PutProject(board.Project{ID: "p", Title: "T", Steps: []board.ProjectStep{{ID: "e1", Title: "A", Rank: 1}}})
	})
	if err != nil {
		t.Fatal(err)
	}
	waitChanged(t, ch, "étape écrite par un autre Store")

	_, done, _, err := watched.Purge(context.Background(), time.Now().AddDate(0, 0, -30))
	if err != nil || done != 1 {
		t.Fatal(errors.Join(err, fmt.Errorf("%d faits purgés, want 1", done)))
	}
	waitChanged(t, ch, "purge par le même Store")
}
