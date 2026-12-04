package sessions

import (
	"context"
	"errors"
	"time"
)

type EventKind string // "user" | "assistant" | "command" (commande ! ou /, texte brut) | "tool" | "unknown" | "truncated" | "reset"

type Event struct {
	Kind    EventKind
	At      time.Time // zéro pour "truncated" et "reset"
	Text    string    // vide pour "unknown", "truncated", "reset"
	Skipped int       // seulement pour "truncated"
	Offset  int64     // octet qui suit la ligne ; 0 pour "truncated" et "reset" (pas d'id SSE)
}

type FollowOptions struct {
	From    int64 // octet de reprise ; 0 : depuis le début
	Backlog int   // nombre maximal d'événements déjà écrits envoyés à l'ouverture
}

var ErrNoTranscript = errors.New("transcript introuvable")

type Transcripts interface {
	// Follow émet les événements puis suit le fichier jusqu'à l'annulation de ctx ;
	// rend nil sur annulation, ErrNoTranscript sans rien émettre si le fichier n'existe pas,
	// l'erreur de emit si emit échoue.
	Follow(ctx context.Context, id SessionID, opt FollowOptions, emit func(Event) error) error
}
