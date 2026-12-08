package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// runMainEnv : le binaire de test lance main() au lieu des tests, pour essayer la ligne de commande.
const runMainEnv = "CLAUDE_CHEF_UI_TEST_RUN_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(runMainEnv) == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestSocketFlagIsRefused(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dir := t.TempDir()
	cmd := exec.CommandContext(ctx, os.Args[0], "-socket", filepath.Join(dir, "ui.sock"))
	// Isolé : ni la base ni la configuration de l'utilisateur, et pas de claude dans le PATH.
	cmd.Env = []string{runMainEnv + "=1", "HOME=" + dir, "XDG_STATE_HOME=" + dir, "XDG_CONFIG_HOME=" + dir, "PATH=" + dir}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatalf("code de sortie : %v, attendu 2 ; sortie : %s", err, out)
	}
	if !strings.Contains(string(out), "flag provided but not defined: -socket") {
		t.Fatalf("sortie : %s", out)
	}
}
