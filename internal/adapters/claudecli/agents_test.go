package claudecli

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

// fakeClaude écrit un script shell exécutable et rend son chemin. Un processus fils l'écrit : un fd
// en écriture ouvert ici pendant qu'un test parallèle fait fork serait hérité par l'enfant jusqu'à
// son exec, et l'exec du script échouerait en « text file busy ».
func fakeClaude(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	cmd := exec.Command("sh", "-c", `cat > "$1" && chmod 700 "$1"`, "sh", path)
	cmd.Stdin = strings.NewReader("#!/bin/sh\n" + body + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("écriture du faux claude : %v %s", err, out)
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	dir := t.TempDir()
	started, release := filepath.Join(dir, "started"), filepath.Join(dir, "release")
	a := New(fakeClaude(t, `touch "`+started+`"; while [ ! -f "`+release+`" ]; do sleep 0.01; done; cat "`+fixturePath(t)+`"`), time.Minute, 30*time.Second)

	ctx1, cancel1 := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		_, err := a.List(ctx1)
		first <- err
	}()
	waitFor(t, started)

	type result struct {
		n   int
		err error
	}
	second := make(chan result, 1)
	go func() {
		got, err := a.List(context.Background())
		second <- result{len(got), err}
	}()
	cancel1()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("premier appel : err = %v, want context.Canceled", err)
	}
	select {
	case r := <-second:
		t.Fatalf("le second appel a fini avant la libération du script : %+v", r)
	case <-time.After(50 * time.Millisecond):
	}
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-second:
		if r.err != nil || r.n != 4 {
			t.Fatalf("second appel : %d sessions, err = %v", r.n, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("le second appel n'a pas fini")
	}
}

func waitFor(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s n'est pas apparu", path)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestListDoesNotCacheErrors(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	counter, ok := filepath.Join(dir, "count"), filepath.Join(dir, "ok")
	a := New(fakeClaude(t, `echo x >> "`+counter+`"; [ -f "`+ok+`" ] || exit 1; echo '[]'`), time.Minute, 5*time.Second)
	if _, err := a.List(context.Background()); err == nil {
		t.Fatal("premier appel : err = nil, want an error")
	}
	if err := os.WriteFile(ok, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.List(context.Background()); err != nil {
		t.Fatalf("second appel : %v", err)
	}
	data, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), "x"); n != 2 {
		t.Errorf("exécutions = %d, want 2", n)
	}
}

func TestListNonJSONOutput(t *testing.T) {
	t.Parallel()
	a := New(fakeClaude(t, "echo not json"), time.Second, 5*time.Second)
	_, err := a.List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "illisible") {
		t.Fatalf("err = %v, want a decoding error", err)
	}
}

func TestListStdoutTooLarge(t *testing.T) {
	t.Parallel()
	a := New(fakeClaude(t, "head -c 100000 /dev/zero"), time.Second, 5*time.Second)
	a.maxStdout = 1000
	_, err := a.List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "trop volumineuse") {
		t.Fatalf("err = %v, want a too-large error", err)
	}
}

func TestListStdoutTooLargeKillsChildIgnoringSIGPIPE(t *testing.T) {
	t.Parallel()
	a := New(fakeClaude(t, "trap '' PIPE\nwhile :; do printf xxxxxxxxxx; done"), time.Second, 10*time.Second)
	a.maxStdout = 1000
	start := time.Now()
	_, err := a.List(context.Background())
	if !errors.Is(err, errStdoutTooLarge) {
		t.Fatalf("err = %v, want errStdoutTooLarge", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("la commande a tourné %s : elle aurait dû être tuée dès le dépassement", d)
	}
}

// captureLogs remplace le logger par défaut le temps du test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

func TestListWarnsOncePerInvalidEntry(t *testing.T) {
	logs := captureLogs(t)
	out := `[{"id":"a1b2c3d4","sessionId":"../etc/passwd","name":"x","cwd":"/","kind":"background","state":"done","startedAt":1}]`
	a := New(fakeClaude(t, "cat <<'EOF'\n"+out+"\nEOF"), 0, 5*time.Second)
	for range 2 {
		if _, err := a.List(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := strings.Count(logs.String(), "session ignorée"); n != 1 {
		t.Errorf("avertissements = %d, want 1\n%s", n, logs)
	}
}

func TestListCommandFails(t *testing.T) {
	t.Parallel()
	a := New(fakeClaude(t, "echo boom >&2; exit 1"), time.Second, 5*time.Second)
	_, err := a.List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want it to contain boom", err)
	}
}

func TestListCommandTimesOut(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	a := New(fakeClaude(t, "exit 3"), time.Second, 5*time.Second)
	_, err := a.List(context.Background())
	if err == nil || strings.HasSuffix(err.Error(), ":") || strings.HasSuffix(err.Error(), ": ") {
		t.Fatalf("err = %v", err)
	}
}
