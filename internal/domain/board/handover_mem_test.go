package board_test

import (
	"slices"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func (x *memTx) AddHandover(h board.Handover) (board.HandoverID, error) {
	h.ID = board.HandoverID(len(x.d.handovers) + 1)
	x.d.handovers = append(x.d.handovers, h)
	return h.ID, nil
}

func (x *memTx) Handover(id board.HandoverID) (board.Handover, bool, error) {
	for _, h := range x.d.handovers {
		if h.ID == id {
			return h, true, nil
		}
	}
	return board.Handover{}, false, nil
}

func (x *memTx) PutHandover(h board.Handover) error {
	for i := range x.d.handovers {
		if x.d.handovers[i].ID == h.ID {
			x.d.handovers[i] = h
		}
	}
	return nil
}

func (x *memTx) OpenHandover() (board.Handover, bool, error) {
	for _, h := range x.d.handovers {
		if h.State.Open() {
			return h, true, nil
		}
	}
	return board.Handover{}, false, nil
}

func (x *memTx) LastHandover(state board.HandoverState) (board.Handover, bool, error) {
	for _, h := range slices.Backward(x.d.handovers) {
		if h.State == state {
			return h, true, nil
		}
	}
	return board.Handover{}, false, nil
}

func (x *memTx) LatestHandoverText() (string, time.Time, bool, error) {
	var best board.Handover
	found := false
	for _, h := range x.d.handovers {
		if h.Text == "" {
			continue
		}
		if !found || h.TextAt.After(best.TextAt) || (h.TextAt.Equal(best.TextAt) && h.ID > best.ID) {
			best, found = h, true
		}
	}
	return best.Text, best.TextAt, found, nil
}

func (x *memTx) HandoversFailedSince(t time.Time) ([]board.Handover, error) {
	var out []board.Handover
	for _, h := range x.d.handovers {
		if h.State == board.HandoverFailed && !h.UpdatedAt.Before(t) {
			out = append(out, h)
		}
	}
	return out, nil
}

func (x *memTx) LastLaunchStartedAt() (time.Time, error) {
	var last time.Time
	for _, h := range x.d.handovers {
		if h.LaunchStartedAt.After(last) {
			last = h.LaunchStartedAt
		}
	}
	return last, nil
}
