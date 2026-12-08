// Package boardtest vérifie qu'un board.Store tient ce que le domaine suppose de ses requêtes :
// ordres, bornes, valeurs d'une base vide. Le faux en mémoire des tests du domaine et sqlitestore
// passent la même suite, pour que le faux ne s'écarte pas de la base.
package boardtest

import (
	"cmp"
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

var t0 = time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)

// RunTxContract lance la suite ; newStore rend une base vide, neuve à chaque appel.
func RunTxContract(t *testing.T, newStore func(t *testing.T) board.Store) {
	t.Helper()
	cases := []struct {
		name string
		run  func(t *testing.T, s board.Store)
	}{
		{"base vide", emptyBase},
		{"Items et ItemsOf : projet, rang, création, id", itemsOrder},
		{"PointsOf : les points de la carte, avec leurs réponses", pointsOf},
		{"PendingGestures et LastGestureID", gestures},
		{"OpenBlockers : non fermés, par id croissant", openBlockers},
		{"AnyUnforwardedReplyUpTo : borne incluse", unforwardedReplies},
		{"OpenHandover et LastHandover", openAndLastHandover},
		{"LatestHandoverText : TextAt puis id décroissants", latestHandoverText},
		{"HandoversFailedSince : borne incluse, par id croissant", handoversFailedSince},
		{"LastLaunchStartedAt : le plus récent", lastLaunchStartedAt},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, newStore(t))
		})
	}
}

func update(t *testing.T, s board.Store, fn func(board.Tx) error) {
	t.Helper()
	if err := s.Update(context.Background(), fn); err != nil {
		t.Fatal(err)
	}
}

func ids[V any, I comparable](vs []V, id func(V) I) []I {
	out := make([]I, 0, len(vs))
	for _, v := range vs {
		out = append(out, id(v))
	}
	return out
}

func checkIDs[I comparable](t *testing.T, what string, got, want []I) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s : %v, attendu %v", what, got, want)
	}
}

func emptyBase(t *testing.T, s board.Store) {
	update(t, s, func(tx board.Tx) error {
		chef, err := tx.Chef()
		if err != nil {
			return err
		}
		if chef != (board.ChefMeta{}) {
			t.Errorf("Chef d'une base vide : %+v, attendu la valeur zéro", chef)
		}
		last, err := tx.LastGestureID()
		if err != nil {
			return err
		}
		if last != 0 {
			t.Errorf("LastGestureID d'une base vide : %d, attendu 0", last)
		}
		at, err := tx.LastLaunchStartedAt()
		if err != nil {
			return err
		}
		if !at.IsZero() {
			t.Errorf("LastLaunchStartedAt d'une base vide : %v, attendu nul", at)
		}
		if _, _, ok, err := tx.LatestHandoverText(); err != nil || ok {
			t.Errorf("LatestHandoverText d'une base vide : trouvé=%v, %v", ok, err)
		}
		if _, ok, err := tx.OpenHandover(); err != nil || ok {
			t.Errorf("OpenHandover d'une base vide : trouvé=%v, %v", ok, err)
		}
		items, err := tx.Items()
		if err != nil {
			return err
		}
		if len(items) != 0 {
			t.Errorf("Items d'une base vide : %d cartes", len(items))
		}
		return nil
	})
}

func itemsOrder(t *testing.T, s board.Store) {
	item := func(id, project string, rank int, created time.Time) board.Item {
		return board.Item{ID: board.ID(id), Project: board.ID(project), Title: "Carte", State: "ready", Rank: rank,
			CreatedAt: created, UpdatedAt: created, StateAt: created}
	}
	later := t0.Add(time.Minute)
	update(t, s, func(tx board.Tx) error {
		// Écrites dans le désordre : l'ordre lu ne doit rien à celui des écritures.
		for _, it := range []board.Item{
			item("b-2", "b", 1, t0),
			item("a-late", "a", 1, later),
			item("a-z", "a", 1, t0),
			item("a-rank2", "a", 2, t0),
			item("a-a", "a", 1, t0),
		} {
			if err := tx.PutItem(it); err != nil {
				return err
			}
		}
		withPRs := item("b-1", "b", 0, t0)
		withPRs.PRs = []string{"https://forge/pr/2", "https://forge/pr/1"}
		return tx.PutItem(withPRs)
	})
	update(t, s, func(tx board.Tx) error {
		all, err := tx.Items()
		if err != nil {
			return err
		}
		itemID := func(it board.Item) board.ID { return it.ID }
		checkIDs(t, "Items", ids(all, itemID), []board.ID{"a-a", "a-z", "a-late", "a-rank2", "b-1", "b-2"})
		of, err := tx.ItemsOf("b")
		if err != nil {
			return err
		}
		checkIDs(t, "ItemsOf(b)", ids(of, itemID), []board.ID{"b-1", "b-2"})
		if len(of) > 0 && !slices.Equal(of[0].PRs, []string{"https://forge/pr/2", "https://forge/pr/1"}) {
			t.Errorf("PR de b-1 par ItemsOf : %v, attendu l'ordre d'ajout", of[0].PRs)
		}
		none, err := tx.ItemsOf("absent")
		if err != nil {
			return err
		}
		if len(none) != 0 {
			t.Errorf("ItemsOf d'un projet sans carte : %d cartes", len(none))
		}
		return nil
	})
}

func pointsOf(t *testing.T, s board.Store) {
	point := func(id, item string, open bool) board.Point {
		return board.Point{ID: board.ID(id), Author: "w", Kind: "question", Title: "Point", Open: open, Item: board.ID(item),
			CreatedAt: t0, UpdatedAt: t0}
	}
	update(t, s, func(tx board.Tx) error {
		withReply := point("p-open", "carte", true)
		withReply.Replies = []board.Reply{{At: t0, Text: "oui"}}
		for _, p := range []board.Point{withReply, point("p-closed", "carte", false), point("p-other", "autre", true), point("p-none", "", true)} {
			if err := tx.PutPoint(p); err != nil {
				return err
			}
		}
		return nil
	})
	update(t, s, func(tx board.Tx) error {
		got, err := tx.PointsOf("carte")
		if err != nil {
			return err
		}
		// Le port ne promet pas d'ordre : on compare les ensembles.
		slices.SortFunc(got, func(a, b board.Point) int { return cmp.Compare(a.ID, b.ID) })
		checkIDs(t, "PointsOf(carte)", ids(got, func(p board.Point) board.ID { return p.ID }), []board.ID{"p-closed", "p-open"})
		if len(got) == 2 && (len(got[1].Replies) != 1 || got[1].Replies[0].Text != "oui") {
			t.Errorf("réponses de p-open par PointsOf : %+v", got[1].Replies)
		}
		return nil
	})
}

func gestures(t *testing.T, s board.Store) {
	var added []board.GestureID
	update(t, s, func(tx board.Tx) error {
		for i := range 4 {
			// At décroissant : PendingGestures suit l'id, pas l'heure.
			id, err := tx.AddGesture(board.Gesture{At: t0.Add(-time.Duration(i) * time.Minute), Kind: board.GestureValidate, Item: "carte"})
			if err != nil {
				return err
			}
			added = append(added, id)
		}
		return nil
	})
	if !slices.IsSorted(added) || len(slices.Compact(slices.Clone(added))) != len(added) {
		t.Fatalf("ids d'AddGesture : %v, attendus croissants et distincts", added)
	}
	update(t, s, func(tx board.Tx) error {
		g, ok, err := tx.Gesture(added[1])
		if err != nil || !ok {
			t.Fatalf("Gesture(%d) : trouvé=%v, %v", added[1], ok, err)
		}
		g.HandledAt = t0
		return tx.PutGesture(g)
	})
	update(t, s, func(tx board.Tx) error {
		pending, err := tx.PendingGestures()
		if err != nil {
			return err
		}
		checkIDs(t, "PendingGestures", ids(pending, func(g board.Gesture) board.GestureID { return g.ID }),
			[]board.GestureID{added[0], added[2], added[3]})
		last, err := tx.LastGestureID()
		if err != nil {
			return err
		}
		if last != added[3] {
			t.Errorf("LastGestureID : %d, attendu %d", last, added[3])
		}
		return nil
	})
}

func openBlockers(t *testing.T, s board.Store) {
	var added []board.BlockerID
	update(t, s, func(tx board.Tx) error {
		for i := range 3 {
			b := board.Blocker{Rule: board.BlockerUnattended, Subject: "carte", Item: "carte",
				StartedAt: t0.Add(-time.Duration(i) * time.Minute), UnseenAt: t0}
			if i == 1 {
				b.EndedAt = t0
			}
			id, err := tx.AddBlocker(b)
			if err != nil {
				return err
			}
			added = append(added, id)
		}
		return nil
	})
	update(t, s, func(tx board.Tx) error {
		open, err := tx.OpenBlockers()
		if err != nil {
			return err
		}
		checkIDs(t, "OpenBlockers", ids(open, func(b board.Blocker) board.BlockerID { return b.ID }),
			[]board.BlockerID{added[0], added[2]})
		return nil
	})
}

func unforwardedReplies(t *testing.T, s board.Store) {
	at := t0.Add(time.Hour)
	update(t, s, func(tx board.Tx) error {
		return tx.PutPoint(board.Point{ID: "p", Author: "w", Kind: "question", Title: "Point", Open: true, CreatedAt: t0, UpdatedAt: t0,
			Replies: []board.Reply{{At: t0, Text: "transmise", ForwardedAt: t0}, {At: at, Text: "pas transmise"}}})
	})
	update(t, s, func(tx board.Tx) error {
		for _, c := range []struct {
			upTo time.Time
			want bool
		}{
			{time.Time{}, false},
			{at.Add(-time.Nanosecond), false},
			{at, true},
			{at.Add(time.Hour), true},
		} {
			got, err := tx.AnyUnforwardedReplyUpTo(c.upTo)
			if err != nil {
				return err
			}
			if got != c.want {
				t.Errorf("AnyUnforwardedReplyUpTo(%v) : %v, attendu %v", c.upTo, got, c.want)
			}
		}
		return nil
	})
}

func handover(state board.HandoverState, updated time.Time) board.Handover {
	return board.Handover{Trigger: board.TriggerAuto, State: state, CreatedAt: t0, UpdatedAt: updated}
}

func addHandovers(t *testing.T, s board.Store, hs ...board.Handover) []board.HandoverID {
	t.Helper()
	var added []board.HandoverID
	update(t, s, func(tx board.Tx) error {
		for _, h := range hs {
			id, err := tx.AddHandover(h)
			if err != nil {
				return err
			}
			added = append(added, id)
		}
		return nil
	})
	return added
}

func openAndLastHandover(t *testing.T, s board.Store) {
	// La seconde relève terminée a l'UpdatedAt le plus ancien : LastHandover suit l'id.
	added := addHandovers(t, s,
		handover(board.HandoverDone, t0.Add(time.Hour)),
		handover(board.HandoverFailed, t0),
		handover(board.HandoverDone, t0),
		handover(board.HandoverReady, t0),
	)
	update(t, s, func(tx board.Tx) error {
		open, ok, err := tx.OpenHandover()
		if err != nil {
			return err
		}
		if !ok || open.ID != added[3] {
			t.Errorf("OpenHandover : %d (trouvé=%v), attendu %d", open.ID, ok, added[3])
		}
		last, ok, err := tx.LastHandover(board.HandoverDone)
		if err != nil {
			return err
		}
		if !ok || last.ID != added[2] {
			t.Errorf("LastHandover(done) : %d (trouvé=%v), attendu %d", last.ID, ok, added[2])
		}
		if _, ok, err := tx.LastHandover(board.HandoverLaunching); err != nil || ok {
			t.Errorf("LastHandover(launching) sans relève dans cet état : trouvé=%v, %v", ok, err)
		}
		return nil
	})
}

func latestHandoverText(t *testing.T, s board.Store) {
	withText := func(text string, at time.Time) board.Handover {
		h := handover(board.HandoverDone, t0)
		h.Text, h.TextAt = text, at
		return h
	}
	later := t0.Add(time.Hour)
	// Ni l'id le plus grand (le texte vide), ni l'ordre d'écriture : TextAt, puis l'id à égalité.
	addHandovers(t, s,
		withText("ancien", t0),
		withText("premier à égalité", later),
		withText("second à égalité", later),
		withText("plus ancien, écrit après", t0.Add(time.Minute)),
		withText("", later.Add(time.Hour)),
	)
	update(t, s, func(tx board.Tx) error {
		text, at, ok, err := tx.LatestHandoverText()
		if err != nil {
			return err
		}
		if !ok || text != "second à égalité" || !at.Equal(later) {
			t.Errorf("LatestHandoverText : %q à %v (trouvé=%v), attendu « second à égalité » à %v", text, at, ok, later)
		}
		return nil
	})
}

func handoversFailedSince(t *testing.T, s board.Store) {
	since := t0.Add(time.Hour)
	added := addHandovers(t, s,
		handover(board.HandoverFailed, since.Add(time.Minute)),
		handover(board.HandoverFailed, since.Add(-time.Nanosecond)),
		handover(board.HandoverDone, since.Add(time.Minute)),
		handover(board.HandoverFailed, since),
	)
	update(t, s, func(tx board.Tx) error {
		got, err := tx.HandoversFailedSince(since)
		if err != nil {
			return err
		}
		checkIDs(t, "HandoversFailedSince", ids(got, func(h board.Handover) board.HandoverID { return h.ID }),
			[]board.HandoverID{added[0], added[3]})
		return nil
	})
}

func lastLaunchStartedAt(t *testing.T, s board.Store) {
	launched := func(at time.Time) board.Handover {
		h := handover(board.HandoverDone, t0)
		h.LaunchStartedAt = at
		return h
	}
	latest := t0.Add(2 * time.Hour)
	addHandovers(t, s, launched(t0), launched(latest), launched(time.Time{}), launched(t0.Add(time.Hour)))
	update(t, s, func(tx board.Tx) error {
		got, err := tx.LastLaunchStartedAt()
		if err != nil {
			return err
		}
		if !got.Equal(latest) {
			t.Errorf("LastLaunchStartedAt : %v, attendu %v", got, latest)
		}
		return nil
	})
}
