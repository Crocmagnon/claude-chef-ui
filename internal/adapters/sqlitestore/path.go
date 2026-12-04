package sqlitestore

import "path/filepath"

// ResolvePath rend le chemin de la base, du plus prioritaire au moins : option -db, variable
// CHEF_BOARD_DB, $XDG_STATE_HOME, ~/.local/state. La spécification XDG demande d'ignorer un
// XDG_STATE_HOME relatif.
func ResolvePath(flag string, getenv func(string) string, home string) string {
	if flag != "" {
		return flag
	}
	if v := getenv("CHEF_BOARD_DB"); v != "" {
		return v
	}
	state := getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(state) {
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "claude-chef-ui", "board.db")
}
