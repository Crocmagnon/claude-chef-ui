package sqlitestore

import "testing"

func TestResolvePath(t *testing.T) {
	t.Parallel()
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	all := map[string]string{"CHEF_BOARD_DB": "/env/board.db", "XDG_STATE_HOME": "/xdg"}
	for _, c := range []struct {
		name, flag string
		env        map[string]string
		want       string
	}{
		{"option", "/flag/board.db", all, "/flag/board.db"},
		{"variable", "", all, "/env/board.db"},
		{"XDG_STATE_HOME", "", map[string]string{"XDG_STATE_HOME": "/xdg"}, "/xdg/claude-chef-ui/board.db"},
		{"défaut", "", nil, "/home/u/.local/state/claude-chef-ui/board.db"},
		{"XDG relatif ignoré", "", map[string]string{"XDG_STATE_HOME": "rel"}, "/home/u/.local/state/claude-chef-ui/board.db"},
	} {
		if got := ResolvePath(c.flag, env(c.env), "/home/u"); got != c.want {
			t.Errorf("%s : got %q, want %q", c.name, got, c.want)
		}
	}
}
