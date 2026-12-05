package main

import (
	"strings"
	"testing"
)

func TestResolveListen(t *testing.T) {
	cases := []struct {
		listen, socket, want string
		wantErr              bool
	}{
		{"", "", "127.0.0.1:8743", false},
		{"10.0.0.5:9000", "", "10.0.0.5:9000", false},
		{"", "/run/ui.sock", "", false},
		{"127.0.0.1:8743", "/run/ui.sock", "", true},
	}
	for _, c := range cases {
		got, err := resolveListen(c.listen, c.socket)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("(%q, %q) : %q, %v", c.listen, c.socket, got, err)
		}
	}
}

func TestHashFromEnv(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k != "CLAUDE_CHEF_UI_HASH" {
				t.Errorf("variable %q lue", k)
			}
			return v
		}
	}
	if _, err := hashFromEnv(env("")); err == nil || !strings.Contains(err.Error(), "CLAUDE_CHEF_UI_HASH") {
		t.Fatalf("hash absent accepté ou erreur sans le nom de la variable : %v", err)
	}
	if _, err := hashFromEnv(env(" \n")); err == nil {
		t.Fatal("hash blanc accepté")
	}
	got, err := hashFromEnv(env("$2a$14$abc\n"))
	if err != nil || string(got) != "$2a$14$abc" {
		t.Fatalf("%q, %v", got, err)
	}
}

func TestTLSDir(t *testing.T) {
	none := func(string) string { return "" }
	if got := tlsDir("/home/g", none); got != "/home/g/.local/state/claude-chef-ui/tls" {
		t.Errorf("sans XDG_STATE_HOME : %q", got)
	}
	xdg := func(string) string { return "/state" }
	if got := tlsDir("/home/g", xdg); got != "/state/claude-chef-ui/tls" {
		t.Errorf("avec XDG_STATE_HOME : %q", got)
	}
}
