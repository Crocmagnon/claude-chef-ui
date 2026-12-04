package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// frictionLine : "- AAAA-MM-JJ : texte", ou "- AAAA-MM-JJ (précision) : texte".
var frictionLine = regexp.MustCompile(`^- (\d{4}-\d{2}-\d{2})(?: (\([^)]+\)))? : (.*\S.*)$`)

// ReadFrictions lit un FRICTIONS.md : titres "# …" et lignes vides ignorés, une entrée par ligne.
// La précision reste en tête du texte, At est midi à Paris du jour, l'id "fm-<jour>-<rang dans
// le jour>". Toute autre ligne est une erreur qui donne son numéro.
func ReadFrictions(r io.Reader, author string) ([]board.Friction, error) {
	var out []board.Friction
	var errs []error
	perDay := map[string]int{}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimRight(sc.Text(), " \t\r")
		if n == 1 {
			line = strings.TrimPrefix(line, "\uFEFF")
		}
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "# ") {
			continue
		}
		m := frictionLine.FindStringSubmatch(line)
		if m == nil {
			errs = append(errs, fmt.Errorf("ligne %d : %q n'a pas la forme « - AAAA-MM-JJ [(précision)] : texte »", n, line))
			continue
		}
		day, precision, text := m[1], m[2], m[3]
		at, err := parseDate(day, 12)
		if err != nil {
			errs = append(errs, fmt.Errorf("ligne %d : %w", n, err))
			continue
		}
		if precision != "" {
			text = precision + " " + text
		}
		perDay[day]++
		out = append(out, board.Friction{ID: board.ID(fmt.Sprintf("fm-%s-%02d", day, perDay[day])), At: at,
			Author: author, Text: text})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, errors.Join(errs...)
}

func importFrictions(ctx context.Context, c Command, svc *board.Service, stdin io.Reader, w io.Writer) error {
	r := stdin
	if c.File != "-" {
		f, err := os.Open(c.File)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }() // lu seulement
		r = f
	}
	fs, err := ReadFrictions(r, c.As)
	if err != nil {
		return fmt.Errorf("import refusé, rien n'est écrit :\n%w", err)
	}
	if err := svc.ImportFrictions(ctx, fs); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "frictions importées : %d\n", len(fs))
	return err
}
