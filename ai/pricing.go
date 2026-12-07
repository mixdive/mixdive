package ai

import (
	"regexp"
	"strings"
)

// price is a model's list price in US dollars per million tokens.
type price struct {
	input, output, cacheRead float64
	// Above longPrompt prompt tokens (when set) the long rates apply.
	longPrompt            int
	longInput, longOutput float64
	longCacheRead         float64
}

// prices are Anthropic's list prices. Models not listed (other providers,
// local models) have no known price, and the console shows no cost.
var prices = map[string]price{
	"claude-fable-5-1":  {input: 10, output: 50, cacheRead: 0.25},
	"claude-fable-5":    {input: 10, output: 50, cacheRead: 1},
	"claude-opus-5-5":   {input: 4, output: 20, cacheRead: 0.20},
	"claude-opus-5":     {input: 5, output: 25, cacheRead: 0.50},
	"claude-sonnet-5-5": {input: 2, output: 10, cacheRead: 0.20},
	"claude-sonnet-5":   {input: 2, output: 10, cacheRead: 0.20},
	"claude-haiku-5-5": {
		input: 0.10, output: 0.50, cacheRead: 0.01,
		longPrompt: 100_000, longInput: 0.50, longOutput: 2.50, longCacheRead: 0.05,
	},
	"claude-opus-4-8":   {input: 5, output: 25, cacheRead: 0.50},
	"claude-sonnet-4-6": {input: 3, output: 15, cacheRead: 0.30},
	"claude-haiku-4-5":  {input: 1, output: 5, cacheRead: 0.10},
}

// dateSuffix matches the snapshot date of a dated model id
// ("claude-haiku-4-5-20251001").
var dateSuffix = regexp.MustCompile(`-\d{8}$`)

// Cost prices one request's usage for a model, in US dollars. ok is false
// when the model's price is unknown. To price a run, add the costs of its
// requests: a tiered price depends on each request's own prompt size.
//
// Cache writes are counted in InputTokens and priced as input, which is
// slightly below what Anthropic charges for them.
func Cost(model string, u Usage) (usd float64, ok bool) {
	model = strings.TrimSpace(model)
	p, ok := prices[model]
	if !ok {
		p, ok = prices[dateSuffix.ReplaceAllString(model, "")]
	}
	if !ok {
		return 0, false
	}
	in, out, cache := p.input, p.output, p.cacheRead
	if p.longPrompt > 0 && u.InputTokens+u.CacheReadTokens > p.longPrompt {
		in, out, cache = p.longInput, p.longOutput, p.longCacheRead
	}
	usd = (float64(u.InputTokens)*in + float64(u.OutputTokens)*out + float64(u.CacheReadTokens)*cache) / 1e6
	return usd, true
}
