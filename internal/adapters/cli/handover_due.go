package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// handoverDueJSON : la sortie JSON de chef handover due. Les clés sont toujours là : contextTokens
// et lastHumanAt valent null quand ils sont inconnus, reasons et blockedBy sont des tableaux.
type handoverDueJSON struct {
	Due                bool     `json:"due"`
	CanGo              bool     `json:"canGo"`
	Reasons            []string `json:"reasons"`
	AgeMinutes         int      `json:"ageMinutes"`
	ContextTokens      *int64   `json:"contextTokens"`
	Compactions        int      `json:"compactions"`
	QuietNeededMinutes int      `json:"quietNeededMinutes"`
	QuietMinutes       int      `json:"quietMinutes"`
	LastHumanAt        *string  `json:"lastHumanAt"`
	BlockedBy          []string `json:"blockedBy"`
}

// WriteHandoverDue écrit le verdict : en JSON, ou en une ligne.
func WriteHandoverDue(w io.Writer, v board.HandoverVerdict, asJSON bool) error {
	if asJSON {
		out := handoverDueJSON{Due: v.Due, CanGo: v.CanGo, Reasons: []string{}, AgeMinutes: v.AgeMinutes,
			ContextTokens: v.ContextTokens, Compactions: v.Compactions, QuietNeededMinutes: v.QuietNeededMinutes,
			QuietMinutes: v.QuietMinutes, BlockedBy: []string{}}
		for _, r := range v.Reasons {
			out.Reasons = append(out.Reasons, string(r))
		}
		for _, b := range v.BlockedBy {
			out.BlockedBy = append(out.BlockedBy, string(b))
		}
		if !v.LastHumanAt.IsZero() {
			at := v.LastHumanAt.UTC().Format(time.RFC3339)
			out.LastHumanAt = &at
		}
		return writeJSON(w, out)
	}
	_, err := fmt.Fprintln(w, handoverDueLine(v))
	return err
}

func handoverDueLine(v board.HandoverVerdict) string {
	if !v.Due {
		return "relève pas due (" + handoverFigures(v) + ")"
	}
	reasons := make([]string, len(v.Reasons))
	for i, r := range v.Reasons {
		switch r {
		case board.ReasonAge:
			reasons[i] = fmt.Sprintf("âge %s", duration(v.AgeMinutes))
		case board.ReasonContext:
			reasons[i] = "contexte " + tokensK(*v.ContextTokens)
		case board.ReasonCompaction:
			reasons[i] = fmt.Sprintf("%d %s automatique", v.Compactions, plural(v.Compactions, "compaction", "compactions"))
		default:
			reasons[i] = string(r)
		}
	}
	line := "relève due (" + strings.Join(reasons, ", ") + ") : "
	if v.CanGo {
		return line + "peut partir"
	}
	blocks := make([]string, len(v.BlockedBy))
	for i, b := range v.BlockedBy {
		blocks[i] = string(b)
		if b == board.BlockQuiet {
			blocks[i] = fmt.Sprintf("calme %d min sur %d exigées", v.QuietMinutes, v.QuietNeededMinutes)
		}
	}
	return line + "retenue (" + strings.Join(blocks, ", ") + ")"
}

func handoverFigures(v board.HandoverVerdict) string {
	ctx := "contexte inconnu"
	if v.ContextTokens != nil {
		ctx = "contexte " + tokensK(*v.ContextTokens)
	}
	return fmt.Sprintf("âge %s, %s", duration(v.AgeMinutes), ctx)
}

func tokensK(n int64) string { return fmt.Sprintf("%dk", n/1000) }

func duration(minutes int) string {
	if minutes < 60 {
		return fmt.Sprintf("%d min", minutes)
	}
	return fmt.Sprintf("%d h %02d", minutes/60, minutes%60)
}
