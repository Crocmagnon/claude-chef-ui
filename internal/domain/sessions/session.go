// Package sessions porte les types du domaine : sessions Claude Code, événements de transcript et
// ports que les adaptateurs implémentent.
package sessions

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"time"
)

var (
	sessionIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	shortIDRe   = regexp.MustCompile(`^([0-9a-f]{8})?$`)
)

// SessionID est un UUID en minuscules, 36 caractères.
type SessionID string

// ParseSessionID accepte un UUID en minuscules.
func ParseSessionID(s string) (SessionID, error) {
	if !sessionIDRe.MatchString(s) {
		return "", fmt.Errorf("identifiant de session invalide : %q", s)
	}
	return SessionID(s), nil
}

// ShortID est l'identifiant court de la vue agents : 8 caractères hexadécimaux minuscules, ou vide
// pour une session interactive.
type ShortID string

// ParseShortID accepte 8 caractères hexadécimaux minuscules, ou "" (session interactive).
func ParseShortID(s string) (ShortID, error) {
	if !shortIDRe.MatchString(s) {
		return "", fmt.Errorf("identifiant court invalide : %q", s)
	}
	return ShortID(s), nil
}

// SessionKind : "background" ou "interactive", lu tel quel.
type SessionKind string

// BackgroundSession : une session lancée en arrière-plan, que claude attach rejoint.
const BackgroundSession SessionKind = "background"

// Status : "busy", "waiting", "idle", ou "" pour une session arrêtée ; lu tel quel.
type Status string

const (
	StatusBusy    Status = "busy"
	StatusWaiting Status = "waiting"
	StatusIdle    Status = "idle"
)

// Session décrit une session de la vue agents. Kind, State et Status sont lus tels quels : Claude
// Code ne documente pas toutes les valeurs.
type Session struct {
	ID         SessionID
	ShortID    ShortID
	Name, Cwd  string
	Kind       SessionKind
	State      string // "working", "done"…
	Status     Status
	WaitingFor string
	StartedAt  time.Time
}

// Live : la session tourne (Claude Code ne donne status qu'aux sessions vivantes).
// Seule définition de « vivante » : Sort et la page (champ JSON "live") s'en servent.
func (s Session) Live() bool { return s.Status != "" }

// Background : la session tourne en arrière-plan.
func (s Session) Background() bool { return s.Kind == BackgroundSession }

// Busy : la session travaille.
func (s Session) Busy() bool { return s.Status == StatusBusy }

func statusRank(s Session) int {
	switch {
	case !s.Live():
		return 4
	case s.Status == StatusWaiting:
		return 0
	case s.Busy():
		return 1
	case s.Status == StatusIdle:
		return 2
	default:
		return 3
	}
}

// Sort ordonne pour la page : vivantes d'abord (waiting, puis busy, puis idle, puis tout autre
// status), les autres ensuite ; à rang égal, StartedAt décroissant.
func Sort(s []Session) {
	slices.SortStableFunc(s, func(a, b Session) int {
		if c := cmp.Compare(statusRank(a), statusRank(b)); c != 0 {
			return c
		}
		return b.StartedAt.Compare(a.StartedAt)
	})
}

// Lister liste les sessions connues de Claude Code.
type Lister interface {
	List(ctx context.Context) ([]Session, error)
}

// Subagent est un sous-agent en cours d'une session.
type Subagent struct {
	Description, Type string
	StartedAt         time.Time
	Unknown           bool // meta.json illisible ou au format inattendu
}

// Subagents rend les sous-agents en cours d'une session.
type Subagents interface {
	Running(ctx context.Context, id SessionID) ([]Subagent, error)
}
