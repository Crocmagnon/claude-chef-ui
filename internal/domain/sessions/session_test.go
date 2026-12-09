package sessions_test

import (
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

func TestParseSessionIDAccepts(t *testing.T) {
	t.Parallel()
	const in = "f7acde20-cdd1-43f0-8d22-9291ba19b6be"
	got, err := sessions.ParseSessionID(in)
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	if string(got) != in {
		t.Errorf("got %q, want %q", got, in)
	}
}

func TestParseSessionIDRejects(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"",
		"../etc/passwd",
		"f7acde20",
		"F7ACDE20-CDD1-43F0-8D22-9291BA19B6BE",
		"f7acde20-cdd1-43f0-8d22-9291ba19b6be/x",
		"*",
	} {
		if _, err := sessions.ParseSessionID(in); err == nil {
			t.Errorf("%q devrait être refusé", in)
		}
	}
}

func TestParseShortID(t *testing.T) {
	t.Parallel()
	for _, in := range []string{"f7acde20", ""} {
		got, err := sessions.ParseShortID(in)
		if err != nil {
			t.Errorf("%q : erreur inattendue : %v", in, err)
		}
		if string(got) != in {
			t.Errorf("got %q, want %q", got, in)
		}
	}
	for _, in := range []string{"f7acde2", "F7ACDE20", "-h", "f7acde20 x"} {
		if _, err := sessions.ParseShortID(in); err == nil {
			t.Errorf("%q devrait être refusé", in)
		}
	}
}

func TestSort(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	in := []sessions.Session{
		{Name: "done récente", State: "done", StartedAt: now},
		{Name: "idle", Status: "idle", StartedAt: now.Add(-time.Hour)},
		{Name: "busy", Status: "busy", StartedAt: now.Add(-2 * time.Hour)},
		{Name: "waiting", Status: "waiting", StartedAt: now.Add(-3 * time.Hour)},
		{Name: "done ancienne", State: "done", StartedAt: now.Add(-24 * time.Hour)},
		{Name: "foo", Status: "foo", StartedAt: now.Add(-4 * time.Hour)},
		{Name: "busy récente", Status: "busy", StartedAt: now},
	}
	sessions.Sort(in)
	want := []string{"waiting", "busy récente", "busy", "idle", "foo", "done récente", "done ancienne"}
	for i, s := range in {
		if s.Name != want[i] {
			t.Errorf("position %d : got %q, want %q", i, s.Name, want[i])
		}
	}
}

func TestSessionBackgroundAndBusy(t *testing.T) {
	t.Parallel()
	cases := []struct {
		s                sessions.Session
		background, busy bool
	}{
		{sessions.Session{Kind: sessions.BackgroundSession, Status: sessions.StatusBusy}, true, true},
		{sessions.Session{Kind: "background", Status: "waiting"}, true, false},
		{sessions.Session{Kind: "interactive", Status: "busy"}, false, true},
		{sessions.Session{}, false, false},
	}
	for _, c := range cases {
		if got := c.s.Background(); got != c.background {
			t.Errorf("%+v : Background() = %v", c.s, got)
		}
		if got := c.s.Busy(); got != c.busy {
			t.Errorf("%+v : Busy() = %v", c.s, got)
		}
	}
}
