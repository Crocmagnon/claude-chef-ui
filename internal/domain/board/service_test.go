package board_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

var t0 = time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)

// clock est l'horloge du service : elle n'avance que par tick.
type clock struct{ now time.Time }

func (c *clock) tick() { c.now = c.now.Add(time.Minute) }

func newService(t *testing.T) (*board.Service, *memStore, *clock) {
	t.Helper()
	m, c := newMem(), &clock{now: t0}
	return board.New(m, func() time.Time { return c.now }), m, c
}

func question(id string) board.Point {
	return board.Point{ID: board.ID(id), Kind: "question", Title: "Quel port ?"}
}

func TestOpenPointRefusesExisting(t *testing.T) {
	t.Parallel()
	s, _, _ := newService(t)
	ctx := context.Background()
	if err := s.OpenPoint(ctx, "worker-a", question("worker-a-port")); err != nil {
		t.Fatal(err)
	}
	err := s.OpenPoint(ctx, "worker-a", question("worker-a-port"))
	if !errors.Is(err, board.ErrExists) {
		t.Fatalf("got %v, want ErrExists", err)
	}
}

func TestOpenPointDefaultWhere(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	p := question("worker-a-port")
	p.SessionID = "1a2b3c4d"
	if err := s.OpenPoint(ctx, "worker-a", p); err != nil {
		t.Fatal(err)
	}
	got := m.d.points["worker-a-port"]
	if got.Where != "claude attach 1a2b3c4d" {
		t.Errorf("Where = %q", got.Where)
	}
	if got.Author != "worker-a" || got.Session != "worker-a" || !got.Open ||
		!got.CreatedAt.Equal(t0) || !got.UpdatedAt.Equal(t0) {
		t.Errorf("point = %+v", got)
	}

	if err := s.OpenPoint(ctx, "worker-a", question("worker-a-other")); err != nil {
		t.Fatal(err)
	}
	if w := m.d.points["worker-a-other"].Where; w != "" {
		t.Errorf("sans SessionID, Where = %q, want vide", w)
	}
}

func TestOpenPointValidatesPriorityAndSessionID(t *testing.T) {
	t.Parallel()
	s, _, _ := newService(t)
	ctx := context.Background()
	for _, p := range []board.Point{
		{ID: "p-prio", Kind: "question", Title: "Q", Priority: 4},
		{ID: "p-prio-neg", Kind: "question", Title: "Q", Priority: -1},
		{ID: "p-sid", Kind: "question", Title: "Q", SessionID: "PAS-HEXA"},
	} {
		if err := s.OpenPoint(ctx, "worker-a", p); err == nil {
			t.Errorf("%s : accepté, want refus", p.ID)
		}
	}
	for i, prio := range []board.Priority{0, 3} {
		p := board.Point{ID: board.ID(fmt.Sprintf("p-ok-%d", i)), Kind: "question", Title: "Q", Priority: prio}
		if err := s.OpenPoint(ctx, "worker-a", p); err != nil {
			t.Errorf("priorité %d : %v", prio, err)
		}
	}
}

func TestOpenPointForOtherSessionOnlyChef(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	p := question("worker-b-port")
	p.Session = "worker-b"
	if err := s.OpenPoint(ctx, "worker-a", p); !errors.Is(err, board.ErrNotAuthor) {
		t.Fatalf("worker-a pour worker-b : got %v, want ErrNotAuthor", err)
	}
	if err := s.OpenPoint(ctx, "chef", p); err != nil {
		t.Fatal(err)
	}
	if got := m.d.points["worker-b-port"]; got.Author != "chef" || got.Session != "worker-b" {
		t.Errorf("point = %+v", got)
	}
}

func TestClosePointOnlyAuthorOrChef(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	ctx := context.Background()
	for _, id := range []string{"p1", "p2"} {
		if err := s.OpenPoint(ctx, "worker-a", question(id)); err != nil {
			t.Fatal(err)
		}
	}
	c.tick()
	if err := s.ClosePoint(ctx, "p1", "worker-b", "fait"); !errors.Is(err, board.ErrNotAuthor) {
		t.Fatalf("tiers : got %v, want ErrNotAuthor", err)
	}
	if err := s.ClosePoint(ctx, "p1", "chef", "repris par le chef"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClosePoint(ctx, "p2", "worker-a", "fait"); err != nil {
		t.Fatal(err)
	}
	got := m.d.points["p1"]
	if got.Open || got.Outcome != "repris par le chef" || !got.ClosedAt.Equal(c.now) ||
		!got.UpdatedAt.Equal(c.now) {
		t.Errorf("point = %+v", got)
	}
	if err := s.ClosePoint(ctx, "absent", "chef", ""); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("absent : got %v, want ErrNotFound", err)
	}
}

func TestClosePointTwiceRefused(t *testing.T) {
	t.Parallel()
	s, _, _ := newService(t)
	ctx := context.Background()
	if err := s.OpenPoint(ctx, "worker-a", question("p1")); err != nil {
		t.Fatal(err)
	}
	if err := s.ClosePoint(ctx, "p1", "worker-a", "fait"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClosePoint(ctx, "p1", "worker-a", "encore"); !errors.Is(err, board.ErrClosed) {
		t.Fatalf("got %v, want ErrClosed", err)
	}
}

func TestEditPointRefusesClosed(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	if err := s.OpenPoint(ctx, "worker-a", question("p1")); err != nil {
		t.Fatal(err)
	}
	title, where := board.Title("Quel port, finalement ?"), "ici"
	if err := s.EditPoint(ctx, "p1", "worker-b", board.PointEdit{Title: &title}); !errors.Is(err, board.ErrNotAuthor) {
		t.Fatalf("tiers : got %v, want ErrNotAuthor", err)
	}
	if err := s.EditPoint(ctx, "p1", "worker-a", board.PointEdit{Title: &title, Where: &where}); err != nil {
		t.Fatal(err)
	}
	if got := m.d.points["p1"]; got.Title != title || got.Where != where || got.Context != "" {
		t.Errorf("point = %+v", got)
	}
	if err := s.ClosePoint(ctx, "p1", "worker-a", "fait"); err != nil {
		t.Fatal(err)
	}
	if err := s.EditPoint(ctx, "p1", "chef", board.PointEdit{Title: &title}); !errors.Is(err, board.ErrClosed) {
		t.Fatalf("got %v, want ErrClosed", err)
	}
}

func TestSetSessionUpdatedAtOnlyOnStateChange(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	ctx := context.Background()
	run, label := board.SessionState("run"), "Phase 1"
	if err := s.SetSession(ctx, "worker-a", board.SessionPatch{State: &run, Label: &label}); err != nil {
		t.Fatal(err)
	}
	c.tick()
	now := "écrit les tests"
	if err := s.SetSession(ctx, "worker-a", board.SessionPatch{Now: &now}); err != nil {
		t.Fatal(err)
	}
	got := m.d.sessions["worker-a"]
	if !got.UpdatedAt.Equal(t0) || got.Now != now || got.Label != label || got.State != run {
		t.Fatalf("Now seul : %+v", got)
	}
	c.tick()
	if err := s.SetSession(ctx, "worker-a", board.SessionPatch{State: &run}); err != nil {
		t.Fatal(err)
	}
	if got := m.d.sessions["worker-a"]; !got.UpdatedAt.Equal(t0) {
		t.Fatalf("même état : UpdatedAt = %v", got.UpdatedAt)
	}
	you := board.SessionState("you")
	if err := s.SetSession(ctx, "worker-a", board.SessionPatch{State: &you}); err != nil {
		t.Fatal(err)
	}
	if got := m.d.sessions["worker-a"]; !got.UpdatedAt.Equal(c.now) || got.State != you {
		t.Fatalf("état changé : %+v", got)
	}
}

func TestSetChefWordSetsWordAt(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	ctx := context.Background()
	word := "Bonne nuit"
	if err := s.SetChef(ctx, board.ChefPatch{Word: &word}); err != nil {
		t.Fatal(err)
	}
	if got := *m.d.chef; got.Word != word || !got.WordAt.Equal(t0) || !got.CheckedAt.IsZero() {
		t.Fatalf("chef = %+v", got)
	}
	c.tick()
	if err := s.SetChef(ctx, board.ChefPatch{Checked: true}); err != nil {
		t.Fatal(err)
	}
	if got := *m.d.chef; got.Word != word || !got.WordAt.Equal(t0) || !got.CheckedAt.Equal(c.now) {
		t.Fatalf("chef = %+v", got)
	}
}

func TestSetChefEmptyWordClears(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	word, empty := "Bonne nuit", ""
	if err := s.SetChef(ctx, board.ChefPatch{Word: &word}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChef(ctx, board.ChefPatch{Word: &empty}); err != nil {
		t.Fatal(err)
	}
	if got := *m.d.chef; got.Word != "" || !got.WordAt.IsZero() {
		t.Fatalf("chef = %+v", got)
	}
}

func TestSetPauseStampsPauseAt(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	ctx := context.Background()
	start, full, none := board.PauseStart, board.PauseFull, board.PauseNone
	if err := s.SetChef(ctx, board.ChefPatch{Pause: &start}); err != nil {
		t.Fatal(err)
	}
	if got := *m.d.chef; got.Pause != board.PauseStart || !got.PauseAt.Equal(t0) {
		t.Fatalf("chef = %+v", got)
	}
	c.tick()
	if err := s.SetChef(ctx, board.ChefPatch{Pause: &full}); err != nil {
		t.Fatal(err)
	}
	if got := *m.d.chef; got.Pause != board.PauseFull || !got.PauseAt.Equal(c.now) {
		t.Fatalf("chef = %+v", got)
	}
	if err := s.SetChef(ctx, board.ChefPatch{Pause: &none}); err != nil {
		t.Fatal(err)
	}
	if got := *m.d.chef; got.Pause != board.PauseNone || !got.PauseAt.IsZero() {
		t.Fatalf("chef = %+v", got)
	}
}

func TestSetPauseSameLevelKeepsPauseAt(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	ctx := context.Background()
	start := board.PauseStart
	if err := s.SetChef(ctx, board.ChefPatch{Pause: &start}); err != nil {
		t.Fatal(err)
	}
	c.tick()
	if err := s.SetChef(ctx, board.ChefPatch{Pause: &start}); err != nil {
		t.Fatal(err)
	}
	if got := *m.d.chef; !got.PauseAt.Equal(t0) {
		t.Fatalf("PauseAt = %v, want %v", got.PauseAt, t0)
	}
}

func TestSetPauseRejectsUnknown(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	start, stop := board.PauseStart, board.PauseLevel("stop")
	if err := s.SetPause(ctx, board.Gabriel, start); err != nil {
		t.Fatal(err)
	}
	before := *m.d.chef
	if err := s.SetChef(ctx, board.ChefPatch{Pause: &stop}); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
	if *m.d.chef != before {
		t.Fatalf("ligne changée : %+v, avant %+v", *m.d.chef, before)
	}
}

func TestSetPauseOnEmptyBase(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	if err := s.SetPause(context.Background(), board.Gabriel, board.PauseStart); err != nil {
		t.Fatal(err)
	}
	if m.d.chef == nil || m.d.chef.Pause != board.PauseStart {
		t.Fatalf("chef = %+v", m.d.chef)
	}
}

func TestSetSessionAndChefValidateSessionID(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	bad := sessions.ShortID("PAS-HEXA")
	if err := s.SetSession(ctx, "worker-a", board.SessionPatch{SessionID: &bad}); err == nil {
		t.Error("SetSession : identifiant court invalide accepté")
	}
	if err := s.SetChef(ctx, board.ChefPatch{SessionID: &bad}); err == nil {
		t.Error("SetChef : identifiant court invalide accepté")
	}
	if len(m.d.sessions) != 0 || m.d.chef != nil {
		t.Errorf("écrit malgré le refus : %+v", m.d)
	}
}

func TestSetProjectCreatesThenMerges(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	ctx := context.Background()
	phase := board.Line("Phase 2")
	if err := s.SetProject(ctx, "vue-web", board.ProjectPatch{Phase: &phase}); err == nil ||
		!strings.Contains(err.Error(), "titre requis") {
		t.Fatalf("création sans titre : %v", err)
	}
	title, repo := board.Title("Vue web"), "claude-chef-ui"
	if err := s.SetProject(ctx, "vue-web", board.ProjectPatch{Title: &title, Repo: &repo, Phase: &phase}); err != nil {
		t.Fatal(err)
	}
	c.tick()
	phase = "Phase 3"
	if err := s.SetProject(ctx, "vue-web", board.ProjectPatch{Phase: &phase}); err != nil {
		t.Fatal(err)
	}
	want := board.Project{ID: "vue-web", Title: title, Repo: repo, Phase: phase, UpdatedAt: c.now}
	if got := m.d.projects["vue-web"]; !reflect.DeepEqual(got, want) {
		t.Errorf("projet = %+v\nwant %+v", got, want)
	}
	if err := s.RemoveProject(ctx, "vue-web"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveProject(ctx, "vue-web"); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("seconde suppression : got %v, want ErrNotFound", err)
	}
}

func TestAddProject(t *testing.T) {
	t.Parallel()
	s, m, c := newService(t)
	ctx := context.Background()
	if err := s.AddProject(ctx, board.Gabriel, board.Project{ID: "liseuses", Title: "Liseuses", Repo: "Crocmagnon/reader-hub"}); err != nil {
		t.Fatal(err)
	}
	want := board.Project{ID: "liseuses", Title: "Liseuses", Repo: "Crocmagnon/reader-hub", UpdatedAt: c.now}
	if got := m.d.projects["liseuses"]; !reflect.DeepEqual(got, want) {
		t.Errorf("projet = %+v\nwant %+v", got, want)
	}
	if err := s.AddProject(ctx, board.Gabriel, board.Project{ID: "sans-depot", Title: "Sans dépôt"}); err != nil {
		t.Errorf("dépôt facultatif : %v", err)
	}
	cases := map[string]struct {
		p    board.Project
		want error
	}{
		"id existant":    {board.Project{ID: "liseuses", Title: "Autre"}, board.ErrExists},
		"sans titre":     {board.Project{ID: "x1"}, board.ErrInvalid},
		"id vide":        {board.Project{Title: "T"}, board.ErrInvalid},
		"id avec /":      {board.Project{ID: "a/b", Title: "T"}, board.ErrInvalid},
		"dépôt 2 lignes": {board.Project{ID: "x2", Title: "T", Repo: "a\nb"}, board.ErrInvalid},
		"phase 2 lignes": {board.Project{ID: "x3", Title: "T", Phase: "a\nb"}, board.ErrInvalid},
	}
	for name, tc := range cases {
		if err := s.AddProject(ctx, board.Gabriel, tc.p); !errors.Is(err, tc.want) {
			t.Errorf("%s : %v, want %v", name, err, tc.want)
		}
	}
	if got := m.d.projects["liseuses"].Title; got != "Liseuses" {
		t.Errorf("projet existant écrasé : titre %q", got)
	}
}

func TestSetProjectRefusesMultilineLines(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	title, bad := board.Title("T"), board.Line("a\rb")
	if err := s.SetProject(ctx, "p", board.ProjectPatch{Title: &title, Phase: &bad}); err == nil {
		t.Error("phase sur deux lignes : acceptée")
	}
	if len(m.d.projects) != 0 {
		t.Errorf("écrit malgré le refus : %+v", m.d.projects)
	}
}

// Session, Holder et Queue nomment des sessions : le service les refuse comme un identifiant
// invalide.
func TestSessionNamesAreValidatedAsIDs(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	p := question("p-session")
	p.Session = "worker/b"
	if err := s.OpenPoint(ctx, "chef", p); !errors.Is(err, board.ErrInvalid) {
		t.Errorf("point pour la session %q : got %v, want ErrInvalid", p.Session, err)
	}
	for name, patch := range map[string]board.ResourcePatch{
		"holder": {Holder: new(board.ID("worker/a"))},
		"queue":  {Queue: new([]board.ID{"worker-a", ""})},
	} {
		if err := s.SetResource(ctx, "stack", patch); !errors.Is(err, board.ErrInvalid) {
			t.Errorf("%s : got %v, want ErrInvalid", name, err)
		}
	}
	if _, found := m.d.resources["stack"]; found {
		t.Error("ressource écrite malgré le refus")
	}
	ok := board.ResourcePatch{Holder: new(board.ID("worker-a")), Queue: new([]board.ID{"worker-b"})}
	if err := s.SetResource(ctx, "stack", ok); err != nil {
		t.Fatal(err)
	}
	if err := s.SetResource(ctx, "stack", board.ResourcePatch{Holder: new(board.ID("")), Queue: new([]board.ID{})}); err != nil {
		t.Errorf("libérer la ressource : %v", err)
	}
}
