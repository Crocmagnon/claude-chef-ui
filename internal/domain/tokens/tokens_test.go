package tokens

import (
	"math"
	"testing"
	"time"
)

func TestSessionRole(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, role string
		pr         int
	}{
		{"", RoleUnnamed, 0},
		{"chef", RoleChef, 0},
		{"chef-ui", RoleWorker, 0},
		{"review-57", RoleReviewer, 57},
		{"review-batch", RoleReviewer, 0},
		{"review-44b", RoleReviewer, 44},
		{"chef (2)", RoleChef, 0},
		{"sf-tokens", RoleWorker, 0},
	} {
		if role, pr := SessionRole(tc.name); role != tc.role || pr != tc.pr {
			t.Errorf("SessionRole(%q) = %s, %d ; attendu %s, %d", tc.name, role, pr, tc.role, tc.pr)
		}
	}
}

func TestSubagentRole(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		desc, role string
		pr         int
	}{
		{"Relecture indépendante PR #31", RoleReviewer, 31},
		{"Review dotfiles PR #19", RoleReviewer, 19},
		{"Review reader-kobo doc PR 67", RoleReviewer, 67},
		{"Re-relecture PR #9", RoleReviewer, 9},
		{"Review Task 2 (spec + quality)", RoleReviewer, 0},
		{"Implement task 3", RoleSubagent, 0},
		{"Fix Task 4 review findings", RoleSubagent, 0},
	} {
		if role, pr := SubagentRole(tc.desc); role != tc.role || pr != tc.pr {
			t.Errorf("SubagentRole(%q) = %s, %d ; attendu %s, %d", tc.desc, role, pr, tc.role, tc.pr)
		}
	}
}

func TestPrice(t *testing.T) {
	t.Parallel()
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-9 }
	// Opus 5.5 : 1M d'entrée à 4, 1M de sortie à 20, 1M d'écriture 5 min à 5, 1M d'écriture 1 h à 8, 1M de lecture à 0,20.
	u := Usage{Input: 1e6, Output: 1e6, CacheWrite5m: 1e6, CacheWrite1h: 1e6, CacheRead: 1e6}
	if c, ok := Price("claude-opus-5-5", u, false); !ok || !near(c, 4+20+5+8+0.20) {
		t.Errorf("Opus 5.5 : %v, %v", c, ok)
	}
	// Haiku 5.5 : le tarif dépend de la taille du prompt de la requête, cache compris.
	short := Usage{Input: 1000, Output: 1000, CacheRead: 99_000}
	if c, _ := Price("claude-haiku-5-5", short, false); !near(c, (1000*0.10+1000*0.50+99_000*0.01)/1e6) {
		t.Errorf("Haiku court : %v", c)
	}
	long := Usage{Input: 1000, Output: 1000, CacheRead: 99_001}
	if c, _ := Price("claude-haiku-5-5", long, false); !near(c, (1000*0.50+1000*2.50+99_001*0.05)/1e6) {
		t.Errorf("Haiku long : %v", c)
	}
	// Mode rapide : le double sur Opus 5.5 (8 $ / 40 $), sans effet sur un modèle qui n'en a pas.
	if c, _ := Price("claude-opus-5-5", Usage{Input: 1e6, Output: 1e6}, true); !near(c, 2*(4+20)) {
		t.Errorf("Opus rapide : %v", c)
	}
	if c, _ := Price("claude-sonnet-5-5", Usage{Input: 1e6}, true); !near(c, 2) {
		t.Errorf("Sonnet n'a pas de mode rapide : %v", c)
	}
	if _, ok := Price("claude-futur-9", u, false); ok {
		t.Error("un modèle inconnu n'a pas de prix")
	}
}

func TestBuild(t *testing.T) {
	t.Parallel()
	since := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	in, old := since.Add(time.Hour), since.Add(-time.Hour)
	req := func(model string, at time.Time, out int64) Request {
		return Request{Model: model, At: at, Usage: Usage{Output: out}}
	}
	sessions := []Session{
		{ID: "aaaaaaaa", Name: "chef", Main: Transcript{Requests: []Request{
			req("claude-opus-5-5", in, 1000), req("claude-opus-5-5", in, 1000), req("claude-opus-5-5", old, 5000)}},
			Subagents: []Transcript{
				{Description: "Relecture PR #7", Requests: []Request{req("claude-sonnet-5-5", in, 1000)}},
				{Description: "Relecture PR #7 tour 2", Requests: []Request{req("claude-sonnet-5-5", in, 1000)}},
				{Description: "Review PR #8", Requests: []Request{req("claude-sonnet-5-5", old, 1000)}},
			}},
		{ID: "bbbbbbbb", Name: "review-7", Main: Transcript{Requests: []Request{req("claude-mystere", in, 10)}},
			// Dans une session « review-7 », le sous-agent travaille pour son tour : ni tour de plus, ni PR 8.
			Subagents: []Transcript{{Description: "Relecture PR #8", Requests: []Request{req("claude-sonnet-5-5", in, 1000)}}}},
	}
	rep := Build(sessions, since)

	if got := rep.Roles[RoleChef]; got.Requests != 2 || got.Usage.Output != 2000 {
		t.Errorf("chef : %+v (la requête d'avant since doit être ignorée)", got)
	}
	if len(rep.Reviews) != 1 || rep.Reviews[0].PR != 7 || rep.Reviews[0].Rounds != 3 {
		t.Errorf("relectures : %+v (PR 7 : 2 sous-agents + la session review-7 ; la PR 8 est hors période)", rep.Reviews)
	}
	if !rep.Reviews[0].Unpriced || !rep.Total.Unpriced || rep.Roles[RoleChef].Unpriced {
		t.Errorf("l'absence de prix doit se voir sur la PR 7 (session review-7) et le total, pas sur le chef : %+v", rep)
	}
	if rep.Total.Requests != 6 {
		t.Errorf("total : %d requêtes", rep.Total.Requests)
	}
	wantCost := 2000*20.0/1e6 + 3000*10.0/1e6
	if math.Abs(rep.Total.Weighted-wantCost) > 1e-12 {
		t.Errorf("pondéré : %v, attendu %v", rep.Total.Weighted, wantCost)
	}
	if len(rep.Unpriced) != 1 || rep.Unpriced[0] != "claude-mystere" {
		t.Errorf("sans prix : %v", rep.Unpriced)
	}
	if rep.Rows[0].Weighted < rep.Rows[len(rep.Rows)-1].Weighted {
		t.Error("les lignes doivent être triées de la plus chère à la moins chère")
	}
}
