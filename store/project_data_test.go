package store

import (
	"context"
	"errors"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// TestScopingRefusesOtherProjects is the scoping layer's unit test: every
// way of naming another project, or of reaching outside the project
// through a pipeline, is refused before anything is sent.
func TestScopingRefusesOtherProjects(t *testing.T) {
	c := &Coll{pid: "p1"}
	refused := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, ErrCrossProject) {
			t.Errorf("%s: want ErrCrossProject, got %v", name, err)
		}
	}
	_, err := c.filter(bson.M{ProjectField: "p2"})
	refused("filter naming another project", err)
	_, err = c.filter(bson.M{ProjectField: bson.M{"$in": bson.A{"p1", "p2"}}})
	refused("filter with an operator on the project", err)
	_, err = c.document(bson.M{"_id": "x", ProjectField: "p2"})
	refused("document of another project", err)
	_, _, err = c.filterUpdate(bson.M{}, bson.M{"$set": bson.M{ProjectField: "p2"}})
	refused("update moving a document", err)
	_, _, err = c.filterUpdate(bson.M{}, bson.M{"$unset": bson.M{ProjectField: ""}})
	refused("update removing the project", err)
	_, _, err = c.filterUpdate(bson.M{}, bson.M{"plain": 1})
	refused("replacement passed as an update", err)
	_, _, err = c.filterUpdate(bson.M{}, []bson.M{{"$set": bson.M{ProjectField: "p2"}}})
	refused("pipeline update setting the project", err)
	_, _, err = c.filterUpdate(bson.M{}, []bson.M{{"$unset": ProjectField}})
	refused("pipeline update unsetting the project", err)
	_, _, err = c.filterUpdate(bson.M{}, []bson.M{{"$replaceWith": bson.M{"a": 1}}})
	refused("pipeline update replacing the document", err)
	if _, _, err := c.filterUpdate(bson.M{}, []bson.M{{"$set": bson.M{"user_id": "$users.0.id"}}}); err != nil {
		t.Errorf("a pipeline update that only sets a field was refused: %v", err)
	}
	for _, stage := range []bson.M{
		{"$graphLookup": bson.M{"from": "users"}},
		{"$out": "elsewhere"},
		{"$merge": bson.M{"into": "elsewhere"}},
		{"$unionWith": bson.M{"coll": ColAccounts}},
		{"$lookup": bson.M{"from": ColSessions, "as": "s"}},
		{"$facet": bson.M{"a": bson.A{bson.M{"$out": "x"}}}},
	} {
		_, err := scopePipeline(bson.A{stage}, "p1")
		refused("pipeline stage", err)
	}
	if _, err := c.writeModel(mongo.NewUpdateOneModel().SetFilter(bson.M{ProjectField: "p2"}).SetUpdate(bson.M{"$set": bson.M{"a": 1}})); !errors.Is(err, ErrCrossProject) {
		t.Errorf("bulk update naming another project: want ErrCrossProject, got %v", err)
	}
}

// TestScopingAddsTheProject checks what the scoping layer adds: the project
// at the top level of filters and documents, a leading $match on every
// pipeline and on every $unionWith and $lookup sub-pipeline.
func TestScopingAddsTheProject(t *testing.T) {
	c := &Coll{pid: "p1"}
	f, err := c.filter(bson.M{"a": 1})
	if err != nil || len(f) != 2 || f.Map()[ProjectField] != "p1" {
		t.Fatalf("filter: %v %v", f, err)
	}
	same, err := c.filter(bson.M{ProjectField: "p1"})
	if err != nil || len(same) != 1 {
		t.Fatalf("filter already naming the project: %v %v", same, err)
	}
	p, err := scopePipeline(bson.A{
		bson.M{"$match": bson.M{"x": 1}},
		bson.M{"$unionWith": bson.M{"coll": ColEntities, "pipeline": bson.A{bson.M{"$match": bson.M{"y": 2}}}}},
		bson.M{"$lookup": bson.M{"from": ColUsers, "localField": "u", "foreignField": "_id", "as": "us"}},
		bson.M{"$unionWith": ColEvents},
	}, "p1")
	if err != nil {
		t.Fatal(err)
	}
	first := p[0].(bson.D)
	if first[0].Key != "$match" || first[0].Value.(bson.D)[0].Value != "p1" {
		t.Fatalf("pipeline does not start with the project's $match: %v", p)
	}
	for _, i := range []int{2, 3, 4} {
		spec := p[i].(bson.D)[0].Value.(bson.D)
		var sub bson.A
		for _, e := range spec {
			if e.Key == "pipeline" {
				sub = e.Value.(bson.A)
			}
		}
		if len(sub) == 0 || sub[0].(bson.D)[0].Key != "$match" {
			t.Fatalf("stage %d: sub-pipeline not scoped: %v", i, spec)
		}
	}
}

// TestProjectDataIsolation runs the scoping layer against MongoDB: two
// projects write the same ids, every read through one project sees only
// its own documents, and an upsert lands in the project that made it.
func TestProjectDataIsolation(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	a, b := s.Data(Scope{ProjectId: "pa"}), s.Data(Scope{ProjectId: "pb"})
	for _, d := range []*ProjectData{a, b} {
		sc := d.Scope()
		if _, err := d.C(ColEvents).UpdateByID(ctx, sc.Id("purchase"), bson.M{
			"$setOnInsert": bson.M{"key": "purchase"}, "$inc": bson.M{"n": 1},
		}, options.Update().SetUpsert(true)); err != nil {
			t.Fatal(err)
		}
		if _, err := d.C(ColEntities).InsertOne(ctx, bson.M{"_id": sc.Id("e1"), "model_key": "post"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.C(ColEvents).UpdateByID(ctx, Scope{ProjectId: "pb"}.Id("purchase"), bson.M{"$inc": bson.M{"n": 5}}); err != nil {
		t.Fatal(err)
	}
	var ev bson.M
	if err := a.C(ColEvents).FindOne(ctx, bson.M{"key": "purchase"}).Decode(&ev); err != nil {
		t.Fatal(err)
	}
	if ev[ProjectField] != "pa" || ev["n"] != int32(1) {
		t.Fatalf("project a reads %v", ev)
	}
	// A filter by another project's id finds nothing.
	if err := a.C(ColEvents).FindOne(ctx, bson.M{"_id": Scope{ProjectId: "pb"}.Id("purchase")}).Err(); err != mongo.ErrNoDocuments {
		t.Fatalf("project a found project b's document: %v", err)
	}
	if n, _ := a.C(ColEvents).CountDocuments(ctx, bson.M{}); n != 1 {
		t.Fatalf("project a counts %d events", n)
	}
	cur, err := a.C(ColEvents).Aggregate(ctx, bson.A{
		bson.M{"$unionWith": bson.M{"coll": ColEntities}},
		bson.M{"$group": bson.M{"_id": "$" + ProjectField, "n": bson.M{"$sum": 1}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var rows []bson.M
	if err := cur.All(ctx, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["_id"] != "pa" || rows[0]["n"] != int32(2) {
		t.Fatalf("aggregation through project a saw %v", rows)
	}
	// Deleting everything in one project leaves the other untouched.
	if err := s.DeleteProjectData(ctx, Scope{ProjectId: "pa"}, []string{ColEvents, ColEntities}); err != nil {
		t.Fatal(err)
	}
	if n, _ := b.C(ColEvents).CountDocuments(ctx, bson.M{}); n != 1 {
		t.Fatalf("project b lost its events: %d", n)
	}
	if n, _ := a.C(ColEntities).CountDocuments(ctx, bson.M{}); n != 0 {
		t.Fatalf("project a kept %d entities", n)
	}
}

// TestDataRefusesUnscopedAndPlatform checks the two panics that keep code
// from reaching data without a project, or a platform collection through
// project data.
func TestDataRefusesUnscopedAndPlatform(t *testing.T) {
	s := &Store{}
	mustPanic := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: did not panic", name)
			}
		}()
		fn()
	}
	mustPanic("Data without a project", func() { s.Data(Scope{}) })
	mustPanic("C on a platform collection", func() { (&ProjectData{sc: Scope{ProjectId: "p"}}).C(ColAccounts) })
	mustPanic("Platform on a project collection", func() { s.Platform(ColOccurrences) })
	mustPanic("AllProjects on a platform collection", func() { s.AllProjects(ColAccounts) })
}
