package tools

import (
	"strings"
	"testing"
)

func TestForModelNamesTheWeekdayOfEveryDay(t *testing.T) {
	got := ForModel(&Result{Data: map[string]any{
		"periods": []string{"2026-11-23", "2026-11-26"},
		"at":      "2026-11-26T09:14:00Z",
		"note":    "since 2026-11-01",
		"bad":     "2026-13-40",
	}})
	for _, want := range []string{`"2026-11-23 Mon"`, `"2026-11-26 Thu"`, `"2026-11-26T09:14:00Z"`, `"since 2026-11-01"`, `"2026-13-40"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}
