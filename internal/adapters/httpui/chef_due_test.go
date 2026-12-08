package httpui

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// dueReader rend la lecture du tableau d'un serveur dont le verdict de relève due vient de due.
func dueReader(t *testing.T, due func(context.Context) (board.HandoverVerdict, error)) func() boardJSON {
	t.Helper()
	h := New(t.Context(), Deps{Lister: &fakeLister{}, Transcripts: &fakeTranscripts{}, Board: &fakeBoard{}, Backlog: 300,
		Chef: &ChefConfig{Name: "chef", Lister: &fakeLister{}, Control: &fakeControl{}, Due: due,
			DueConfig: board.HandoverDueConfig{ContextThreshold: 250_000, ContextCeiling: 340_000}}})
	return func() boardJSON {
		w := get(t, h, "/api/board", nil)
		var out boardJSON
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%v : %s", err, w.Body.String())
		}
		return out
	}
}

func TestSnapshotHandoverDue(t *testing.T) {
	t.Parallel()
	read := dueReader(t, func(context.Context) (board.HandoverVerdict, error) {
		return board.HandoverVerdict{Due: true, Reasons: []board.HandoverReason{board.ReasonContext}, AgeMinutes: 152,
			ContextTokens: new(int64(281_000)), QuietNeededMinutes: 19, QuietMinutes: 7,
			BlockedBy: []board.HandoverBlock{board.BlockQuiet}}, nil
	})
	d := read().Handover.Due
	if d == nil || !d.Due || d.CanGo || d.ContextTokens == nil || *d.ContextTokens != 281_000 || d.QuietNeededMinutes != 19 ||
		d.QuietMinutes != 7 || d.AgeMinutes != 152 || d.ContextThreshold != 250_000 || d.ContextCeiling != 340_000 ||
		len(d.Reasons) != 1 || d.Reasons[0] != "context" || len(d.BlockedBy) != 1 || d.BlockedBy[0] != "quiet" {
		t.Fatalf("%+v", d)
	}
}

func TestSnapshotHandoverDueAbsentWhenItFails(t *testing.T) {
	t.Parallel()
	read := dueReader(t, func(context.Context) (board.HandoverVerdict, error) {
		return board.HandoverVerdict{}, errors.New("transcript illisible")
	})
	if h := read().Handover; h == nil || h.Due != nil {
		t.Fatalf("%+v", h)
	}
}

func TestSnapshotHandoverDueAbsentWithoutSource(t *testing.T) {
	t.Parallel()
	if h := snapshotOf(t, &fakeControl{}).Handover; h == nil || h.Due != nil {
		t.Fatalf("%+v", h)
	}
}

func TestHandoverDueIsCachedBetweenReads(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	read := dueReader(t, func(context.Context) (board.HandoverVerdict, error) {
		calls.Add(1)
		return board.HandoverVerdict{}, nil
	})
	for range 3 {
		read()
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("%d calculs pour 3 lectures de suite, attendu 1", n)
	}
}
