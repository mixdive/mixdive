package models

import "time"

// ConfigurationId is the fixed _id of the single configuration document.
const ConfigurationId = "config"

// PlatformSchema marks a configuration document written by the multi-tenant
// server. A configuration without it belongs to a single-project
// installation, which this server refuses to open (store.CheckPlatform).
const PlatformSchema = 2

// Configuration holds the server's own settings, which the organization's
// owners and admins change under Settings → Server. It is created by the
// setup form on a fresh installation; its presence switches the server from
// setup mode to running mode. Everything else configurable lives on the
// Organization or a Project.
type Configuration struct {
	Id     string `bson:"_id"` // always ConfigurationId
	Schema int    `bson:"schema"`
	// ServerUrl is the address clients reach the platform at — the origin
	// (scheme + host, optionally a path prefix, no trailing slash) SDKs
	// and the web tag are configured with, and the base of every
	// integration snippet the console shows. Mixdive never derives it from
	// a request: behind a proxy the Host header is whatever the proxy says.
	ServerUrl string `bson:"server_url,omitempty"`
	// UpdateCheckDisabled turns off the release check under Settings →
	// Server. Absent means on.
	UpdateCheckDisabled bool `bson:"update_check_disabled,omitempty"`
	// Update caches the last check's result (models.UpdateState).
	Update *UpdateState `bson:"update,omitempty"`
	// Captcha is the sign-in check; nil means off.
	Captcha *CaptchaSettings `bson:"captcha,omitempty"`
	// Demo marks a database demo mode filled; nil on every installation
	// set up through the setup form.
	Demo      *DemoState `bson:"demo,omitempty"`
	CreatedAt time.Time  `bson:"created_at"`
}
