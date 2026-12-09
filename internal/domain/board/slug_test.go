package board

import (
	"strings"
	"testing"
)

func TestSlug(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Élan vers l'été":              "elan-vers-l-ete",
		"Straße":                       "strasse",
		"Œuvre et æther":               "oeuvre-et-aether",
		"ﬁchier ﬂou":                   "fichier-flou",
		"   ":                          "idee",
		strings.Repeat("a", 70):        strings.Repeat("a", 60),
		strings.Repeat("a", 59) + "ﬃ":  strings.Repeat("a", 59) + "f",
		strings.Repeat("a", 59) + " ﬃ": strings.Repeat("a", 59),
	} {
		if got := slug(title, 60); got != want {
			t.Errorf("slug(%q) = %q, want %q", title, got, want)
		}
	}
	if got := slug("Élan vers", 5); got != "elan" {
		t.Errorf("slug borné à 5 = %q, veut « elan » (sans tiret final)", got)
	}
}
