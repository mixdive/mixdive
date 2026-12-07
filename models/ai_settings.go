package models

import "time"

// AISettingsId is the _id of the AI settings document, which lives in the
// configuration collection beside the configuration itself: a setting the
// organization's owners and admins make for the whole server (Settings →
// AI), kept by "Delete all collected data".
const AISettingsId = "ai"

// AISettings is the AI provider the organization connected. Every project
// of the server asks through it.
//
// The API key is stored as given. Encrypting it with a key kept in the same
// database would protect nothing an attacker with the database lacks, an
// environment variable would break the three-variable rule, and a key file
// does not survive on platforms without a disk. It is write-only instead: no
// API returns it, only its last four characters (KeyHint), and nothing logs
// it.
type AISettings struct {
	Id       string `bson:"_id"` // always AISettingsId
	Provider string `bson:"provider"`
	Model    string `bson:"model"`
	APIKey   string `bson:"api_key,omitempty"`
	BaseURL  string `bson:"base_url,omitempty"`
	// MonthlyLimitUSD pauses Ask once the month's estimated spend reaches
	// it; 0 means no limit. Spend counts only answers whose price is known.
	MonthlyLimitUSD float64 `bson:"monthly_limit_usd,omitempty"`
	// PriceInput and PriceOutput are dollars per million tokens for a model
	// with no listed price (a local or unlisted model), so its spend can be
	// estimated; 0 means the listed price, or none.
	PriceInput  float64 `bson:"price_input,omitempty"`
	PriceOutput float64 `bson:"price_output,omitempty"`
	// Tested is the outcome of the last "Test connection".
	Tested    *AITest   `bson:"tested,omitempty"`
	UpdatedAt time.Time `bson:"updated_at"`
}

// AITest is one "Test connection" outcome.
type AITest struct {
	At    time.Time `bson:"at"`
	Ok    bool      `bson:"ok"`
	Ms    int64     `bson:"ms"`
	Error string    `bson:"error,omitempty"`
}

// KeyHint is what the console may show of the key: "…" and its last four
// characters, or "" when no key is set.
func (a *AISettings) KeyHint() string {
	if a == nil || a.APIKey == "" {
		return ""
	}
	k := a.APIKey
	if len(k) <= 8 {
		return "…"
	}
	return "…" + k[len(k)-4:]
}
