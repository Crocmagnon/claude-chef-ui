package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// handoverStore ne garde que les relèves : le reste de board.Tx n'est jamais appelé.
type handoverStore struct {
	hs       []board.Handover
	gestures []board.Gesture
}

type handoverTx struct {
	board.Tx
	s *handoverStore
}

func (s *handoverStore) Read(context.Context) (board.Snapshot, error) {
	return board.Snapshot{Gestures: s.gestures}, nil
}
func (s *handoverStore) Update(_ context.Context, fn func(board.Tx) error) error {
	return fn(handoverTx{s: s})
}

func (t handoverTx) AddHandover(h board.Handover) (board.HandoverID, error) {
	h.ID = board.HandoverID(len(t.s.hs) + 1)
	t.s.hs = append(t.s.hs, h)
	return h.ID, nil
}
func (t handoverTx) Handover(id board.HandoverID) (board.Handover, bool, error) {
	for _, h := range t.s.hs {
		if h.ID == id {
			return h, true, nil
		}
	}
	return board.Handover{}, false, nil
}
func (t handoverTx) PutHandover(h board.Handover) error { t.s.hs[h.ID-1] = h; return nil }
func (t handoverTx) OpenHandover() (board.Handover, bool, error) {
	for _, h := range t.s.hs {
		if h.State.Open() {
			return h, true, nil
		}
	}
	return board.Handover{}, false, nil
}
func (t handoverTx) LastHandover(st board.HandoverState) (board.Handover, bool, error) {
	for i := len(t.s.hs) - 1; i >= 0; i-- {
		if t.s.hs[i].State == st {
			return t.s.hs[i], true, nil
		}
	}
	return board.Handover{}, false, nil
}
func (t handoverTx) LatestHandoverText() (string, time.Time, bool, error) {
	for i := len(t.s.hs) - 1; i >= 0; i-- {
		if t.s.hs[i].Text != "" {
			return t.s.hs[i].Text, t.s.hs[i].TextAt, true, nil
		}
	}
	return "", time.Time{}, false, nil
}
func (t handoverTx) LastLaunchStartedAt() (time.Time, error) { return time.Time{}, nil }

func runCLI(t *testing.T, svc *board.Service, stdin string, args ...string) string {
	t.Helper()
	c, err := cli.Parse(args)
	if err != nil {
		t.Fatalf("%v : %v", args, err)
	}
	var out bytes.Buffer
	if err := cli.Execute(context.Background(), c, svc, strings.NewReader(stdin), &out); err != nil {
		t.Fatalf("%v : %v", args, err)
	}
	return out.String()
}

func newHandoverSvc() (*board.Service, *handoverStore) {
	st := &handoverStore{}
	return board.New(st, func() time.Time { return time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC) }), st
}

func TestHandoverReadyStdin(t *testing.T) {
	svc, st := newHandoverSvc()
	got := runCLI(t, svc, "ligne 1\nligne é 2\n", "chef", "handover", "ready", "--text", "-", "--as", "chef")
	if got != "relève 1 : prête\n" {
		t.Fatalf("sortie %q", got)
	}
	if st.hs[0].Text != "ligne 1\nligne é 2" || st.hs[0].State != board.HandoverReady {
		t.Fatalf("%+v", st.hs[0])
	}
}

func TestHandoverSeed(t *testing.T) {
	svc, st := newHandoverSvc()
	got := runCLI(t, svc, "ancienne passation", "chef", "handover", "seed", "--text", "-", "--as", "chef")
	if got != "passation reprise (relève 1)\n" || st.hs[0].Trigger != board.TriggerSeed {
		t.Fatalf("%q %+v", got, st.hs)
	}
}

func TestHandoverStatusNone(t *testing.T) {
	svc, _ := newHandoverSvc()
	if got := runCLI(t, svc, "", "chef", "handover", "status"); got != "aucune relève ouverte\n" {
		t.Fatalf("texte %q", got)
	}
	if got := runCLI(t, svc, "", "chef", "handover", "status", "--json"); got != "null\n" {
		t.Fatalf("json %q", got)
	}
	runCLI(t, svc, "T", "chef", "handover", "ready", "--text", "-", "--as", "chef")
	if got := runCLI(t, svc, "", "chef", "handover", "status"); got != "relève 1 : ready (auto)\n" {
		t.Fatalf("ouverte %q", got)
	}
}

func TestHandoverStatusShowsLastFailed(t *testing.T) {
	svc, st := newHandoverSvc()
	st.hs = []board.Handover{{ID: 1, State: board.HandoverDone}, {ID: 2, State: board.HandoverFailed, Reason: "x"}}
	if got := runCLI(t, svc, "", "chef", "handover", "status"); got != "relève 2 : failed ()\n" {
		t.Fatalf("échouée %q", got)
	}
	st.hs = append(st.hs, board.Handover{ID: 3, State: board.HandoverDone})
	if got := runCLI(t, svc, "", "chef", "handover", "status", "--json"); got != "null\n" {
		t.Fatalf("après une relève terminée %q", got)
	}
}

func TestListGesturesShowsHandoverState(t *testing.T) {
	svc, st := newHandoverSvc()
	st.hs = []board.Handover{{ID: 4, State: board.HandoverFailed}}
	st.gestures = []board.Gesture{{ID: 1, Kind: board.GestureHandover, Handover: 4}}
	var got []map[string]any
	if err := json.Unmarshal([]byte(runCLI(t, svc, "", "list", "gestures", "--json")), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["handover"] != float64(4) || got[0]["handoverState"] != "failed" {
		t.Fatalf("%v", got)
	}
}

func TestGetHandoverJSON(t *testing.T) {
	svc, st := newHandoverSvc()
	st.hs = []board.Handover{{ID: 1, State: board.HandoverDone, Text: "passation\nsuite", Stale: true, OldID: "aaaaaaaa", NewID: "bbbbbbbb",
		TextAt: time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC)}}
	var got map[string]any
	if err := json.Unmarshal([]byte(runCLI(t, svc, "", "get", "handover", "--json")), &got); err != nil {
		t.Fatal(err)
	}
	if got["text"] != "passation\nsuite" || got["stale"] != true || got["oldId"] != "aaaaaaaa" || got["newId"] != "bbbbbbbb" || got["id"] != float64(1) || got["at"] == nil {
		t.Fatalf("%v", got)
	}
}

func TestGetHandoverNone(t *testing.T) {
	svc, _ := newHandoverSvc()
	if got := runCLI(t, svc, "", "get", "handover"); got != "aucune passation\n" {
		t.Fatalf("texte %q", got)
	}
	if got := runCLI(t, svc, "", "get", "handover", "--json"); got != "null\n" {
		t.Fatalf("json %q", got)
	}
}
