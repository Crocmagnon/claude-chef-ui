package board

import (
	"context"
	"time"
)

// Retention : un point fermé, un fait, un geste traité, un blocage fermé ou une carte écartée plus
// anciens sortent du tableau.
const Retention = 30 * 24 * time.Hour

// PurgeCounts : ce qu'une purge a supprimé.
type PurgeCounts struct{ Points, Done, Items, Gestures, Blockers int }

// Purge supprime du tableau ce qui a fini depuis plus de Retention, à l'horloge du Service.
func (s *Service) Purge(ctx context.Context) (PurgeCounts, error) {
	return s.store.Purge(ctx, s.now().Add(-Retention))
}
