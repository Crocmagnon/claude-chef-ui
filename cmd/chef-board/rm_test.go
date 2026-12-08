package main

import (
	"slices"
	"testing"
)

// Chaque rm retire l'entrée de sa seule collection : le même id dans les autres reste, l'autre
// entrée de la collection aussi, et un second rm dit introuvable.
func TestRemoveTouchesOnlyItsCollection(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	type coll struct {
		object, collection string
		set                []string
		done               string
	}
	colls := []coll{
		{"session", "sessions", []string{"--state", "run"}, "session x : supprimée\n"},
		{"resource", "resources", []string{"--name", "Port"}, "resource x : supprimée\n"},
		{"note", "notes", []string{"--title", "T"}, "note x : supprimée\n"},
		{"rule", "rules", []string{"--title", "T"}, "rule x : supprimée\n"},
	}
	for _, c := range colls {
		for _, id := range []string{"x", "y"} {
			b.ok(append([]string{c.object, "set", id}, c.set...)...)
		}
	}
	for i, c := range colls {
		if out := b.ok(c.object, "rm", "x"); out != c.done {
			t.Errorf("%s rm : %q, want %q", c.object, out, c.done)
		}
		b.fails("introuvable", "get", c.collection, "x")
		b.fails("introuvable", c.object, "rm", "x")
		var left []string
		for _, m := range b.list(c.collection) {
			left = append(left, key(c.collection, m))
		}
		if !slices.Equal(left, []string{"y"}) {
			t.Errorf("%s après rm : %v, want [y]", c.collection, left)
		}
		for _, other := range colls[i+1:] {
			if got := b.get(other.collection, "x"); key(other.collection, got) != "x" {
				t.Errorf("%s rm a touché %s : %v", c.object, other.collection, got)
			}
		}
	}
}

// key : l'identifiant d'une entrée JSON, name pour une ligne de session.
func key(collection string, m map[string]any) string {
	f := "id"
	if collection == "sessions" {
		f = "name"
	}
	k, _ := m[f].(string)
	return k
}
