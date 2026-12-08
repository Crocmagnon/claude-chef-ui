package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)

type result struct {
	code        int
	out, errOut string
}

type fixture struct {
	t     *testing.T
	db    string
	env   map[string]string
	now   time.Time
	stdin string
	// waitCtx termine `wait board` ; nil vaut t.Context().
	waitCtx context.Context
}

func newBoard(t *testing.T) *fixture {
	t.Helper()
	return &fixture{t: t, db: dbPath(t, "board.db"), env: map[string]string{"HOME": t.TempDir()}, now: t0}
}

// run lance chef-board sur la base du test ; args commence par la commande.
func (b *fixture) run(args ...string) result {
	b.t.Helper()
	if b.db != "" {
		args = append([]string{"-db", b.db}, args...)
	}
	var out, errOut bytes.Buffer
	code := run(args, func(k string) string { return b.env[k] }, func() time.Time { return b.now }, b.waitContext,
		strings.NewReader(b.stdin), &out, &errOut)
	return result{code, out.String(), errOut.String()}
}

func (b *fixture) waitContext() (context.Context, context.CancelFunc) {
	if b.waitCtx != nil {
		return b.waitCtx, func() {}
	}
	return b.t.Context(), func() {}
}

func (b *fixture) ok(args ...string) string {
	b.t.Helper()
	r := b.run(args...)
	if r.code != 0 {
		b.t.Fatalf("%v : code %d, %s", args, r.code, r.errOut)
	}
	return r.out
}

func (b *fixture) fails(want string, args ...string) {
	b.t.Helper()
	r := b.run(args...)
	if r.code != 1 || !strings.Contains(r.errOut, want) {
		b.t.Errorf("%v : code %d, stderr %q, attendu code 1 et %q", args, r.code, r.errOut, want)
	}
}

func (b *fixture) list(collection string, flags ...string) []map[string]any {
	b.t.Helper()
	var l []map[string]any
	if err := json.Unmarshal([]byte(b.ok(append([]string{"list", collection, "--json"}, flags...)...)), &l); err != nil {
		b.t.Fatal(err)
	}
	return l
}

func (b *fixture) get(collection, id string) map[string]any {
	b.t.Helper()
	args := []string{"get", collection, id, "--json"}
	if id == "" {
		args = slices.Delete(args, 2, 3)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(b.ok(args...)), &m); err != nil {
		b.t.Fatal(err)
	}
	return m
}

func openPoint(id, as string, more ...string) []string {
	return append([]string{"point", "open", id, "--as", as, "--kind", "question", "--title", "Un titre",
		"--context", "Le contexte"}, more...)
}

func TestPointLifecycle(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.stdin = "ligne 1\n« ligne 2 » https://example.org/x\n"
	b.ok("point", "open", "w-sujet", "--as", "w", "--kind", "question", "--title", "Un titre",
		"--context", "-", "--session-id", "0123abcd")
	b.stdin = ""
	open := b.list("points", "--open")
	if len(open) != 1 || open[0]["id"] != "w-sujet" || open[0]["createdAt"] != "2026-12-04T09:00:00Z" ||
		open[0]["context"] != "ligne 1\n« ligne 2 » https://example.org/x" || open[0]["where"] != "claude attach 0123abcd" {
		t.Fatalf("points ouverts : %v", open)
	}

	b.fails("auteur w", "point", "close", "w-sujet", "--as", "x", "--outcome", "non")
	b.now = t0.Add(time.Hour)
	b.ok("point", "close", "w-sujet", "--as", "chef", "--outcome", "répondu")
	p := b.get("points", "w-sujet")
	if p["open"] != false || p["closedAt"] != "2026-12-04T10:00:00Z" || p["outcome"] != "répondu" {
		t.Errorf("point fermé : %v", p)
	}
	if l := b.list("points", "--open"); len(l) != 0 {
		t.Errorf("points ouverts après fermeture : %v", l)
	}
	b.fails("déjà fermé", "point", "close", "w-sujet", "--as", "chef", "--outcome", "encore")
}

func TestPointOpenExistingSuggestsAnotherTopic(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.ok(openPoint("w-sujet", "w")...)
	b.fails("choisis un autre sujet", openPoint("w-sujet", "w")...)
}

func TestPointOpenForOtherSession(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.ok(openPoint("w-a", "chef", "--session", "w")...)
	if p := b.get("points", "w-a"); p["author"] != "chef" || p["session"] != "w" {
		t.Errorf("point : %v", p)
	}
	b.fails("réservé", openPoint("w-b", "x", "--session", "w")...)
}

func TestRejectsBadValues(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.ok(openPoint("p", "w")...)
	b.fails("demande", "point", "open", "q", "--as", "w", "--kind", "demande", "--title", "T", "--context", "C")
	b.fails("1 à 3", "point", "priority", "p", "4")
	b.fails("plusieurs lignes", "point", "open", "r", "--as", "w", "--kind", "question", "--title", "a\nb", "--context", "C")
	b.ok("project", "set", "pj", "--title", "Projet")
	b.fails("AAAA-MM-JJ", "item", "add", "i", "--project", "pj", "--title", "T", "--due", "12/04", "--as", "w")
	if l := b.list("points"); len(l) != 1 || l[0]["priority"] != nil {
		t.Errorf("points : %v", l)
	}
	if l := b.list("items"); len(l) != 0 {
		t.Errorf("cartes : %v", l)
	}
}

func TestSessionSetMerges(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.ok("session", "set", "w", "--state", "run", "--role", "reviewer")
	b.now = t0.Add(time.Minute)
	b.ok("session", "set", "w", "--label", "travaille")
	s := b.get("sessions", "w")
	if s["state"] != "run" || s["label"] != "travaille" || s["role"] != "reviewer" || s["updatedAt"] != "2026-12-04T09:00:00Z" {
		t.Errorf("session : %v", s)
	}
}

func TestListDoneToday(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.now = time.Date(2026, 12, 5, 8, 0, 0, 0, time.FixedZone("CET", 3600))
	b.ok("done", "add", "a", "--title", "À 00 h 30 Paris", "--at", "2026-12-04T23:30:00Z")
	b.ok("done", "add", "b", "--title", "À 23 h Paris la veille", "--at", "2026-12-04T22:00:00Z")
	l := b.list("done", "--today")
	if len(l) != 1 || l[0]["id"] != "a" {
		t.Errorf("faits du jour : %v", l)
	}
	if out := b.ok("list", "done", "--today"); !strings.HasPrefix(out, "a ") ||
		strings.Count(out, "\n") != 1 {
		t.Errorf("sortie texte : %q", out)
	}
	if len(b.list("done")) != 2 {
		t.Error("list done sans --today devrait tout lister")
	}
}

func TestProjectLifecycle(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.fails("titre requis", "project", "set", "vue-web", "--phase", "Phase 2")
	b.ok("project", "set", "vue-web", "--title", "Vue web", "--repo", "claude-chef-ui", "--phase", "Phase 2")
	b.now = t0.Add(time.Minute)
	if out := b.ok("project", "set", "vue-web", "--phase", "Phase 3"); out != "project vue-web : à jour\n" {
		t.Errorf("confirmation : %q", out)
	}
	want := map[string]any{"id": "vue-web", "title": "Vue web", "repo": "claude-chef-ui", "phase": "Phase 3",
		"updatedAt": "2026-12-04T09:01:00Z"}
	if p := b.get("projects", "vue-web"); !reflect.DeepEqual(p, want) {
		t.Errorf("projet : %v\nattendu %v", p, want)
	}
	if l := b.list("projects"); len(l) != 1 || !reflect.DeepEqual(l[0], want) {
		t.Errorf("list projects --json : %v", l)
	}
	if out := b.ok("list", "projects"); out != "vue-web · Vue web · Phase 3\n" {
		t.Errorf("list projects : %q", out)
	}
	for _, opt := range []string{"--progress", "--done-text", "--left", "--next"} {
		b.fails(opt+" retirée : les cartes du backlog les remplacent", "project", "set", "vue-web", opt, "x")
	}
	b.fails("project step est retiré", "project", "step", "add", "vue-web", "e1", "--title", "Base locale")
	b.fails("chef-board item add", "project", "step", "done", "vue-web", "e1")

	if out := b.ok("project", "rm", "vue-web"); out != "project vue-web : supprimé\n" {
		t.Errorf("confirmation : %q", out)
	}
	if l := b.list("projects"); len(l) != 0 {
		t.Errorf("projets après rm : %v", l)
	}
	b.fails("introuvable", "project", "rm", "vue-web")
}

func TestImportProjectsWithStepsAndNextReportedNotImported(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	out := b.ok("import", writeExport(t, `{"projects": [{"id": "p", "data": {"title": "T", "next": "x",
		"steps": [{"id": "e1", "title": "A", "done": true}]}}]}`))
	if !strings.Contains(out, "projects/p") {
		t.Errorf("rapport sans projects/p : %q", out)
	}
	if l := b.list("projects"); len(l) != 0 {
		t.Errorf("projet importé : %v", l)
	}
}

func TestAtRefusesTheFuture(t *testing.T) {
	t.Parallel()
	b := newBoard(t) // maintenant : 2026-12-04T09:00:00Z, 10 h à Paris
	// L'heure de Paris suffixée Z : une heure dans le futur.
	b.fails("date dans le futur", "friction", "add", "f1", "--as", "a", "--text", "T", "--at", "2026-12-04T10:00:00Z")
	b.fails("date dans le futur", "done", "add", "d1", "--title", "T", "--at", "2026-12-04T10:00:00Z")
	b.fails("date dans le futur", "done", "add", "d1", "--title", "T", "--at", "2026-12-05")
	// Aujourd'hui sans heure vaut midi à Paris, après maintenant : il se ramène à maintenant.
	b.ok("done", "add", "d2", "--title", "T", "--at", "2026-12-04")
	if d := b.get("done", "d2"); d["at"] != "2026-12-04T09:00:00Z" {
		t.Errorf("--at du jour sans heure : maintenant attendu, lu %v", d["at"])
	}
	b.ok("friction", "add", "f2", "--as", "a", "--text", "T", "--at", "2026-12-04T09:00:00Z")
}

func TestFrictionLifecycle(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.fails("--as manquante", "friction", "add", "f1", "--text", "T")
	b.fails("--text manquante", "friction", "add", "f1", "--as", "atelier")
	b.fails("plusieurs lignes", "friction", "add", "f1", "--as", "atelier", "--text", "a\nb")
	if out := b.ok("friction", "add", "f1", "--as", "atelier", "--text", "Le hook relance tout"); out != "friction f1 : ajoutée\n" {
		t.Errorf("confirmation : %q", out)
	}
	b.ok("friction", "add", "f2", "--as", "jardin", "--text", "Datée d'un jour", "--at", "2026-12-02")
	b.stdin = "Lue sur l'entrée standard\n"
	b.ok("friction", "add", "f3", "--as", "jardin", "--text", "-", "--at", "2026-12-03T20:15:00+01:00")
	b.stdin = ""
	b.fails("existe déjà", "friction", "add", "f1", "--as", "atelier", "--text", "Autre")
	b.fails("date illisible", "friction", "add", "f4", "--as", "atelier", "--text", "T", "--at", "hier")

	want := map[string]any{"id": "f1", "at": "2026-12-04T09:00:00Z", "author": "atelier",
		"text": "Le hook relance tout", "createdAt": "2026-12-04T09:00:00Z", "updatedAt": "2026-12-04T09:00:00Z"}
	if f := b.get("frictions", "f1"); !reflect.DeepEqual(f, want) {
		t.Errorf("friction : %v\nattendu %v", f, want)
	}
	if f := b.get("frictions", "f2"); f["at"] != "2026-12-02T11:00:00Z" {
		t.Errorf("--at AAAA-MM-JJ : midi de Paris attendu, lu %v", f["at"])
	}
	if f := b.get("frictions", "f3"); f["text"] != "Lue sur l'entrée standard" || f["at"] != "2026-12-03T19:15:00Z" {
		t.Errorf("friction lue sur l'entrée standard : %v", f)
	}
	want3 := "f1 · 2026-12-04 10:00 · atelier · Le hook relance tout\n" +
		"f3 · 2026-12-03 20:15 · jardin · Lue sur l'entrée standard\n" +
		"f2 · 2026-12-02 12:00 · jardin · Datée d'un jour\n"
	if out := b.ok("list", "frictions"); out != want3 {
		t.Errorf("list frictions, la plus récente d'abord : %q\nattendu %q", out, want3)
	}

	if out := b.ok("friction", "rm", "f1"); out != "friction f1 : supprimée\n" {
		t.Errorf("confirmation : %q", out)
	}
	if l := b.list("frictions"); len(l) != 2 {
		t.Errorf("frictions après rm : %v", l)
	}
	b.fails("introuvable", "friction", "rm", "f1")
}

// frictionsFile est un FRICTIONS.md inventé, dans la forme du vrai.
const frictionsFile = `# Frictions

- 2026-11-30 : la première, avec https://exemple.org/x
- 2026-12-01 : une le lendemain
- 2026-12-01 (soir) : une autre le même jour : avec deux-points
- 2026-12-01 (23 h 45) : la dernière du jour
`

func TestFrictionImport(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	// Le reste du tableau peut être rempli.
	b.ok("note", "set", "n", "--title", "Déjà là")
	if out := b.ok("friction", "import", writeExport(t, frictionsFile), "--as", "gabriel"); out != "frictions importées : 4\n" {
		t.Errorf("message : %q", out)
	}
	l := b.list("frictions")
	var got []string
	for _, f := range l {
		if f["author"] != "gabriel" {
			t.Errorf("auteur : %v", f)
		}
		got = append(got, f["id"].(string)+" "+f["at"].(string)+" "+f["text"].(string))
	}
	want := []string{
		"fm-2026-12-01-03 2026-12-01T11:00:00Z (23 h 45) la dernière du jour",
		"fm-2026-12-01-02 2026-12-01T11:00:00Z (soir) une autre le même jour : avec deux-points",
		"fm-2026-12-01-01 2026-12-01T11:00:00Z une le lendemain",
		"fm-2026-11-30-01 2026-11-30T11:00:00Z la première, avec https://exemple.org/x",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("frictions importées :\n%q\nattendu\n%q", got, want)
	}
	b.fails("déjà dans la base", "friction", "import", writeExport(t, frictionsFile), "--as", "gabriel")
	if l := b.list("frictions"); len(l) != 4 {
		t.Errorf("second import : %d frictions", len(l))
	}
}

func TestFrictionImportFromStdin(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.stdin = frictionsFile
	b.ok("friction", "import", "-", "--as", "gabriel")
	if l := b.list("frictions"); len(l) != 4 {
		t.Errorf("import de l'entrée standard : %d frictions", len(l))
	}
}

func TestFrictionImportToleratesBOMAndTrailingSpaces(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.ok("friction", "import", writeExport(t, "\uFEFF# Frictions\n- 2026-12-01 : espaces en fin  \n"), "--as", "chef")
	l := b.list("frictions")
	if len(l) != 1 || l[0]["text"] != "espaces en fin" {
		t.Errorf("frictions : %v", l)
	}
}

func TestFrictionImportRefusesBadLineWritingNothing(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.fails("--as manquante", "friction", "import", writeExport(t, frictionsFile))
	for name, tc := range map[string]struct{ file, want string }{
		"ligne libre":     {frictionsFile + "texte sans tiret\n", "ligne 7"},
		"date impossible": {"# Frictions\n- 2026-12-01 : bonne\n- 2026-02-30 : mauvaise\n", "ligne 3"},
		"texte vide":      {"- 2026-12-01 : bonne\n- 2026-12-02 : \n", "ligne 2"},
		"sans espace":     {"- 2026-12-01: collé\n", "ligne 1"},
	} {
		r := b.run("friction", "import", writeExport(t, tc.file), "--as", "gabriel")
		if r.code != 1 || !strings.Contains(r.errOut, tc.want) || !strings.Contains(r.errOut, "rien n'est écrit") {
			t.Errorf("%s : code %d, stderr %q, attendu %q", name, r.code, r.errOut, tc.want)
		}
	}
	if l := b.list("frictions"); len(l) != 0 {
		t.Errorf("écrit malgré l'erreur : %v", l)
	}
}

func TestDbFlagAndEnv(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	fromEnv := dbPath(t, "env.db")
	b.env["CHEF_BOARD_DB"] = fromEnv
	b.db = ""
	b.ok("note", "set", "n", "--title", "Dans la base de l'environnement")
	if _, err := os.Stat(fromEnv); err != nil {
		t.Fatal(err)
	}
	b.db = dbPath(t, "flag.db")
	if l := b.list("notes"); len(l) != 0 {
		t.Errorf("-db n'a pas pris le pas sur CHEF_BOARD_DB : %v", l)
	}
	b.db = ""
	if l := b.list("notes"); len(l) != 1 {
		t.Errorf("notes de la base de l'environnement : %v", l)
	}
}

// fieldNames : ceux de chef.md, plus role, id, project, updatedAt et les champs des projets, ceux de
// /api/board.
var fieldNames = []string{
	"id", "author", "session", "sessionId", "kind", "title", "context", "where", "priority", "open",
	"createdAt", "closedAt", "outcome", "name", "repo", "worktree", "pr", "state", "label", "now",
	"updatedAt", "holder", "queue", "note", "text", "due", "project", "at", "given", "word",
	"wordAt", "checkedAt", "chefSessionId", "reminders", "phase", "role",
	"pause", "pauseAt", "sessionLimit", "sessionsActive", "chefBusy", "chefIdleSince", "blockersCheckedAt",
	"blockersDelay", "blockersListeningAt",
}

func TestChefSessionLimit(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.ok("project", "set", "pj", "--title", "Projet")
	for i, w := range []string{"w1", "w2", "w3", "w4"} {
		b.ok("session", "set", w, "--session-id", fmt.Sprintf("0123abc%d", i))
	}
	b.ok("import", writeExport(t, `{
		"items": [{"id": "pj-c", "data": {"project": "pj", "text": "T", "state": "ready", "rank": 1,
			"createdAt": "2026-12-04T08:00:00Z", "stateAt": "2026-12-04T08:00:00Z"}}]}`))
	b.fails("limite de 3 sessions atteinte", "item", "move", "pj-c", "build", "--assignee", "w4", "--as", "chef")
	b.fails("--session-limit", "chef", "set", "--session-limit", "x")
	b.fails("hors de 1 à 20", "chef", "set", "--session-limit", "21")
	b.ok("chef", "set", "--session-limit", "4")
	if c := b.get("chef", ""); c["sessionLimit"] != 4.0 || len(c["sessionsActive"].([]any)) != 4 {
		t.Errorf("chef : %v", c)
	}
	b.ok("item", "move", "pj-c", "build", "--assignee", "w4", "--as", "chef")
}

func TestChefPause(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	// Seul Gabriel, depuis la page, rend une carte prête : l'import la pose.
	b.ok("project", "set", "pj", "--title", "Projet")
	b.ok("session", "set", "w", "--session-id", "0123abcd")
	b.ok("import", writeExport(t, `{
		"items": [{"id": "pj-c", "data": {"project": "pj", "text": "T", "state": "ready", "rank": 1,
			"createdAt": "2026-12-04T08:00:00Z", "stateAt": "2026-12-04T08:00:00Z"}}]}`))
	b.ok("chef", "set", "--pause", "full")
	c := b.get("chef", "")
	if c["pause"] != "full" || c["pauseAt"] != "2026-12-04T09:00:00Z" {
		t.Errorf("chef en pause : %v", c)
	}
	b.fails("pause complète", "item", "move", "pj-c", "build", "--assignee", "w", "--as", "chef")
	b.fails("--resume", "chef", "set", "--pause", "stop")
	b.ok("chef", "set", "--resume")
	c = b.get("chef", "")
	if _, ok := c["pause"]; ok {
		t.Errorf("pause après --resume : %v", c)
	}
	if _, ok := c["pauseAt"]; ok {
		t.Errorf("pauseAt après --resume : %v", c)
	}
	b.ok("item", "move", "pj-c", "build", "--assignee", "w", "--as", "chef")
}

func TestImportChefPause(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.fails("pauseAt", "import", writeExport(t, `{"meta": [{"id": "chef", "data": {"pause": "start"}}]}`))
	b.ok("import", writeExport(t, `{"meta": [{"id": "chef", "data": {"pause": "start", "pauseAt": "2026-12-04T08:00:00Z"}}]}`))
	if c := b.get("chef", ""); c["pause"] != "start" || c["pauseAt"] != "2026-12-04T08:00:00Z" {
		t.Errorf("chef importé : %v", c)
	}
}

func TestJSONFieldNames(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.ok(openPoint("p", "w", "--where", "ici", "--session-id", "0123abcd")...)
	b.ok("point", "priority", "p", "1")
	b.ok("point", "close", "p", "--as", "w", "--outcome", "fait")
	b.ok("session", "set", "s", "--state", "you", "--role", "worker", "--label", "L", "--now", "N", "--pr", "https://example.org/pr/1",
		"--repo", "r", "--worktree", "wt", "--session-id", "0123abcd")
	b.ok("resource", "set", "res", "--name", "Port", "--holder", "s", "--queue", "a,b", "--note", "N")
	b.ok("note", "set", "n", "--title", "T", "--text", "X")
	b.ok("done", "add", "d", "--title", "T", "--text", "X", "--at", "2026-12-03")
	b.ok("rule", "set", "r", "--title", "T", "--text", "X", "--given", "G")
	b.ok("chef", "set", "--word", "Mot", "--checked", "--session-id", "0123abcd", "--reminders", "R")
	b.ok("project", "set", "pj", "--title", "T", "--repo", "R", "--phase", "P")
	b.ok("friction", "add", "fr", "--as", "s", "--text", "X")
	for coll, id := range map[string]string{"points": "p", "sessions": "s", "resources": "res",
		"notes": "n", "done": "d", "rules": "r", "projects": "pj", "frictions": "fr", "chef": ""} {
		m := b.get(coll, id)
		if len(m) < 3 {
			t.Errorf("%s : trop peu de champs : %v", coll, m)
		}
		for k := range m {
			if !slices.Contains(fieldNames, k) {
				t.Errorf("%s : champ %q hors de la liste", coll, k)
			}
		}
	}
	if d := b.get("done", "d"); d["at"] != "2026-12-03T11:00:00Z" {
		t.Errorf("done --at AAAA-MM-JJ : midi de Paris attendu, lu %v", d["at"])
	}
}

func writeExport(t *testing.T, s string) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "export.json")
	if err := os.WriteFile(f, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestImportIsAllOrNothing(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	f := writeExport(t, `{
		"notes": [{"id": "bonne", "data": {"title": "Valide"}}],
		"points": [{"id": "mauvaise", "data": {"kind": "demande", "title": "T"}}]
	}`)
	r := b.run("import", f)
	if r.code != 1 || !strings.Contains(r.errOut, "points/mauvaise") {
		t.Errorf("import : code %d, stderr %q", r.code, r.errOut)
	}
	if l := b.list("notes"); len(l) != 0 {
		t.Errorf("notes importées malgré l'erreur : %v", l)
	}

	f = writeExport(t, `{"notes": [{"id": "bonne", "data": {"text": "Titre tiré\nsuite", "foo": 1}}]}`)
	out := b.ok("import", f)
	for _, want := range []string{"notes : 1 dans l'export, 1 dans la base", "notes/bonne.foo", "notes/bonne.title"} {
		if !strings.Contains(out, want) {
			t.Errorf("rapport sans %q : %q", want, out)
		}
	}
	if n := b.get("notes", "bonne"); n["title"] != "Titre tiré" {
		t.Errorf("note : %v", n)
	}
}

func TestImportRefusesNonEmptyBase(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.ok("note", "set", "n", "--title", "Déjà là")
	b.fails("pas vide", "import", writeExport(t, `{"notes": [{"id": "m", "data": {"title": "T"}}]}`))
}

func TestUnknownGlobalFlagInFrench(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.db = ""
	r := b.run("-base", "x", "list", "points")
	if r.code != 1 || !strings.Contains(r.errOut, "option globale") || strings.Contains(r.errOut, "flag provided") ||
		!strings.Contains(r.errOut, "usage") {
		t.Errorf("code %d, stderr %q", r.code, r.errOut)
	}
}

// dbPath place la base dans un dossier que chef-board crée en 0700 : celui de t.TempDir() est en
// 0755, que Open refuse.
func dbPath(t *testing.T, name string) string {
	return filepath.Join(t.TempDir(), "state", name)
}

func TestWaitRepliesRemoved(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	// Contexte déjà fini : tant que la commande existe, elle s'arrête aussitôt au lieu d'attendre.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	b.waitCtx = ctx
	b.fails("wait board", "wait", "replies")
	b.fails("wait board", "wait", "replies", "--interval", "100ms")
	if _, err := os.Stat(b.db); !os.IsNotExist(err) {
		t.Errorf("wait replies a créé la base (%v)", err)
	}
}
