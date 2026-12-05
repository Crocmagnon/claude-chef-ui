package cli_test

import (
	"strings"
	"testing"
)

func TestImportSessionRole(t *testing.T) {
	snap, rep := readExport(t, `{"sessions": [
		{"id": "w", "data": {"state": "run", "role": "reviewer"}},
		{"id": "x", "data": {"state": "run", "role": "Pas Valide"}}
	]}`)
	if len(snap.Sessions) != 2 || snap.Sessions[0].Role != "reviewer" {
		t.Errorf("sessions : %+v", snap.Sessions)
	}
	if len(rep.Invalid) != 1 || !strings.HasPrefix(rep.Invalid[0], "sessions/x : ") || !strings.Contains(rep.Invalid[0], "Pas Valide") {
		t.Errorf("invalides : %v", rep.Invalid)
	}
}
