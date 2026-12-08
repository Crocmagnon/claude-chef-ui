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

// DefaultWaitInterval : la sonde de la base de `wait board`, aussi rapide que celle du serveur.
const DefaultWaitInterval = 2 * time.Second

// ListeningBeat : l'intervalle auquel `wait board` écrit son battement en base. La page tient le
// chef pour sourd passé trois battements manqués (listeningTimeout de la page) : les deux se
// règlent ensemble.
const ListeningBeat = 30 * time.Second

// pendingOut est un point et ses réponses non transmises, tels que `wait board` les écrit : upto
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
	// Handover : la relève d'un geste handover, et HandoverState son état actuel (pas celui d'à la
	// demande) : le chef n'agit que sur requested.
	Handover      int64  `json:"handover,omitempty"`
	HandoverState string `json:"handoverState,omitempty"`
}

// wakeOut est la sortie de `wait board`, sur une ligne : replies et gestures sont toujours des
// listes, gesturesUpto vaut 0 sans geste.
type wakeOut struct {
	Replies      []pendingOut `json:"replies"`
	Gestures     []gestureOut `json:"gestures"`
	GesturesUpto int64        `json:"gesturesUpto"`
	Blockers     []blockerOut `json:"blockers"`
}

// blockerOut est un épisode de blocage tel que `wait board --blockers` l'écrit.
type blockerOut struct {
	ID        int64  `json:"id"`
	Rule      string `json:"rule"`
	Subject   string `json:"subject"`
	Item      string `json:"item,omitempty"`
	ItemTitle string `json:"itemTitle,omitempty"`
	Situation string `json:"situation"`
	StartedAt string `json:"startedAt"`
}

func blockersOut(snap board.Snapshot, bs []board.Blocker) []blockerOut {
	titles := make(map[board.ID]board.Title, len(snap.Items))
	for _, it := range snap.Items {
		titles[it.ID] = it.Title
	}
	out := make([]blockerOut, 0, len(bs))
	for _, b := range bs {
		out = append(out, blockerOut{ID: int64(b.ID), Rule: string(b.Rule), Subject: string(b.Subject), Item: string(b.Item),
			ItemTitle: string(titles[b.Item]), Situation: b.Situation, StartedAt: b.StartedAt.UTC().Format(time.RFC3339)})
	}
	return out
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
			PauseFrom: string(g.PauseFrom), PauseTo: string(g.PauseTo),
			Handover: int64(g.Handover), HandoverState: string(snap.HandoverStates[g.Handover])})
	}
	return out
}

// WaitBoard bloque jusqu'à ce qu'une réponse de Gabriel ou un geste de la page attende le chef et
// que la page n'ait pas écrit depuis quiet, puis écrit tout ce qui attend sur w, en une ligne de
// JSON, et rend nil. Avec blockers, un épisode de blocage dû le réveille aussi, sans attendre le
// calme (PendingWake) ; il l'attend alors à l'heure où l'épisode devient dû, même sans changement. Elle relit le tableau d'abord, puis à chaque appel de changed par watch, et à
// l'heure où le calme finit (une page qui s'arrête d'écrire ne signale rien). Une base
// momentanément indisponible ne l'arrête pas ; une base plus récente que le binaire, si.
//
// Au départ elle efface le traitement d'un chef qui ne l'a pas terminé, et pose les battements ;
// elle les réécrit tous les beat. Si la base manquait au départ, le départ est rejoué à chaque
// battement jusqu'à ce qu'il passe. À la sortie elle note ce qu'elle rend (MarkHandling) : un échec
// est journalisé et ne retient pas la sortie. L'arrêt de ctx n'écrit rien sur w et efface les
// battements ; le retour avec du travail les laisse, le chef relançant l'attente aussitôt.
func WaitBoard(ctx context.Context, svc *board.Service, watch func(context.Context, func()) error, beat, quiet time.Duration, blockers bool, w io.Writer) error {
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
		logBeat(svc.SetBoardListening(clearCtx, false, blockers))
		return fmt.Errorf("attente interrompue : %w", ctx.Err())
	}
	ticker := time.NewTicker(beat)
	defer ticker.Stop()
	// Le départ se rejoue à chaque battement tant qu'il n'a pas réussi : sans lui, le vieux
	// traitement resterait et la page croirait le chef occupé.
	begun := false
	begin := func() {
		err := svc.BeginBoardWait(ctx, blockers)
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
		snap, err := svc.Snapshot(ctx)
		switch {
		case err == nil:
			lastUnavailable = ""
			pending, dueAt, ok := board.PendingWake(snap, svc.Now(), quiet, blockers)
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
			if begun {
				logBeat(svc.SetBoardListening(ctx, true, blockers))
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
	var oldestBlocker time.Duration
	for _, b := range pending.Blockers {
		oldestBlocker = max(oldestBlocker, now.Sub(b.StartedAt))
	}
	slog.Info("wait board : sortie", "points", len(pending.Replies), "gestes", len(pending.Gestures),
		"gestePlusAncien", oldest.Round(time.Second), "blocages", len(pending.Blockers),
		"blocagePlusAncien", oldestBlocker.Round(time.Second))
	if states, err := svc.HandoverStatesOf(ctx, pending.Gestures); err != nil {
		slog.Warn("wait board : état des relèves illisible, les gestes handover partent sans", "err", err)
	} else {
		snap.HandoverStates = states
	}
	out := wakeOut{Replies: pendingOutputs(pending.Replies), Gestures: gesturesOut(snap, pending.Gestures),
		GesturesUpto: int64(pending.GesturesUpto), Blockers: blockersOut(snap, pending.Blockers)}
	_, err := w.Write(append(marshal(out), '\n'))
	return err
}
