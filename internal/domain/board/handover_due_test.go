package board_test

import (
	"slices"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/board"
)

func TestEvaluateHandover(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC)
	started := now.Add(-3 * time.Hour)
	cfg := board.DefaultHandoverDue()
	cases := []struct {
		name    string
		mod     func(f *board.HandoverFacts)
		due     bool
		canGo   bool
		reasons []board.HandoverReason
		blocked []board.HandoverBlock
		needed  int
		quiet   int
	}{
		{name: "chef jeune, contexte sous le seuil : pas due",
			mod: func(f *board.HandoverFacts) { f.ContextTokens = new(int64(55_000)) }, needed: 30, quiet: 180},
		{name: "contexte inconnu : pas due par ce motif",
			mod: func(f *board.HandoverFacts) {}, needed: 30, quiet: 180},
		{name: "juste sous le seuil : pas due",
			mod: func(f *board.HandoverFacts) { f.ContextTokens = new(int64(249_999)) }, needed: 30, quiet: 180},
		{name: "au seuil, Gabriel écrit à l'instant : due, retenue par le calme",
			mod: func(f *board.HandoverFacts) {
				f.ContextTokens = new(int64(250_000))
				f.LastHumanAt = now.Add(-time.Minute)
			},
			due: true, reasons: []board.HandoverReason{board.ReasonContext}, blocked: []board.HandoverBlock{board.BlockQuiet}, needed: 30, quiet: 1},
		{name: "au seuil, calme de 30 min : part",
			mod: func(f *board.HandoverFacts) {
				f.ContextTokens = new(int64(250_000))
				f.LastHumanAt = now.Add(-30 * time.Minute)
			},
			due: true, canGo: true, reasons: []board.HandoverReason{board.ReasonContext}, needed: 30, quiet: 30},
		{name: "281k : 19 min exigées (exemple de la conception), 7 constatées",
			mod: func(f *board.HandoverFacts) {
				f.ContextTokens = new(int64(281_000))
				f.LastHumanAt = now.Add(-7 * time.Minute)
			},
			due: true, reasons: []board.HandoverReason{board.ReasonContext}, blocked: []board.HandoverBlock{board.BlockQuiet}, needed: 19, quiet: 7},
		{name: "295k : 15 min exigées",
			mod: func(f *board.HandoverFacts) {
				f.ContextTokens = new(int64(295_000))
				f.LastHumanAt = now.Add(-15 * time.Minute)
			},
			due: true, canGo: true, reasons: []board.HandoverReason{board.ReasonContext}, needed: 15, quiet: 15},
		{name: "au plafond : calme nul, part à l'instant",
			mod: func(f *board.HandoverFacts) {
				f.ContextTokens = new(int64(340_000))
				f.LastHumanAt = now
			},
			due: true, canGo: true, reasons: []board.HandoverReason{board.ReasonContext}, needed: 0, quiet: 0},
		{name: "au-delà du plafond : calme nul",
			mod: func(f *board.HandoverFacts) {
				f.ContextTokens = new(int64(369_000))
				f.LastHumanAt = now
			},
			due: true, canGo: true, reasons: []board.HandoverReason{board.ReasonContext}, needed: 0, quiet: 0},
		{name: "âge seul, sans message de Gabriel : calme depuis le départ",
			mod: func(f *board.HandoverFacts) {
				f.StartedAt = now.Add(-9 * time.Hour)
				f.ContextTokens = new(int64(100_000))
			},
			due: true, canGo: true, reasons: []board.HandoverReason{board.ReasonAge}, needed: 30, quiet: 9 * 60},
		{name: "âge exactement 8 h : due",
			mod: func(f *board.HandoverFacts) { f.StartedAt = now.Add(-8 * time.Hour) },
			due: true, canGo: true, reasons: []board.HandoverReason{board.ReasonAge}, needed: 30, quiet: 8 * 60},
		{name: "âge et contexte : le plus petit calme exigé l'emporte",
			mod: func(f *board.HandoverFacts) {
				f.StartedAt = now.Add(-9 * time.Hour)
				f.ContextTokens = new(int64(340_000))
				f.LastHumanAt = now
			},
			due: true, canGo: true, reasons: []board.HandoverReason{board.ReasonAge, board.ReasonContext}, needed: 0, quiet: 0},
		{name: "compaction automatique : due sans calme",
			mod: func(f *board.HandoverFacts) {
				f.ContextTokens = new(int64(70_000))
				f.Compactions = 1
				f.LastHumanAt = now
			},
			due: true, canGo: true, reasons: []board.HandoverReason{board.ReasonCompaction}, needed: 0, quiet: 0},
		{name: "dernier message humain d'avant le départ : le calme se compte depuis le départ",
			mod: func(f *board.HandoverFacts) {
				f.ContextTokens = new(int64(250_000))
				f.LastHumanAt = started.Add(-time.Hour)
			},
			due: true, canGo: true, reasons: []board.HandoverReason{board.ReasonContext}, needed: 30, quiet: 180},
		{name: "pause complète retient une relève due",
			mod: func(f *board.HandoverFacts) {
				f.ContextTokens = new(int64(340_000))
				f.Pause = board.PauseFull
			},
			due: true, reasons: []board.HandoverReason{board.ReasonContext}, blocked: []board.HandoverBlock{board.BlockPauseFull}, needed: 0, quiet: 180},
		{name: "pause de démarrage ne retient pas",
			mod: func(f *board.HandoverFacts) {
				f.ContextTokens = new(int64(340_000))
				f.Pause = board.PauseStart
			},
			due: true, canGo: true, reasons: []board.HandoverReason{board.ReasonContext}, needed: 0, quiet: 180},
		{name: "relève échouée pour ce chef, relève ouverte et calme : tout est dit",
			mod: func(f *board.HandoverFacts) {
				f.ContextTokens = new(int64(250_000))
				f.LastHumanAt = now.Add(-time.Minute)
				f.FailedHandover, f.OpenHandover = true, true
			},
			due: true, reasons: []board.HandoverReason{board.ReasonContext},
			blocked: []board.HandoverBlock{board.BlockQuiet, board.BlockFailedHandover, board.BlockOpenHandover}, needed: 30, quiet: 1},
		{name: "pas due : rien ne la retient, même avec une relève ouverte",
			mod: func(f *board.HandoverFacts) {
				f.ContextTokens = new(int64(55_000))
				f.OpenHandover = true
			},
			needed: 30, quiet: 180},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := board.HandoverFacts{Now: now, StartedAt: started}
			c.mod(&f)
			v := board.EvaluateHandover(f, cfg)
			if v.Due != c.due || v.CanGo != c.canGo {
				t.Errorf("due %v canGo %v, attendu %v %v (%+v)", v.Due, v.CanGo, c.due, c.canGo, v)
			}
			if !slices.Equal(v.Reasons, c.reasons) {
				t.Errorf("motifs %v, attendu %v", v.Reasons, c.reasons)
			}
			if !slices.Equal(v.BlockedBy, c.blocked) {
				t.Errorf("retenue par %v, attendu %v", v.BlockedBy, c.blocked)
			}
			if v.QuietNeededMinutes != c.needed || v.QuietMinutes != c.quiet {
				t.Errorf("calme %d/%d, attendu %d/%d", v.QuietMinutes, v.QuietNeededMinutes, c.quiet, c.needed)
			}
		})
	}
}

func TestEvaluateHandoverCopiesFacts(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC)
	last := now.Add(-5 * time.Minute)
	v := board.EvaluateHandover(board.HandoverFacts{Now: now, StartedAt: now.Add(-152 * time.Minute),
		ContextTokens: new(int64(281_000)), Compactions: 0, LastHumanAt: last}, board.DefaultHandoverDue())
	if v.AgeMinutes != 152 || v.ContextTokens == nil || *v.ContextTokens != 281_000 || !v.LastHumanAt.Equal(last) {
		t.Errorf("%+v", v)
	}
	v = board.EvaluateHandover(board.HandoverFacts{Now: now, StartedAt: now.Add(-time.Hour)}, board.DefaultHandoverDue())
	if v.ContextTokens != nil || !v.LastHumanAt.IsZero() {
		t.Errorf("contexte inconnu et sans message humain : %+v", v)
	}
}

func TestHandoverDueConfigValidate(t *testing.T) {
	t.Parallel()
	if err := board.DefaultHandoverDue().Validate(); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(c *board.HandoverDueConfig){
		"plafond égal au seuil": func(c *board.HandoverDueConfig) { c.ContextCeiling = c.ContextThreshold },
		"plafond sous le seuil": func(c *board.HandoverDueConfig) { c.ContextCeiling = c.ContextThreshold - 1 },
		"seuil nul":             func(c *board.HandoverDueConfig) { c.ContextThreshold = 0 },
		"âge nul":               func(c *board.HandoverDueConfig) { c.Age = 0 },
		"calme négatif":         func(c *board.HandoverDueConfig) { c.Quiet = -time.Minute },
	}
	for name, mod := range bad {
		c := board.DefaultHandoverDue()
		mod(&c)
		if c.Validate() == nil {
			t.Errorf("%s : accepté", name)
		}
	}
}
