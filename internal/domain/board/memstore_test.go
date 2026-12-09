package board_test

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// memStore est un Store en mémoire : Update travaille sur une copie, gardée seulement si fn
// réussit, comme une transaction. Purge ne supprime rien : elle note sa borne et rend
// purgeCounts ou purgeErr (ce qui est purgé est testé sur SQLite).
type memStore struct {
	d            memData
	purgedBefore []time.Time
	purgeCounts  board.PurgeCounts
	purgeErr     error
}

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

func (m *memStore) Purge(_ context.Context, before time.Time) (board.PurgeCounts, error) {
	m.purgedBefore = append(m.purgedBefore, before)
	return m.purgeCounts, m.purgeErr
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

func (x *memTx) AddHandover(h board.Handover) (board.HandoverID, error) {
	h.ID = board.HandoverID(len(x.d.handovers) + 1)
	x.d.handovers = append(x.d.handovers, h)
	return h.ID, nil
}

func (x *memTx) Handover(id board.HandoverID) (board.Handover, bool, error) {
	for _, h := range x.d.handovers {
		if h.ID == id {
			return h, true, nil
		}
	}
	return board.Handover{}, false, nil
}

func (x *memTx) PutHandover(h board.Handover) error {
	for i := range x.d.handovers {
		if x.d.handovers[i].ID == h.ID {
			x.d.handovers[i] = h
		}
	}
	return nil
}

func (x *memTx) OpenHandover() (board.Handover, bool, error) {
	for _, h := range x.d.handovers {
		if h.State.Open() {
			return h, true, nil
		}
	}
	return board.Handover{}, false, nil
}

func (x *memTx) LastHandover(state board.HandoverState) (board.Handover, bool, error) {
	for _, h := range slices.Backward(x.d.handovers) {
		if h.State == state {
			return h, true, nil
		}
	}
	return board.Handover{}, false, nil
}

func (x *memTx) LatestHandoverText() (string, time.Time, bool, error) {
	var best board.Handover
	found := false
	for _, h := range x.d.handovers {
		if h.Text == "" {
			continue
		}
		if !found || h.TextAt.After(best.TextAt) || (h.TextAt.Equal(best.TextAt) && h.ID > best.ID) {
			best, found = h, true
		}
	}
	return best.Text, best.TextAt, found, nil
}

func (x *memTx) HandoversFailedSince(t time.Time) ([]board.Handover, error) {
	var out []board.Handover
	for _, h := range x.d.handovers {
		if h.State == board.HandoverFailed && !h.UpdatedAt.Before(t) {
			out = append(out, h)
		}
	}
	return out, nil
}

func (x *memTx) LastLaunchStartedAt() (time.Time, error) {
	var last time.Time
	for _, h := range x.d.handovers {
		if h.LaunchStartedAt.After(last) {
			last = h.LaunchStartedAt
		}
	}
	return last, nil
}
