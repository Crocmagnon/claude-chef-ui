package board

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// HandoverDueConfig : les seuils de la relève due. Le calme exigé baisse linéairement de Quiet à
// ContextThreshold jusqu'à zéro à ContextCeiling.
type HandoverDueConfig struct {
	Age              time.Duration // âge du chef à partir duquel la relève est due
	Quiet            time.Duration // calme exigé de base
	ContextThreshold int64         // taille du contexte (tokens) à partir de laquelle elle est due
	ContextCeiling   int64         // taille où le calme exigé est nul
}

// DefaultHandoverDue : les seuils de docs/plans/2026-12-08-releve-contexte-design.md.
func DefaultHandoverDue() HandoverDueConfig {
	return HandoverDueConfig{Age: 8 * time.Hour, Quiet: 30 * time.Minute,
		ContextThreshold: 250_000, ContextCeiling: 340_000}
}

// Validate refuse des seuils incohérents : un plafond qui ne dépasse pas le seuil rendrait la
// pente du calme indéfinie.
func (c HandoverDueConfig) Validate() error {
	switch {
	case c.Age <= 0:
		return errors.New("relève due : l'âge doit être positif")
	case c.Quiet < 0:
		return errors.New("relève due : le calme ne peut pas être négatif")
	case c.ContextThreshold <= 0:
		return errors.New("relève due : le seuil de contexte doit être positif")
	case c.ContextCeiling <= c.ContextThreshold:
		return errors.New("relève due : le plafond de contexte doit dépasser le seuil")
	}
	return nil
}

// HandoverReason : pourquoi une relève est due.
type HandoverReason string

const (
	ReasonAge        HandoverReason = "age"
	ReasonContext    HandoverReason = "context"
	ReasonCompaction HandoverReason = "compaction"
)

// HandoverBlock : ce qui retient une relève due.
type HandoverBlock string

const (
	BlockQuiet          HandoverBlock = "quiet"
	BlockPauseFull      HandoverBlock = "pause-full"
	BlockFailedHandover HandoverBlock = "failed-handover"
	BlockOpenHandover   HandoverBlock = "open-handover"
)

// HandoverFacts : ce que la règle juge. ContextTokens nil : taille inconnue (aucune requête lue),
// le motif context ne joue pas. Compactions : les compactions automatiques d'après StartedAt.
// LastHumanAt nul : aucun message de Gabriel depuis le départ.
type HandoverFacts struct {
	Now, StartedAt time.Time
	ContextTokens  *int64
	Compactions    int
	LastHumanAt    time.Time
	Pause          PauseLevel
	FailedHandover bool // une relève échouée a ce chef pour OldID
	OpenHandover   bool
}

// HandoverVerdict : le verdict et ses chiffres. CanGo ne dit pas que le chef peut partir : il lui
// reste la condition qu'il est seul à connaître (aucun geste, réponse ou message en attente).
type HandoverVerdict struct {
	Due                bool
	CanGo              bool
	Reasons            []HandoverReason
	AgeMinutes         int
	ContextTokens      *int64
	Compactions        int
	QuietNeededMinutes int
	QuietMinutes       int
	LastHumanAt        time.Time
	BlockedBy          []HandoverBlock
}

// quietFor : le calme exigé à ce contexte : Quiet jusqu'au seuil, nul au plafond, linéaire entre.
func (c HandoverDueConfig) quietFor(tokens int64) time.Duration {
	switch {
	case tokens <= c.ContextThreshold:
		return c.Quiet
	case tokens >= c.ContextCeiling:
		return 0
	}
	span := c.ContextCeiling - c.ContextThreshold
	return time.Duration(int64(c.Quiet) * (c.ContextCeiling - tokens) / span)
}

// EvaluateHandover applique la règle. Pure : le temps et la lecture sont dans f.
func EvaluateHandover(f HandoverFacts, cfg HandoverDueConfig) HandoverVerdict {
	age := f.Now.Sub(f.StartedAt)
	v := HandoverVerdict{AgeMinutes: int(age.Minutes()), ContextTokens: f.ContextTokens,
		Compactions: f.Compactions, LastHumanAt: f.LastHumanAt}

	needed := cfg.Quiet
	reason := func(r HandoverReason, quiet time.Duration) {
		if len(v.Reasons) == 0 || quiet < needed {
			needed = quiet
		}
		v.Reasons = append(v.Reasons, r)
	}
	if age >= cfg.Age {
		reason(ReasonAge, cfg.Quiet)
	}
	if f.ContextTokens != nil && *f.ContextTokens >= cfg.ContextThreshold {
		reason(ReasonContext, cfg.quietFor(*f.ContextTokens))
	}
	if f.Compactions > 0 {
		reason(ReasonCompaction, 0)
	}

	since := f.StartedAt
	if f.LastHumanAt.After(since) {
		since = f.LastHumanAt
	}
	quiet := max(f.Now.Sub(since), 0)
	v.QuietNeededMinutes, v.QuietMinutes = int(needed.Minutes()), int(quiet.Minutes())

	v.Due = len(v.Reasons) > 0
	if !v.Due {
		return v
	}
	if quiet < needed {
		v.BlockedBy = append(v.BlockedBy, BlockQuiet)
	}
	if f.Pause == PauseFull {
		v.BlockedBy = append(v.BlockedBy, BlockPauseFull)
	}
	if f.FailedHandover {
		v.BlockedBy = append(v.BlockedBy, BlockFailedHandover)
	}
	if f.OpenHandover {
		v.BlockedBy = append(v.BlockedBy, BlockOpenHandover)
	}
	v.CanGo = len(v.BlockedBy) == 0
	return v
}

// ChefTranscript : ce que la règle lit du transcript du chef, d'un seul parcours. ContextTokens nil :
// aucune requête d'usage non nul (chef qui vient de partir). Compactions : les compactions
// automatiques datées d'après since ; LastHumanAt : le dernier message de Gabriel d'après since.
type ChefTranscript struct {
	ContextTokens *int64
	Compactions   int
	LastHumanAt   time.Time
}

// ChefTranscripts lit le transcript du chef. Une lecture illisible ou partielle est une erreur :
// elle ne rend pas un verdict partiel.
type ChefTranscripts interface {
	ReadChef(ctx context.Context, id sessions.SessionID, since time.Time) (ChefTranscript, error)
}

// HandoverDue juge le chef de la base, quel que soit l'appelant : un chef neuf qui n'a pas encore
// mis son id à jour ne doit pas lire le transcript de l'ancien. Refuse quand cet id n'est pas une
// session « chef » vivante de la vue.
func (s *Service) HandoverDue(ctx context.Context, lister sessions.Lister, tr ChefTranscripts, cfg HandoverDueConfig, chefName string) (HandoverVerdict, error) {
	if err := cfg.Validate(); err != nil {
		return HandoverVerdict{}, err
	}
	var chefID sessions.ShortID
	err := s.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Chef()
		chefID = c.ChefSessionID
		return err
	})
	if err != nil {
		return HandoverVerdict{}, err
	}
	if chefID == "" {
		return HandoverVerdict{}, errors.New("aucun chef en base : chef-board chef set --session-id <id court du chef>")
	}
	all, err := lister.List(ctx)
	if err != nil {
		return HandoverVerdict{}, fmt.Errorf("claude agents : %w", err)
	}
	chef, ok := liveChef(all, chefID, chefName)
	if !ok {
		return HandoverVerdict{}, fmt.Errorf("le chef de la base (%s) n'est pas le chef vivant : %w", chefID, ErrConflict)
	}
	read, err := tr.ReadChef(ctx, chef.ID, chef.StartedAt)
	if err != nil {
		return HandoverVerdict{}, fmt.Errorf("transcript du chef %s : %w", chefID, err)
	}

	var f HandoverFacts
	err = s.store.Update(ctx, func(tx Tx) error {
		f = HandoverFacts{Now: s.nowUTC(), StartedAt: chef.StartedAt, ContextTokens: read.ContextTokens,
			Compactions: read.Compactions, LastHumanAt: read.LastHumanAt}
		c, err := tx.Chef()
		if err != nil {
			return err
		}
		f.Pause = c.Pause
		if _, f.OpenHandover, err = tx.OpenHandover(); err != nil {
			return err
		}
		failed, err := tx.HandoversFailedSince(chef.StartedAt)
		if err != nil {
			return err
		}
		f.FailedHandover = slices.ContainsFunc(failed, func(h Handover) bool { return h.OldID == chefID })
		return nil
	})
	if err != nil {
		return HandoverVerdict{}, err
	}
	return EvaluateHandover(f, cfg), nil
}

// liveChef : la session vivante nommée « chef » qui porte id, comme la page la désigne (Join).
func liveChef(all []sessions.Session, id sessions.ShortID, name string) (sessions.Session, bool) {
	i := slices.IndexFunc(all, func(a sessions.Session) bool {
		return a.Live() && a.Name == name &&
			(a.ShortID == id || (a.ShortID == "" && strings.HasPrefix(string(a.ID), string(id))))
	})
	if i < 0 {
		return sessions.Session{}, false
	}
	return all[i], true
}
