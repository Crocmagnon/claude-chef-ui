package cli

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// Un champ ajouté à une entité du tableau doit sortir de `chef-board list --json`, ou être exclu ici
// avec sa raison. La page a la même garde (httpui/fields_guard_test.go) : les deux sorties restent
// séparées.
func TestListServesEveryField(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	render := func(s board.Snapshot, coll string) string {
		var out []json.RawMessage
		for _, fs := range entries(s, nil, coll, false) {
			out = append(out, fs.json())
		}
		b, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	t.Run("Item", func(t *testing.T) {
		t.Parallel()
		base := board.Item{ID: "carte", Project: "p", Title: "T", State: board.ItemReady, CreatedAt: at}
		requireEveryFieldServed(t, base, func(it board.Item) string { return render(board.Snapshot{Items: []board.Item{it}}, "items") }, nil)
	})
	t.Run("Point", func(t *testing.T) {
		t.Parallel()
		base := board.Point{ID: "point", Kind: "question", Title: "T", Open: true, CreatedAt: at}
		requireEveryFieldServed(t, base, func(p board.Point) string { return render(board.Snapshot{Points: []board.Point{p}}, "points") }, nil)
	})
	t.Run("ChefMeta", func(t *testing.T) {
		t.Parallel()
		requireEveryFieldServed(t, board.ChefMeta{Word: "mot", UpdatedAt: at}, func(c board.ChefMeta) string { return render(board.Snapshot{Chef: c}, "chef") }, nil)
	})
}

// requireEveryFieldServed change chaque champ exporté de base, un à la fois, et exige que la sortie
// de render change ; skip donne, par nom de champ, la raison pour laquelle il n'est pas servi.
func requireEveryFieldServed[T any](t *testing.T, base T, render func(T) string, skip map[string]string) {
	t.Helper()
	want := render(base)
	typ := reflect.TypeFor[T]()
	for i := range typ.NumField() {
		f := typ.Field(i)
		if !f.IsExported() {
			continue
		}
		v := base
		perturb(t, f.Name, reflect.ValueOf(&v).Elem().Field(i))
		served := render(v) != want
		switch _, skipped := skip[f.Name]; {
		case !served && !skipped:
			t.Errorf("%s.%s n'est pas servi : sers-le, ou exclus-le avec sa raison", typ.Name(), f.Name)
		case served && skipped:
			t.Errorf("%s.%s est servi mais exclu : retire l'exclusion", typ.Name(), f.Name)
		}
	}
}

// perturb donne à v une valeur différente et non nulle.
func perturb(t *testing.T, name string, v reflect.Value) {
	t.Helper()
	switch {
	case v.Type() == reflect.TypeFor[time.Time]():
		v.Set(reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
	case v.Kind() == reflect.String:
		v.SetString(v.String() + "-change")
	case v.Kind() == reflect.Bool:
		v.SetBool(!v.Bool())
	case v.CanInt():
		// Une heure en nanosecondes : une durée servie en secondes ou en millisecondes change aussi.
		v.SetInt(v.Int() + int64(time.Hour))
	case v.Kind() == reflect.Slice:
		v.Set(reflect.Append(v, reflect.New(v.Type().Elem()).Elem()))
	default:
		t.Fatalf("champ %s : type %s non géré par perturb", name, v.Type())
	}
}
