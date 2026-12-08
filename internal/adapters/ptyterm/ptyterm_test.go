package ptyterm

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/terminal"
)

// fakeClaude écrit ses arguments et sa taille, puis renvoie ce qu'on lui tape.
func fakeClaude(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func size(t *testing.T, cols, rows int) terminal.Size {
	t.Helper()
	s, err := terminal.NewSize(cols, rows)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// readUntil lit jusqu'à voir want, ou échoue après 5 s.
func readUntil(t *testing.T, r io.Reader, want string) string {
	t.Helper()
	var got bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		for !strings.Contains(got.String(), want) {
			n, err := r.Read(buf)
			got.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("« %s » jamais vu, lu : %q", want, got.String())
	}
	if !strings.Contains(got.String(), want) {
		t.Fatalf("« %s » jamais vu, lu : %q", want, got.String())
	}
	return got.String()
}

func TestStartPassesArgsSizeAndInput(t *testing.T) {
	s := New(fakeClaude(t, `echo "args:$*"; echo "size:$(stty size)"; exec cat`), t.TempDir())
	p, err := s.Start("ab12cd34", size(t, 100, 30))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	readUntil(t, p, "args:attach ab12cd34")
	readUntil(t, p, "size:30 100")
	if _, err := p.Write([]byte("bonjour\n")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, p, "bonjour")
	if err := p.Resize(size(t, 50, 20)); err != nil {
		t.Fatal(err)
	}
}

func TestCloseTerminatesAndReaps(t *testing.T) {
	s := New(fakeClaude(t, `echo ready; exec sleep 600`), t.TempDir())
	p, err := s.Start("ab12cd34", size(t, 80, 24))
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, p, "ready")
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	code, err := p.Wait()
	if err != nil {
		t.Fatalf("Wait : %v", err)
	}
	if code == 0 {
		t.Errorf("code de sortie %d : le processus aurait dû être tué", code)
	}
	if err := p.Close(); err != nil { // idempotente
		t.Fatal(err)
	}
}

// La page lit le terminal en continu : Close arrive pendant un Read bloqué, et doit raccrocher
// sans attendre le délai du SIGKILL.
func TestCloseHangsUpDuringPendingRead(t *testing.T) {
	s := New(fakeClaude(t, `echo ready; exec sleep 600`), t.TempDir())
	s.killAfter = 5 * time.Second
	p, err := s.Start("ab12cd34", size(t, 80, 24))
	if err != nil {
		t.Fatal(err)
	}
	reading := make(chan struct{})
	go func() {
		var got bytes.Buffer
		buf := make([]byte, 4096)
		signaled := false
		for {
			if !signaled && strings.Contains(got.String(), "ready") {
				signaled = true
				close(reading)
			}
			n, err := p.Read(buf)
			got.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-reading:
	case <-time.After(5 * time.Second):
		t.Fatal("« ready » jamais lu")
	}
	time.Sleep(100 * time.Millisecond) // laisse la goroutine entrer dans son Read
	start := time.Now()
	_ = p.Close()
	if d := time.Since(start); d > time.Second {
		t.Errorf("fermeture en %v : le processus n'a pas raccroché avant le SIGKILL", d)
	}
}

func TestCloseKillsWhatIgnoresHangup(t *testing.T) {
	s := New(fakeClaude(t, `trap '' HUP; echo ready; while :; do sleep 1; done`), t.TempDir())
	s.killAfter = 200 * time.Millisecond
	p, err := s.Start("ab12cd34", size(t, 80, 24))
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, p, "ready")
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	start := time.Now()
	_ = p.Close()
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("fermeture en %v", d)
	}
	if code, _ := p.Wait(); code != -1 {
		t.Errorf("code %d, -1 attendu pour un SIGKILL", code)
	}
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "delai=200ms") {
		t.Errorf("SIGKILL non journalisé : %q", logs.String())
	}
}

func TestWaitReturnsExitCode(t *testing.T) {
	s := New(fakeClaude(t, `exit 7`), t.TempDir())
	p, err := s.Start("ab12cd34", size(t, 80, 24))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	if code, err := p.Wait(); err != nil || code != 7 {
		t.Errorf("code %d, erreur %v", code, err)
	}
}

func TestEnvIsAllowList(t *testing.T) {
	got := Env([]string{
		"HOME=/h", "PATH=/bin", "LC_ALL=C", "LANG=fr", "CLAUDE_CHEF_UI_HASH=secret",
		"TERM=dumb", "AWS_SECRET_ACCESS_KEY=x", "XDG_RUNTIME_DIR=/run",
	})
	want := []string{"HOME=/h", "PATH=/bin", "LC_ALL=C", "LANG=fr", "XDG_RUNTIME_DIR=/run", "TERM=xterm-256color", "COLORTERM=truecolor"}
	if !slices.Equal(got, want) {
		t.Errorf("environnement %v, attendu %v", got, want)
	}
}

func TestStartFailsOnMissingBinary(t *testing.T) {
	if _, err := New("/nonexistent/claude", t.TempDir()).Start("ab12cd34", size(t, 80, 24)); err == nil {
		t.Fatal("erreur attendue")
	}
}

func TestStartRefusesEmptyID(t *testing.T) {
	if _, err := New("/bin/true", t.TempDir()).Start("", size(t, 80, 24)); err == nil {
		t.Fatal("erreur attendue")
	}
}
