package store

import (
	"strings"

	"go.mongodb.org/mongo-driver/bson"
)

// ProjectField is the name every project document carries its project
// under. One name, spelled once, so a query and the write it reads back
// can never disagree.
const ProjectField = "project_id"

// Scope is the project a read or a write belongs to (models.Project).
// Everything that touches collected data takes one: ingest resolves it
// from the API key's app, the worker from the queue item, console requests
// from RequireProject after checking the signed-in account's membership.
//
// Data(sc) is how code reaches the project's documents; every operation
// there carries the project by itself. Id is the other half: every
// document addressed by a client-supplied string — event keys, user ids,
// entity ids, occurrence, device and session ids, and the composite
// aggregate ids built from them — is keyed with the project in front, so
// two projects tracking "purchase" own two documents and a lookup by id
// can only ever find its own project's.
//
// The zero Scope is unscoped: Data refuses it, Id returns its input.
type Scope struct {
	// ProjectId is the project's document id; empty means unscoped.
	ProjectId string
}

// scopeSep separates the project id from the raw key in a scoped document
// id. Not a character sequence an id generator ever produces.
const scopeSep = "|@"

// Id returns the document id raw takes in this scope: the project id, the
// separator, then raw. Reads and writes must agree — an id written scoped
// and read raw silently splits one document in two.
func (sc Scope) Id(raw string) string {
	if sc.ProjectId == "" {
		return raw
	}
	return sc.ProjectId + scopeSep + raw
}

// Ids maps Id over a slice — for the $in lookups that resolve display
// names in bulk.
func (sc Scope) Ids(raw []string) []string {
	if sc.ProjectId == "" || len(raw) == 0 {
		return raw
	}
	out := make([]string, len(raw))
	for i, r := range raw {
		out[i] = sc.Id(r)
	}
	return out
}

// Raw strips the scope prefix from a document id, returning the
// client-supplied key. The inverse of Id: use it when a stored _id is
// rendered or matched against payload values. Documents also carry their
// raw key in a field of its own (Event.Key, User.UserId, Entity.EntityId),
// which is the preferred source; this covers the ids that have no such
// field, like an occurrence's.
func (sc Scope) Raw(id string) string {
	if sc.ProjectId == "" {
		return id
	}
	return strings.TrimPrefix(id, sc.ProjectId+scopeSep)
}

// Filter adds the project constraint to a query filter, returning the same
// map for chaining. Data(sc) adds it by itself; Filter remains for reads
// through AllProjects that serve one project (the queue screens) and for
// code that builds a filter before choosing where to run it.
func (sc Scope) Filter(m bson.M) bson.M {
	if sc.ProjectId == "" {
		return m
	}
	if m == nil {
		m = bson.M{}
	}
	m[ProjectField] = sc.ProjectId
	return m
}

// Match is Filter for a fresh filter — the aggregation-pipeline spelling.
func (sc Scope) Match() bson.M { return sc.Filter(bson.M{}) }

// Stamp adds the project to a document's fields, returning the same map.
// Data(sc) stamps inserts and upserts by itself, so Stamp is redundant
// there; it stays harmless (the value always matches).
func (sc Scope) Stamp(m bson.M) bson.M {
	if sc.ProjectId == "" {
		return m
	}
	if m == nil {
		m = bson.M{}
	}
	m[ProjectField] = sc.ProjectId
	return m
}
