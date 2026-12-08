package httpui

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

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

// waitDue lit le tableau jusqu'à ce que le verdict (le calcul tourne hors de la lecture) apparaisse.
func waitDue(t *testing.T, read func() boardJSON) *dueJSON {
	t.Helper()
	for range 200 {
		if d := read().Handover.Due; d != nil {
			return d
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("aucun verdict au bout de 2 s")
	return nil
}

func TestSnapshotHandoverDue(t *testing.T) {
	t.Parallel()
	read := dueReader(t, func(context.Context) (board.HandoverVerdict, error) {
		return board.HandoverVerdict{Due: true, Reasons: []board.HandoverReason{board.ReasonContext}, AgeMinutes: 152,
			ContextTokens: new(int64(281_000)), QuietNeededMinutes: 19, QuietMinutes: 7,
			BlockedBy: []board.HandoverBlock{board.BlockQuiet}}, nil
	})
	d := waitDue(t, read)
	if !d.Due || d.CanGo || d.ContextTokens == nil || *d.ContextTokens != 281_000 || d.QuietNeededMinutes != 19 ||
		d.QuietMinutes != 7 || d.AgeMinutes != 152 || d.ContextThreshold != 250_000 || d.ContextCeiling != 340_000 ||
		len(d.Reasons) != 1 || d.Reasons[0] != "context" || len(d.BlockedBy) != 1 || d.BlockedBy[0] != "quiet" {
		t.Fatalf("%+v", d)
	}
}

func TestSnapshotHandoverDueAbsentWhenItFails(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	read := dueReader(t, func(context.Context) (board.HandoverVerdict, error) {
		calls.Add(1)
		return board.HandoverVerdict{}, errors.New("transcript illisible")
	})
	for calls.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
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

// Un `claude agents` lent ne retient pas la lecture du tableau, et le calcul n'est pas refait à
// chaque lecture.
func TestHandoverDueDoesNotBlockReads(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	var calls atomic.Int32
	read := dueReader(t, func(ctx context.Context) (board.HandoverVerdict, error) {
		calls.Add(1)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return board.HandoverVerdict{}, nil
	})
	// Les lectures tournent dans une goroutine : une lecture qui attendrait le calcul fait échouer le
	// test net, au lieu de le bloquer jusqu'à son délai.
	type result struct {
		due *dueJSON
		ok  bool
	}
	reads := make(chan result, 3)
	go func() {
		for range 3 {
			h := read().Handover
			reads <- result{ok: h != nil, due: func() *dueJSON {
				if h == nil {
					return nil
				}
				return h.Due
			}()}
		}
	}()
	for range 3 {
		select {
		case r := <-reads:
			if !r.ok || r.due != nil {
				t.Fatalf("lecture : %+v", r)
			}
		case <-time.After(time.Second):
			t.Fatal("une lecture du tableau attend le calcul du verdict")
		}
	}
	if n := calls.Load(); n > 1 {
		t.Errorf("%d calculs en cours, attendu 1", n)
	}
	close(release)
	waitDue(t, read)
}
