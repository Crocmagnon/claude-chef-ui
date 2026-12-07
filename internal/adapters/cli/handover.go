package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// handoverCommand : chef handover ready | seed | status (la relève ouverte, ou la dernière si elle a échoué).
func handoverCommand(ctx context.Context, c Command, svc *board.Service, w io.Writer) error {
	switch c.Verb {
	case "handover ready":
		id, err := svc.ReadyHandover(ctx, c.As, c.Values["text"])
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "relève %d : prête\n", id)
		return err
	case "handover seed":
		id, err := svc.SeedHandover(ctx, c.As, c.Values["text"])
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "passation reprise (relève %d)\n", id)
		return err
	}
	open, last, err := svc.HandoverView(ctx)
	if err != nil {
		return err
	}
	// Une relève échouée reste visible jusqu'à la suivante : l'ancien chef, resté vivant, la trouve ainsi.
	if open == nil && last != nil && last.State == board.HandoverFailed {
		open = last
	}
	if open == nil {
		if c.JSON {
			_, err = fmt.Fprintln(w, "null")
			return err
		}
		_, err = fmt.Fprintln(w, "aucune relève ouverte")
		return err
	}
	fs := fields{{"id", int64(open.ID)}, {"trigger", string(open.Trigger)}, {"state", string(open.State)},
		{"stale", open.Stale}, {"oldId", string(open.OldID)}, {"newId", string(open.NewID)},
		{"launchStartedAt", open.LaunchStartedAt}, {"launchEndedAt", open.LaunchEndedAt},
		{"createdAt", open.CreatedAt}, {"updatedAt", open.UpdatedAt}, {"reason", open.Reason}}
	if c.JSON {
		return writeJSON(w, fs.json())
	}
	_, err = fmt.Fprintf(w, "relève %d : %s (%s)\n", open.ID, open.State, open.Trigger)
	return err
}

// getHandover : la dernière relève terminée (done) ; null / « aucune passation » sans elle.
func getHandover(ctx context.Context, c Command, svc *board.Service, w io.Writer) error {
	done, err := svc.LastDoneHandover(ctx)
	if err != nil {
		return err
	}
	if done == nil {
		if c.JSON {
			_, err := fmt.Fprintln(w, "null")
			return err
		}
		_, err := fmt.Fprintln(w, "aucune passation")
		return err
	}
	if c.JSON {
		return writeJSON(w, fields{{"id", int64(done.ID)}, {"text", done.Text}, {"stale", done.Stale},
			{"oldId", string(done.OldID)}, {"newId", string(done.NewID)}, {"at", done.TextAt}}.json())
	}
	head := fmt.Sprintf("relève %d, passation du %s", done.ID, done.TextAt.Format(time.RFC3339))
	if done.Stale {
		head += " (écrite pour une relève précédente)"
	}
	_, err = fmt.Fprintf(w, "%s\n\n%s\n", head, done.Text)
	return err
}
