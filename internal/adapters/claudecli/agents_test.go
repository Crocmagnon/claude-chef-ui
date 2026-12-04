package claudecli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// fakeClaude écrit un script shell exécutable et rend son chemin.
func fakeClaude(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func fixturePath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("testdata/agents.json")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestListParsesFixture(t *testing.T) {
	a := New(fakeClaude(t, `cat "`+fixturePath(t)+`"`), time.Second, 5*time.Second)
	got, err := a.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("len = %d, want 4", len(got))
	}
	done, waiting := got[0], got[3]
	if done.Status != "" || done.Live() {
		t.Errorf("done: Status=%q Live=%v", done.Status, done.Live())
	}
	if waiting.Status != "waiting" || waiting.WaitingFor == "" {
		t.Errorf("waiting: Status=%q WaitingFor=%q", waiting.Status, waiting.WaitingFor)
	}
	if want := time.UnixMilli(1764870123456); !waiting.StartedAt.Equal(want) {
		t.Errorf("StartedAt = %v, want %v", waiting.StartedAt, want)
	}
	if waiting.ID != "44444444-4444-4444-8444-444444444444" || waiting.ShortID != "d4e5f6a7" ||
		waiting.Name != "deploiement" || waiting.Cwd != "/home/exemple/projets/delta" ||
		waiting.Kind != "background" || waiting.State != "working" {
		t.Errorf("waiting mal décodée : %+v", waiting)
	}
}

func TestListSkipsBadIDs(t *testing.T) {
	out := `[
 {"id":"a1b2c3d4","sessionId":"../etc/passwd","name":"x","cwd":"/","kind":"background","state":"done","startedAt":1},
 {"id":"NOPE","sessionId":"11111111-1111-4111-8111-111111111111","name":"y","cwd":"/","kind":"background","state":"done","startedAt":2},
 {"id":"a1b2c3d4","sessionId":"22222222-2222-4222-8222-222222222222","name":"ok","cwd":"/","kind":"background","state":"done","startedAt":3}
]`
	a := New(fakeClaude(t, "cat <<'EOF'\n"+out+"\nEOF"), time.Second, 5*time.Second)
	got, err := a.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "ok" {
		t.Fatalf("got %+v, want only the valid entry", got)
	}
}

func TestListCaches(t *testing.T) {
	counter := filepath.Join(t.TempDir(), "count")
	a := New(fakeClaude(t, `echo x >> "`+counter+`"; echo '[]'`), time.Minute, 5*time.Second)
	for range 2 {
		if _, err := a.List(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), "x"); n != 1 {
		t.Errorf("exécutions = %d, want 1", n)
	}
}

func TestListSharedRunSurvivesCallerCancel(t *testing.T) {
	a := New(fakeClaude(t, `sleep 0.3; cat "`+fixturePath(t)+`"`), time.Minute, 5*time.Second)
	ctx1, cancel1 := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = a.List(ctx1) // le premier appelant peut recevoir son annulation ou la liste
	}()
	time.Sleep(100 * time.Millisecond)
	cancel1()
	got, err := a.List(context.Background())
	wg.Wait()
	if err != nil || len(got) != 4 {
		t.Fatalf("second appel : %d sessions, err = %v", len(got), err)
	}
}

func TestListCommandFails(t *testing.T) {
	a := New(fakeClaude(t, "echo boom >&2; exit 1"), time.Second, 5*time.Second)
	_, err := a.List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want it to contain boom", err)
	}
}

func TestListCommandTimesOut(t *testing.T) {
	a := New(fakeClaude(t, "exec sleep 5"), time.Second, 100*time.Millisecond)
	start := time.Now()
	_, err := a.List(context.Background())
	if err == nil {
		t.Fatal("err = nil, want a timeout error")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("a pris %v, want < 1s", d)
	}
}

func TestListConcurrentSort(t *testing.T) {
	a := New(fakeClaude(t, `cat "`+fixturePath(t)+`"`), time.Minute, 5*time.Second)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := a.List(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			sessions.Sort(got)
		}()
	}
	wg.Wait()
}

func TestListCommandTimesOutWithGrandchild(t *testing.T) {
	a := New(fakeClaude(t, "sleep 5 & wait"), time.Second, 100*time.Millisecond)
	start := time.Now()
	_, err := a.List(context.Background())
	if err == nil {
		t.Fatal("err = nil, want a timeout error")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("a pris %v, want < 2s", d)
	}
}

func TestListErrorWithoutStderrHasNoDanglingColon(t *testing.T) {
	a := New(fakeClaude(t, "exit 3"), time.Second, 5*time.Second)
	_, err := a.List(context.Background())
	if err == nil || strings.HasSuffix(err.Error(), ":") || strings.HasSuffix(err.Error(), ": ") {
		t.Fatalf("err = %v", err)
	}
}
