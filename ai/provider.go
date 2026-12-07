package ai

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// ProviderInfo describes one provider for the settings screen.
type ProviderInfo struct {
	Key   string // the Settings.Provider value
	Label string
	// DefaultModel prefills the model field; "" when the admin types it.
	DefaultModel string
	// Models are suggestions for the model field, not a limit.
	Models []string
	// NeedsKey reports an API key as required; NeedsBaseURL a base URL.
	NeedsKey     bool
	NeedsBaseURL bool
	// DefaultBaseURL is used when Settings.BaseURL is empty.
	DefaultBaseURL string
}

// Providers is the catalogue the settings screen offers, in its order.
var Providers = []ProviderInfo{
	{
		Key:            ProviderAnthropic,
		Label:          "Anthropic",
		DefaultModel:   "claude-opus-5-5",
		Models:         []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-1"},
		NeedsKey:       true,
		DefaultBaseURL: "https://api.anthropic.com",
	},
	{
		Key:            ProviderOpenAI,
		Label:          "OpenAI",
		NeedsKey:       true,
		DefaultBaseURL: "https://api.openai.com/v1",
	},
	{
		Key:            ProviderGemini,
		Label:          "Google Gemini",
		NeedsKey:       true,
		DefaultBaseURL: "https://generativelanguage.googleapis.com",
	},
	{
		Key:            ProviderOpenAICompatible,
		Label:          "OpenAI-compatible (Ollama, vLLM, LM Studio, OpenRouter…)",
		NeedsBaseURL:   true,
		DefaultBaseURL: "http://localhost:11434/v1",
	},
}

// Info returns the catalogue entry for a provider key.
func Info(key string) (ProviderInfo, bool) {
	for _, p := range Providers {
		if p.Key == key {
			return p, true
		}
	}
	return ProviderInfo{}, false
}

// New returns the client for the provider the settings name. hc carries
// the requests; nil means a client that waits at most two minutes for an
// answer to start and for each part of a streamed answer.
func New(s Settings, hc *http.Client) (Provider, error) {
	s.Provider = strings.TrimSpace(s.Provider)
	s.Model = strings.TrimSpace(s.Model)
	s.APIKey = strings.TrimSpace(s.APIKey)
	s.BaseURL = strings.TrimSpace(s.BaseURL)

	info, ok := Info(s.Provider)
	if !ok {
		return nil, fmt.Errorf("unknown AI provider %q", s.Provider)
	}
	// The label without its parenthesized examples names the provider in
	// an error.
	name, _, _ := strings.Cut(info.Label, " (")
	if s.Model == "" {
		return nil, fmt.Errorf("%s: no model is set", name)
	}
	if info.NeedsKey && s.APIKey == "" {
		return nil, fmt.Errorf("%s: an API key is required", name)
	}
	if info.NeedsBaseURL && s.BaseURL == "" {
		return nil, fmt.Errorf("%s: a base URL is required, for example %s", name, info.DefaultBaseURL)
	}
	base := info.DefaultBaseURL
	if s.BaseURL != "" {
		u, err := checkBaseURL(s.BaseURL)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		base = u
	}
	if hc == nil {
		hc = defaultClient()
	}
	ep := endpoint{provider: s.Provider, hc: hc, secret: s.APIKey}

	switch s.Provider {
	case ProviderAnthropic:
		return newAnthropic(s, base, ep), nil
	case ProviderOpenAI, ProviderOpenAICompatible:
		return newOpenAI(s, base, ep), nil
	case ProviderGemini:
		return newGemini(s, base, ep), nil
	}
	return nil, fmt.Errorf("unknown AI provider %q", s.Provider)
}

// checkBaseURL accepts an absolute http or https URL with a host and no
// query or fragment, and returns it without a trailing slash.
func checkBaseURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("the base URL %q is not a URL", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("the base URL must start with http:// or https://")
	}
	if u.Host == "" {
		return "", fmt.Errorf("the base URL %q has no host", raw)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("the base URL must not carry a query or a fragment")
	}
	return strings.TrimRight(u.String(), "/"), nil
}
