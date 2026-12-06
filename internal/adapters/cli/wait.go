package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// DefaultWaitInterval : la sonde de la base de `wait replies`, aussi rapide que celle du serveur.
const DefaultWaitInterval = 2 * time.Second

// ListeningBeat : l'intervalle auquel `wait replies` écrit son battement en base. La page tient le
// chef pour sourd passé trois battements manqués (listeningTimeout de la page) : les deux se
// règlent ensemble.
const ListeningBeat = 30 * time.Second

// pendingOut est un point et ses réponses non transmises, tels que `wait replies` les écrit : upto
// est la valeur à passer à `point forwarded --upto`.
type pendingOut struct {
	Point     string     `json:"point"`
	Item      string     `json:"item,omitempty"`
	Session   string     `json:"session,omitempty"`
	SessionID string     `json:"sessionId,omitempty"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Upto      int        `json:"upto"`
	Replies   []replyOut `json:"replies"`
}

// WaitReplies bloque jusqu'à ce qu'une réponse de Gabriel soit à transmettre, puis l'écrit sur w en
// JSON et rend nil. Elle relit le tableau d'abord, puis à chaque appel de changed par watch. Une
// base momentanément indisponible (absente, en migration) ne l'arrête pas ; une base plus récente
// que le binaire, si. À l'arrêt de ctx elle n'écrit rien et rend une erreur qui enveloppe
// ctx.Err() : aucune réponse n'est marquée transmise.
//
// Tant qu'elle attend, elle écrit un battement en base au départ puis tous les beat : la page le
// lit pour dire si le chef écoute. Un échec d'écriture est journalisé et n'arrête pas l'attente.
// L'arrêt de ctx efface le battement ; le retour avec des réponses le laisse, le chef relançant
// l'attente aussitôt.
func WaitReplies(ctx context.Context, svc *board.Service, watch func(context.Context, func()) error, beat time.Duration, w io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	wake := make(chan struct{}, 1)
	watchDone := make(chan error, 1)
	go func() {
		watchDone <- watch(ctx, func() {
			select {
			case wake <- struct{}{}:
			default: // un réveil est déjà en attente : la lecture qui suit verra tout
			}
		})
	}()

	var lastBeatErr string
	setListening := func(ctx context.Context, on bool) {
		err := svc.SetListening(ctx, on)
		switch {
		case err == nil:
			lastBeatErr = ""
		case err.Error() != lastBeatErr:
			slog.Warn("wait replies : battement non écrit, la page croira le chef sourd", "err", err)
			lastBeatErr = err.Error()
		}
	}
	interrupted := func() error {
		// ctx est fini : l'effacement a son propre délai.
		clearCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		setListening(clearCtx, false)
		return fmt.Errorf("attente interrompue : %w", ctx.Err())
	}
	ticker := time.NewTicker(beat)
	defer ticker.Stop()
	setListening(ctx, true)
	var lastUnavailable string
	for {
		snap, err := svc.Snapshot(ctx)
		switch {
		case err == nil:
			if pending := board.PendingReplies(snap); len(pending) > 0 {
				return writeJSON(w, pendingOutputs(pending))
			}
			lastUnavailable = ""
		case ctx.Err() != nil:
			return interrupted()
		case errors.Is(err, board.ErrUnavailable) && !errors.Is(err, board.ErrSchemaTooNew):
			if msg := err.Error(); msg != lastUnavailable {
				slog.Warn("wait replies : base indisponible, j'attends", "err", err)
				lastUnavailable = msg
			}
		default:
			return err
		}
		select {
		case <-wake:
		case <-ticker.C:
			setListening(ctx, true)
		case <-ctx.Done():
			return interrupted()
		case err := <-watchDone:
			switch {
			case ctx.Err() != nil:
				return interrupted()
			case err != nil:
				return fmt.Errorf("surveillance de la base : %w", err)
			}
			return errors.New("surveillance de la base arrêtée sans raison")
		}
	}
}

func pendingOutputs(pending []board.PendingReply) []pendingOut {
	out := make([]pendingOut, 0, len(pending))
	for _, p := range pending {
		out = append(out, pendingOut{
			Point: string(p.Point.ID), Item: string(p.Point.Item), Session: p.Point.Session,
			SessionID: string(p.Point.SessionID), Kind: string(p.Point.Kind), Title: string(p.Point.Title),
			Upto: p.Upto(), Replies: repliesOut(p.Replies, p.First),
		})
	}
	return out
}
