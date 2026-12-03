// Package config loads process configuration from environment variables.
//
// The list is two long: a server needs a database and a port, and
// everything else it might want to change is a setting with a screen —
// the server's under Settings → Server, each project's in its settings.
package config

import "os"

// Config is the process configuration, sourced from environment variables.
type Config struct {
	// MongoURI is the connection string for the one database Mixdive uses,
	// from MONGODB_URI.
	MongoURI string
	// Port the HTTP server listens on, from PORT.
	Port string
}

// Load reads configuration from the environment, applying defaults that make
// `docker compose up` work with zero additional settings.
func Load() Config {
	return Config{
		MongoURI: getenv("MONGODB_URI", "mongodb://localhost:27017"),
		Port:     getenv("PORT", "8080"),
	}
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
