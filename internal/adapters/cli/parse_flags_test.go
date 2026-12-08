package cli

import "testing"

// TestEverySpecBoolHasAField : une option booléenne sans champ dans flags ferait paniquer Parse.
func TestEverySpecBoolHasAField(t *testing.T) {
	t.Parallel()
	flags := (&Command{}).flags()
	for key, sp := range specs {
		for _, name := range sp.bools {
			if flags[name] == nil {
				t.Errorf("%s --%s : pas de champ dans Command.flags", key, name)
			}
		}
	}
}
