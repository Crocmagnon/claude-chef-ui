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
	points      map[board.ID]board.Point
	sessions    map[board.ID]board.SessionLine
	resources   map[board.ID]board.Resource
	notes       map[board.ID]board.Note
	done        map[board.ID]board.DoneItem
	rules       map[board.ID]board.Rule
	projects    map[board.ID]board.Project
	frictions   map[board.ID]board.Friction
	items       map[board.ID]board.Item
	gestures    []board.Gesture
	lastGest    board.GestureID // jamais réutilisé, comme AUTOINCREMENT
	chef        *board.ChefMeta
	handovers   []board.Handover
	blockers    []board.Blocker
	lastBlk     board.BlockerID // jamais réutilisé, comme AUTOINCREMENT
	blockerPuts int             // écritures de PutBlocker, pour vérifier qu'une synchronisation n'écrit que ce qui change
}

func newMem() *memStore {
	return &memStore{d: memData{
		points: map[board.ID]board.Point{}, sessions: map[board.ID]board.SessionLine{},
		resources: map[board.ID]board.Resource{},
		notes:     map[board.ID]board.Note{}, done: map[board.ID]board.DoneItem{},
		rules: map[board.ID]board.Rule{}, projects: map[board.ID]board.Project{},
		frictions: map[board.ID]board.Friction{}, items: map[board.ID]board.Item{},
	}}
}

func (m *memStore) Read(context.Context) (board.Snapshot, error) {
	s := board.Snapshot{
		Points: values(m.d.points), Sessions: values(m.d.sessions),
		Resources: values(m.d.resources), Notes: values(m.d.notes),
		Done: values(m.d.done), Rules: values(m.d.rules), Projects: values(m.d.projects),
		Frictions: values(m.d.frictions), Items: sortedItems(m.d.items, ""),
		Gestures: slices.Clone(m.d.gestures), Blockers: slices.Clone(m.d.blockers),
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
		resources: maps.Clone(m.d.resources),
		notes:     maps.Clone(m.d.notes), done: maps.Clone(m.d.done), rules: maps.Clone(m.d.rules),
		projects: maps.Clone(m.d.projects), frictions: maps.Clone(m.d.frictions), items: maps.Clone(m.d.items), chef: m.d.chef,
		gestures: slices.Clone(m.d.gestures), lastGest: m.d.lastGest, handovers: slices.Clone(m.d.handovers),
		blockers: slices.Clone(m.d.blockers), lastBlk: m.d.lastBlk, blockerPuts: m.d.blockerPuts,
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
func (x *memTx) PointsOf(item board.ID) ([]board.Point, error) {
	var out []board.Point
	for _, p := range x.d.points {
		if p.Item == item {
			out = append(out, p)
		}
	}
	return out, nil
}
func (x *memTx) Session(id board.ID) (board.SessionLine, bool, error) {
	return get(x.d.sessions, id)
}
func (x *memTx) PutSession(v board.SessionLine) error    { x.d.sessions[v.Name] = v; return nil }
func (x *memTx) DeleteSession(id board.ID) (bool, error) { return del(x.d.sessions, id) }
func (x *memTx) Resource(id board.ID) (board.Resource, bool, error) {
	return get(x.d.resources, id)
}
func (x *memTx) PutResource(v board.Resource) error             { x.d.resources[v.ID] = v; return nil }
func (x *memTx) DeleteResource(id board.ID) (bool, error)       { return del(x.d.resources, id) }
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
func (x *memTx) Items() ([]board.Item, error)           { return sortedItems(x.d.items, ""), nil }
func (x *memTx) Sessions() ([]board.SessionLine, error) { return values(x.d.sessions), nil }
func (x *memTx) PutChef(v board.ChefMeta) error         { x.d.chef = &v; return nil }
func (x *memTx) Chef() (board.ChefMeta, error) {
	if x.d.chef == nil {
		return board.ChefMeta{}, nil
	}
	return *x.d.chef, nil
}
func (x *memTx) Empty() (bool, error) {
	return len(x.d.points)+len(x.d.sessions)+len(x.d.resources)+len(x.d.notes)+len(x.d.done)+
		len(x.d.rules)+len(x.d.projects)+len(x.d.frictions)+len(x.d.items)+len(x.d.gestures)+len(x.d.handovers)+len(x.d.blockers) == 0 && x.d.chef == nil, nil
}
func (x *memTx) AddGesture(g board.Gesture) (board.GestureID, error) {
	x.d.lastGest++
	g.ID = x.d.lastGest
	x.d.gestures = append(x.d.gestures, g)
	return g.ID, nil
}
func (x *memTx) Gesture(id board.GestureID) (board.Gesture, bool, error) {
	for _, g := range x.d.gestures {
		if g.ID == id {
			return g, true, nil
		}
	}
	return board.Gesture{}, false, nil
}
func (x *memTx) PutGesture(g board.Gesture) error {
	for i := range x.d.gestures {
		if x.d.gestures[i].ID == g.ID {
			x.d.gestures[i] = g
		}
	}
	return nil
}
func (x *memTx) PendingGestures() ([]board.Gesture, error) {
	var out []board.Gesture
	for _, g := range x.d.gestures {
		if g.Pending() {
			out = append(out, g)
		}
	}
	return out, nil
}
func (x *memTx) AddBlocker(b board.Blocker) (board.BlockerID, error) {
	x.d.lastBlk++
	b.ID = x.d.lastBlk
	x.d.blockers = append(x.d.blockers, b)
	return b.ID, nil
}
func (x *memTx) Blocker(id board.BlockerID) (board.Blocker, bool, error) {
	for _, b := range x.d.blockers {
		if b.ID == id {
			return b, true, nil
		}
	}
	return board.Blocker{}, false, nil
}
func (x *memTx) PutBlocker(b board.Blocker) error {
	x.d.blockerPuts++
	for i := range x.d.blockers {
		if x.d.blockers[i].ID == b.ID {
			x.d.blockers[i] = b
		}
	}
	return nil
}
func (x *memTx) OpenBlockers() ([]board.Blocker, error) {
	var out []board.Blocker
	for _, b := range x.d.blockers {
		if b.Open() {
			out = append(out, b)
		}
	}
	return out, nil
}
func (x *memTx) LastGestureID() (board.GestureID, error) { return x.d.lastGest, nil }
func (x *memTx) AnyUnforwardedReplyUpTo(at time.Time) (bool, error) {
	if at.IsZero() {
		return false, nil
	}
	for _, p := range x.d.points {
		for _, r := range p.Replies {
			if r.ForwardedAt.IsZero() && !r.At.After(at) {
				return true, nil
			}
		}
	}
	return false, nil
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

func TestImportWithoutPause(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	snap := board.Snapshot{Notes: []board.Note{{ID: "n", Title: "T"}}, Chef: board.ChefMeta{Word: "Bonjour", WordAt: t0}}
	if err := s.Import(context.Background(), snap); err != nil {
		t.Fatal(err)
	}
	if got := *m.d.chef; got.Pause != board.PauseNone || !got.PauseAt.IsZero() {
		t.Fatalf("chef = %+v", got)
	}
}

func TestImportPauseWithoutPauseAt(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	snap := board.Snapshot{Notes: []board.Note{{ID: "n", Title: "T"}}, Chef: board.ChefMeta{Pause: board.PauseStart}}
	if err := s.Import(context.Background(), snap); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
	if len(m.d.notes) != 0 || m.d.chef != nil {
		t.Fatalf("écrit malgré le refus : %+v", m.d)
	}
}

func TestImportRefusesNonEmpty(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
		"titre de fait":     {Done: []board.DoneItem{{ID: "d", At: t0}}},
		"fait sans date":    {Done: []board.DoneItem{{ID: "d", Title: "T"}}},
		"titre de consigne": {Rules: []board.Rule{{ID: "r", Title: "a\rb"}}},
		"chefSessionId":     {Chef: board.ChefMeta{ChefSessionID: "PAS-HEXA"}},
		"pause":             {Chef: board.ChefMeta{Pause: "stop"}},
		"titre de projet":   {Projects: []board.Project{{ID: "pr"}}},
		"phase de projet":   {Projects: []board.Project{{ID: "pr", Title: "T", Phase: "a\nb"}}},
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

func TestImportProjectsAndEmpty(t *testing.T) {
	t.Parallel()
	s, m, _ := newService(t)
	ctx := context.Background()
	p := board.Project{ID: "p", Title: "Vue web", Phase: "Phase 2", UpdatedAt: t0}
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
