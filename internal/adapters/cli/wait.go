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

// DefaultQuiet : le calme de `wait board` par défaut, depuis la dernière écriture de la page. La
// page écrit la même durée en dur (QUIET_MS) pour dater le retard d'un geste.
const DefaultQuiet = 60 * time.Second

// ListeningBeat : l'intervalle auquel `wait replies` et `wait board` écrivent leur battement en base. La page tient le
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

// gestureOut est un geste tel que `wait board` et `list gestures` le servent.
type gestureOut struct {
	ID        int64  `json:"id"`
	At        string `json:"at"`
	Kind      string `json:"kind"`
	Item      string `json:"item,omitempty"`
	ItemTitle string `json:"itemTitle,omitempty"`
	Note      string `json:"note,omitempty"`
	PauseFrom string `json:"pauseFrom,omitempty"`
	PauseTo   string `json:"pauseTo,omitempty"`
}

// wakeOut est la sortie de `wait board`, sur une ligne : replies et gestures sont toujours des
// listes, gesturesUpto vaut 0 sans geste.
type wakeOut struct {
	Replies      []pendingOut `json:"replies"`
	Gestures     []gestureOut `json:"gestures"`
	GesturesUpto int64        `json:"gesturesUpto"`
}

func gesturesOut(snap board.Snapshot, gs []board.Gesture) []gestureOut {
	titles := make(map[board.ID]board.Title, len(snap.Items))
	for _, it := range snap.Items {
		titles[it.ID] = it.Title
	}
	out := make([]gestureOut, 0, len(gs))
	for _, g := range gs {
		out = append(out, gestureOut{ID: int64(g.ID), At: g.At.UTC().Format(time.RFC3339), Kind: string(g.Kind),
			Item: string(g.Item), ItemTitle: string(titles[g.Item]), Note: string(g.Note),
			PauseFrom: string(g.PauseFrom), PauseTo: string(g.PauseTo)})
	}
	return out
}

// WaitBoard bloque jusqu'à ce qu'une réponse de Gabriel ou un geste de la page attende le chef et
// que la page n'ait pas écrit depuis quiet, puis écrit tout ce qui attend sur w, en une ligne de
// JSON, et rend nil. Elle relit le tableau d'abord, puis à chaque appel de changed par watch, et à
// l'heure où le calme finit (une page qui s'arrête d'écrire ne signale rien). Une base
// momentanément indisponible ne l'arrête pas ; une base plus récente que le binaire, si.
//
// Au départ elle efface le traitement d'un chef qui ne l'a pas terminé, et pose les battements ;
// elle les réécrit tous les beat. À la sortie elle note ce qu'elle rend (MarkHandling) : un échec
// est journalisé et ne retient pas la sortie. L'arrêt de ctx n'écrit rien sur w et efface les
// battements ; le retour avec du travail les laisse, le chef relançant l'attente aussitôt.
func WaitBoard(ctx context.Context, svc *board.Service, watch func(context.Context, func()) error, beat, quiet time.Duration, w io.Writer) error {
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
	interrupted := func() error {
		// ctx est fini : l'effacement a son propre délai.
		clearCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		logBeat(svc.SetBoardListening(clearCtx, false))
		return fmt.Errorf("attente interrompue : %w", ctx.Err())
	}
	ticker := time.NewTicker(beat)
	defer ticker.Stop()
	logBeat(svc.BeginBoardWait(ctx))

	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	var quietAt <-chan time.Time
	var lastUnavailable string
	for {
		snap, err := svc.Snapshot(ctx)
		switch {
		case err == nil:
			lastUnavailable = ""
			pending, dueAt, ok := board.PendingWake(snap, svc.Now(), quiet)
			if ok {
				return deliver(ctx, svc, snap, pending, w)
			}
			timer.Stop()
			quietAt = nil
			if !dueAt.IsZero() {
				timer.Reset(max(dueAt.Sub(svc.Now()), 0))
				quietAt = timer.C
			}
		case ctx.Err() != nil:
			return interrupted()
		case errors.Is(err, board.ErrUnavailable) && !errors.Is(err, board.ErrSchemaTooNew):
			if msg := err.Error(); msg != lastUnavailable {
				slog.Warn("wait board : base indisponible, j'attends", "err", err)
				lastUnavailable = msg
			}
		default:
			return err
		}
		select {
		case <-wake:
		case <-quietAt:
		case <-ticker.C:
			logBeat(svc.SetBoardListening(ctx, true))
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

// deliver note le traitement, journalise la sortie et écrit ce qui attend.
func deliver(ctx context.Context, svc *board.Service, snap board.Snapshot, pending board.Wake, w io.Writer) error {
	if err := svc.MarkHandling(ctx, pending); err != nil {
		slog.Warn("wait board : traitement non noté, le chef sera réveillé à nouveau si besoin", "err", err)
	}
	now := svc.Now()
	var oldest time.Duration
	for _, g := range pending.Gestures {
		oldest = max(oldest, now.Sub(g.At))
	}
	slog.Info("wait board : sortie", "points", len(pending.Replies), "gestes", len(pending.Gestures),
		"gestePlusAncien", oldest.Round(time.Second))
	out := wakeOut{Replies: pendingOutputs(pending.Replies), Gestures: gesturesOut(snap, pending.Gestures),
		GesturesUpto: int64(pending.GesturesUpto)}
	_, err := w.Write(append(marshal(out), '\n'))
	return err
}
