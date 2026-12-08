package claudecli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const bgLine = "backgrounded · ab12cd34 · chef\n  claude agents   list sessions\n"

// fakeScript écrit un script shell exécutable et rend son chemin.
func fakeScript(t *testing.T, body string) string {
	t.Helper()
	return fakeClaude(t, body)
}

// launcher écrit un faux `claude` : `agents` rend agentsJSON, le reste enregistre ses arguments, son
// dossier et son environnement dans out, puis exécute body.
func launcher(t *testing.T, agentsJSON, body string) (*Launcher, string) {
	t.Helper()
	out := t.TempDir()
	script := `
if [ "$1" = agents ]; then echo '` + agentsJSON + `'; exit 0; fi
echo "$@" > "$OUT/args"; pwd > "$OUT/pwd"; env > "$OUT/env"
` + body
	return &Launcher{Bin: fakeClaude(t, script), Dir: t.TempDir(), Agent: "chef", Name: "chef",
		Env: []string{"OUT=" + out, "FOO=bar"}, Timeout: 5 * time.Second}, out
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestLaunchArgsAndDir(t *testing.T) {
	t.Parallel()
	l, out := launcher(t, `[]`, `printf '`+strings.ReplaceAll(bgLine, "\n", `\n`)+`'`)
	id, err := l.Launch(context.Background())
	if err != nil || id != "ab12cd34" {
		t.Fatalf("id %q, err %v", id, err)
	}
	if got := read(t, out, "args"); got != "--bg --agent chef -n chef "+launchPrompt {
		t.Errorf("args %q", got)
	}
	if got, _ := filepath.EvalSymlinks(l.Dir); read(t, out, "pwd") != got {
		t.Errorf("dossier %q, attendu %q", read(t, out, "pwd"), got)
	}
}

func TestLaunchEnvExact(t *testing.T) {
	t.Setenv("LEAK_ME", "x")
	l, out := launcher(t, `[]`, `printf '`+strings.ReplaceAll(bgLine, "\n", `\n`)+`'`)
	if _, err := l.Launch(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(read(t, out, "env"), "\n") {
		key, _, _ := strings.Cut(line, "=")
		if !slices.Contains([]string{"OUT", "FOO", "PWD", "SHLVL", "_", "OLDPWD"}, key) {
			t.Errorf("variable hors liste : %q", line)
		}
	}
}

func TestLaunchParsesID(t *testing.T) {
	t.Parallel()
	l, _ := launcher(t, `[]`, `printf 'Starting background service…\nbackgrounded · 0123abcd · chef\n'`)
	if id, err := l.Launch(context.Background()); err != nil || id != "0123abcd" {
		t.Fatalf("id %q, err %v", id, err)
	}
	l, _ = launcher(t, `[]`, `echo rien`)
	if id, err := l.Launch(context.Background()); err == nil || id != "" {
		t.Fatalf("sortie sans id : %q, %v", id, err)
	}
}

func TestLaunchNotesIDOnError(t *testing.T) {
	t.Parallel()
	l, _ := launcher(t, `[]`, `printf 'backgrounded · ab12cd34 · chef\n'; echo "boum" >&2; exit 3`)
	id, err := l.Launch(context.Background())
	if id != "ab12cd34" || err == nil || !strings.Contains(err.Error(), "boum") {
		t.Fatalf("id %q, err %v", id, err)
	}
}

func TestLaunchTimeoutKeepsPartialID(t *testing.T) {
	t.Parallel()
	l, _ := launcher(t, `[]`, `printf 'backgrounded · ab12cd34 · chef\n'; exec sleep 30`)
	l.Timeout = 500 * time.Millisecond
	start := time.Now()
	id, err := l.Launch(context.Background())
	if id != "ab12cd34" || err == nil || time.Since(start) > 10*time.Second {
		t.Fatalf("id %q, err %v, après %v", id, err, time.Since(start))
	}
}

func TestLaunchIgnoresChildHoldingStdout(t *testing.T) {
	t.Parallel()
	l, _ := launcher(t, `[]`, `printf 'backgrounded · ab12cd34 · chef\n'; (sleep 5 &); exit 0`)
	id, err := l.Launch(context.Background())
	if err != nil || id != "ab12cd34" {
		t.Fatalf("id %q, err %v", id, err)
	}
}

func TestLaunchScopePrefix(t *testing.T) {
	t.Parallel()
	l, out := launcher(t, `[]`, `printf 'backgrounded · ab12cd34 · chef\n'`)
	l.Scope = true
	l.Now = func() time.Time { return time.Unix(1796643000, 0) }
	l.SystemdRun = fakeScript(t, `echo "$@" > "$OUT/sd-args"; while [ "$1" != -- ]; do shift; done; shift; exec "$@"`)
	if id, err := l.Launch(context.Background()); err != nil || id != "ab12cd34" {
		t.Fatalf("id %q, err %v", id, err)
	}
	want := "--user --scope --collect --unit claude-chef-1796643000 -- " + l.Bin + " --bg --agent chef -n chef " + launchPrompt
	if got := read(t, out, "sd-args"); got != want {
		t.Errorf("systemd-run %q\nattendu %q", got, want)
	}
}

func TestLaunchSkipsWhenNamedSessionLives(t *testing.T) {
	t.Parallel()
	live := `[{"id":"feed0001","sessionId":"feed0001-0000-0000-0000-000000000000","name":"chef","kind":"background","status":"busy","state":"working","cwd":"/x"}]`
	l, out := launcher(t, live, `printf 'backgrounded · ab12cd34 · chef\n'`)
	id, err := l.Launch(context.Background())
	if err != nil || id != "feed0001" {
		t.Fatalf("id %q, err %v", id, err)
	}
	if _, err := os.Stat(filepath.Join(out, "args")); err == nil {
		t.Fatal("claude --bg a été appelé")
	}
}

func TestCommandTimeout(t *testing.T) {
	t.Parallel()
	l, out := launcher(t, `[]`, `echo $$ > "$OUT/pid"; exec sleep 30`)
	l.Timeout = 300 * time.Millisecond
	start := time.Now()
	err := l.Stop(context.Background(), "ab12cd34")
	if err == nil || time.Since(start) > 10*time.Second {
		t.Fatalf("err %v après %v", err, time.Since(start))
	}
	if got := read(t, out, "args"); got != "stop ab12cd34" {
		t.Errorf("args %q", got)
	}
	pid, perr := strconv.Atoi(read(t, out, "pid"))
	if perr != nil {
		t.Fatal(perr)
	}
	if syscall.Kill(pid, 0) == nil {
		// zombie non réclamé mis à part, le processus doit avoir disparu
		if b, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); !strings.Contains(string(b), ") Z") {
			t.Errorf("le processus %d vit encore", pid)
		}
	}
}

func TestRemoveArgs(t *testing.T) {
	t.Parallel()
	l, out := launcher(t, `[]`, `true`)
	if err := l.Remove(context.Background(), "ab12cd34"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, out, "args"); got != "rm ab12cd34" {
		t.Errorf("args %q", got)
	}
}
