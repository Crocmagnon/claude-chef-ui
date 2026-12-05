// Package cli porte la ligne de commande chef-board : lecture des arguments, appel du domaine,
// sorties texte et JSON, import de l'export de l'ancienne page artifact.
package cli

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// Command est une ligne de commande lue et vérifiée dans sa forme ; les valeurs, elles, sont
// validées par le domaine.
type Command struct {
	// Object : point, session, resource, later, note, done, rule, project, friction, item, chef,
	// list, get ou import. Verb a deux mots pour les étapes d'un projet et les PR d'une carte :
	// "step add", "pr add".
	Object, Verb string
	ID           string
	// Step : l'étape de project step, ID étant le projet.
	Step string
	// State, URL et Rank : les arguments de item move (l'état), item pr add (l'URL) et item rank.
	State, URL string
	Rank       int
	// Collection de list et get.
	Collection string
	// Priority de point priority.
	Priority int
	// File d'import et de friction import ; "-" : l'entrée standard.
	File string
	As   string
	// Values garde les options à valeur données, par nom sans "--" : une option donnée vide
	// ("--word ''") y est, une option absente n'y est pas.
	Values map[string]string
	Queue  *[]string
	// Stdin nomme l'option dont la valeur ("-") se lit sur l'entrée standard.
	Stdin                            string
	JSON, Open, Today, Checked, Done bool
}

type spec struct {
	usage string
	// args nomme les arguments sans option, dans l'ordre : id, step, collection, priority, file.
	args     []string
	values   []string
	required []string
	bools    []string
	// removed : options retirées, avec ce qui les remplace.
	removed map[string]string
}

// stdinTexts : les options de texte libre, seules à pouvoir se lire sur l'entrée standard.
var stdinTexts = []string{"title", "context", "where", "outcome", "label", "now", "note", "text", "when",
	"given", "word", "reminders", "phase", "next"}

// argNames : le nom des arguments sans option dans les messages.
var argNames = map[string]string{"step": "étape", "collection": "collection", "priority": "priorité",
	"file": "fichier", "state": "état", "url": "URL", "rank": "rang"}

// bySteps remplace l'avancement et les textes « fait » et « reste » d'un projet.
const bySteps = "utilise project step add|done|undo|rm (fait/total se calcule sur les étapes)"

var collections = []string{"points", "sessions", "resources", "later", "notes", "done", "rules", "projects",
	"frictions", "items", "chef"}

var specs = map[string]spec{
	"point open": {
		usage:    "point open <id> --as <session> --kind <question|decision|approval|pr|trial> --title … --context … [--where …] [--session-id …] [--session <nom>]",
		args:     []string{"id"},
		values:   []string{"as", "kind", "title", "context", "where", "session-id", "session"},
		required: []string{"as", "kind", "title", "context"},
	},
	"point close": {
		usage:    "point close <id> --as <session> --outcome …",
		args:     []string{"id"},
		values:   []string{"as", "outcome"},
		required: []string{"as", "outcome"},
	},
	"point priority": {usage: "point priority <id> <1-3>", args: []string{"id", "priority"}},
	"point edit": {
		usage:    "point edit <id> --as <session> [--title …] [--context …] [--where …]",
		args:     []string{"id"},
		values:   []string{"as", "title", "context", "where"},
		required: []string{"as"},
	},
	"session set": {
		usage:  "session set <nom> [--state <run|you|hold|done>] [--role …] [--label …] [--now …] [--pr …] [--repo …] [--worktree …] [--session-id …] [--item <carte> (\"\" la vide)]",
		args:   []string{"id"},
		values: []string{"state", "role", "label", "now", "pr", "repo", "worktree", "session-id", "item"},
	},
	"session rm": {usage: "session rm <nom>", args: []string{"id"}},
	"resource set": {
		usage:  "resource set <id> [--name …] [--holder …] [--queue a,b] [--note …]",
		args:   []string{"id"},
		values: []string{"name", "holder", "queue", "note"},
	},
	"resource rm": {usage: "resource rm <id>", args: []string{"id"}},
	"later add": {
		usage:    "later add <id> --kind <commitment|idea> --title … [--text …] [--when …] [--due AAAA-MM-JJ] [--project …]",
		args:     []string{"id"},
		values:   []string{"kind", "title", "text", "when", "due", "project"},
		required: []string{"kind", "title"},
	},
	"later edit": {
		usage:  "later edit <id> [--kind …] [--title …] [--text …] [--when …] [--due AAAA-MM-JJ] [--project …]",
		args:   []string{"id"},
		values: []string{"kind", "title", "text", "when", "due", "project"},
	},
	"later rm": {usage: "later rm <id>", args: []string{"id"}},
	"note set": {
		usage:  "note set <id> [--title …] [--text …]",
		args:   []string{"id"},
		values: []string{"title", "text"},
	},
	"note rm": {usage: "note rm <id>", args: []string{"id"}},
	"done add": {
		usage:    "done add <id> --title … [--text …] [--at <RFC 3339 ou AAAA-MM-JJ>]",
		args:     []string{"id"},
		values:   []string{"title", "text", "at"},
		required: []string{"title"},
	},
	"rule set": {
		usage:  "rule set <id> [--title …] [--text …] [--given …]",
		args:   []string{"id"},
		values: []string{"title", "text", "given"},
	},
	"rule rm": {usage: "rule rm <id>", args: []string{"id"}},
	"project set": {
		usage:   "project set <id> [--title …] [--repo …] [--phase …] [--next …]",
		args:    []string{"id"},
		values:  []string{"title", "repo", "phase", "next"},
		removed: map[string]string{"progress": bySteps, "done-text": bySteps, "left": bySteps},
	},
	"project rm": {usage: "project rm <id>", args: []string{"id"}},
	"project step add": {
		usage:    "project step add <projet> <étape> --title … [--done] (ajoutée à la fin)",
		args:     []string{"id", "step"},
		values:   []string{"title"},
		required: []string{"title"},
		bools:    []string{"done"},
	},
	"project step set": {
		usage:    "project step set <projet> <étape> --title … (renommée, rang gardé)",
		args:     []string{"id", "step"},
		values:   []string{"title"},
		required: []string{"title"},
	},
	"project step done": {usage: "project step done <projet> <étape> (cochée)", args: []string{"id", "step"}},
	"project step undo": {usage: "project step undo <projet> <étape> (décochée)", args: []string{"id", "step"}},
	"project step rm":   {usage: "project step rm <projet> <étape>", args: []string{"id", "step"}},
	"friction add": {
		usage:    "friction add <id> --as <session> --text … [--at <RFC 3339 ou AAAA-MM-JJ>]",
		args:     []string{"id"},
		values:   []string{"as", "text", "at"},
		required: []string{"as", "text"},
	},
	"friction rm": {usage: "friction rm <id>", args: []string{"id"}},
	"friction import": {
		usage:    "friction import <FRICTIONS.md | -> --as <auteur> (une seule fois, - : l'entrée standard)",
		args:     []string{"file"},
		values:   []string{"as"},
		required: []string{"as"},
	},
	"item add": {
		usage:    "item add <id> --project <projet> --title … [--text …] [--state validate] --as <session> (naît à valider)",
		args:     []string{"id"},
		values:   []string{"project", "title", "text", "state", "as"},
		required: []string{"project", "title", "as"},
	},
	"item set": {
		usage:    "item set <id> [--title …] [--text …] [--assignee <session>] --as <session> (--assignee : le chef, en design, build ou review)",
		args:     []string{"id"},
		values:   []string{"title", "text", "assignee", "as"},
		required: []string{"as"},
	},
	"item move": {
		usage:    "item move <id> <validate|ready|design|build|review|trial|done|dropped> --as <session> [--assignee <session>] [--note …]",
		args:     []string{"id", "state"},
		values:   []string{"assignee", "note", "as"},
		required: []string{"as"},
	},
	"item pr add": {
		usage:    "item pr add <id> <url> --as <session>",
		args:     []string{"id", "url"},
		values:   []string{"as"},
		required: []string{"as"},
	},
	"item rank": {
		usage:    "item rank <id> <rang> --as <session> (position dans la colonne, à partir de 1)",
		args:     []string{"id", "rank"},
		values:   []string{"as"},
		required: []string{"as"},
	},
	"item rm": {
		usage:    "item rm <id> --as chef",
		args:     []string{"id"},
		values:   []string{"as"},
		required: []string{"as"},
	},
	"chef set": {
		usage:  "chef set [--word …] [--checked] [--session-id …] [--reminders …]",
		values: []string{"word", "session-id", "reminders"},
		bools:  []string{"checked"},
	},
	"list": {
		usage:  "list <collection> [--open] [--today] [--project <projet>] [--state <état>] [--json] (--project et --state : list items)",
		args:   []string{"collection"},
		values: []string{"project", "state"},
		bools:  []string{"open", "today", "json"},
	},
	"get": {
		usage: "get <collection> <id> [--json] (get chef, sans id)",
		args:  []string{"collection", "id"},
		bools: []string{"json"},
	},
	"import": {usage: "import <export.json | -> (- : l'entrée standard)", args: []string{"file"}},
}

// Usage liste les commandes.
func Usage() string {
	keys := make([]string, 0, len(specs))
	for k := range specs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	b.WriteString("usage : chef-board [-db <base>] <commande>\n")
	for _, k := range keys {
		b.WriteString("  " + specs[k].usage + "\n")
	}
	b.WriteString("Collections : " + strings.Join(collections, ", ") + ". Un texte \"-\" se lit sur l'entrée standard (un seul par commande).")
	return b.String()
}

func Parse(args []string) (Command, error) {
	if len(args) == 0 {
		return Command{}, errors.New("commande manquante\n" + Usage())
	}
	c := Command{Object: args[0], Values: map[string]string{}}
	key, rest := c.Object, args[1:]
	// Seules list, get et import sont des commandes d'un mot : "point open" donné en un seul
	// argument ne doit pas trouver sa clé.
	if !slices.Contains([]string{"list", "get", "import"}, key) {
		if len(rest) == 0 || strings.HasPrefix(rest[0], "-") {
			return Command{}, fmt.Errorf("commande inconnue ou incomplète : %q\n%s", c.Object, Usage())
		}
		c.Verb, key, rest = rest[0], key+" "+rest[0], rest[1:]
	}
	if key == "project step" || key == "item pr" {
		if len(rest) == 0 || strings.HasPrefix(rest[0], "-") {
			return Command{}, fmt.Errorf("commande incomplète : %q\n%s", key, Usage())
		}
		c.Verb, key, rest = c.Verb+" "+rest[0], key+" "+rest[0], rest[1:]
	}
	sp, ok := specs[key]
	if !ok {
		return Command{}, fmt.Errorf("commande inconnue : %q\n%s", key, Usage())
	}
	fail := func(format string, a ...any) (Command, error) {
		return Command{}, fmt.Errorf(format+"\nusage : chef-board %s", append(a, sp.usage)...)
	}

	var positional []string
	for i := 0; i < len(rest); i++ {
		tok := rest[i]
		if !strings.HasPrefix(tok, "--") {
			positional = append(positional, tok)
			continue
		}
		name, value, hasValue := strings.Cut(tok[2:], "=")
		if instead, ok := sp.removed[name]; ok {
			return fail("--%s retirée : %s", name, instead)
		}
		switch {
		case slices.Contains(sp.bools, name):
			if hasValue {
				return fail("--%s ne prend pas de valeur", name)
			}
			switch name {
			case "json":
				c.JSON = true
			case "open":
				c.Open = true
			case "today":
				c.Today = true
			case "checked":
				c.Checked = true
			case "done":
				c.Done = true
			}
		case slices.Contains(sp.values, name):
			if !hasValue {
				if i+1 == len(rest) {
					return fail("--%s attend une valeur", name)
				}
				i++
				value = rest[i]
				// "--word --checked" : la valeur oubliée avalerait l'option suivante.
				if next, ok := strings.CutPrefix(value, "--"); ok {
					next, _, _ = strings.Cut(next, "=")
					if slices.Contains(sp.values, next) || slices.Contains(sp.bools, next) {
						return fail("--%s attend une valeur, lu l'option %s ; pour une valeur qui commence par --, écris --%s=<valeur>",
							name, value, name)
					}
				}
			}
			if _, dup := c.Values[name]; dup {
				return fail("--%s donnée deux fois", name)
			}
			if value == "-" {
				if !slices.Contains(stdinTexts, name) {
					return fail("--%s ne se lit pas sur l'entrée standard : seuls les textes (%s) le peuvent",
						name, strings.Join(stdinTexts, ", "))
				}
				if c.Stdin != "" {
					return fail("--%s et --%s lisent toutes deux l'entrée standard : une seule par commande", c.Stdin, name)
				}
				c.Stdin = name
			}
			c.Values[name] = value
		default:
			return fail("option inconnue : --%s", name)
		}
	}
	for _, name := range sp.required {
		if _, ok := c.Values[name]; !ok {
			return fail("--%s manquante", name)
		}
	}
	if as, ok := c.Values["as"]; ok {
		c.As = as
		delete(c.Values, "as")
	}
	if q, ok := c.Values["queue"]; ok {
		queue := splitList(q)
		c.Queue = &queue
		delete(c.Values, "queue")
	}

	need := sp.args
	if key == "get" && len(positional) > 0 && positional[0] == "chef" {
		need = need[:1] // meta/chef n'a pas d'identifiant
	}
	for _, p := range positional {
		if p == "-db" || strings.HasPrefix(p, "-db=") {
			return fail("-db se place avant la commande : chef-board -db <base> %s …", key)
		}
	}
	if len(positional) > len(need) {
		return fail("argument en trop : %q", positional[len(need)])
	}
	for i, name := range need {
		if i >= len(positional) {
			if name == "id" {
				return fail("identifiant manquant")
			}
			return fail("argument <%s> manquant", argNames[name])
		}
		v := positional[i]
		switch name {
		case "id":
			c.ID = v
		case "step":
			c.Step = v
		case "collection":
			if !slices.Contains(collections, v) {
				return fail("collection inconnue : %q (collections : %s)", v, strings.Join(collections, ", "))
			}
			c.Collection = v
		case "priority":
			n, err := strconv.Atoi(v)
			if err != nil {
				return fail("priorité invalide : %q (de 1 à 3)", v)
			}
			c.Priority = n
		case "file":
			c.File = v
		case "state":
			c.State = v
		case "url":
			c.URL = v
		case "rank":
			n, err := strconv.Atoi(v)
			if err != nil {
				return fail("rang invalide : %q (un entier, à partir de 1)", v)
			}
			c.Rank = n
		}
	}
	if c.Open && c.Collection != "points" {
		return fail("--open ne vaut que pour list points")
	}
	if c.Today && c.Collection != "done" {
		return fail("--today ne vaut que pour list done")
	}
	if key == "list" {
		for _, name := range []string{"project", "state"} {
			if _, ok := c.Values[name]; ok && c.Collection != "items" {
				return fail("--%s ne vaut que pour list items", name)
			}
		}
		if st, ok := c.Values["state"]; ok {
			if _, err := board.ParseItemState(st); err != nil {
				return fail("--state : %v", err)
			}
		}
	}
	return c, nil
}

// splitList coupe "a, b,,c" en ["a" "b" "c"] ; "" donne une liste vide.
func splitList(s string) []string {
	var out []string
	for v := range strings.SplitSeq(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	if out == nil {
		out = []string{}
	}
	return out
}
