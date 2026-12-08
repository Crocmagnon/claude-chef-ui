package main

import (
	"slices"
	"strings"
	"testing"
)

func TestHandoverEnvKeepsOnlyListedWithValue(t *testing.T) {
	t.Parallel()
	vars := map[string]string{"PATH": "/bin", "HOME": "/h", "SECRET": "x", "EMPTY": ""}
	env, missing := handoverEnv("PATH, HOME,EMPTY,ABSENT,", func(k string) (string, bool) { v, ok := vars[k]; return v, ok })
	if !slices.Equal(env, []string{"PATH=/bin", "HOME=/h"}) {
		t.Errorf("env %v", env)
	}
	if !slices.Equal(missing, []string{"EMPTY", "ABSENT"}) {
		t.Errorf("manquantes %v", missing)
	}
}

func TestCheckHandoverEnvScopeNeedsBus(t *testing.T) {
	t.Parallel()
	if err := checkHandoverEnv([]string{"PATH=/bin"}, false); err != nil {
		t.Fatal(err)
	}
	err := checkHandoverEnv([]string{"XDG_RUNTIME_DIR=/run/user/1000"}, true)
	if err == nil || !strings.Contains(err.Error(), "DBUS_SESSION_BUS_ADDRESS") {
		t.Fatalf("got %v", err)
	}
	if err := checkHandoverEnv([]string{"XDG_RUNTIME_DIR=/r", "DBUS_SESSION_BUS_ADDRESS=unix:path=/b"}, true); err != nil {
		t.Fatal(err)
	}
}

func TestCheckConfigDir(t *testing.T) {
	t.Parallel()
	withDir := func(k string) (string, bool) { return "/cfg", k == "CLAUDE_CONFIG_DIR" }
	if err := checkConfigDir(nil, withDir); err == nil {
		t.Error("CLAUDE_CONFIG_DIR défini pour le serveur mais absent de la liste : doit être refusé")
	}
	if err := checkConfigDir([]string{"CLAUDE_CONFIG_DIR=/cfg"}, withDir); err != nil {
		t.Error(err)
	}
	if err := checkConfigDir(nil, func(string) (string, bool) { return "", false }); err != nil {
		t.Error(err)
	}
}
