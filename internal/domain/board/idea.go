package board

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// maxIdeaSuffix : au-delà, deux idées au même titre se départagent en changeant le titre.
const maxIdeaSuffix = 9

// maxIdeaSlug : la part du titre dans l'identifiant d'une idée, quand le projet laisse la place.
const maxIdeaSlug = 60

// AddIdea crée une idée à valider depuis un titre seul et rend son identifiant :
// <projet>-<titre en minuscules ASCII>, suffixé -2 à -9 quand il est pris. Le titre est raccourci
// pour que l'identifiant tienne, suffixe compris.
func (s *Service) AddIdea(ctx context.Context, as string, project ID, title Title, text string) (ID, error) {
	room := maxIDBytes - len(project) - len("-") - len(fmt.Sprintf("-%d", maxIdeaSuffix))
	if room < len(emptySlug) {
		return "", validate(fmt.Errorf("projet %s : identifiant trop long pour nommer une idée (%d octets au plus)",
			project, maxIDBytes-len("-")-len(emptySlug)-len(fmt.Sprintf("-%d", maxIdeaSuffix))))
	}
	base := string(project) + "-" + slug(string(title), min(room, maxIdeaSlug))
	var err error
	for n := 1; n <= maxIdeaSuffix; n++ {
		id := ID(base)
		if n > 1 {
			id = ID(fmt.Sprintf("%s-%d", base, n))
		}
		err = s.AddItem(ctx, as, Item{ID: id, Project: project, Title: title, Text: text})
		if !errors.Is(err, ErrExists) {
			if err != nil {
				return "", err
			}
			return id, nil
		}
	}
	return "", err
}

// emptySlug : le slug d'un titre sans lettre ni chiffre.
const emptySlug = "idee"

// slug rend le titre en minuscules ASCII, mots joints par des tirets, accents français retirés,
// ß et ligatures décomposés, en max octets au plus ; emptySlug quand il ne reste rien.
func slug(title string, max int) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		s := string(r)
		if a, ok := unaccent[r]; ok {
			s = a
		}
		switch {
		case s[0] < unicode.MaxASCII && (unicode.IsLetter(rune(s[0])) || unicode.IsDigit(rune(s[0]))):
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteString(s)
			dash = false
		default:
			dash = true
		}
		if b.Len() >= max {
			break
		}
	}
	if b.Len() == 0 {
		return emptySlug
	}
	// Une ligature décomposée peut dépasser la borne de deux lettres.
	return strings.TrimSuffix(b.String()[:min(b.Len(), max)], "-")
}

var unaccent = map[rune]string{
	'à': "a", 'â': "a", 'ä': "a", 'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'î': "i", 'ï': "i",
	'ô': "o", 'ö': "o", 'ù': "u", 'û': "u", 'ü': "u", 'ÿ': "y", 'ç': "c", 'œ': "oe", 'æ': "ae",
	'ß': "ss", 'ﬀ': "ff", 'ﬁ': "fi", 'ﬂ': "fl", 'ﬃ': "ffi", 'ﬄ': "ffl", 'ﬅ': "st", 'ﬆ': "st",
}
