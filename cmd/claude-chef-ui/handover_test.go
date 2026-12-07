package main

import (
	"slices"
	"strings"
	"testing"
)

func TestHandoverEnvKeepsOnlyListedWithValue(t *testing.T) {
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
