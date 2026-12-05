package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/tokens"
)

// TokensUsage : la commande tokens, qui ne touche pas à la base du tableau.
const TokensUsage = "tokens [--days <n>] [--top <n>] [--json]"

// WriteTokens écrit le relevé : en JSON, ou en texte avec les top sessions les plus chères
// (top <= 0 : toutes).
func WriteTokens(w io.Writer, rep tokens.Report, asJSON bool, top int) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		paris = time.UTC
	}
	p := &printer{w: w}
	p.printf("Tokens depuis le %s (Europe/Paris). « $ » : tokens pondérés par les prix publics, pas une facture.\n",
		rep.Since.In(paris).Format("02/01/2006 15:04"))
	p.printf("Total : %s\n\n", totalText(rep.Total))

	p.printf("Par rôle\n")
	p.table(func(t *tabwriter.Writer) {
		header(t, "rôle")
		for _, role := range slices.Sorted(maps.Keys(rep.Roles)) {
			totalLine(t, role, rep.Roles[role])
		}
	})
	p.printf("\nPar modèle\n")
	p.table(func(t *tabwriter.Writer) {
		header(t, "modèle")
		for _, m := range slices.Sorted(maps.Keys(rep.Models)) {
			totalLine(t, m, rep.Models[m])
		}
	})

	rows := rep.Rows
	title := "Par session, rôle et modèle"
	if top > 0 && len(rows) > top {
		rows = rows[:top]
		title += fmt.Sprintf(" (les %d plus chères sur %d ; --top 0 pour toutes)", top, len(rep.Rows))
	}
	p.printf("\n%s\n", title)
	p.table(func(t *tabwriter.Writer) {
		_, _ = fmt.Fprintln(t, "session\trôle\tmodèle\treq.\tentrée\tsortie\tcache écrit\tcache lu\t$")
		for _, r := range rows {
			name := r.Session
			if name == "" {
				name = r.SessionID[:min(8, len(r.SessionID))]
			}
			_, _ = fmt.Fprintf(t, "%s\t%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\n", name, r.Role, r.Model, r.Requests,
				num(r.Usage.Input), num(r.Usage.Output), num(r.Usage.CacheWrite5m+r.Usage.CacheWrite1h),
				num(r.Usage.CacheRead), dollars(r.Weighted, r.Priced))
		}
	})

	p.printf("\nTours de relecture par PR (numéro seul : le dépôt n'est pas distingué)\n")
	if len(rep.Reviews) == 0 {
		p.printf("  aucun\n")
	} else {
		p.table(func(t *tabwriter.Writer) {
			_, _ = fmt.Fprintln(t, "PR\ttours\t$")
			for _, r := range rep.Reviews {
				_, _ = fmt.Fprintf(t, "#%d\t%d\t%s\n", r.PR, r.Rounds, dollars(r.Weighted, !r.Unpriced))
			}
		})
	}
	if len(rep.Unpriced) > 0 {
		p.printf("\nSans prix (comptés en tokens, pas en $) : %v\n", rep.Unpriced)
	}
	if len(rep.Skipped) > 0 {
		p.printf("\nFichiers illisibles, sautés (le relevé est incomplet) :\n")
		for _, s := range rep.Skipped {
			p.printf("  %s\n", s)
		}
	}
	return p.err
}

type printer struct {
	w   io.Writer
	err error
}

func (p *printer) printf(format string, a ...any) {
	if p.err == nil {
		_, p.err = fmt.Fprintf(p.w, format, a...)
	}
}

func (p *printer) table(fill func(*tabwriter.Writer)) {
	t := tabwriter.NewWriter(p.w, 0, 0, 2, ' ', tabwriter.AlignRight|tabwriter.Debug)
	fill(t)
	if p.err == nil {
		p.err = t.Flush()
	}
}

func header(t *tabwriter.Writer, first string) {
	_, _ = fmt.Fprintf(t, "%s\treq.\tentrée\tsortie\tcache écrit\tcache lu\t$\n", first)
}

func totalLine(t *tabwriter.Writer, name string, tot tokens.Total) {
	_, _ = fmt.Fprintf(t, "%s\t%d\t%s\t%s\t%s\t%s\t%s\n", name, tot.Requests, num(tot.Usage.Input), num(tot.Usage.Output),
		num(tot.Usage.CacheWrite5m+tot.Usage.CacheWrite1h), num(tot.Usage.CacheRead), dollars(tot.Weighted, !tot.Unpriced))
}

func totalText(t tokens.Total) string {
	return fmt.Sprintf("%d requêtes, entrée %s, sortie %s, cache écrit %s, cache lu %s, %s",
		t.Requests, num(t.Usage.Input), num(t.Usage.Output), num(t.Usage.CacheWrite5m+t.Usage.CacheWrite1h),
		num(t.Usage.CacheRead), dollars(t.Weighted, !t.Unpriced))
}

// num écrit un nombre de tokens en k ou M pour rester lisible.
func num(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%.0fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

func dollars(v float64, priced bool) string {
	if !priced {
		return fmt.Sprintf("≥$%.2f", v) // un modèle sans prix manque à la somme
	}
	return fmt.Sprintf("$%.2f", v)
}
