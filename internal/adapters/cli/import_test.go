package cli_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func readExport(t *testing.T, s string) (board.Snapshot, cli.ImportReport) {
	t.Helper()
	snap, rep, err := cli.ReadExport(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return snap, rep
}

func TestImportReportsUnknownFields(t *testing.T) {
	snap, rep := readExport(t, `{
		"notes": [{"id": "x", "data": {"title": "Une note", "foo": 1}}],
		"meta": [{"id": "chef", "data": {"word": "Bonjour", "pageSha256": "abc"}}]
	}`)
	if !slices.Equal(rep.Unknown, []string{"meta/chef.pageSha256", "notes/x.foo"}) {
		t.Errorf("inconnus : %v", rep.Unknown)
	}
	if len(rep.Invalid) != 0 {
		t.Errorf("invalides : %v", rep.Invalid)
	}
	if len(snap.Notes) != 1 || snap.Notes[0].Title != "Une note" || snap.Chef.Word != "Bonjour" {
		t.Errorf("instantané : %+v", snap)
	}
	if rep.Counts["notes"] != 1 || rep.Counts["meta"] != 1 {
		t.Errorf("comptes : %v", rep.Counts)
	}
}

// Une clé later non vide refuse tout l'import ; vide, elle est ignorée.
func TestImportRefusesLater(t *testing.T) {
	_, _, err := cli.ReadExport(strings.NewReader(`{"later": [{"id": "x", "data": {"kind": "idea", "title": "T"}}]}`))
	if err == nil || !strings.Contains(err.Error(), "« Plus tard » est retiré") {
		t.Errorf("erreur %v", err)
	}
	_, rep := readExport(t, `{"later": [], "notes": [{"id": "n", "data": {"title": "T"}}]}`)
	if len(rep.Invalid) != 0 {
		t.Errorf("invalides : %v", rep.Invalid)
	}
	if _, found := rep.Counts["later"]; found {
		t.Errorf("later compté dans le rapport : %v", rep.Counts)
	}
}

func TestImportDerivesMissingTitle(t *testing.T) {
	long := strings.Repeat("é", 70)
	snap, rep := readExport(t, `{"notes": [
		{"id": "y", "data": {"text": "\n  Première ligne  \nseconde"}},
		{"id": "z", "data": {"text": "`+long+`"}}
	]}`)
	if !slices.Equal(rep.Derived, []string{"notes/y.title", "notes/z.title"}) {
		t.Errorf("titres tirés : %v", rep.Derived)
	}
	if len(snap.Notes) != 2 || snap.Notes[0].Title != "Première ligne" ||
		snap.Notes[1].Title != board.Title(strings.Repeat("é", 60)) {
		t.Errorf("notes : %+v", snap.Notes)
	}
}

func TestImportInvalidListsAll(t *testing.T) {
	_, rep := readExport(t, `{
		"notes": [{"id": "z", "data": {}}],
		"points": [{"id": "p", "data": {"kind": "demande", "title": "T"}}],
		"done": [{"id": "d", "data": {"title": "Fait", "at": "2026-12-04"}}]
	}`)
	if len(rep.Invalid) != 2 {
		t.Fatalf("invalides : %v", rep.Invalid)
	}
	if !strings.HasPrefix(rep.Invalid[0], "notes/z") || !strings.Contains(rep.Invalid[0], "titre et texte absents") ||
		!strings.HasPrefix(rep.Invalid[1], "points/p") || !strings.Contains(rep.Invalid[1], "demande") {
		t.Errorf("invalides : %v", rep.Invalid)
	}
}

func TestImportPriorityAsText(t *testing.T) {
	snap, rep := readExport(t, `{"points": [
		{"id": "a", "data": {"kind": "pr", "title": "A", "priority": "2", "createdAt": "2026-12-04"}},
		{"id": "b", "data": {"kind": "pr", "title": "B", "priority": 3, "open": false,
			"closedAt": "2026-12-04T10:00:00Z"}}
	]}`)
	if len(rep.Invalid) != 0 {
		t.Fatalf("invalides : %v", rep.Invalid)
	}
	if snap.Points[0].Priority != 2 || snap.Points[1].Priority != 3 {
		t.Errorf("priorités : %d, %d", snap.Points[0].Priority, snap.Points[1].Priority)
	}
	paris, _ := time.LoadLocation("Europe/Paris")
	if !snap.Points[0].CreatedAt.Equal(time.Date(2026, 12, 4, 0, 0, 0, 0, paris)) || !snap.Points[0].Open {
		t.Errorf("point a : %+v", snap.Points[0])
	}
	if snap.Points[1].Open || !snap.Points[1].ClosedAt.Equal(time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("point b : %+v", snap.Points[1])
	}
	_, rep = readExport(t, `{"points": [{"id": "c", "data": {"kind": "pr", "title": "C", "priority": "4"}}]}`)
	if len(rep.Invalid) != 1 {
		t.Errorf("priorité 4 : %v", rep.Invalid)
	}
}

func TestImportValidatesIDsAndValues(t *testing.T) {
	_, rep := readExport(t, `{
		"notes": [{"id": "a/b", "data": {"title": "T"}}, {"id": "n", "data": {"title": "T"}},
			{"id": "n", "data": {"title": "U"}}],
		"sessions": [{"id": "w", "data": {"state": "busy", "sessionId": "PAS-HEXA"}}],
		"rules": [{"id": "r", "data": {"title": "a\nb"}}]
	}`)
	want := []string{"notes/a/b : ", "notes/n : identifiant en double", "rules/r : titre sur plusieurs lignes",
		"sessions/w : "}
	if len(rep.Invalid) != len(want) {
		t.Fatalf("invalides : %v", rep.Invalid)
	}
	for i, w := range want {
		if !strings.HasPrefix(rep.Invalid[i], w) {
			t.Errorf("invalide %d : %q, attendu %q…", i, rep.Invalid[i], w)
		}
	}
	if !strings.Contains(rep.Invalid[3], "busy") || !strings.Contains(rep.Invalid[3], "PAS-HEXA") {
		t.Errorf("session : %q", rep.Invalid[3])
	}
}

func TestImportRefusesDuplicateCollection(t *testing.T) {
	_, _, err := cli.ReadExport(strings.NewReader(`{"notes": [{"id": "a", "data": {"title": "A"}}],
		"notes": [{"id": "b", "data": {"title": "B"}}]}`))
	if err == nil || !strings.Contains(err.Error(), "clé en double : notes") {
		t.Fatalf("erreur : %v", err)
	}
}

func TestImportRefusesDuplicateField(t *testing.T) {
	_, _, err := cli.ReadExport(strings.NewReader(`{"notes": [{"id": "x", "data": {"title": "A", "title": "B"}}]}`))
	if err == nil || !strings.Contains(err.Error(), "clé en double : notes/x.title") {
		t.Fatalf("erreur : %v", err)
	}
}

func TestImportRefusesTrailingData(t *testing.T) {
	_, _, err := cli.ReadExport(strings.NewReader(`{"notes": []} {"notes": [{"id": "x", "data": {"title": "A"}}]}`))
	if err == nil || !strings.Contains(err.Error(), "export illisible : données après l'objet") {
		t.Fatalf("erreur : %v", err)
	}
}

func TestImportUnreadableAtIsNotAbsent(t *testing.T) {
	_, rep := readExport(t, `{"done": [{"id": "d", "data": {"title": "T", "at": "hier"}},
		{"id": "e", "data": {"title": "T"}}]}`)
	if len(rep.Invalid) != 2 || !strings.Contains(rep.Invalid[0], "illisible") || strings.Contains(rep.Invalid[0], "absent") ||
		!strings.Contains(rep.Invalid[1], "at absent") {
		t.Errorf("invalides : %v", rep.Invalid)
	}
}

func TestImportRejectsInconsistentPoints(t *testing.T) {
	_, rep := readExport(t, `{"points": [
		{"id": "a", "data": {"kind": "pr", "title": "A", "open": true, "closedAt": "2026-12-04T10:00:00Z"}},
		{"id": "b", "data": {"kind": "pr", "title": "B", "open": false}},
		{"id": "c", "data": {"kind": "pr", "title": "C", "open": false, "closedAt": "2026-12-04T10:00:00Z"}}
	]}`)
	if len(rep.Invalid) != 2 || !strings.HasPrefix(rep.Invalid[0], "points/a : ") ||
		!strings.HasPrefix(rep.Invalid[1], "points/b : ") {
		t.Errorf("invalides : %v", rep.Invalid)
	}
}

func TestImportReportsUnknownEnvelopeKeys(t *testing.T) {
	_, rep := readExport(t, `{"notes": [{"id": "x", "version": 3, "data": {"title": "T"}}]}`)
	if !slices.Equal(rep.Unknown, []string{"notes/x.version"}) || len(rep.Invalid) != 0 {
		t.Errorf("rapport : %+v", rep)
	}
}

func TestImportRefusesDuplicateEmptyKey(t *testing.T) {
	for name, export := range map[string]string{
		"collection": `{"": [{}], "": []}`,
		"enveloppe":  `{"notes": [{"id": "x", "": 1, "": 2, "data": {"title": "T"}}]}`,
		"data":       `{"notes": [{"id": "x", "data": {"title": "T", "": 1, "": 2}}]}`,
	} {
		if _, _, err := cli.ReadExport(strings.NewReader(export)); err == nil || !strings.Contains(err.Error(), "clé en double") {
			t.Errorf("%s : erreur %v", name, err)
		}
	}
}

func TestImportMergesDeployedIntoNote(t *testing.T) {
	snap, rep := readExport(t, `{"resources": [
		{"id": "a", "data": {"name": "Serveur A", "note": "Port 8080", "deployed": "v1.2.3"}},
		{"id": "b", "data": {"name": "Serveur B", "deployed": "v2.0.0"}},
		{"id": "c", "data": {"name": "Serveur C", "note": "Libre", "deployed": ""}},
		{"id": "d", "data": {"name": "Serveur D", "note": "Libre"}},
		{"id": "e", "data": {"name": "Serveur E", "note": "Libre", "deployed": " \t\n"}},
		{"id": "f", "data": {"name": "Serveur F", "note": "Libre", "deployed": null}},
		{"id": "g", "data": {"name": "Serveur G", "note": "  \n", "deployed": "v3"}}
	]}`)
	if len(rep.Invalid) != 0 {
		t.Fatalf("invalides : %v", rep.Invalid)
	}
	if len(snap.Resources) != 7 {
		t.Fatalf("ressources : %+v", snap.Resources)
	}
	for i, want := range []string{
		"Port 8080\ndéployé : v1.2.3", "déployé : v2.0.0", "Libre", "Libre", "Libre", "Libre", "déployé : v3",
	} {
		if got := snap.Resources[i].Note; got != want {
			t.Errorf("note %d : %q, attendu %q", i, got, want)
		}
	}
	if len(rep.Unknown) != 0 {
		t.Errorf("inconnus : %v", rep.Unknown)
	}
	if !slices.Equal(rep.Derived, []string{"resources/a.deployed", "resources/b.deployed", "resources/g.deployed"}) {
		t.Errorf("tirés : %v", rep.Derived)
	}
}

func TestImportDeployedMustBeText(t *testing.T) {
	_, rep := readExport(t, `{"resources": [{"id": "a", "data": {"name": "Serveur A", "deployed": 3}}]}`)
	if len(rep.Invalid) != 1 || !strings.HasPrefix(rep.Invalid[0], "resources/a : ") ||
		!strings.Contains(rep.Invalid[0], "deployed : texte attendu") {
		t.Errorf("invalides : %v", rep.Invalid)
	}
	if len(rep.Unknown) != 0 {
		t.Errorf("inconnus : %v", rep.Unknown)
	}
}

func TestImportEmptyAtIsInvalid(t *testing.T) {
	_, rep := readExport(t, `{"done": [{"id": "d", "data": {"title": "T", "at": ""}}]}`)
	if len(rep.Invalid) != 1 || !strings.Contains(rep.Invalid[0], "at absent") {
		t.Errorf("invalides : %v", rep.Invalid)
	}
}
