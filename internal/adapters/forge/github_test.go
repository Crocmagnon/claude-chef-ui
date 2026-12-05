package forge

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// fakeGh écrit un faux gh qui note chaque appel dans calls et répond selon l'URL ($3).
func fakeGh(t *testing.T) (bin, calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls")
	script := `#!/bin/sh
echo "$*" >> "` + calls + `"
[ "$1 $2 $4 $5" = "pr view --json state,mergedAt" ] || { echo "arguments inattendus : $*" >&2; exit 2; }
case "$3" in
  */pull/1) echo '{"state":"OPEN","mergedAt":null}' ;;
  */pull/2) echo '{"state":"MERGED","mergedAt":"2026-12-05T16:40:33Z"}' ;;
  */pull/3) echo '{"state":"CLOSED","mergedAt":null}' ;;
  */pull/4) echo 'pas du JSON' ;;
  */pull/6) echo '{"state":""}' ;;
  */pull/5) sleep 5 ;;
  *) echo "GraphQL: Could not resolve to a PullRequest" >&2; exit 1 ;;
esac
`
	bin = filepath.Join(dir, "gh")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, calls
}

func callCount(t *testing.T, calls string) int {
	t.Helper()
	data, err := os.ReadFile(calls)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "\n")
}

const gh = "https://github.com/o/r/pull/"

func TestPRStates(t *testing.T) {
	bin, calls := fakeGh(t)
	g := NewGitHub(bin, 2*time.Minute, time.Second)
	got := g.PRStates(context.Background(), []string{
		gh + "1", gh + "2", gh + "3", gh + "4", gh + "6", gh + "9",
		"https://stash.example.com/projects/P/repos/r/pull-requests/1",
		"https://github.com/o/r/issues/1",
		"https://forge.example/o/r/pull/1",
		"pas une URL",
	})
	want := map[string]board.PRState{gh + "1": board.PROpen, gh + "2": board.PRMerged, gh + "3": board.PRClosed}
	if !maps.Equal(got, want) {
		t.Errorf("états = %v, want %v", got, want)
	}
	if n := callCount(t, calls); n != 6 {
		t.Errorf("gh appelé %d fois, want 6 (les URL qui ne sont pas des PR GitHub ne l'appellent pas)", n)
	}
}

func TestPRStatesCachesForTTL(t *testing.T) {
	bin, calls := fakeGh(t)
	g := NewGitHub(bin, 2*time.Minute, time.Second)
	now := time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }
	urls := []string{gh + "1", gh + "9"}
	g.PRStates(context.Background(), urls)
	now = now.Add(119 * time.Second)
	got := g.PRStates(context.Background(), urls)
	if n := callCount(t, calls); n != 2 {
		t.Errorf("gh appelé %d fois avant 2 minutes, want 2 (échecs compris en cache)", n)
	}
	if got[gh+"1"] != board.PROpen {
		t.Errorf("état en cache = %q", got[gh+"1"])
	}
	now = now.Add(time.Second)
	g.PRStates(context.Background(), urls)
	if n := callCount(t, calls); n != 4 {
		t.Errorf("gh appelé %d fois après 2 minutes, want 4", n)
	}
}

// Un appelant parti (page rechargée) ne doit pas laisser un état inconnu en cache pour 2 minutes.
func TestPRStatesCallerCancelled(t *testing.T) {
	bin, _ := fakeGh(t)
	g := NewGitHub(bin, 2*time.Minute, time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	g.PRStates(ctx, []string{gh + "2"})
	if got := g.PRStates(context.Background(), []string{gh + "2"}); got[gh+"2"] != board.PRMerged {
		t.Errorf("état après un appelant parti = %q, want merged", got[gh+"2"])
	}
}

func TestPRStatesReadsDuplicatesOnce(t *testing.T) {
	bin, calls := fakeGh(t)
	g := NewGitHub(bin, 2*time.Minute, time.Second)
	g.PRStates(context.Background(), []string{gh + "1", gh + "1"})
	if n := callCount(t, calls); n != 1 {
		t.Errorf("gh appelé %d fois pour une même PR, want 1", n)
	}
}

func TestPRStatesTimeout(t *testing.T) {
	bin, _ := fakeGh(t)
	g := NewGitHub(bin, 2*time.Minute, 100*time.Millisecond)
	start := time.Now()
	got := g.PRStates(context.Background(), []string{gh + "5", gh + "1"})
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("PRStates a duré %s, le délai est 100 ms", d)
	}
	if want := map[string]board.PRState{gh + "1": board.PROpen}; !maps.Equal(got, want) {
		t.Errorf("états = %v, want %v", got, want)
	}
}

func TestPRStatesWithoutGh(t *testing.T) {
	g := NewGitHub(filepath.Join(t.TempDir(), "absent"), 2*time.Minute, time.Second)
	if got := g.PRStates(context.Background(), []string{gh + "1"}); len(got) != 0 {
		t.Errorf("états = %v, want aucun", got)
	}
}
