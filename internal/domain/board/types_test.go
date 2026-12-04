package board_test

import (
	"strings"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestParseIDRejects(t *testing.T) {
	for _, in := range []string{"", "a/b", "a\nb", "a\x00b", strings.Repeat("a", 129)} {
		if _, err := board.ParseID(in); err == nil {
			t.Errorf("%q devrait être refusé", in)
		}
	}
	for _, in := range []string{"chef", "web-view-2-plan", strings.Repeat("é", 64)} {
		if _, err := board.ParseID(in); err != nil {
			t.Errorf("%q : erreur inattendue : %v", in, err)
		}
	}
}

func TestParseTitleRejectsNewline(t *testing.T) {
	for _, in := range []string{"", "deux\nlignes", "retour\rchariot"} {
		if _, err := board.ParseTitle(in); err == nil {
			t.Errorf("%q devrait être refusé", in)
		}
	}
	if _, err := board.ParseTitle("Une ligne"); err != nil {
		t.Errorf("erreur inattendue : %v", err)
	}
}

func TestParseLineAcceptsEmptyRejectsNewline(t *testing.T) {
	for _, in := range []string{"deux\nlignes", "retour\rchariot"} {
		if _, err := board.ParseLine(in); err == nil {
			t.Errorf("%q devrait être refusé", in)
		}
	}
	for _, in := range []string{"", "Une ligne"} {
		if _, err := board.ParseLine(in); err != nil {
			t.Errorf("%q : erreur inattendue : %v", in, err)
		}
	}
}

func TestParsePriorityRange(t *testing.T) {
	for _, in := range []int{0, 4, -1} {
		if _, err := board.ParsePriority(in); err == nil {
			t.Errorf("%d devrait être refusé", in)
		}
	}
	for _, in := range []int{1, 2, 3} {
		if got, err := board.ParsePriority(in); err != nil || int(got) != in {
			t.Errorf("%d : got %d, %v", in, got, err)
		}
	}
}

func TestParseDue(t *testing.T) {
	for _, in := range []string{"2026-12-04", ""} {
		if got, err := board.ParseDue(in); err != nil || string(got) != in {
			t.Errorf("%q : got %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"12/04", "2026-02-30", "2026-12-4", "2026-12-04T10:00:00Z"} {
		if _, err := board.ParseDue(in); err == nil {
			t.Errorf("%q devrait être refusé", in)
		}
	}
}

func TestParseClosedValues(t *testing.T) {
	for _, in := range []string{"question", "decision", "approval", "pr", "trial"} {
		if _, err := board.ParsePointKind(in); err != nil {
			t.Errorf("kind %q : %v", in, err)
		}
	}
	for _, in := range []string{"run", "you", "hold", "done"} {
		if _, err := board.ParseSessionState(in); err != nil {
			t.Errorf("state %q : %v", in, err)
		}
	}
	for _, in := range []string{"commitment", "idea"} {
		if _, err := board.ParseLaterKind(in); err != nil {
			t.Errorf("later kind %q : %v", in, err)
		}
	}
	if _, err := board.ParsePointKind("idea"); err == nil {
		t.Error("kind idea devrait être refusé pour un point")
	}
	if _, err := board.ParseSessionState("busy"); err == nil {
		t.Error("state busy devrait être refusé")
	}
	if _, err := board.ParseLaterKind(""); err == nil {
		t.Error("later kind vide devrait être refusé")
	}
}
