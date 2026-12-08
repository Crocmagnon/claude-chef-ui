package sessions

import (
	"context"
	"errors"
	"time"
)

type EventKind string

const (
	KindUser      EventKind = "user"
	KindAssistant EventKind = "assistant"
	KindCommand   EventKind = "command" // commande ! ou /, texte brut
	KindTool      EventKind = "tool"
	KindUnknown   EventKind = "unknown"
	KindTruncated EventKind = "truncated"
	KindReset     EventKind = "reset"
	KindPeerIn    EventKind = "peer-in"  // message reçu d'une autre session
	KindPeerOut   EventKind = "peer-out" // message envoyé par SendMessage
	KindModel     EventKind = "model"    // modèle et effort actuels de la session
)

// ToolCall est un appel d'outil : Summary tient sur une ligne, Detail en donne l'entrée complète.
type ToolCall struct{ Name, Summary, Detail string }

type Event struct {
	Kind    EventKind
	At      time.Time // zéro pour "truncated" et "reset"
	Text    string    // vide pour "unknown", "truncated", "reset" et les appels d'outils
	Skipped int       // seulement pour "truncated"
	// Octet qui suit la ligne ; 0 pour "truncated" et "reset", et pour les événements d'une ligne
	// qui en donne plusieurs, sauf le dernier (pas d'id SSE).
	Offset   int64
	Peer     string // peer-in : expéditeur ; peer-out : destinataire
	Handback bool   // peer-in : retour d'un sous-agent
	// peer-in, peer-out : une ligne qui résume le message, pour la vue repliée.
	Summary string
	// peer-in : notes du harnais retirées de Text, telles qu'écrites.
	Notes []string
	// model : modèle et effort de la dernière réponse ; Effort vide si le transcript ne l'enregistre pas.
	Model, Effort string
	Tools         []ToolCall // tool : un par appel ; vide pour les autres (fin de tâche, sortie de !, contexte compacté)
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

// Rest : l'état du tour d'une session, lu dans la queue de son transcript.
type Rest struct {
	Idle     bool
	Since    time.Time // passage au repos, quand Idle
	Fallback bool      // fin de tour illisible : Idle vrai, Since = dernière modification du fichier
}

// RestReader lit le repos d'une session. ErrNoTranscript : pas de fichier.
type RestReader interface {
	Rest(ctx context.Context, id SessionID, now time.Time) (Rest, error)
}
