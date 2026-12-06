package cli_test

import (
	"context"
	"fmt"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

var waitAt = time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)

func withReply(forwarded ...bool) board.Snapshot {
	p := board.Point{ID: "w-q", Session: "w", SessionID: "aaaaaaaa", Kind: "question", Title: "Quel port ?",
		Item: "p-a", Open: true, CreatedAt: waitAt}
	for i, f := range forwarded {
		r := board.Reply{At: waitAt, Text: fmt.Sprintf("réponse %d", i)}
		if f {
			r.ForwardedAt = waitAt
		}
		p.Replies = append(p.Replies, r)
	}
	return board.Snapshot{Points: []board.Point{p}}
}

// blockingWatch ne signale rien et rend nil à la fin du contexte, comme Lazy.Watch.
func blockingWatch(ctx context.Context, _ func()) error {
	<-ctx.Done()
	return nil
}

type waitResult struct {
	out string
	err error
}
