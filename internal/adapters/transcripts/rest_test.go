package transcripts

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

const restID = sessions.SessionID("aaaaaaaa-0000-4000-8000-000000000001")

var restT0 = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

func ts(d time.Duration) string { return restT0.Add(d).Format(time.RFC3339Nano) }

func jl(v map[string]any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b) + "\n"
}

func asst(d time.Duration, stop string) string {
	return jl(map[string]any{"type": "assistant", "timestamp": ts(d),
		"message": map[string]any{"stop_reason": stop, "content": []any{map[string]any{"type": "text", "text": "x"}}}})
}

func userMsg(d time.Duration, content any, extra ...string) string {
	m := map[string]any{"type": "user", "timestamp": ts(d), "message": map[string]any{"role": "user", "content": content}}
	if len(extra) > 0 {
		m[extra[0]] = true
	}
	return jl(m)
}

func turnDur(d time.Duration) string {
	return jl(map[string]any{"type": "system", "subtype": "turn_duration", "timestamp": ts(d)})
}

func noTS(typ string) string { return jl(map[string]any{"type": typ}) }

func writeTranscript(t *testing.T, project string, content ...string) (dir, path string) {
	t.Helper()
	dir = t.TempDir()
	path = filepath.Join(dir, project, string(restID)+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(content, "")), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, path
}

func restOf(t *testing.T, dir string, now time.Time) sessions.Rest {
	t.Helper()
	r, err := New(dir, 0, 0).Rest(context.Background(), restID, now)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func wantRest(t *testing.T, got sessions.Rest, want sessions.Rest) {
	t.Helper()
	if got.Idle != want.Idle || !got.Since.Equal(want.Since) || got.Fallback != want.Fallback {
		t.Errorf("Rest = %+v, veut %+v", got, want)
	}
}

func TestRestEndTurn(t *testing.T) {
	t.Parallel()
	dir, _ := writeTranscript(t, "p", userMsg(0, "salut"), asst(time.Second, "end_turn"))
	wantRest(t, restOf(t, dir, restT0.Add(time.Minute)), sessions.Rest{Idle: true, Since: restT0.Add(time.Second)})
}

func TestRestTurnDurationGoesBack(t *testing.T) {
	t.Parallel()
	dir, _ := writeTranscript(t, "p", asst(0, "end_turn"), turnDur(1800*time.Millisecond),
		noTS("last-prompt"), noTS("custom-title"), noTS("attachment"))
	wantRest(t, restOf(t, dir, restT0.Add(time.Minute)), sessions.Rest{Idle: true, Since: restT0})
}

func TestRestToolUse(t *testing.T) {
	t.Parallel()
	dir, _ := writeTranscript(t, "p", asst(0, "end_turn"), asst(time.Second, "tool_use"))
	wantRest(t, restOf(t, dir, restT0.Add(time.Hour)), sessions.Rest{})
}

func toolResult(d time.Duration, text string) string {
	return userMsg(d, []any{map[string]any{"type": "tool_result", "content": text}})
}

func TestRestToolResult(t *testing.T) {
	t.Parallel()
	dir, _ := writeTranscript(t, "p", asst(0, "tool_use"), toolResult(time.Second, "ok"))
	wantRest(t, restOf(t, dir, restT0.Add(time.Hour)), sessions.Rest{})
}

func TestRestToolResultQuotingLocalCommand(t *testing.T) {
	t.Parallel()
	dir, _ := writeTranscript(t, "p", asst(0, "tool_use"), toolResult(time.Second, "<command-name>x</command-name>"))
	wantRest(t, restOf(t, dir, restT0.Add(time.Hour)), sessions.Rest{})
}

func TestRestApiError(t *testing.T) {
	t.Parallel()
	line := jl(map[string]any{"type": "assistant", "timestamp": ts(5 * time.Second), "isApiErrorMessage": true,
		"message": map[string]any{"stop_reason": "stop_sequence", "content": []any{}}})
	dir, _ := writeTranscript(t, "p", asst(0, "tool_use"), line)
	wantRest(t, restOf(t, dir, restT0.Add(time.Hour)), sessions.Rest{Idle: true, Since: restT0.Add(5 * time.Second)})
}

func TestRestInterrupted(t *testing.T) {
	t.Parallel()
	dir, _ := writeTranscript(t, "p", asst(0, "tool_use"),
		userMsg(3*time.Second, []any{map[string]any{"type": "text", "text": "[Request interrupted by user for tool use]"}}))
	wantRest(t, restOf(t, dir, restT0.Add(time.Hour)), sessions.Rest{Idle: true, Since: restT0.Add(3 * time.Second)})
}

func TestRestLocalCommandIgnored(t *testing.T) {
	t.Parallel()
	dir, _ := writeTranscript(t, "p", asst(0, "end_turn"), turnDur(time.Second),
		userMsg(time.Minute, "<local-command-stdout>ok</local-command-stdout>"))
	wantRest(t, restOf(t, dir, restT0.Add(time.Hour)), sessions.Rest{Idle: true, Since: restT0})
}

func TestRestPendingUser(t *testing.T) {
	t.Parallel()
	u := 5 * time.Minute
	dir, _ := writeTranscript(t, "p", asst(0, "end_turn"), turnDur(time.Second), userMsg(u, "x", "isMeta"))
	wantRest(t, restOf(t, dir, restT0.Add(u+10*time.Second)), sessions.Rest{})
	wantRest(t, restOf(t, dir, restT0.Add(u+31*time.Second)), sessions.Rest{Idle: true, Since: restT0.Add(u + 30*time.Second)})
}

func TestRestPendingUserWithoutEarlierEntry(t *testing.T) {
	t.Parallel()
	dir, _ := writeTranscript(t, "p", userMsg(0, "x"))
	wantRest(t, restOf(t, dir, restT0.Add(time.Hour)), sessions.Rest{})
}

func TestRestPartialLastLine(t *testing.T) {
	t.Parallel()
	dir, _ := writeTranscript(t, "p", asst(0, "end_turn"),
		`{"type":"assistant","timestamp":"`+ts(time.Minute)+`","message":{"stop_reason":"tool_use"`)
	wantRest(t, restOf(t, dir, restT0.Add(time.Hour)), sessions.Rest{Idle: true, Since: restT0})
}

func TestRestLongLine(t *testing.T) {
	t.Parallel()
	big := jl(map[string]any{"type": "assistant", "timestamp": ts(0),
		"message": map[string]any{"stop_reason": "end_turn",
			"content": []any{map[string]any{"type": "text", "text": strings.Repeat("x", 1_500_000)}}}})
	dir, _ := writeTranscript(t, "p", big)
	wantRest(t, restOf(t, dir, restT0.Add(time.Hour)), sessions.Rest{Idle: true, Since: restT0})
}

func TestRestBeyondCap(t *testing.T) {
	t.Parallel()
	filler := strings.Repeat(jl(map[string]any{"type": "attachment", "timestamp": ts(0)}), 9<<20/len(jl(map[string]any{"type": "attachment", "timestamp": ts(0)})))
	dir, path := writeTranscript(t, "p", asst(0, "end_turn"), filler)
	mod := restT0.Add(-time.Hour)
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
	wantRest(t, restOf(t, dir, restT0), sessions.Rest{Idle: true, Since: mod, Fallback: true})
}

func TestRestNoCountingEntry(t *testing.T) {
	t.Parallel()
	dir, path := writeTranscript(t, "p", noTS("mode"), noTS("mode"))
	mod := restT0.Add(-time.Hour)
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
	wantRest(t, restOf(t, dir, restT0), sessions.Rest{Idle: true, Since: mod, Fallback: true})
}

func TestRestNoTranscript(t *testing.T) {
	t.Parallel()
	_, err := New(t.TempDir(), 0, 0).Rest(context.Background(), restID, restT0)
	if !errors.Is(err, sessions.ErrNoTranscript) {
		t.Errorf("err = %v, veut ErrNoTranscript", err)
	}
}

func TestRestUsesCacheWhenUnchanged(t *testing.T) {
	t.Parallel()
	dir, path := writeTranscript(t, "p", asst(0, "end_turn"))
	st := New(dir, 0, 0)
	r1, err := st.Rest(context.Background(), restID, restT0)
	if err != nil || r1.Idle != true {
		t.Fatalf("premier appel : %+v %v", r1, err)
	}
	info, _ := os.Stat(path)
	if err := os.WriteFile(path, []byte(asst(0, "tool_use")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if n := int64(len(asst(0, "tool_use"))); n != info.Size() {
		t.Fatalf("le test veut la même taille : %d et %d", n, info.Size())
	}
	r2, _ := st.Rest(context.Background(), restID, restT0)
	if !r2.Idle {
		t.Errorf("le cache n'a pas servi : %+v", r2)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(asst(time.Second, "tool_use")); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	r3, _ := st.Rest(context.Background(), restID, restT0)
	if r3.Idle {
		t.Errorf("le fichier changé n'a pas été relu : %+v", r3)
	}
}

func TestRestFindsMovedFile(t *testing.T) {
	t.Parallel()
	dir, path := writeTranscript(t, "a", asst(0, "end_turn"))
	st := New(dir, 0, 0)
	if _, err := st.Rest(context.Background(), restID, restT0); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(dir, "b", string(restID)+".jsonl")
	if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(moved, []byte(asst(time.Second, "tool_use")), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := st.Rest(context.Background(), restID, restT0)
	if err != nil || r.Idle {
		t.Errorf("Rest = %+v, %v ; veut au travail", r, err)
	}
}

func TestRestConsecutiveTurnDurations(t *testing.T) {
	t.Parallel()
	dir, _ := writeTranscript(t, "p", asst(0, "end_turn"), turnDur(time.Second), turnDur(2*time.Second), turnDur(3*time.Second))
	wantRest(t, restOf(t, dir, restT0.Add(time.Hour)), sessions.Rest{Idle: true, Since: restT0})
}

func TestRestCommandUserEntriesIgnored(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"command-name":         "<command-name>/model</command-name>",
		"local-command-caveat": "<local-command-caveat>Caveat: ...</local-command-caveat>",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, _ := writeTranscript(t, "p", asst(0, "end_turn"), turnDur(time.Second), userMsg(time.Minute, text))
			wantRest(t, restOf(t, dir, restT0.Add(time.Hour)), sessions.Rest{Idle: true, Since: restT0})
		})
	}
}

func TestRestCompleteLastLineWithoutNewlineIgnored(t *testing.T) {
	t.Parallel()
	last := strings.TrimSuffix(asst(time.Minute, "tool_use"), "\n")
	dir, _ := writeTranscript(t, "p", asst(0, "end_turn"), last)
	wantRest(t, restOf(t, dir, restT0.Add(time.Hour)), sessions.Rest{Idle: true, Since: restT0})
}

// rewriteKeepingMtime remplace le contenu de path en gardant l'heure de modification.
func rewriteKeepingMtime(t *testing.T, path, content string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
}

func TestRestCacheKeyIsSizeAndMtime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	start := asst(0, "end_turn")
	dir, path := writeTranscript(t, "p", start)
	st := New(dir, 0, 0)
	if r, err := st.Rest(ctx, restID, restT0); err != nil || !r.Idle {
		t.Fatalf("premier appel : %+v %v", r, err)
	}
	// Même heure de modification, taille différente : le fichier est relu.
	rewriteKeepingMtime(t, path, start+asst(time.Second, "tool_use"))
	if r, _ := st.Rest(ctx, restID, restT0); r.Idle {
		t.Errorf("taille changée seule : le fichier n'a pas été relu : %+v", r)
	}
	// Même taille, heure de modification différente : le fichier est relu.
	pad := strings.Repeat(" ", len("tool_use")-len("end_turn"))
	same := strings.Replace(start+asst(time.Second, "tool_use"), `"tool_use"`, `"end_turn"`+pad, 1)
	info, _ := os.Stat(path)
	if int64(len(same)) != info.Size() {
		t.Fatalf("le test veut la même taille : %d et %d", len(same), info.Size())
	}
	if err := os.WriteFile(path, []byte(same), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime().Add(time.Hour), info.ModTime().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if r, _ := st.Rest(ctx, restID, restT0); !r.Idle {
		t.Errorf("heure de modification changée seule : le fichier n'a pas été relu : %+v", r)
	}
}
