package store

import (
	"go.mongodb.org/mongo-driver/x/mongo/driver/connstring"
)

// DefaultDatabase is the database Mixdive uses when MONGODB_URI names none.
const DefaultDatabase = "mixdive"

// DemoDatabase is the database demo mode (IS_DEMO=1) uses when
// MONGODB_URI names none: never DefaultDatabase, so starting a demo
// against the MongoDB an installation uses leaves the installation alone.
const DemoDatabase = "mixdive-demo"

// systemDatabases are MongoDB's own databases. None of them can hold
// Mixdive's data (local is not even replicated), and a URI usually names
// admin only because the path doubles as the default authSource — so a URI
// naming one of them is read as naming none.
var systemDatabases = map[string]bool{"admin": true, "local": true, "config": true}

// uriDatabase returns the database a MongoDB connection string names in its
// path ("mongodb://host:27017/acme" names "acme"), or "" when it names none
// or names one of MongoDB's own databases.
func uriDatabase(uri string) (string, error) {
	cs, err := connstring.ParseAndValidate(uri)
	if err != nil {
		return "", err
	}
	if systemDatabases[cs.Database] {
		return "", nil
	}
	return cs.Database, nil
}
