package transcripts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

const testPoll = 20 * time.Millisecond

func userLine(i int) string {
	return fmt.Sprintf(`{"type":"user","timestamp":"2026-01-02T10:00:00Z","message":{"role":"user","content":"message %d"}}`+"\n", i)
}

func userLines(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString(userLine(i))
	}
	return b.String()
}

// follower lance Follow dans une goroutine et range les événements dans un canal.
type follower struct {
	events chan sessions.Event
	done   chan error
	cancel context.CancelFunc
}

func startFollow(t *testing.T, dir string, opt sessions.FollowOptions, emitErr error) *follower {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	f := &follower{events: make(chan sessions.Event, 4096), done: make(chan error, 1), cancel: cancel}
	t.Cleanup(cancel)
	go func() {
		f.done <- New(dir, testPoll, 0).Follow(ctx, testID, opt, func(e sessions.Event) error {
			f.events <- e
			return emitErr
		})
	}()
	return f
}

func (f *follower) next(t *testing.T, within time.Duration) sessions.Event {
	t.Helper()
	select {
	case e := <-f.events:
		return e
	case <-time.After(within):
		t.Fatal("aucun événement reçu à temps")
		return sessions.Event{}
	}
}

func (f *follower) expectSilence(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case e := <-f.events:
		t.Fatalf("événement inattendu : %+v", e)
	case <-time.After(d):
	}
}

func (f *follower) drain(t *testing.T, n int) []sessions.Event {
	t.Helper()
	out := make([]sessions.Event, 0, n)
	for range n {
		out = append(out, f.next(t, 2*time.Second))
	}
	return out
}

func setup(t *testing.T, content string) (dir, path string) {
	t.Helper()
	dir = t.TempDir()
	path = filepath.Join(dir, "proj", string(testID)+".jsonl")
	writeFile(t, path, content)
	return dir, path
}

func offsetAfter(content string, n int) int64 {
	var off int64
	for _, l := range strings.SplitAfter(content, "\n")[:n] {
		off += int64(len(l))
	}
	return off
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	fh, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fh.Close() }()
	if _, err := fh.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func TestFollowBacklogTruncates(t *testing.T) {
	t.Parallel()
	content := userLines(1000)
	dir, _ := setup(t, content)
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 300}, nil)

	tr := f.next(t, 2*time.Second)
	if tr.Kind != "truncated" || tr.Skipped != 700 {
		t.Fatalf("attendu truncated/700, reçu %+v", tr)
	}
	evs := f.drain(t, 300)
	if evs[0].Text != "message 701" || evs[299].Text != "message 1000" {
		t.Fatalf("mauvaise fenêtre : %q … %q", evs[0].Text, evs[299].Text)
	}
	if evs[299].Offset != int64(len(content)) {
		t.Fatalf("dernier Offset %d, taille %d", evs[299].Offset, len(content))
	}
	f.expectSilence(t, 3*testPoll)
}

func TestFollowResumeCapsBacklog(t *testing.T) {
	t.Parallel()
	content := userLines(1000)
	dir, _ := setup(t, content)
	f := startFollow(t, dir, sessions.FollowOptions{From: offsetAfter(content, 10), Backlog: 300}, nil)

	tr := f.next(t, 2*time.Second)
	if tr.Kind != "truncated" || tr.Skipped != 690 {
		t.Fatalf("attendu truncated/690, reçu %+v", tr)
	}
	if evs := f.drain(t, 300); evs[0].Text != "message 701" {
		t.Fatalf("premier événement %q", evs[0].Text)
	}
}

func TestFollowResumesFromOffset(t *testing.T) {
	t.Parallel()
	content := userLines(20)
	dir, _ := setup(t, content)
	f := startFollow(t, dir, sessions.FollowOptions{From: offsetAfter(content, 10), Backlog: 300}, nil)

	evs := f.drain(t, 10)
	for i, e := range evs {
		if want := fmt.Sprintf("message %d", 11+i); e.Kind != "user" || e.Text != want {
			t.Fatalf("événement %d : %+v, attendu %q", i, e, want)
		}
	}
	if last := evs[9].Offset; last != int64(len(content)) {
		t.Fatalf("dernier Offset %d, taille %d", last, len(content))
	}
	f.expectSilence(t, 3*testPoll)
}

func TestFollowOffsetPastEndResets(t *testing.T) {
	t.Parallel()
	content := userLines(3)
	dir, _ := setup(t, content)
	f := startFollow(t, dir, sessions.FollowOptions{From: int64(len(content)) + 100, Backlog: 300}, nil)

	if e := f.next(t, 2*time.Second); e.Kind != "reset" {
		t.Fatalf("attendu reset, reçu %+v", e)
	}
	evs := f.drain(t, 3)
	if evs[0].Text != "message 1" || evs[2].Text != "message 3" {
		t.Fatalf("pas de relecture depuis le début : %+v", evs)
	}
	f.expectSilence(t, 3*testPoll)
}

func TestFollowEmitsAppendedLines(t *testing.T) {
	t.Parallel()
	dir, path := setup(t, userLines(2))
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 300}, nil)
	f.drain(t, 2)

	appendTo(t, path, userLine(3))
	if e := f.next(t, 20*testPoll); e.Text != "message 3" {
		t.Fatalf("reçu %+v", e)
	}
}

func TestFollowWaitsForCompleteLine(t *testing.T) {
	t.Parallel()
	dir, path := setup(t, "")
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 300}, nil)

	line := userLine(1)
	half := len(line) / 2
	appendTo(t, path, line[:half])
	f.expectSilence(t, 5*testPoll)

	appendTo(t, path, line[half:])
	e := f.next(t, 20*testPoll)
	if e.Text != "message 1" || e.Offset != int64(len(line)) {
		t.Fatalf("reçu %+v", e)
	}
	f.expectSilence(t, 3*testPoll)
}

func TestFollowMissing(t *testing.T) {
	t.Parallel()
	f := startFollow(t, t.TempDir(), sessions.FollowOptions{Backlog: 300}, nil)
	select {
	case err := <-f.done:
		if !errors.Is(err, sessions.ErrNoTranscript) {
			t.Fatalf("reçu %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Follow ne rend pas")
	}
	f.expectSilence(t, testPoll)
}

func TestFollowStopsOnCancel(t *testing.T) {
	t.Parallel()
	dir, _ := setup(t, userLines(1))
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 300}, nil)
	f.drain(t, 1)

	f.cancel()
	select {
	case err := <-f.done:
		if err != nil {
			t.Fatalf("reçu %v, attendu nil", err)
		}
	case <-time.After(10 * testPoll):
		t.Fatal("Follow ne s'arrête pas après l'annulation")
	}
}

func TestFollowStopsOnEmitError(t *testing.T) {
	t.Parallel()
	dir, _ := setup(t, userLines(3))
	boom := errors.New("boom")
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 300}, boom)
	select {
	case err := <-f.done:
		if !errors.Is(err, boom) {
			t.Fatalf("reçu %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Follow ne rend pas l'erreur de emit")
	}
}

func TestFollowHugeLine(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("x", 1_500_000)
	line := fmt.Sprintf(`{"type":"user","timestamp":"2026-01-02T10:00:00Z","message":{"role":"user","content":%q}}`+"\n", text)
	dir, _ := setup(t, line)
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 300}, nil)

	e := f.next(t, 2*time.Second)
	if e.Text != text || e.Offset != int64(len(line)) {
		t.Fatalf("texte de %d octets, Offset %d (taille %d)", len(e.Text), e.Offset, len(line))
	}
}

func TestFollowCancelledDuringBacklog(t *testing.T) {
	t.Parallel()
	dir, _ := setup(t, userLines(1000))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var n int
	err := New(dir, testPoll, 0).Follow(ctx, testID, sessions.FollowOptions{Backlog: 300}, func(sessions.Event) error {
		n++
		return nil
	})
	if err != nil || n != 0 {
		t.Fatalf("reçu %v, %d événements ; attendu nil, 0", err, n)
	}
}

func TestFollowNonPositivePollFallsBack(t *testing.T) {
	t.Parallel()
	dir, path := setup(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	events := make(chan sessions.Event, 16)
	done := make(chan error, 1)
	go func() {
		done <- New(dir, 0, 0).Follow(ctx, testID, sessions.FollowOptions{Backlog: 10}, func(e sessions.Event) error {
			events <- e
			return nil
		})
	}()
	appendTo(t, path, userLine(1))
	select {
	case e := <-events:
		if e.Text != "message 1" {
			t.Fatalf("reçu %+v", e)
		}
	case err := <-done:
		t.Fatalf("Follow a rendu %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("aucun événement reçu à temps")
	}
}

func TestFollowTruncatedFileResets(t *testing.T) {
	t.Parallel()
	dir, path := setup(t, userLines(3))
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 10}, nil)
	f.drain(t, 3)

	writeFile(t, path, userLine(9))
	if e := f.next(t, 5*time.Second); e.Kind != "reset" {
		t.Fatalf("attendu reset, reçu %+v", e)
	}
	if e := f.next(t, 5*time.Second); e.Text != "message 9" {
		t.Fatalf("attendu message 9, reçu %+v", e)
	}
	appendTo(t, path, userLine(10))
	if e := f.next(t, 5*time.Second); e.Text != "message 10" {
		t.Fatalf("attendu message 10, reçu %+v", e)
	}
}

func TestFollowTruncatedWithPartialLineResets(t *testing.T) {
	t.Parallel()
	dir, path := setup(t, userLines(2)+`{"type":"user","message":{"cont`)
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 10}, nil)
	f.drain(t, 2)

	writeFile(t, path, userLines(2))
	if e := f.next(t, 5*time.Second); e.Kind != "reset" {
		t.Fatalf("attendu reset, reçu %+v", e)
	}
	if evs := f.drain(t, 2); evs[0].Text != "message 1" || evs[1].Text != "message 2" {
		t.Fatalf("relecture depuis 0 attendue : %+v", evs)
	}
}

func TestFollowRotationReopenErrorIsTransient(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root ignore les permissions")
	}
	dir, path := setup(t, userLines(2))
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 10}, nil)
	f.drain(t, 2)

	tmp := path + ".new"
	writeFile(t, tmp, userLines(3))
	if err := os.Chmod(tmp, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-f.done:
		t.Fatalf("le suivi s'est arrêté : %v", err)
	case <-time.After(10 * testPoll):
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if e := f.next(t, 5*time.Second); e.Kind != "reset" {
		t.Fatalf("attendu reset, reçu %+v", e)
	}
	if evs := f.drain(t, 3); evs[2].Text != "message 3" {
		t.Fatalf("relecture attendue : %+v", evs)
	}
}

func TestFollowReplacedFileResets(t *testing.T) {
	t.Parallel()
	dir, path := setup(t, userLines(2))
	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 10}, nil)
	f.drain(t, 2)

	tmp := path + ".new"
	writeFile(t, tmp, userLines(5))
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	if e := f.next(t, 5*time.Second); e.Kind != "reset" {
		t.Fatalf("attendu reset, reçu %+v", e)
	}
	evs := f.drain(t, 5)
	if evs[0].Text != "message 1" || evs[4].Text != "message 5" {
		t.Fatalf("relecture depuis 0 attendue : %q … %q", evs[0].Text, evs[4].Text)
	}
}

func TestFollowResumeAfterMultiEventLine(t *testing.T) {
	t.Parallel()
	multi := `{"type":"assistant","timestamp":"2026-01-02T10:00:00Z","message":{"content":[` +
		`{"type":"text","text":"je lance"},` +
		`{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"make"}},` +
		`{"type":"tool_use","id":"t2","name":"SendMessage","input":{"to":"chef","message":"fait"}}]}}` + "\n"
	content := userLine(1) + multi + userLine(2)
	dir, _ := setup(t, content)

	f := startFollow(t, dir, sessions.FollowOptions{Backlog: 300}, nil)
	evs := f.drain(t, 5)
	kinds := []sessions.EventKind{"user", "assistant", "tool", "peer-out", "user"}
	offsets := []int64{offsetAfter(content, 1), 0, 0, offsetAfter(content, 2), offsetAfter(content, 3)}
	for i, e := range evs {
		if e.Kind != kinds[i] || e.Offset != offsets[i] {
			t.Fatalf("événement %d : %s@%d, attendu %s@%d", i, e.Kind, e.Offset, kinds[i], offsets[i])
		}
	}

	r := startFollow(t, dir, sessions.FollowOptions{From: evs[3].Offset, Backlog: 300}, nil)
	if e := r.next(t, 2*time.Second); e.Kind != "user" || e.Text != "message 2" {
		t.Fatalf("reprise : %+v", e)
	}
	r.expectSilence(t, 3*testPoll)
}
