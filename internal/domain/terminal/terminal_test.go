package terminal_test

import (
	"errors"
	"testing"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/terminal"
)

func TestNewSizeBounds(t *testing.T) {
	t.Parallel()
	const maxDim = terminal.MaxDimension
	for _, tc := range []struct {
		name       string
		cols, rows int
		ok         bool
	}{
		{"minimum", 1, 1, true},
		{"courant", 80, 24, true},
		{"maximum", maxDim, maxDim, true},
		{"colonnes nulles", 0, 24, false},
		{"lignes nulles", 80, 0, false},
		{"colonnes négatives", -1, 24, false},
		{"lignes négatives", 80, -1, false},
		{"colonnes au-delà", maxDim + 1, 24, false},
		{"lignes au-delà", 80, maxDim + 1, false},
		{"au-delà d'un uint16", 1 << 16, 1 << 16, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, err := terminal.NewSize(tc.cols, tc.rows)
			if !tc.ok {
				if !errors.Is(err, terminal.ErrInvalidSize) || s != (terminal.Size{}) {
					t.Fatalf("NewSize(%d, %d) = %+v, %v ; want ErrInvalidSize", tc.cols, tc.rows, s, err)
				}
				return
			}
			if err != nil || int(s.Cols()) != tc.cols || int(s.Rows()) != tc.rows {
				t.Fatalf("NewSize(%d, %d) = %d×%d, %v", tc.cols, tc.rows, s.Cols(), s.Rows(), err)
			}
		})
	}
}
