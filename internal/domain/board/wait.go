package board

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// WaitWake bloque jusqu'à ce qu'une réponse de Gabriel ou un geste de la page attende le chef et
// que la page n'ait pas écrit depuis quiet, puis note ce qui attend (MarkHandling) et le rend, avec
// le tableau lu et l'état des relèves des gestes rendus (HandoverStates). Un épisode de blocage dû
// la réveille aussi, sans attendre le calme (PendingWake) ; elle l'attend alors à l'heure où
// l'épisode devient dû, même sans changement. Elle relit le tableau d'abord, puis à chaque appel de
// changed par watch, et à l'heure où le calme finit (une page qui s'arrête d'écrire ne signale
// rien). Une base momentanément indisponible ne l'arrête pas ; une base plus récente que le
// binaire, si.
//
// Au départ elle efface le traitement d'un chef qui ne l'a pas terminé, et pose les battements ;
// elle les réécrit tous les beat. Si la base manquait au départ, le départ est rejoué à chaque
// battement jusqu'à ce qu'il passe. Un échec de MarkHandling est journalisé et ne retient pas la
// sortie. L'arrêt de ctx rend une erreur et efface les battements ; le retour avec du travail les
// laisse, le chef relançant l'attente aussitôt.
func (s *Service) WaitWake(ctx context.Context, watch func(context.Context, func()) error, beat, quiet time.Duration) (Wake, Snapshot, error) {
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
	logBeat := func(err error) {
		switch {
		case err == nil:
			lastBeatErr = ""
		case err.Error() != lastBeatErr:
			slog.Warn("wait board : battement non écrit, la page croira le chef sourd", "err", err)
			lastBeatErr = err.Error()
		}
	}
	interrupted := func() (Wake, Snapshot, error) {
		// ctx est fini : l'effacement a son propre délai.
		clearCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		logBeat(s.SetBoardListening(clearCtx, false))
		return Wake{}, Snapshot{}, fmt.Errorf("attente interrompue : %w", ctx.Err())
	}
	ticker := time.NewTicker(beat)
	defer ticker.Stop()
	// Le départ se rejoue à chaque battement tant qu'il n'a pas réussi : sans lui, le vieux
	// traitement resterait et la page croirait le chef occupé.
	begun := false
	begin := func() {
		err := s.BeginBoardWait(ctx)
		begun = err == nil
		logBeat(err)
	}
	begin()

	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	var quietAt <-chan time.Time
	var lastUnavailable string
	for {
		snap, err := s.Snapshot(ctx)
		switch {
		case err == nil:
			lastUnavailable = ""
			pending, dueAt, ok := PendingWake(snap, s.Now(), quiet)
			if ok {
				return pending, s.handOver(ctx, snap, pending), nil
			}
			timer.Stop()
			quietAt = nil
			if !dueAt.IsZero() {
				timer.Reset(max(dueAt.Sub(s.Now()), 0))
				quietAt = timer.C
			}
		case ctx.Err() != nil:
			return interrupted()
		case errors.Is(err, ErrUnavailable) && !errors.Is(err, ErrSchemaTooNew):
			if msg := err.Error(); msg != lastUnavailable {
				slog.Warn("wait board : base indisponible, j'attends", "err", err)
				lastUnavailable = msg
			}
		default:
			return Wake{}, Snapshot{}, err
		}
		select {
		case <-wake:
		case <-quietAt:
		case <-ticker.C:
			if begun {
				logBeat(s.SetBoardListening(ctx, true))
			} else {
				begin()
			}
		case <-ctx.Done():
			return interrupted()
		case err := <-watchDone:
			switch {
			case ctx.Err() != nil:
				return interrupted()
			case err != nil:
				return Wake{}, Snapshot{}, fmt.Errorf("surveillance de la base : %w", err)
			}
			return Wake{}, Snapshot{}, errors.New("surveillance de la base arrêtée sans raison")
		}
	}
}

// handOver note le traitement, journalise la sortie et rend snap avec l'état des relèves des
// gestes rendus.
func (s *Service) handOver(ctx context.Context, snap Snapshot, pending Wake) Snapshot {
	if err := s.MarkHandling(ctx, pending); err != nil {
		slog.Warn("wait board : traitement non noté, le chef sera réveillé à nouveau si besoin", "err", err)
	}
	now := s.Now()
	var oldest time.Duration
	for _, g := range pending.Gestures {
		oldest = max(oldest, now.Sub(g.At))
	}
	var oldestBlocker time.Duration
	for _, b := range pending.Blockers {
		oldestBlocker = max(oldestBlocker, now.Sub(b.StartedAt))
	}
	slog.Info("wait board : sortie", "points", len(pending.Replies), "gestes", len(pending.Gestures),
		"gestePlusAncien", oldest.Round(time.Second), "blocages", len(pending.Blockers),
		"blocagePlusAncien", oldestBlocker.Round(time.Second))
	if states, err := s.HandoverStatesOf(ctx, pending.Gestures); err != nil {
		slog.Warn("wait board : état des relèves illisible, les gestes handover partent sans", "err", err)
	} else {
		snap.HandoverStates = states
	}
	return snap
}
