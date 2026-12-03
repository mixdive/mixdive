package models

// CaptchaSettings turns on the sign-in captcha (Cloudflare Turnstile).
// Absent, or without a site key, the form shows no captcha and the server
// calls nobody.
type CaptchaSettings struct {
	// SiteKey is public: the form renders the widget with it.
	SiteKey string `bson:"site_key"`
	// SecretKey checks the widget's tokens with Cloudflare; never answered
	// by any request.
	SecretKey string `bson:"secret_key"`
}

// On reports whether the captcha is in force.
func (c *CaptchaSettings) On() bool {
	return c != nil && c.SiteKey != "" && c.SecretKey != ""
}
