package cli_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/adapters/cli"
)

// TestParseErrorMessages fige la première ligne de chaque refus, et le premier refus rendu quand
// une commande en mérite plusieurs : la suite (usage) varie avec les specs.
func TestParseErrorMessages(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "commande manquante"},
		{[]string{"later"}, "« Plus tard » est retiré : ses entrées sont des cartes du backlog (chef-board item add|set <id> --waiting … --due AAAA-MM-JJ, chef-board list items --due)"},
		{[]string{"get", "later"}, "« Plus tard » est retiré : ses entrées sont des cartes du backlog (chef-board item add|set <id> --waiting … --due AAAA-MM-JJ, chef-board list items --due)"},
		{[]string{"import", "x"}, "import, friction import et chef handover seed sont retirés : ils ne servaient qu'à la bascule depuis l'ancien artifact ; pour importer, installe v0.15.0, importe, puis remets à jour (docs/install.md)"},
		{[]string{"friction", "import"}, "import, friction import et chef handover seed sont retirés : ils ne servaient qu'à la bascule depuis l'ancien artifact ; pour importer, installe v0.15.0, importe, puis remets à jour (docs/install.md)"},
		{[]string{"chef", "handover", "seed"}, "import, friction import et chef handover seed sont retirés : ils ne servaient qu'à la bascule depuis l'ancien artifact ; pour importer, installe v0.15.0, importe, puis remets à jour (docs/install.md)"},
		{[]string{"wait", "replies"}, "wait replies est retirée : wait board la remplace (réponses de Gabriel et gestes de la page)"},
		{[]string{"project", "step", "x"}, "project step est retiré : les cartes du backlog remplacent les étapes de projet (chef-board item add|move|set|rm…, chef-board list items --project <projet>)"},
		{[]string{"point"}, `commande inconnue ou incomplète : "point"`},
		{[]string{"point", "--as", "w"}, `commande inconnue ou incomplète : "point"`},
		{[]string{"point open"}, `commande inconnue ou incomplète : "point open"`},
		{[]string{"item", "pr"}, `commande incomplète : "item pr"`},
		{[]string{"item", "pr", "--as", "w"}, `commande incomplète : "item pr"`},
		{[]string{"chef", "handover"}, `commande incomplète : "chef handover"`},
		{[]string{"item", "pr", "rm"}, `commande inconnue : "item pr rm"`},
		{[]string{"point", "sing"}, `commande inconnue : "point sing"`},
		{[]string{"project", "set", "p", "--next", "x"}, "--next retirée : les cartes du backlog les remplacent : chef-board item add|move|set… (fait/total se calcule sur les cartes)"},
		{[]string{"list", "points", "--json=1"}, "--json ne prend pas de valeur"},
		{[]string{"chef", "set", "--word"}, "--word attend une valeur"},
		{[]string{"chef", "set", "--word", "--checked"}, "--word attend une valeur, lu l'option --checked ; pour une valeur qui commence par --, écris --word=<valeur>"},
		{[]string{"chef", "set", "--word", "a", "--word=b"}, "--word donnée deux fois"},
		{[]string{"chef", "set", "--pause", "-"}, "--pause ne se lit pas sur l'entrée standard : seuls les textes (title, context, where, outcome, label, now, note, text, when, given, word, reminders, phase) le peuvent"},
		{[]string{"point", "edit", "p", "--as", "w", "--title", "-", "--where", "-"}, "--title et --where lisent toutes deux l'entrée standard : une seule par commande"},
		{[]string{"session", "set", "w", "--etat", "run"}, "option inconnue : --etat"},
		{[]string{"point", "close", "p", "--etat", "x"}, "option inconnue : --etat"},
		{[]string{"point", "close", "p", "--outcome", "x"}, "--as manquante"},
		{[]string{"point", "close", "--outcome", "x"}, "--as manquante"},
		{[]string{"chef", "set", "--pause", "start", "--resume"}, "--pause et --resume s'excluent"},
		{[]string{"chef", "set", "--pause", "long"}, `--pause "long" : start ou full ; --resume lève la pause`},
		{[]string{"gesture", "done", "--upto", "-1", "--as", "chef"}, `--upto "-1" : entier à partir de 0 attendu`},
		{[]string{"chef", "set", "--session-limit", "x"}, `--session-limit "x" : entier attendu`},
		{[]string{"wait", "board", "--interval", "10ms", "--quiet", "0s"}, `--interval "10ms" : durée d'au moins 100ms attendue (2s, 500ms…)`},
		{[]string{"wait", "board", "--quiet", "0s"}, `--quiet "0s" : durée positive attendue (15s, 10s…)`},
		{[]string{"note", "rm", "n", "-db", "x"}, "-db se place avant la commande : chef-board -db <base> note rm …"},
		{[]string{"note", "rm", "n", "-db=x"}, "-db se place avant la commande : chef-board -db <base> note rm …"},
		{[]string{"note", "rm", "n", "m"}, `argument en trop : "m"`},
		{[]string{"get", "chef", "x"}, `argument en trop : "x"`},
		{[]string{"note", "rm"}, "identifiant manquant"},
		{[]string{"list"}, "argument <collection> manquant"},
		{[]string{"item", "move", "c", "--as", "w"}, "argument <état> manquant"},
		{[]string{"item", "pr", "add", "c", "--as", "w"}, "argument <URL> manquant"},
		{[]string{"item", "rank", "c", "--as", "w"}, "argument <rang> manquant"},
		{[]string{"point", "priority", "p"}, "argument <priorité> manquant"},
		{[]string{"list", "pommes"}, `collection inconnue : "pommes" (collections : points, sessions, resources, notes, done, rules, projects, frictions, items, gestures, blockers, chef)`},
		{[]string{"list", "handover"}, `collection inconnue : "handover" (collections : points, sessions, resources, notes, done, rules, projects, frictions, items, gestures, blockers, chef)`},
		{[]string{"point", "priority", "p", "haute"}, `priorité invalide : "haute" (de 1 à 3)`},
		{[]string{"item", "rank", "c", "premier", "--as", "w"}, `rang invalide : "premier" (un entier, à partir de 1)`},
		{[]string{"list", "items", "--open", "--today"}, "--open ne vaut que pour list points ou list blockers"},
		{[]string{"blocker", "done", "0", "--as", "chef"}, `blocage "0" : des identifiants entiers à partir de 1, séparés par des virgules (chef-board list blockers)`},
		{[]string{"blocker", "note", "1,2", "--text", "t", "--as", "chef"}, `blocage "1,2" : des identifiants entiers à partir de 1, séparés par des virgules (chef-board list blockers)`},
		{[]string{"list", "items", "--today", "--pending"}, "--today ne vaut que pour list done"},
		{[]string{"list", "items", "--pending"}, "--pending ne vaut que pour list gestures"},
		{[]string{"list", "points", "--due", "--project", "p"}, "--due ne vaut que pour list items"},
		{[]string{"list", "points", "--project", "p", "--state", "x"}, "--project ne vaut que pour list items"},
		{[]string{"list", "points", "--state", "x"}, "--state ne vaut que pour list items"},
		{[]string{"list", "items", "--state", "x"}, `--state : état invalide : "x" (valeurs : validate, ready, design, build, review, trial, done, dropped)`},
	} {
		_, err := cli.Parse(tc.args)
		if err == nil {
			t.Errorf("%q : accepté, attendu %q", tc.args, tc.want)
			continue
		}
		if got, _, _ := strings.Cut(err.Error(), "\n"); got != tc.want {
			t.Errorf("%q :\n  rendu   %q\n  attendu %q", tc.args, got, tc.want)
		}
	}
}

// TestParseBindsTypedOptions fige où chaque option typée atterrit : hors de Values, dans son champ.
func TestParseBindsTypedOptions(t *testing.T) {
	t.Parallel()
	c, err := cli.Parse([]string{"wait", "board", "--interval", "2s", "--quiet=5s"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Interval != 2*time.Second || c.Quiet != 5*time.Second || len(c.Values) != 0 {
		t.Errorf("wait board : %+v", c)
	}
	c, err = cli.Parse([]string{"chef", "set", "--session-limit", "4", "--checked", "--resume"})
	if err != nil {
		t.Fatal(err)
	}
	if c.SessionLimit == nil || *c.SessionLimit != 4 || !c.Checked || !c.Resume || len(c.Values) != 0 {
		t.Errorf("chef set : %+v", c)
	}
	c, err = cli.Parse([]string{"gesture", "done", "--upto", "0", "--as", "chef"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Upto != 0 || c.As != "chef" || len(c.Values) != 0 {
		t.Errorf("gesture done : %+v", c)
	}
	c, err = cli.Parse([]string{"resource", "set", "port", "--queue", "", "--note", "n"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Queue == nil || len(*c.Queue) != 0 || !maps.Equal(c.Values, map[string]string{"note": "n"}) {
		t.Errorf("resource set : %+v", c)
	}
	c, err = cli.Parse([]string{"list", "items", "--due", "--project", "p", "--state", "build", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if !c.Due || !c.JSON || c.Collection != "items" || !maps.Equal(c.Values, map[string]string{"project": "p", "state": "build"}) {
		t.Errorf("list items : %+v", c)
	}
	for _, args := range [][]string{
		{"list", "done", "--today"},
		{"list", "gestures", "--pending"},
		{"list", "blockers", "--open"},
	} {
		c, err = cli.Parse(args)
		if err != nil {
			t.Fatalf("%q : %v", args, err)
		}
		if c.Today != (args[2] == "--today") || c.Pending != (args[2] == "--pending") || c.Open != (args[2] == "--open") {
			t.Errorf("%q : %+v", args, c)
		}
	}
	c, err = cli.Parse([]string{"item", "move", "c", "build", "--as", "w"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Verb != "move" || c.ID != "c" || c.State != "build" {
		t.Errorf("item move : %+v", c)
	}
	c, err = cli.Parse([]string{"item", "pr", "add", "c", "https://x/1", "--as", "w"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Object != "item" || c.Verb != "pr add" || c.URL != "https://x/1" {
		t.Errorf("item pr add : %+v", c)
	}
	c, err = cli.Parse([]string{"item", "rank", "c", "2", "--as", "w"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Rank != 2 {
		t.Errorf("item rank : %+v", c)
	}
	c, err = cli.Parse([]string{"point", "priority", "p", "3"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Priority != 3 || c.ID != "p" {
		t.Errorf("point priority : %+v", c)
	}
	c, err = cli.Parse([]string{"blocker", "done", "3,5", "--listed", "--as", "chef"})
	if err != nil {
		t.Fatal(err)
	}
	if !c.Listed || !slices.Equal(c.BlockerIDs, []int64{3, 5}) {
		t.Errorf("blocker done : %+v", c)
	}
	c, err = cli.Parse([]string{"get", "handover"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Collection != "handover" || c.ID != "" {
		t.Errorf("get handover : %+v", c)
	}
}
