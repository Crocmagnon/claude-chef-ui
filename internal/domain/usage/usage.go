// Package usage porte les types du domaine pour les quotas d'usage de l'abonnement.
package usage

import (
	"context"
	"errors"
	"time"
)

// ErrNoUsage : aucune donnée de quota exploitable (fichier absent, ou sans fenêtre valide).
var ErrNoUsage = errors.New("aucun quota disponible")

// Window est une fenêtre de quota : part consommée (0 à 100) et instant de remise à zéro.
type Window struct {
	UsedPercent float64
	ResetsAt    time.Time
}

// Snapshot est le dernier état connu des quotas ; une fenêtre absente ou expirée est nil.
type Snapshot struct {
	FiveHour, SevenDay *Window
	// WrittenAt est l'heure à laquelle la source a été écrite : les valeurs vieillissent sans
	// session active.
	WrittenAt time.Time
}

// Reader lit le dernier état des quotas.
type Reader interface {
	Read(ctx context.Context) (Snapshot, error)
}
