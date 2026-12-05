package tokens

// price : dollars par million de tokens, d'après la page de prix d'Anthropic
// (https://platform.claude.com/docs/en/about-claude/pricing) lue le 5/12/2026. Un modèle sans
// entrée ici est compté en tokens mais pas dans la pondération : ajoute-le quand Anthropic en sort
// un.
type price struct {
	input, write5m, write1h, read, output float64
	// longPrompt : tarif d'une requête dont le prompt dépasse longPromptTokens (Haiku 5.5 seul).
	longPrompt *price
	// fastFactor : multiplicateur du mode rapide (2 : 8 $ / 40 $ au lieu de 4 $ / 20 $ pour Opus 5.5), cache compris ; 0 : pas de mode rapide.
	fastFactor float64
}

// longPromptTokens : seuil de prompt au-delà duquel Haiku 5.5 change de tarif ; le prompt compte
// tous les tokens d'entrée, cache compris.
const longPromptTokens = 100_000

var prices = map[string]price{
	"claude-fable-5-2":  {input: 8, write5m: 10, write1h: 16, read: 0.20, output: 40, fastFactor: 2},
	"claude-opus-5-5":   {input: 4, write5m: 5, write1h: 8, read: 0.20, output: 20, fastFactor: 2},
	"claude-sonnet-5-5": {input: 2, write5m: 2.5, write1h: 4, read: 0.10, output: 10},
	"claude-haiku-5-5": {input: 0.10, write5m: 0.125, write1h: 0.20, read: 0.01, output: 0.50,
		longPrompt: &price{input: 0.50, write5m: 0.625, write1h: 1, read: 0.05, output: 2.50}},
}

// Price donne le coût pondéré, en dollars, d'une requête ; false si le modèle n'a pas de prix.
func Price(model string, u Usage, fast bool) (float64, bool) {
	p, ok := prices[model]
	if !ok {
		return 0, false
	}
	if p.longPrompt != nil && u.Prompt() > longPromptTokens {
		p = *p.longPrompt
	}
	const mtok = 1_000_000
	cost := (float64(u.Input)*p.input + float64(u.CacheWrite5m)*p.write5m + float64(u.CacheWrite1h)*p.write1h +
		float64(u.CacheRead)*p.read + float64(u.Output)*p.output) / mtok
	if fast && p.fastFactor > 0 {
		cost *= p.fastFactor
	}
	return cost, true
}
