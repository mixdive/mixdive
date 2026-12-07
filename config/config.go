// Package config loads process configuration from environment variables.
//
// The list is short: a server needs a database and a port, and everything
// else it might want to change is a setting with a screen — the server's
// under Settings → Server, each project's in its settings. The one other
// variable, IS_DEMO, is off unless set and turns the server into a demo
// (package demo).
package config

import (
	"fmt"
	"os"
	"strconv"
)

// Config is the process configuration, sourced from environment variables.
type Config struct {
	// MongoURI is the connection string for the one database Mixdive uses,
	// from MONGODB_URI.
	MongoURI string
	// Port the HTTP server listens on, from PORT.
	Port string
	// Demo is demo mode, from IS_DEMO=1: the database is filled with a
	// sample company and its traffic keeps coming (package demo).
	Demo bool
}

// Load reads configuration from the environment, applying defaults that make
// `docker compose up` work with zero additional settings. A value it cannot
// read is an error, so a typo stops the server instead of starting it in a
// mode nobody asked for.
func Load() (Config, error) {
	demo, err := getbool("IS_DEMO")
	if err != nil {
		return Config{}, err
	}
	return Config{
		MongoURI: getenv("MONGODB_URI", "mongodb://localhost:27017"),
		Port:     getenv("PORT", "8080"),
		Demo:     demo,
	}, nil
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// getbool reads a switch that is off unless set: unset or empty is false,
// and 1/0 or true/false (any case) say which.
func getbool(key string) (bool, error) {
	v := os.Getenv(key)
	if v == "" {
		return false, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s=%q: set it to 1 to turn it on, or leave it unset", key, v)
	}
	return b, nil
}
