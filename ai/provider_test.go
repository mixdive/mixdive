package ai

import (
	"io"
	"math"
	"strings"
	"testing"
)

func TestNewValidatesSettings(t *testing.T) {
	cases := []struct {
		s    Settings
		want string // "" means accepted
	}{
		{Settings{Provider: "mistral", Model: "m", APIKey: "k"}, `unknown AI provider "mistral"`},
		{Settings{Provider: ProviderAnthropic, APIKey: "k"}, "no model is set"},
		{Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5"}, "an API key is required"},
		{Settings{Provider: ProviderOpenAI, Model: "gpt-5.1", APIKey: " "}, "an API key is required"},
		{Settings{Provider: ProviderGemini, Model: "gemini-3-pro"}, "an API key is required"},
		{Settings{Provider: ProviderOpenAICompatible, Model: "qwen3"}, "a base URL is required"},
		{Settings{Provider: ProviderOpenAICompatible, Model: "qwen3", BaseURL: "localhost:11434/v1"}, "must start with http"},
		{Settings{Provider: ProviderOpenAICompatible, Model: "qwen3", BaseURL: "http:///v1"}, "has no host"},
		{Settings{Provider: ProviderOpenAICompatible, Model: "qwen3", BaseURL: "http://h/v1?x=1"}, "query"},
		{Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: "k", BaseURL: "ftp://x"}, "must start with http"},
		{Settings{Provider: ProviderOpenAICompatible, Model: "qwen3", BaseURL: "http://localhost:11434/v1"}, ""},
		{Settings{Provider: ProviderOpenAICompatible, Model: "m", APIKey: "k", BaseURL: "https://openrouter.ai/api/v1/"}, ""},
		{Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: "k"}, ""},
		{Settings{Provider: ProviderGemini, Model: "gemini-3-pro", APIKey: "k"}, ""},
	}
	for _, c := range cases {
		p, err := New(c.s, nil)
		if c.want == "" {
			if err != nil {
				t.Errorf("%+v: %v", c.s, err)
			} else if p.Name() != c.s.Provider || p.Model() != c.s.Model {
				t.Errorf("%+v: name %q model %q", c.s, p.Name(), p.Model())
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: error %v, want %q", c.s, err, c.want)
		}
	}
}

func TestBaseURLs(t *testing.T) {
	cases := []struct {
		s    Settings
		want string
	}{
		{Settings{Provider: ProviderAnthropic, Model: "m", APIKey: "k"}, "https://api.anthropic.com/v1/messages"},
		{Settings{Provider: ProviderAnthropic, Model: "m", APIKey: "k", BaseURL: "https://gw.example/anthropic"}, "https://gw.example/anthropic/v1/messages"},
		{Settings{Provider: ProviderOpenAI, Model: "m", APIKey: "k"}, "https://api.openai.com/v1/chat/completions"},
		{Settings{Provider: ProviderOpenAI, Model: "m", APIKey: "k", BaseURL: "https://res.openai.azure.com/openai/v1"}, "https://res.openai.azure.com/openai/v1/chat/completions"},
		{Settings{Provider: ProviderOpenAICompatible, Model: "m", BaseURL: "http://localhost:11434/v1/"}, "http://localhost:11434/v1/chat/completions"},
		{Settings{Provider: ProviderGemini, Model: "gemini-3-pro", APIKey: "k"}, "https://generativelanguage.googleapis.com/v1beta/models/gemini-3-pro:streamGenerateContent?alt=sse"},
		{Settings{Provider: ProviderGemini, Model: "gemini-3-pro", APIKey: "k", BaseURL: "https://gw.example/v1beta"}, "https://gw.example/v1beta/models/gemini-3-pro:streamGenerateContent?alt=sse"},
	}
	for _, c := range cases {
		p, err := New(c.s, nil)
		if err != nil {
			t.Fatal(err)
		}
		var got string
		switch v := p.(type) {
		case *anthropicClient:
			got = v.url
			if v.direct != (c.s.BaseURL == "") {
				t.Errorf("%s: direct %v", got, v.direct)
			}
		case *openAIClient:
			got = v.url
			if v.azure != strings.Contains(got, "azure") {
				t.Errorf("%s: azure %v", got, v.azure)
			}
		case *geminiClient:
			got = v.url
		}
		if got != c.want {
			t.Errorf("url %q, want %q", got, c.want)
		}
	}
}

func TestCatalogue(t *testing.T) {
	var keys []string
	for _, p := range Providers {
		keys = append(keys, p.Key)
		if p.Label == "" || p.DefaultBaseURL == "" {
			t.Errorf("%s: incomplete entry", p.Key)
		}
		if _, err := checkBaseURL(p.DefaultBaseURL); err != nil {
			t.Errorf("%s: default base URL: %v", p.Key, err)
		}
	}
	if got := strings.Join(keys, ","); got != "anthropic,openai,gemini,openai_compatible" {
		t.Fatalf("order %s", got)
	}
	a, ok := Info(ProviderAnthropic)
	if !ok || a.DefaultModel != "claude-opus-5-5" || len(a.Models) != 4 || !a.NeedsKey {
		t.Fatalf("anthropic %+v", a)
	}
	c, _ := Info(ProviderOpenAICompatible)
	if c.NeedsKey || !c.NeedsBaseURL || c.DefaultBaseURL != "http://localhost:11434/v1" {
		t.Fatalf("compatible %+v", c)
	}
	if _, ok := Info("nope"); ok {
		t.Fatal("unknown key found")
	}
}

func TestCost(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	usd, ok := Cost("claude-opus-5-5", Usage{InputTokens: 1_000_000, OutputTokens: 100_000, CacheReadTokens: 2_000_000})
	if !ok || !near(usd, 4+2+0.4) {
		t.Fatalf("opus 5.5: %v %v", usd, ok)
	}
	if usd, ok := Cost("claude-haiku-4-5-20251001", Usage{InputTokens: 1_000_000}); !ok || !near(usd, 1) {
		t.Fatalf("dated haiku: %v %v", usd, ok)
	}
	short, _ := Cost("claude-haiku-5-5", Usage{InputTokens: 50_000, OutputTokens: 1_000_000})
	long, _ := Cost("claude-haiku-5-5", Usage{InputTokens: 150_000, OutputTokens: 1_000_000})
	if !near(short, 0.005+0.5) || !near(long, 0.075+2.5) {
		t.Fatalf("haiku 5.5 tiers: %v %v", short, long)
	}
	for _, m := range []string{"gpt-5.1", "qwen3.8:27b-mlx", "gemini-3-pro", ""} {
		if _, ok := Cost(m, Usage{InputTokens: 1}); ok {
			t.Errorf("%q priced", m)
		}
	}
}

func TestSSEReader(t *testing.T) {
	in := ": keep-alive\r\n" +
		"event: one\r\ndata: {\"a\":1}\r\n\r\n" +
		"data: line 1\ndata:line 2\nid: 7\nretry: 100\n\n" +
		"\n\n" +
		"event: ignored-without-data\n\n" +
		"data: [DONE]\n\n" +
		"data: tail without blank line"
	r := newSSEReader(strings.NewReader(in))
	want := []sseEvent{
		{Event: "one", Data: `{"a":1}`},
		{Data: "line 1\nline 2"},
		{Data: "[DONE]"},
		{Data: "tail without blank line"},
	}
	for i, w := range want {
		ev, err := r.Next()
		if err != nil || ev != w {
			t.Fatalf("event %d: %+v %v, want %+v", i, ev, err, w)
		}
		if ev.Done() != (i == 2) {
			t.Fatalf("event %d: Done %v", i, ev.Done())
		}
	}
	if _, err := r.Next(); err != io.EOF {
		t.Fatalf("end: %v", err)
	}
}

func TestProviderMessage(t *testing.T) {
	cases := map[string]string{
		`{"error":{"message":"bad key"}}`:                      "bad key",
		`[{"error":{"code":400,"message":"nope"}}]`:            "nope",
		`{"error":"model 'x' not found"}`:                      "model 'x' not found",
		`{"object":"error","message":"too long","code":400}`:   "too long",
		`{"detail":[{"msg":"field required","loc":["body"]}]}`: "field required",
		"<html><body>Bad Gateway</body></html>":                "",
		"upstream connect error":                               "upstream connect error",
		"":                                                     "",
	}
	for body, want := range cases {
		if got := providerMessage([]byte(body)); got != want {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
	}
	long := cleanMessage(strings.Repeat("é", 400)+" secret-key", "secret-key")
	if len(long) > maxErrorMessage+len("…") || strings.Contains(long, "secret") || !strings.HasSuffix(long, "…") {
		t.Fatalf("clean: %q", long)
	}
}
