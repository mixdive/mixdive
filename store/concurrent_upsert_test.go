package store

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// TestConcurrentUpsertsLoseNothing: many requests upserting the same new
// document at the same moment — the first page view of a new event key on
// a busy site — all apply, exactly once each. MongoDB refuses all but one
// insert with a duplicate key, and the scoping layer runs the refused ones
// again as the updates they now are; a write that failed instead would lose
// its count for good, since a retried occurrence moves no counter.
func TestConcurrentUpsertsLoseNothing(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	sc := Scope{ProjectId: "p1"}
	const rounds, writers = 25, 16
	for r := 0; r < rounds; r++ {
		id := fmt.Sprintf("doc-%d", r)
		var wg sync.WaitGroup
		errs := make(chan error, 2*writers)
		start := make(chan struct{})
		for w := 0; w < writers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if _, err := s.Data(sc).C(ColAggDaily).UpdateOne(ctx, bson.M{"_id": sc.Id(id)},
					bson.M{"$inc": bson.M{"count": 1}}, options.Update().SetUpsert(true)); err != nil {
					errs <- err
				}
				if _, err := s.Data(sc).C(ColAggUser).BulkWrite(ctx, []mongo.WriteModel{
					mongo.NewUpdateOneModel().SetFilter(bson.M{"_id": sc.Id(id)}).
						SetUpdate(bson.M{"$inc": bson.M{"count": 1}}).SetUpsert(true),
				}, options.BulkWrite().SetOrdered(false)); err != nil {
					errs <- err
				}
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatalf("round %d: a concurrent upsert failed: %v", r, err)
		}
		for _, col := range []string{ColAggDaily, ColAggUser} {
			var doc struct {
				Count int `bson:"count"`
			}
			if err := s.Database().Collection(col).FindOne(ctx, bson.M{"_id": sc.Id(id)}).Decode(&doc); err != nil {
				t.Fatal(err)
			}
			if doc.Count != writers {
				t.Fatalf("round %d, %s: count = %d, want %d", r, col, doc.Count, writers)
			}
		}
	}
}
