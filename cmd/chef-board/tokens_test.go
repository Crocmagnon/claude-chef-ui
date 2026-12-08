package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTokensCommand(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	p := filepath.Join(home, ".claude", "projects", "-p", "s1.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"assistant","timestamp":"2026-12-05T10:00:00Z","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1000000}}}` + "\n"
	if err := os.WriteFile(p, []byte(`{"type":"agent-name","agentName":"review-12"}`+"\n"+line), 0o600); err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC) }
	getenv := func(k string) string {
		if k == "HOME" {
			return home
		}
		return ""
	}

	var out bytes.Buffer
	if code := run([]string{"tokens", "--json"}, getenv, now, signalContext, nil, &out, os.Stderr); code != 0 {
		t.Fatalf("code %d", code)
	}
	var rep struct {
		Total struct {
			Weighted float64 `json:"weighted_usd"`
		} `json:"total"`
		Reviews []struct{ PR, Rounds int }     `json:"reviews"`
		Rows    []struct{ Role, Model string } `json:"rows"`
	}
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("JSON invalide : %v\n%s", err, out.String())
	}
	if math.Abs(rep.Total.Weighted-20) > 1e-3 || len(rep.Reviews) != 1 || rep.Reviews[0].PR != 12 || rep.Rows[0].Role != "relecteur" {
		t.Errorf("relevé inattendu : %+v", rep)
	}

	out.Reset()
	if code := run([]string{"tokens"}, getenv, now, signalContext, nil, &out, os.Stderr); code != 0 {
		t.Fatalf("code %d", code)
	}
	for _, want := range []string{"Par rôle", "relecteur", "#12", "$20.00"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("la sortie texte ne contient pas %q :\n%s", want, out.String())
		}
	}

	var errOut bytes.Buffer
	if code := run([]string{"tokens", "--days", "0"}, getenv, now, signalContext, nil, &out, &errOut); code == 0 || !strings.Contains(errOut.String(), "usage") {
		t.Errorf("--days 0 doit échouer avec l'usage : %d %q", code, errOut.String())
	}
}
