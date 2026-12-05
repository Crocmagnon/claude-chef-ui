// Package tokens mesure la dépense de tokens des sessions Claude Code : relevé par session, rôle et
// modèle, pondéré par les prix publics, et tours de relecture par PR.
package tokens

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Usage compte les tokens d'une ou de plusieurs requêtes.
type Usage struct {
	Input        int64 `json:"input"`
	Output       int64 `json:"output"`
	CacheWrite5m int64 `json:"cache_write_5m"`
	CacheWrite1h int64 `json:"cache_write_1h"`
	CacheRead    int64 `json:"cache_read"`
}

// Add additionne deux usages.
func (u Usage) Add(o Usage) Usage {
	return Usage{u.Input + o.Input, u.Output + o.Output, u.CacheWrite5m + o.CacheWrite5m,
		u.CacheWrite1h + o.CacheWrite1h, u.CacheRead + o.CacheRead}
}

// Prompt est la taille du prompt d'une requête : tout ce qui entre, cache compris.
func (u Usage) Prompt() int64 { return u.Input + u.CacheWrite5m + u.CacheWrite1h + u.CacheRead }

// Request est une réponse du modèle (une requête à l'API) et son usage.
type Request struct {
	Model string
	At    time.Time
	Usage Usage
	// Fast : requête en mode rapide, facturée au tarif rapide.
	Fast bool
}

// Transcript est ce qu'une session, ou un de ses sous-agents, a envoyé à l'API.
type Transcript struct {
	// Description : celle donnée au sous-agent ; vide pour la session elle-même.
	Description string
	Requests    []Request
}

// Session est une session et ses sous-agents.
type Session struct {
	ID string
	// Name : nom donné à la session (« chef », « review-12 ») ; vide si elle n'en a pas.
	Name      string
	Main      Transcript
	Subagents []Transcript
}

// Source lit les sessions dont une requête date d'après since. skipped décrit les fichiers
// illisibles, sautés : le relevé est alors incomplet.
type Source interface {
	Sessions(ctx context.Context, since time.Time) (sessions []Session, skipped []string, err error)
}

// Rôles : le rôle se déduit du nom de la session et de la description du sous-agent.
const (
	RoleChef      = "chef"
	RoleReviewer  = "relecteur"
	RoleWorker    = "worker"
	RoleSubagent  = "sous-agent"
	RoleUnnamed   = "sans-nom"
	reviewSession = "review-"
)

var (
	reviewWords = regexp.MustCompile(`(?i)\b(review|re-review|relecture|re-relecture|relire)\b`)
	prNumber    = regexp.MustCompile(`(?i)\bPR\s*#?(\d+)|#(\d+)`)
	// fixWords : un sous-agent qui corrige des retours de relecture n'est pas un relecteur.
	fixWords  = regexp.MustCompile(`(?i)^(fix|corrige|correct)`)
	sessionPR = regexp.MustCompile(`^review-(\d+)`)
)

// SessionRole donne le rôle d'une session d'après son nom et, pour une relecture « review-<n> », la
// PR qu'elle relit (0 sinon).
func SessionRole(name string) (role string, pr int) {
	switch {
	case name == "":
		return RoleUnnamed, 0
	case name == "chef" || strings.HasPrefix(name, "chef ("): // « chef (2) » : le chef relancé
		return RoleChef, 0
	case strings.HasPrefix(name, reviewSession):
		if m := sessionPR.FindStringSubmatch(name); m != nil {
			pr, _ = strconv.Atoi(m[1])
		}
		return RoleReviewer, pr
	}
	return RoleWorker, 0
}

// SubagentRole donne le rôle d'un sous-agent d'après sa description : « relecteur » si elle parle
// de relecture, avec la PR citée (0 si aucune).
func SubagentRole(description string) (role string, pr int) {
	if !reviewWords.MatchString(description) || fixWords.MatchString(description) {
		return RoleSubagent, 0
	}
	if m := prNumber.FindStringSubmatch(description); m != nil {
		pr, _ = strconv.Atoi(m[1] + m[2])
	}
	return RoleReviewer, pr
}

// Row est la dépense d'une session pour un rôle et un modèle.
type Row struct {
	SessionID string `json:"session_id"`
	Session   string `json:"session"`
	Role      string `json:"role"`
	Model     string `json:"model"`
	Requests  int    `json:"requests"`
	Usage     Usage  `json:"usage"`
	// Weighted : tokens pondérés par les prix publics, en dollars ; zéro si Priced est faux.
	Weighted float64 `json:"weighted_usd"`
	Priced   bool    `json:"priced"`
}

// Review est le relevé des tours de relecture d'une PR.
type Review struct {
	PR int `json:"pr"`
	// Rounds : sessions « review-<n> » et sous-agents de relecture citant la PR.
	Rounds int `json:"rounds"`
	// Unpriced : un modèle sans prix a travaillé sur cette PR, Weighted est incomplet.
	Unpriced bool    `json:"unpriced,omitempty"`
	Weighted float64 `json:"weighted_usd"`
}

// Total est une somme de lignes.
type Total struct {
	Requests int `json:"requests"`
	// Unpriced : une des lignes sommées n'a pas de prix, Weighted est alors incomplet.
	Unpriced bool    `json:"unpriced,omitempty"`
	Usage    Usage   `json:"usage"`
	Weighted float64 `json:"weighted_usd"`
}

// Report est le relevé sur la période.
type Report struct {
	Since   time.Time        `json:"since"`
	Rows    []Row            `json:"rows"`
	Roles   map[string]Total `json:"roles"`
	Models  map[string]Total `json:"models"`
	Reviews []Review         `json:"reviews"`
	Total   Total            `json:"total"`
	// Unpriced : modèles vus sans prix, comptés en tokens mais pas dans la pondération.
	Unpriced []string `json:"unpriced_models,omitempty"`
	// Skipped : fichiers illisibles, absents du relevé ; rempli par l'appelant d'après Source.
	Skipped []string `json:"skipped_files,omitempty"`
}

// Build tire le relevé des sessions, sur les requêtes datées d'après since.
func Build(sessions []Session, since time.Time) Report {
	rep := Report{Since: since, Rows: []Row{}, Roles: map[string]Total{}, Models: map[string]Total{}, Reviews: []Review{}}
	type key struct{ session, role, model string }
	rows := map[key]*Row{}
	reviews := map[int]*Review{}
	unpriced := map[string]bool{}

	addTranscript := func(s Session, t Transcript, role string, pr int, countRound bool) {
		var cost float64
		var seen, missing bool
		for _, r := range t.Requests {
			if r.At.Before(since) {
				continue
			}
			seen = true
			k := key{s.ID, role, r.Model}
			row, ok := rows[k]
			if !ok {
				row = &Row{SessionID: s.ID, Session: s.Name, Role: role, Model: r.Model}
				rows[k] = row
			}
			c, priced := Price(r.Model, r.Usage, r.Fast)
			row.Requests++
			row.Usage = row.Usage.Add(r.Usage)
			row.Weighted += c
			row.Priced = priced
			cost += c
			if !priced {
				unpriced[r.Model] = true
				missing = true
			}
		}
		if seen && role == RoleReviewer && pr > 0 {
			rv, ok := reviews[pr]
			if !ok {
				rv = &Review{PR: pr}
				reviews[pr] = rv
			}
			if countRound {
				rv.Rounds++
			}
			rv.Weighted += cost
			rv.Unpriced = rv.Unpriced || missing
		}
	}

	for _, s := range sessions {
		role, pr := SessionRole(s.Name)
		addTranscript(s, s.Main, role, pr, true)
		for _, sub := range s.Subagents {
			subRole, subPR := SubagentRole(sub.Description)
			if role == RoleReviewer && pr > 0 && subRole == RoleReviewer {
				// Le sous-agent d'une session « review-<n> » travaille pour le tour de la session.
				addTranscript(s, sub, subRole, pr, false)
				continue
			}
			addTranscript(s, sub, subRole, subPR, true)
		}
	}

	for _, row := range rows {
		rep.Rows = append(rep.Rows, *row)
		rep.Roles[row.Role] = addRow(rep.Roles[row.Role], *row)
		rep.Models[row.Model] = addRow(rep.Models[row.Model], *row)
		rep.Total = addRow(rep.Total, *row)
	}
	sort.Slice(rep.Rows, func(i, j int) bool {
		a, b := rep.Rows[i], rep.Rows[j]
		if a.Weighted != b.Weighted {
			return a.Weighted > b.Weighted
		}
		return a.SessionID+a.Role+a.Model < b.SessionID+b.Role+b.Model
	})
	for _, rv := range reviews {
		rep.Reviews = append(rep.Reviews, *rv)
	}
	sort.Slice(rep.Reviews, func(i, j int) bool { return rep.Reviews[i].PR < rep.Reviews[j].PR })
	for m := range unpriced {
		rep.Unpriced = append(rep.Unpriced, m)
	}
	sort.Strings(rep.Unpriced)
	return rep
}

func addRow(t Total, r Row) Total {
	return Total{t.Requests + r.Requests, t.Unpriced || !r.Priced, t.Usage.Add(r.Usage), t.Weighted + r.Weighted}
}
