package board

// BlockerRule : une des quatre règles dont la fausseté tient le chef éveillé. Le nom Rule est déjà
// pris par la collection des règles.
type BlockerRule string

const (
	BlockerUnattended     BlockerRule = "unattended"      // règle 1
	BlockerPRsClosed      BlockerRule = "prs-closed"      // règle 2
	BlockerSessionWaiting BlockerRule = "session-waiting" // règle 3
	BlockerPointUntriaged BlockerRule = "point-untriaged" // règle 4
)

// Les situations, montrées au chef et sur la page.
const (
	SituationNoAssignee     = "sans session assignée"
	SituationStopped        = "session arrêtée"
	SituationDone           = "session finie"
	SituationHold           = "session en hold sans relecteur ni point"
	SituationIdle           = "session au repos sans relecteur ni point"
	SituationIdleLineRun    = "session au repos, ligne en run"
	SituationBlockedNoPoint = "session bloquée sans point"
	SituationYouNoPoint     = "session t'attend sans point"
	SituationUntriaged      = "point sans priorité"
)

// Finding : une règle fausse. Subject : la carte (règles 1 et 2), le nom de la ligne de session
// (règle 3), le point (règle 4). Item : la carte concernée, vide sans carte.
type Finding struct {
	Rule          BlockerRule
	Subject, Item ID
	Situation     string
}

// BlockerCheck : ce qu'une vérification a jugé. UnjudgedRules : règles non jugées en entier (vue
// inconnue) ; UnjudgedItems : cartes dont la règle 2 n'est pas jugée (une PR d'état inconnu).
type BlockerCheck struct {
	Found         []Finding
	UnjudgedRules []BlockerRule
	UnjudgedItems []ID
}

// PRsInProgress : les PR des cartes en conception, construction ou relecture, les seules que la
// forge doit lire.
func PRsInProgress(s Snapshot) []string {
	var urls []string
	for _, it := range s.Items {
		if needsAssignee(it.State) {
			urls = append(urls, it.PRs...)
		}
	}
	return urls
}

// Blockers juge les quatre règles sur l'instantané du tableau, le rattachement des sessions et
// l'état des PR (une PR absente de prs est d'état inconnu). Fonction pure : elle n'ouvre rien.
func Blockers(s Snapshot, j Joined, prs map[string]PRState) BlockerCheck {
	var out BlockerCheck
	judgeUnattended(s, j, &out)
	judgePRs(s, prs, &out)
	judgeSessionsWaiting(s, j, &out)
	for _, p := range s.Points {
		if p.Open && p.Priority == 0 {
			out.Found = append(out.Found, Finding{BlockerPointUntriaged, p.ID, p.Item, SituationUntriaged})
		}
	}
	return out
}

// Règle 1 : une carte en cours sans personne qui agit.
func judgeUnattended(s Snapshot, j Joined, out *BlockerCheck) {
	if !j.Known {
		out.UnjudgedRules = append(out.UnjudgedRules, BlockerUnattended)
		return
	}
	if s.Chef.Pause == PauseFull {
		return
	}
	for _, it := range s.Items {
		if !needsAssignee(it.State) {
			continue
		}
		a, found := j.Assignee(it)
		if found && assigneeActs(a) || len(j.Reviewers(it)) > 0 || pointCovers(s.Points, it) {
			continue
		}
		out.Found = append(out.Found, Finding{BlockerUnattended, it.ID, it.ID, unattendedSituation(it, a, found)})
	}
}

// assigneeActs : l'assignée travaille, ou attend quelqu'un d'une façon que la règle 3 juge.
func assigneeActs(a Entry) bool {
	switch a.State {
	case EntryBlocked, EntryYou:
		return true
	case EntryRun:
		return a.Session == nil || a.Session.Status == "busy"
	case EntryStopped, EntryDone, EntryHold, EntryIdle:
	}
	return false
}

// pointCovers : un point ouvert est posé sur la carte ou par sa session assignée.
func pointCovers(points []Point, it Item) bool {
	for _, p := range points {
		if !p.Open {
			continue
		}
		if p.Item == it.ID || it.Assignee != "" && p.Session == it.Assignee ||
			p.SessionID != "" && p.SessionID == it.AssigneeID {
			return true
		}
	}
	return false
}

func unattendedSituation(it Item, a Entry, found bool) string {
	switch {
	case it.AssigneeID == "":
		return SituationNoAssignee
	case !found || a.State == EntryStopped:
		return SituationStopped
	case a.State == EntryDone:
		return SituationDone
	case a.State == EntryHold:
		return SituationHold
	case a.State == EntryRun:
		return SituationIdleLineRun
	}
	return SituationIdle
}

// Règle 2 : toutes les PR d'une carte en cours sont closes. Une carte sortie de l'état « en cours »
// est jugée sans rien trouver : son épisode se ferme par la synchronisation.
func judgePRs(s Snapshot, prs map[string]PRState, out *BlockerCheck) {
	for _, it := range s.Items {
		if !needsAssignee(it.State) {
			continue
		}
		unknown := false
		for _, u := range it.PRs {
			if prs[u] == PRUnknown {
				unknown = true
			}
		}
		if unknown {
			out.UnjudgedItems = append(out.UnjudgedItems, it.ID)
			continue
		}
		for _, c := range prContradictions(it, prs) {
			out.Found = append(out.Found, Finding{BlockerPRsClosed, it.ID, it.ID, c.Text})
		}
	}
}

// Règle 3 : une session bloquée ou qui attend Gabriel, qu'aucun point ne nomme.
func judgeSessionsWaiting(s Snapshot, j Joined, out *BlockerCheck) {
	if !j.Known {
		out.UnjudgedRules = append(out.UnjudgedRules, BlockerSessionWaiting)
		return
	}
	for _, e := range j.Live {
		if e.Line == nil || e.State != EntryBlocked && e.State != EntryYou || pointNames(s.Points, e) {
			continue
		}
		sit := SituationYouNoPoint
		if e.State == EntryBlocked {
			sit = SituationBlockedNoPoint
		}
		out.Found = append(out.Found, Finding{BlockerSessionWaiting, e.Line.Name, e.Line.Item, sit})
	}
}

func pointNames(points []Point, e Entry) bool {
	for _, p := range points {
		if p.Open && (p.Session == string(e.Line.Name) || e.Carries(p.SessionID)) {
			return true
		}
	}
	return false
}
