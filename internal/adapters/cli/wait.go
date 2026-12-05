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
func WaitReplies(ctx context.Context, svc *board.Service, watch func(context.Context, func()) error, w io.Writer) error {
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

	interrupted := func() error { return fmt.Errorf("attente interrompue : %w", ctx.Err()) }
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
