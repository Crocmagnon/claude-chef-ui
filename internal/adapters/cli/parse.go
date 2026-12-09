// Package cli porte la ligne de commande chef-board : lecture des arguments, appel du domaine,
// sorties texte et JSON.
package cli

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

// Command est une ligne de commande lue et vérifiée dans sa forme ; les valeurs, elles, sont
// validées par le domaine.
type Command struct {
	// Object : point, session, resource, note, done, rule, project, friction, item, chef,
	// list ou get. Verb a deux mots pour les PR d'une carte : "pr add".
	Object, Verb string
	ID           string
	// State, URL et Rank : les arguments de item move (l'état), item pr add (l'URL) et item rank.
	State, URL string
	Rank       int
	// Collection de list et get.
	Collection string
	// Priority de point priority.
	Priority int
	As       string
	// Values garde les options à valeur données, par nom sans "--" : une option donnée vide
	// ("--word ''") y est, une option absente n'y est pas.
	Values map[string]string
	Queue  *[]board.ID
	// Stdin nomme l'option dont la valeur ("-") se lit sur l'entrée standard.
	Stdin string
	// Upto de point forwarded et de gesture done ; Interval de wait board, Quiet
	// de wait board (0 : celui par défaut).
	Upto     int
	Interval time.Duration
	// SessionLimit de chef set ; nil : option absente.
	SessionLimit *int
	Quiet        time.Duration
	// Due : list items --due, les cartes dont l'échéance est atteinte.
	JSON, Open, Today, Checked, Due, Resume, Pending bool
	// Listed : blocker done --listed (la passe : les épisodes lus dans list blockers --open).
	Listed bool
	// BlockerIDs : les identifiants de blocker done (liste) et de blocker note (un seul).
	BlockerIDs []int64
}

type spec struct {
	usage string
	// args nomme les arguments sans option, dans l'ordre : id, collection, priority, file.
	args     []string
	values   []string
	required []string
	bools    []string
	// removed : options retirées, avec ce qui les remplace.
	removed map[string]string
}

// stdinTexts : les options de texte libre, seules à pouvoir se lire sur l'entrée standard.
var stdinTexts = []string{"title", "context", "where", "outcome", "label", "now", "note", "text", "when",
	"given", "word", "reminders", "phase"}

// argNames : le nom des arguments sans option dans les messages.
var argNames = map[string]string{"collection": "collection", "priority": "priorité",
	"state": "état", "url": "URL", "rank": "rang"}

// minWaitInterval : sous cette durée, la sonde de la base ne ferait que la charger.
const minWaitInterval = 100 * time.Millisecond

// TODO: retirer le 09/01/2027 byItems, stepsRemoved, waitRepliesRemoved, laterRemoved et les
// options retirées des specs (removed) : ces messages ont guidé les agents pendant la transition,
// un mois après la phase 5 du plan qualité ils ne servent plus. importRemoved reste : il dit
// comment importer depuis l'ancien artifact.

// byItems remplace l'avancement, les textes « fait » et « reste » et le « next » d'un projet.
const byItems = "les cartes du backlog les remplacent : chef-board item add|move|set… (fait/total se calcule sur les cartes)"

// stepsRemoved est le message de project step, retiré avec les étapes.
const stepsRemoved = "project step est retiré : les cartes du backlog remplacent les étapes de projet " +
	"(chef-board item add|move|set|rm…, chef-board list items --project <projet>)"

// waitRepliesRemoved est le message de wait replies, que wait board remplace.
const waitRepliesRemoved = "wait replies est retirée : wait board la remplace (réponses de Gabriel et gestes de la page)"

// importRemoved est le message d'import, friction import et chef handover seed.
const importRemoved = "import, friction import et chef handover seed sont retirés : ils ne servaient qu'à la bascule " +
	"depuis l'ancien artifact ; pour importer, installe v0.15.0, importe, puis remets à jour (docs/install.md)"

// laterRemoved est le message de later, list later et get later.
const laterRemoved = "« Plus tard » est retiré : ses entrées sont des cartes du backlog " +
	"(chef-board item add|set <id> --waiting … --due AAAA-MM-JJ, chef-board list items --due)"

var collections = []string{"points", "sessions", "resources", "notes", "done", "rules", "projects",
	"frictions", "items", "gestures", "blockers", "chef"}

var specs = map[string]spec{
	"point open": {
		usage:    "point open <id> --as <session> --kind <question|decision|approval|pr|trial> --title … --context … [--where …] [--session-id …] [--session <nom>] [--item <carte>]",
		args:     []string{"id"},
		values:   []string{"as", "kind", "title", "context", "where", "session-id", "session", "item"},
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
		usage:    "point edit <id> --as <session> [--title …] [--context …] [--where …] [--item <carte> (\"\" le détache)]",
		args:     []string{"id"},
		values:   []string{"as", "title", "context", "where", "item"},
		required: []string{"as"},
	},
	"point forwarded": {
		usage:    "point forwarded <id> --upto <n> --as chef (marque transmises les réponses de position < n, celles que wait board a rendues)",
		args:     []string{"id"},
		values:   []string{"upto", "as"},
		required: []string{"upto", "as"},
	},
	"wait board": {
		usage: "wait board [--interval <durée>] [--quiet <durée>] (attend une réponse de Gabriel ou un geste de la page, " +
			"une fois la page calme depuis --quiet (15s par défaut), et les écrit en JSON ; Ctrl-C l'arrête ; " +
			"rend aussi les épisodes de blocage dus (le chef les marque par blocker done))",
		values:  []string{"interval", "quiet"},
		removed: map[string]string{"blockers": "les blocages sont toujours rendus"},
	},
	"blocker done": {
		usage: "blocker done <id>[,<id>…] [--listed] --as chef (marque traités les épisodes de blocage d'id donnés, ceux que wait board a rendus ; " +
			"--listed, pour la passe : ceux de list blockers --open, que tu as lus dans la liste)",
		args:     []string{"id"},
		values:   []string{"as"},
		bools:    []string{"listed"},
		required: []string{"as"},
	},
	"blocker note": {
		usage:    "blocker note <id> --text <texte|-> --as chef (pose ta note sur un épisode ouvert et le marque traité)",
		args:     []string{"id"},
		values:   []string{"text", "as"},
		required: []string{"text", "as"},
	},
	"gesture done": {
		usage:    "gesture done --upto <id> --as chef (marque traités les gestes d'id <= n, ceux que wait board a rendus)",
		values:   []string{"upto", "as"},
		required: []string{"upto", "as"},
	},
	"gesture hold": {
		usage:    "gesture hold <id> --as chef (marque traité et retenu un renvoi non traité, pendant une pause complète)",
		args:     []string{"id"},
		values:   []string{"as"},
		required: []string{"as"},
	},
	"gesture release": {
		usage:    "gesture release <id> --as chef (efface la mention « retenu », le renvoi étant transmis à la reprise)",
		args:     []string{"id"},
		values:   []string{"as"},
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
		usage:   "project set <id> [--title …] [--repo …] [--phase …]",
		args:    []string{"id"},
		values:  []string{"title", "repo", "phase"},
		removed: map[string]string{"progress": byItems, "done-text": byItems, "left": byItems, "next": byItems},
	},
	"project rm": {usage: "project rm <id>", args: []string{"id"}},
	"friction add": {
		usage:    "friction add <id> --as <session> --text … [--at <RFC 3339 ou AAAA-MM-JJ>]",
		args:     []string{"id"},
		values:   []string{"as", "text", "at"},
		required: []string{"as", "text"},
	},
	"friction rm": {usage: "friction rm <id>", args: []string{"id"}},
	"item add": {
		usage:    "item add <id> --project <projet> --title … [--text …] [--waiting …] [--due AAAA-MM-JJ] [--state validate] [--requested \"<date et circonstance>\"] --as <session> (naît à valider, en haut de la colonne ; --requested, réservé à --as chef, pour une tâche que Gabriel a demandée explicitement dans le chat : la carte naît prête, la mention reste sur la carte et sur la page ; jamais à l'initiative du chef)",
		args:     []string{"id"},
		values:   []string{"project", "title", "text", "waiting", "due", "state", "requested", "as"},
		required: []string{"project", "title", "as"},
	},
	"item set": {
		usage:    "item set <id> [--title …] [--text …] [--waiting …] [--due AAAA-MM-JJ] [--assignee <session>] [--more-prs true|false] --as <session> (--waiting : ce qu'attend la carte, \"\" la lève ; --assignee : le chef, en design, build ou review ; --more-prs true : d'autres PR à venir, coupe l'alerte « PR fusionnée » jusqu'à la prochaine `item pr add`)",
		args:     []string{"id"},
		values:   []string{"title", "text", "waiting", "due", "assignee", "more-prs", "as"},
		required: []string{"as"},
	},
	"item status": {
		usage:    "item status <id> --text <texte|-> --as <session> (le dernier état, réécrit en entier ; \"\" l'efface)",
		args:     []string{"id"},
		values:   []string{"text", "as"},
		required: []string{"text", "as"},
	},
	"item move": {
		usage: "item move <id> <validate|ready|design|build|review|trial|done|dropped> --as <session> [--assignee <session>] [--note …] " +
			"(trial → build, un renvoi : --note obligatoire ; par le chef ou la session assignée sur un retour de Gabriel, jamais à leur initiative)",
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
		usage:  "chef set [--word …] [--checked] [--session-id …] [--reminders …] [--pause start|full | --resume] [--session-limit <n>]",
		values: []string{"word", "session-id", "reminders", "pause", "session-limit"},
		bools:  []string{"checked", "resume"},
	},
	"chef handover ready": {
		usage:    "chef handover ready --text … --as chef (la passation du chef pour le suivant ; --text - la lit sur l'entrée standard)",
		values:   []string{"text", "as"},
		required: []string{"text", "as"},
	},
	"chef handover status": {
		usage: "chef handover status [--json] (la relève ouverte, ou la dernière si elle a échoué)",
		bools: []string{"json"},
	},
	"chef handover due": {
		usage: "chef handover due [--json] (la relève du chef est-elle due, et peut-elle partir : âge, taille du contexte, compaction, calme)",
		bools: []string{"json"},
	},
	"list": {
		usage:  "list <collection> [--open] [--today] [--project <projet>] [--state <état>] [--due] [--pending] [--json] (--project, --state et --due, échéance atteinte : list items ; --pending, gestes non traités : list gestures)",
		args:   []string{"collection"},
		values: []string{"project", "state"},
		bools:  []string{"open", "today", "due", "pending", "json"},
	},
	"get": {
		usage: "get <collection> <id> [--json] (get chef et get handover, sans id : la dernière passation reprise)",
		args:  []string{"collection", "id"},
		bools: []string{"json"},
	},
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
	b.WriteString("Collections : " + strings.Join(collections, ", ") + " (get seulement : handover). Un texte \"-\" se lit sur l'entrée standard (un seul par commande).")
	return b.String()
}

// oneWordKeys : les seules commandes d'un mot. "point open" donné en un seul argument ne doit pas
// trouver sa clé.
var oneWordKeys = []string{"list", "get"}

// threeWordKeys : les commandes dont le verbe a deux mots (item pr add, chef handover ready).
var threeWordKeys = []string{"item pr", "chef handover"}

// removedObjects et removedKeys : les commandes retirées, avec ce qui les remplace.
var (
	removedObjects = map[string]string{"later": laterRemoved, "import": importRemoved}
	removedKeys    = map[string]string{"wait replies": waitRepliesRemoved, "project step": stepsRemoved,
		"friction import": importRemoved, "chef handover seed": importRemoved}
)

func Parse(args []string) (Command, error) {
	c, key, rest, err := resolveKey(args)
	if err != nil {
		return Command{}, err
	}
	sp, ok := specs[key]
	if !ok {
		return Command{}, fmt.Errorf("commande inconnue : %q\n%s", key, Usage())
	}
	if err := parseWith(&c, sp, key, rest); err != nil {
		return Command{}, fmt.Errorf("%w\nusage : chef-board %s", err, sp.usage)
	}
	return c, nil
}

// resolveKey lit la clé de la commande (« list », « point open », « item pr add ») et rend les
// arguments qui la suivent.
func resolveKey(args []string) (c Command, key string, rest []string, err error) {
	if len(args) == 0 {
		return c, "", nil, errors.New("commande manquante\n" + Usage())
	}
	if msg, ok := removedObjects[args[0]]; ok {
		return c, "", nil, errors.New(msg)
	}
	if len(args) > 1 && slices.Contains(oneWordKeys, args[0]) && args[1] == "later" {
		return c, "", nil, errors.New(laterRemoved)
	}
	c = Command{Object: args[0], Values: map[string]string{}}
	key, rest = c.Object, args[1:]
	if !slices.Contains(oneWordKeys, key) {
		if !startsWithWord(rest) {
			return c, "", nil, fmt.Errorf("commande inconnue ou incomplète : %q\n%s", c.Object, Usage())
		}
		c.Verb, key, rest = rest[0], key+" "+rest[0], rest[1:]
	}
	if slices.Contains(threeWordKeys, key) {
		if !startsWithWord(rest) {
			return c, "", nil, fmt.Errorf("commande incomplète : %q\n%s", key, Usage())
		}
		c.Verb, key, rest = c.Verb+" "+rest[0], key+" "+rest[0], rest[1:]
	}
	if msg, ok := removedKeys[key]; ok {
		return c, "", nil, errors.New(msg)
	}
	return c, key, rest, nil
}

func startsWithWord(rest []string) bool {
	return len(rest) > 0 && !strings.HasPrefix(rest[0], "-")
}

// parseWith lit les options et les arguments d'une commande dont la spec est connue. Ses erreurs
// n'ont pas l'usage, que Parse leur ajoute.
func parseWith(c *Command, sp spec, key string, rest []string) error {
	positional, err := scanOptions(c, sp, rest)
	if err != nil {
		return err
	}
	if err := bindOptions(c, sp); err != nil {
		return err
	}
	if err := bindArgs(c, sp, key, positional); err != nil {
		return err
	}
	return crossChecks(c, key)
}

// flags rend le champ de chaque option booléenne.
func (c *Command) flags() map[string]*bool {
	return map[string]*bool{"json": &c.JSON, "open": &c.Open, "today": &c.Today, "due": &c.Due,
		"pending": &c.Pending, "checked": &c.Checked, "resume": &c.Resume, "listed": &c.Listed}
}

// scanOptions range les options données dans c, booléens dans leur champ, les autres dans Values,
// et rend les arguments sans option.
func scanOptions(c *Command, sp spec, rest []string) ([]string, error) {
	var positional []string
	flags := c.flags()
	for i := 0; i < len(rest); i++ {
		tok := rest[i]
		if !strings.HasPrefix(tok, "--") {
			positional = append(positional, tok)
			continue
		}
		name, value, hasValue := strings.Cut(tok[2:], "=")
		if instead, ok := sp.removed[name]; ok {
			return nil, fmt.Errorf("--%s retirée : %s", name, instead)
		}
		switch {
		case slices.Contains(sp.bools, name):
			if hasValue {
				return nil, fmt.Errorf("--%s ne prend pas de valeur", name)
			}
			*flags[name] = true
		case slices.Contains(sp.values, name):
			if !hasValue {
				i++
				var err error
				if value, err = sp.followingValue(name, rest, i); err != nil {
					return nil, err
				}
			}
			if err := c.setValue(name, value); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("option inconnue : --%s", name)
		}
	}
	return positional, nil
}

// followingValue rend rest[i], la valeur de --name donnée dans l'argument suivant.
func (sp spec) followingValue(name string, rest []string, i int) (string, error) {
	if i == len(rest) {
		return "", fmt.Errorf("--%s attend une valeur", name)
	}
	value := rest[i]
	// "--word --checked" : la valeur oubliée avalerait l'option suivante.
	if next, ok := strings.CutPrefix(value, "--"); ok {
		next, _, _ = strings.Cut(next, "=")
		if slices.Contains(sp.values, next) || slices.Contains(sp.bools, next) {
			return "", fmt.Errorf("--%s attend une valeur, lu l'option %s ; pour une valeur qui commence par --, écris --%s=<valeur>",
				name, value, name)
		}
	}
	return value, nil
}

func (c *Command) setValue(name, value string) error {
	if _, dup := c.Values[name]; dup {
		return fmt.Errorf("--%s donnée deux fois", name)
	}
	if value == "-" {
		if !slices.Contains(stdinTexts, name) {
			return fmt.Errorf("--%s ne se lit pas sur l'entrée standard : seuls les textes (%s) le peuvent",
				name, strings.Join(stdinTexts, ", "))
		}
		if c.Stdin != "" {
			return fmt.Errorf("--%s et --%s lisent toutes deux l'entrée standard : une seule par commande", c.Stdin, name)
		}
		c.Stdin = name
	}
	c.Values[name] = value
	return nil
}

// typedOptions : les options qui quittent Values pour un champ typé, dans l'ordre de leurs
// contrôles.
var typedOptions = []struct {
	name string
	bind func(c *Command, v string) error
}{
	{"upto", func(c *Command, v string) error {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return fmt.Errorf("--upto %q : entier à partir de 0 attendu", v)
		}
		c.Upto = n
		return nil
	}},
	{"session-limit", func(c *Command, v string) error {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("--session-limit %q : entier attendu", v)
		}
		c.SessionLimit = new(n)
		return nil
	}},
	{"interval", func(c *Command, v string) error {
		d, err := time.ParseDuration(v)
		if err != nil || d < minWaitInterval {
			return fmt.Errorf("--interval %q : durée d'au moins %s attendue (2s, 500ms…)", v, minWaitInterval)
		}
		c.Interval = d
		return nil
	}},
	{"quiet", func(c *Command, v string) error {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return fmt.Errorf("--quiet %q : durée positive attendue (15s, 10s…)", v)
		}
		c.Quiet = d
		return nil
	}},
	{"as", func(c *Command, v string) error {
		c.As = v
		return nil
	}},
	{"queue", func(c *Command, v string) error {
		q := []board.ID{}
		for _, s := range splitList(v) {
			q = append(q, board.ID(s))
		}
		c.Queue = &q
		return nil
	}},
}

// bindOptions contrôle les options obligatoires et la pause, puis passe les options typées dans
// leur champ.
func bindOptions(c *Command, sp spec) error {
	for _, name := range sp.required {
		if _, ok := c.Values[name]; !ok {
			return fmt.Errorf("--%s manquante", name)
		}
	}
	if p, ok := c.Values["pause"]; ok {
		if c.Resume {
			return errors.New("--pause et --resume s'excluent")
		}
		if p != string(board.PauseStart) && p != string(board.PauseFull) {
			return fmt.Errorf("--pause %q : start ou full ; --resume lève la pause", p)
		}
	}
	for _, o := range typedOptions {
		v, ok := c.Values[o.name]
		if !ok {
			continue
		}
		if err := o.bind(c, v); err != nil {
			return err
		}
		delete(c.Values, o.name)
	}
	return nil
}

// bindArgs range les arguments sans option dans leur champ.
func bindArgs(c *Command, sp spec, key string, positional []string) error {
	need := sp.args
	if key == "get" && len(positional) > 0 && (positional[0] == "chef" || positional[0] == "handover") {
		need = need[:1] // meta/chef n'a pas d'identifiant
	}
	if slices.ContainsFunc(positional, func(p string) bool { return p == "-db" || strings.HasPrefix(p, "-db=") }) {
		return fmt.Errorf("-db se place avant la commande : chef-board -db <base> %s …", key)
	}
	if len(positional) > len(need) {
		return fmt.Errorf("argument en trop : %q", positional[len(need)])
	}
	for i, name := range need {
		if i >= len(positional) {
			if name == "id" {
				return errors.New("identifiant manquant")
			}
			return fmt.Errorf("argument <%s> manquant", argNames[name])
		}
		if err := bindArg(c, key, name, positional[i]); err != nil {
			return err
		}
	}
	return nil
}

func bindArg(c *Command, key, name, v string) error {
	switch name {
	case "id":
		c.ID = v
	case "collection":
		if !slices.Contains(collections, v) && (key != "get" || v != "handover") {
			return fmt.Errorf("collection inconnue : %q (collections : %s)", v, strings.Join(collections, ", "))
		}
		c.Collection = v
	case "priority":
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("priorité invalide : %q (de 1 à 3)", v)
		}
		c.Priority = n
	case "state":
		c.State = v
	case "url":
		c.URL = v
	case "rank":
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("rang invalide : %q (un entier, à partir de 1)", v)
		}
		c.Rank = n
	}
	return nil
}

// listOnly : les options de list qui ne valent que pour certaines collections, dans l'ordre de
// leurs contrôles.
var listOnly = []struct {
	option      string
	collections []string
}{
	{"open", []string{"points", "blockers"}},
	{"today", []string{"done"}},
	{"pending", []string{"gestures"}},
	{"due", []string{"items"}},
	{"project", []string{"items"}},
	{"state", []string{"items"}},
}

// crossChecks contrôle ce qui lie plusieurs options ou arguments entre eux.
func crossChecks(c *Command, key string) error {
	if c.Object == "blocker" {
		ids, err := parseBlockerIDs(c.ID)
		if err != nil || (c.Verb == "note" && len(ids) != 1) {
			return fmt.Errorf("blocage %q : des identifiants entiers à partir de 1, séparés par des virgules (chef-board list blockers)", c.ID)
		}
		c.BlockerIDs = ids
	}
	if key != "list" {
		return nil
	}
	flags := c.flags()
	for _, o := range listOnly {
		given := false
		if p, ok := flags[o.option]; ok {
			given = *p
		} else {
			_, given = c.Values[o.option]
		}
		if given && !slices.Contains(o.collections, c.Collection) {
			return fmt.Errorf("--%s ne vaut que pour list %s", o.option, strings.Join(o.collections, " ou list "))
		}
	}
	if st, ok := c.Values["state"]; ok {
		if _, err := board.ParseItemState(st); err != nil {
			return fmt.Errorf("--state : %w", err)
		}
	}
	return nil
}

// parseBlockerIDs lit « 3,5 » : des entiers à partir de 1.
func parseBlockerIDs(s string) ([]int64, error) {
	var ids []int64
	for part := range strings.SplitSeq(s, ",") {
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil || n < 1 {
			return nil, fmt.Errorf("identifiant %q", part)
		}
		ids = append(ids, n)
	}
	return ids, nil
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
