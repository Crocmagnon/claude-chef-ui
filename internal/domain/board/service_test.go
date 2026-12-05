package board_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
	"github.com/Crocmagnon/claude-chef-ui/internal/domain/sessions"
)

var t0 = time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)

// memStore est un Store en mémoire : Update travaille sur une copie, gardée seulement si fn
// réussit, comme une transaction.
type memStore struct{ d memData }

type memData struct {
	points    map[board.ID]board.Point
	sessions  map[board.ID]board.SessionLine
	resources map[board.ID]board.Resource
	later     map[board.ID]board.LaterItem
	notes     map[board.ID]board.Note
	done      map[board.ID]board.DoneItem
	rules     map[board.ID]board.Rule
	projects  map[board.ID]board.Project
	frictions map[board.ID]board.Friction
	items     map[board.ID]board.Item
	chef      *board.ChefMeta
}

func newMem() *memStore {
	return &memStore{d: memData{
		points: map[board.ID]board.Point{}, sessions: map[board.ID]board.SessionLine{},
		resources: map[board.ID]board.Resource{}, later: map[board.ID]board.LaterItem{},
		notes: map[board.ID]board.Note{}, done: map[board.ID]board.DoneItem{},
		rules: map[board.ID]board.Rule{}, projects: map[board.ID]board.Project{},
		frictions: map[board.ID]board.Friction{}, items: map[board.ID]board.Item{},
	}}
}

func (m *memStore) Read(context.Context) (board.Snapshot, error) {
	s := board.Snapshot{
		Points: values(m.d.points), Sessions: values(m.d.sessions),
		Resources: values(m.d.resources), Later: values(m.d.later), Notes: values(m.d.notes),
		Done: values(m.d.done), Rules: values(m.d.rules), Projects: values(m.d.projects),
		Frictions: values(m.d.frictions), Items: sortedItems(m.d.items, ""),
	}
	if m.d.chef != nil {
		s.Chef = *m.d.chef
	}
	return s, nil
}

func values[V any](m map[board.ID]V) []V {
	var out []V
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

// sortedItems rend les cartes du projet (tous, si project est vide) dans l'ordre de la base :
// projet, rang, création, identifiant.
func sortedItems(m map[board.ID]board.Item, project board.ID) []board.Item {
	var out []board.Item
	for _, it := range m {
		if project == "" || it.Project == project {
			out = append(out, it)
		}
	}
	slices.SortFunc(out, func(a, b board.Item) int {
		return cmp.Or(strings.Compare(string(a.Project), string(b.Project)), a.Rank-b.Rank,
			a.CreatedAt.Compare(b.CreatedAt), strings.Compare(string(a.ID), string(b.ID)))
	})
	return out
}

func (m *memStore) Update(_ context.Context, fn func(board.Tx) error) error {
	c := memData{
		points: maps.Clone(m.d.points), sessions: maps.Clone(m.d.sessions),
		resources: maps.Clone(m.d.resources), later: maps.Clone(m.d.later),
		notes: maps.Clone(m.d.notes), done: maps.Clone(m.d.done), rules: maps.Clone(m.d.rules),
		projects: maps.Clone(m.d.projects), frictions: maps.Clone(m.d.frictions), items: maps.Clone(m.d.items), chef: m.d.chef,
	}
	if err := fn(&memTx{&c}); err != nil {
		return err
	}
	m.d = c
	return nil
}

type memTx struct{ d *memData }

func get[V any](m map[board.ID]V, id board.ID) (V, bool, error) {
	v, ok := m[id]
	return v, ok, nil
}

func del[V any](m map[board.ID]V, id board.ID) (bool, error) {
	_, ok := m[id]
	delete(m, id)
	return ok, nil
}

func (x *memTx) Point(id board.ID) (board.Point, bool, error) { return get(x.d.points, id) }
func (x *memTx) PutPoint(v board.Point) error                 { x.d.points[v.ID] = v; return nil }
func (x *memTx) Session(id board.ID) (board.SessionLine, bool, error) {
	return get(x.d.sessions, id)
}
func (x *memTx) PutSession(v board.SessionLine) error    { x.d.sessions[v.Name] = v; return nil }
func (x *memTx) DeleteSession(id board.ID) (bool, error) { return del(x.d.sessions, id) }
func (x *memTx) Resource(id board.ID) (board.Resource, bool, error) {
	return get(x.d.resources, id)
}
func (x *memTx) PutResource(v board.Resource) error       { x.d.resources[v.ID] = v; return nil }
func (x *memTx) DeleteResource(id board.ID) (bool, error) { return del(x.d.resources, id) }
func (x *memTx) Later(id board.ID) (board.LaterItem, bool, error) {
	return get(x.d.later, id)
}
func (x *memTx) PutLater(v board.LaterItem) error               { x.d.later[v.ID] = v; return nil }
func (x *memTx) DeleteLater(id board.ID) (bool, error)          { return del(x.d.later, id) }
func (x *memTx) Note(id board.ID) (board.Note, bool, error)     { return get(x.d.notes, id) }
func (x *memTx) PutNote(v board.Note) error                     { x.d.notes[v.ID] = v; return nil }
func (x *memTx) DeleteNote(id board.ID) (bool, error)           { return del(x.d.notes, id) }
func (x *memTx) Done(id board.ID) (board.DoneItem, bool, error) { return get(x.d.done, id) }
func (x *memTx) PutDone(v board.DoneItem) error                 { x.d.done[v.ID] = v; return nil }
func (x *memTx) Rule(id board.ID) (board.Rule, bool, error)     { return get(x.d.rules, id) }
func (x *memTx) PutRule(v board.Rule) error                     { x.d.rules[v.ID] = v; return nil }
func (x *memTx) DeleteRule(id board.ID) (bool, error)           { return del(x.d.rules, id) }
func (x *memTx) Project(id board.ID) (board.Project, bool, error) {
	return get(x.d.projects, id)
}
func (x *memTx) PutProject(v board.Project) error        { x.d.projects[v.ID] = v; return nil }
func (x *memTx) DeleteProject(id board.ID) (bool, error) { return del(x.d.projects, id) }
func (x *memTx) Friction(id board.ID) (board.Friction, bool, error) {
	return get(x.d.frictions, id)
}
func (x *memTx) PutFriction(v board.Friction) error         { x.d.frictions[v.ID] = v; return nil }
func (x *memTx) DeleteFriction(id board.ID) (bool, error)   { return del(x.d.frictions, id) }
func (x *memTx) AnyFriction() (bool, error)                 { return len(x.d.frictions) > 0, nil }
func (x *memTx) Item(id board.ID) (board.Item, bool, error) { return get(x.d.items, id) }
func (x *memTx) PutItem(v board.Item) error                 { x.d.items[v.ID] = v; return nil }
func (x *memTx) DeleteItem(id board.ID) (bool, error)       { return del(x.d.items, id) }
func (x *memTx) ItemsOf(project board.ID) ([]board.Item, error) {
	return sortedItems(x.d.items, project), nil
}
func (x *memTx) PutChef(v board.ChefMeta) error { x.d.chef = &v; return nil }
func (x *memTx) Chef() (board.ChefMeta, error) {
	if x.d.chef == nil {
		return board.ChefMeta{}, nil
	}
	return *x.d.chef, nil
}
func (x *memTx) Empty() (bool, error) {
	return len(x.d.points)+len(x.d.sessions)+len(x.d.resources)+len(x.d.later)+
		len(x.d.notes)+len(x.d.done)+len(x.d.rules)+len(x.d.projects)+len(x.d.frictions)+len(x.d.items) == 0 && x.d.chef == nil, nil
}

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

func TestImportRefusesNonEmpty(t *testing.T) {
	s, m, _ := newService(t)
	ctx := context.Background()
	snap := board.Snapshot{
		Points: []board.Point{{ID: "p1", Kind: "question", Title: "Q", Open: true, CreatedAt: t0}},
		Notes:  []board.Note{{ID: "n1", Title: "Note"}},
	}
	if err := s.Import(ctx, snap); err != nil {
		t.Fatal(err)
	}
	if len(m.d.points) != 1 || len(m.d.notes) != 1 {
		t.Fatalf("import incomplet : %+v", m.d)
	}
	err := s.Import(ctx, board.Snapshot{Notes: []board.Note{{ID: "n2", Title: "Autre"}}})
	if !errors.Is(err, board.ErrNotEmpty) {
		t.Fatalf("got %v, want ErrNotEmpty", err)
	}
	if _, ok := m.d.notes["n2"]; ok {
		t.Error("n2 écrite malgré le refus")
	}
}

func TestImportValidatesEntries(t *testing.T) {
	s, m, _ := newService(t)
	ctx := context.Background()
	for name, snap := range map[string]board.Snapshot{
		"id avec /":         {Notes: []board.Note{{ID: "a/b", Title: "T"}}},
		"titre multiligne":  {Points: []board.Point{{ID: "p", Kind: "question", Title: "a\nb"}}},
		"kind de point":     {Points: []board.Point{{ID: "p", Kind: "demande", Title: "T"}}},
		"priorité":          {Points: []board.Point{{ID: "p", Kind: "pr", Title: "T", Priority: 4}}},
		"state":             {Sessions: []board.SessionLine{{Name: "w", State: "busy"}}},
		"sessionId":         {Sessions: []board.SessionLine{{Name: "w", SessionID: "PAS-HEXA"}}},
		"id de ressource":   {Resources: []board.Resource{{ID: ""}}},
		"kind de plus tard": {Later: []board.LaterItem{{ID: "l", Kind: "envie", Title: "T"}}},
		"due":               {Later: []board.LaterItem{{ID: "l", Kind: "idea", Title: "T", Due: "12/04"}}},
		"titre de fait":     {Done: []board.DoneItem{{ID: "d", At: t0}}},
		"fait sans date":    {Done: []board.DoneItem{{ID: "d", Title: "T"}}},
		"titre de consigne": {Rules: []board.Rule{{ID: "r", Title: "a\rb"}}},
		"chefSessionId":     {Chef: board.ChefMeta{ChefSessionID: "PAS-HEXA"}},
		"titre de projet":   {Projects: []board.Project{{ID: "pr"}}},
		"phase de projet":   {Projects: []board.Project{{ID: "pr", Title: "T", Phase: "a\nb"}}},
		"étape sans titre":  {Projects: []board.Project{{ID: "pr", Title: "T", Steps: []board.ProjectStep{{ID: "e1"}}}}},
		"étape en double": {Projects: []board.Project{{ID: "pr", Title: "T", Steps: []board.ProjectStep{
			{ID: "e1", Title: "A", Rank: 1}, {ID: "e1", Title: "B", Rank: 2}}}}},
		"id d'étape": {Projects: []board.Project{{ID: "pr", Title: "T", Steps: []board.ProjectStep{{ID: "a/b", Title: "A"}}}}},
	} {
		snap.Notes = append(snap.Notes, board.Note{ID: "valide", Title: "Valide"})
		if err := s.Import(ctx, snap); err == nil {
			t.Errorf("%s : import accepté", name)
		}
		if len(m.d.notes) != 0 {
			t.Fatalf("%s : écrit malgré le refus", name)
		}
	}
}

func TestSetSessionAndChefValidateSessionID(t *testing.T) {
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
	if err := s.AddProjectStep(ctx, "vue-web", board.ProjectStep{ID: "e1", Title: "La page"}); err != nil {
		t.Fatal(err)
	}
	c.tick()
	next := board.Line("2.10b")
	if err := s.SetProject(ctx, "vue-web", board.ProjectPatch{Next: &next}); err != nil {
		t.Fatal(err)
	}
	want := board.Project{ID: "vue-web", Title: title, Repo: repo, Phase: phase, Next: next, UpdatedAt: c.now,
		Steps: []board.ProjectStep{{ID: "e1", Title: "La page", Rank: 1}}}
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

func newProject(t *testing.T) (*board.Service, *memStore, *clock) {
	t.Helper()
	s, m, c := newService(t)
	title := board.Title("Vue web")
	if err := s.SetProject(context.Background(), "p", board.ProjectPatch{Title: &title}); err != nil {
		t.Fatal(err)
	}
	return s, m, c
}

func TestProjectStepsLifecycle(t *testing.T) {
	s, m, c := newProject(t)
	ctx := context.Background()
	for _, st := range []board.ProjectStep{
		{ID: "e1", Title: "La page", Done: true},
		{ID: "e2", Title: "La base"},
		{ID: "e3", Title: "Le favicon"},
	} {
		c.tick()
		if err := s.AddProjectStep(ctx, "p", st); err != nil {
			t.Fatal(err)
		}
	}
	if got := m.d.projects["p"]; !got.UpdatedAt.Equal(c.now) {
		t.Errorf("updatedAt après ajout : %v, want %v", got.UpdatedAt, c.now)
	}
	c.tick()
	if err := s.RemoveProjectStep(ctx, "p", "e2"); err != nil {
		t.Fatal(err)
	}
	c.tick()
	if err := s.SetProjectStepDone(ctx, "p", "e3", true); err != nil {
		t.Fatal(err)
	}
	c.tick()
	if err := s.SetProjectStepDone(ctx, "p", "e1", false); err != nil {
		t.Fatal(err)
	}
	c.tick()
	// Ajout après un retrait : rang max + 1, le trou du retrait reste.
	if err := s.AddProjectStep(ctx, "p", board.ProjectStep{ID: "e4", Title: "Le bureau"}); err != nil {
		t.Fatal(err)
	}
	got := m.d.projects["p"]
	want := []board.ProjectStep{
		{ID: "e1", Title: "La page", Rank: 1},
		{ID: "e3", Title: "Le favicon", Done: true, Rank: 3},
		{ID: "e4", Title: "Le bureau", Rank: 4},
	}
	if !reflect.DeepEqual(got.Steps, want) {
		t.Errorf("étapes = %+v\nwant %+v", got.Steps, want)
	}
	if !got.UpdatedAt.Equal(c.now) {
		t.Errorf("updatedAt : %v, want %v", got.UpdatedAt, c.now)
	}
	if done, total := (board.Snapshot{}).Progress(got); done != 1 || total != 3 {
		t.Errorf("avancement : %d/%d, want 1/3", done, total)
	}
}

func TestSetProjectStepTitleKeepsRankAndDone(t *testing.T) {
	s, m, c := newProject(t)
	ctx := context.Background()
	for _, st := range []board.ProjectStep{
		{ID: "e1", Title: "La page", Done: true},
		{ID: "e2", Title: "La base"},
		{ID: "e3", Title: "Le favicon"},
	} {
		if err := s.AddProjectStep(ctx, "p", st); err != nil {
			t.Fatal(err)
		}
	}
	c.tick()
	if err := s.SetProjectStepTitle(ctx, "p", "e1", "La page de lecture"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProjectStepTitle(ctx, "p", "e2", "La base locale"); err != nil {
		t.Fatal(err)
	}
	got := m.d.projects["p"]
	want := []board.ProjectStep{
		{ID: "e1", Title: "La page de lecture", Done: true, Rank: 1},
		{ID: "e2", Title: "La base locale", Rank: 2},
		{ID: "e3", Title: "Le favicon", Rank: 3},
	}
	if !reflect.DeepEqual(got.Steps, want) {
		t.Errorf("étapes = %+v\nwant %+v", got.Steps, want)
	}
	if !got.UpdatedAt.Equal(c.now) {
		t.Errorf("updatedAt : %v, want %v", got.UpdatedAt, c.now)
	}
}

func TestProjectStepsUpdateProjectDateOnEveryChange(t *testing.T) {
	s, m, c := newProject(t)
	ctx := context.Background()
	if err := s.AddProjectStep(ctx, "p", board.ProjectStep{ID: "e1", Title: "A"}); err != nil {
		t.Fatal(err)
	}
	for _, op := range []struct {
		name string
		do   func() error
	}{
		{"cocher", func() error { return s.SetProjectStepDone(ctx, "p", "e1", true) }},
		{"décocher", func() error { return s.SetProjectStepDone(ctx, "p", "e1", false) }},
		{"renommer", func() error { return s.SetProjectStepTitle(ctx, "p", "e1", "B") }},
		{"retirer", func() error { return s.RemoveProjectStep(ctx, "p", "e1") }},
	} {
		c.tick()
		if err := op.do(); err != nil {
			t.Fatalf("%s : %v", op.name, err)
		}
		if got := m.d.projects["p"].UpdatedAt; !got.Equal(c.now) {
			t.Errorf("%s : updatedAt %v, want %v", op.name, got, c.now)
		}
	}
}

func TestProjectStepsRefusals(t *testing.T) {
	s, m, _ := newProject(t)
	ctx := context.Background()
	if err := s.AddProjectStep(ctx, "p", board.ProjectStep{ID: "e1", Title: "A"}); err != nil {
		t.Fatal(err)
	}
	before := m.d.projects["p"]
	for _, tc := range []struct {
		name string
		err  error
		do   func() error
	}{
		{"id déjà pris", board.ErrExists, func() error {
			return s.AddProjectStep(ctx, "p", board.ProjectStep{ID: "e1", Title: "B"})
		}},
		{"ajout, projet inconnu", board.ErrNotFound, func() error {
			return s.AddProjectStep(ctx, "inconnu", board.ProjectStep{ID: "e1", Title: "B"})
		}},
		{"cocher, projet inconnu", board.ErrNotFound, func() error { return s.SetProjectStepDone(ctx, "inconnu", "e1", true) }},
		{"cocher, étape inconnue", board.ErrNotFound, func() error { return s.SetProjectStepDone(ctx, "p", "e9", true) }},
		{"renommer, projet inconnu", board.ErrNotFound, func() error { return s.SetProjectStepTitle(ctx, "inconnu", "e1", "B") }},
		{"renommer, étape inconnue", board.ErrNotFound, func() error { return s.SetProjectStepTitle(ctx, "p", "e9", "B") }},
		{"renommer, titre vide", nil, func() error { return s.SetProjectStepTitle(ctx, "p", "e1", "") }},
		{"renommer, titre sur deux lignes", nil, func() error { return s.SetProjectStepTitle(ctx, "p", "e1", "a\nb") }},
		{"retirer, projet inconnu", board.ErrNotFound, func() error { return s.RemoveProjectStep(ctx, "inconnu", "e1") }},
		{"retirer, étape inconnue", board.ErrNotFound, func() error { return s.RemoveProjectStep(ctx, "p", "e9") }},
		{"titre vide", nil, func() error { return s.AddProjectStep(ctx, "p", board.ProjectStep{ID: "e2"}) }},
		{"titre sur deux lignes", nil, func() error {
			return s.AddProjectStep(ctx, "p", board.ProjectStep{ID: "e2", Title: "a\nb"})
		}},
		{"id invalide", nil, func() error { return s.AddProjectStep(ctx, "p", board.ProjectStep{ID: "a/b", Title: "B"}) }},
	} {
		err := tc.do()
		if err == nil || (tc.err != nil && !errors.Is(err, tc.err)) {
			t.Errorf("%s : got %v, want %v", tc.name, err, tc.err)
		}
	}
	if got := m.d.projects["p"]; !reflect.DeepEqual(got, before) {
		t.Errorf("écrit malgré le refus : %+v", got)
	}
}

func TestRemoveProjectTakesItsSteps(t *testing.T) {
	s, m, _ := newProject(t)
	ctx := context.Background()
	if err := s.AddProjectStep(ctx, "p", board.ProjectStep{ID: "e1", Title: "A"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveProject(ctx, "p"); err != nil {
		t.Fatal(err)
	}
	title := board.Title("Recréé")
	if err := s.SetProject(ctx, "p", board.ProjectPatch{Title: &title}); err != nil {
		t.Fatal(err)
	}
	if got := m.d.projects["p"].Steps; len(got) != 0 {
		t.Errorf("étapes revenues avec le projet recréé : %+v", got)
	}
}

func TestSetProjectRefusesMultilineLines(t *testing.T) {
	s, m, _ := newService(t)
	ctx := context.Background()
	title, bad := board.Title("T"), board.Line("a\rb")
	for name, p := range map[string]board.ProjectPatch{
		"phase": {Title: &title, Phase: &bad},
		"next":  {Title: &title, Next: &bad},
	} {
		if err := s.SetProject(ctx, "p", p); err == nil {
			t.Errorf("%s sur deux lignes : accepté", name)
		}
	}
	if len(m.d.projects) != 0 {
		t.Errorf("écrit malgré le refus : %+v", m.d.projects)
	}
}

func TestImportProjectsAndEmpty(t *testing.T) {
	s, m, _ := newService(t)
	ctx := context.Background()
	p := board.Project{ID: "p", Title: "Vue web", UpdatedAt: t0, Steps: []board.ProjectStep{
		{ID: "e1", Title: "A", Done: true, Rank: 1}, {ID: "e2", Title: "B", Rank: 2}}}
	if err := s.Import(ctx, board.Snapshot{Projects: []board.Project{p}}); err != nil {
		t.Fatal(err)
	}
	if got := m.d.projects["p"]; !reflect.DeepEqual(got, p) {
		t.Fatalf("projet importé : %+v", got)
	}
	err := s.Import(ctx, board.Snapshot{Notes: []board.Note{{ID: "n", Title: "T"}}})
	if !errors.Is(err, board.ErrNotEmpty) {
		t.Fatalf("base avec un seul projet : got %v, want ErrNotEmpty", err)
	}
}
