package cli

import (
	"context"
	"encoding/json"
	"io"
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
			Point: string(p.Point.ID), Item: string(p.Point.Item), Session: string(p.Point.Session),
			SessionID: string(p.Point.SessionID), Kind: string(p.Point.Kind), Title: string(p.Point.Title),
			Upto: p.Upto(), Replies: repliesOut(p.Replies, p.First),
		})
	}
	return out
}

// wakeOut est la sortie de `wait board`, sur une ligne : replies et gestures sont toujours des
// listes, gesturesUpto vaut 0 sans geste.
type wakeOut struct {
	Replies      []pendingOut      `json:"replies"`
	Gestures     []json.RawMessage `json:"gestures"`
	GesturesUpto int64             `json:"gesturesUpto"`
	Blockers     []blockerOut      `json:"blockers"`
}

// blockerOut est un épisode de blocage tel que `wait board` l'écrit.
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
	titles := itemTitles(snap)
	out := make([]blockerOut, 0, len(bs))
	for _, b := range bs {
		out = append(out, blockerOut{ID: int64(b.ID), Rule: string(b.Rule), Subject: string(b.Subject), Item: string(b.Item),
			ItemTitle: string(titles[b.Item]), Situation: b.Situation, StartedAt: b.StartedAt.UTC().Format(time.RFC3339)})
	}
	return out
}

// gesturesOut sert les gestes comme `list gestures`.
func gesturesOut(snap board.Snapshot, states map[board.HandoverID]board.HandoverState, gs []board.Gesture) []json.RawMessage {
	titles := itemTitles(snap)
	out := make([]json.RawMessage, 0, len(gs))
	for _, g := range gs {
		out = append(out, gestureFields(states, titles, g).json())
	}
	return out
}

// WaitBoard attend ce qui attend le chef (board.Service.WaitWake) et l'écrit sur w, en une ligne de
// JSON. L'arrêt de ctx n'écrit rien sur w.
func WaitBoard(ctx context.Context, svc *board.Service, watch func(context.Context, func()) error, beat, quiet time.Duration, w io.Writer) error {
	pending, snap, err := svc.WaitWake(ctx, watch, beat, quiet)
	if err != nil {
		return err
	}
	_, err = w.Write(append(marshal(wakeOutput(snap, pending)), '\n'))
	return err
}

// wakeOutput sert ce qui attend le chef ; snap donne les titres des cartes.
func wakeOutput(snap board.Snapshot, pending board.Wake) wakeOut {
	return wakeOut{Replies: pendingOutputs(pending.Replies), Gestures: gesturesOut(snap, pending.HandoverStates, pending.Gestures),
		GesturesUpto: int64(pending.GesturesUpto), Blockers: blockersOut(snap, pending.Blockers)}
}
