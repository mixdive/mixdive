package worker

import (
	"context"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

// TestRetriedItemCountsOnce: an item processed a second time — a retry after
// a failure halfway, or a tick taking over from one that died — counts
// nothing twice, even for events and records that carried no id of
// their own: their ids derive from the queue item and their position in it.
func TestRetriedItemCountsOnce(t *testing.T) {
	ctx := context.Background()
	w, s, q := testWorker(t)
	item, err := q.Enqueue(ctx, "track", testApp(), queue.Meta{}, []byte(`{"items":[
		{"event":"view"},
		{"event":"view","count":3},
		{"model":"order","data":{"total":9}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := w.process(ctx, item); err != nil {
			t.Fatalf("process #%d: %v", i+1, err)
		}
	}
	if n := count(t, s, store.ColOccurrences, bson.M{}); n != 2 {
		t.Errorf("occurrences = %d, want 2", n)
	}
	for _, pos := range []string{"0", "1"} {
		if n := count(t, s, store.ColOccurrences, bson.M{"_id": tsc.Id(item.Id + ":" + pos)}); n != 1 {
			t.Errorf("occurrence %s:%s missing — ids are not derived from the queue item", item.Id, pos)
		}
	}
	var day struct {
		Count int64 `bson:"count"`
	}
	if err := s.Database().Collection(store.ColAggDaily).FindOne(ctx, bson.M{"event_key": "view"}).Decode(&day); err != nil {
		t.Fatal(err)
	}
	if day.Count != 4 {
		t.Errorf("view count = %d after two runs of one item, want 4", day.Count)
	}
	if n := count(t, s, store.ColEntities, bson.M{"model_key": "order"}); n != 1 {
		t.Errorf("order records = %d, want 1 — a record without an id must not split on a retry", n)
	}
}

// TestOneTickAtATime: callers racing for the tick — two schedulers, a
// scheduler and somebody calling the public endpoint — run exactly one tick
// between them, and nobody gets another within the minute.
func TestOneTickAtATime(t *testing.T) {
	ctx := context.Background()
	w, _, _ := testWorker(t)
	var (
		mu  sync.Mutex
		ran int
		wg  sync.WaitGroup
	)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rep, err := w.Tick(ctx)
			if err != nil {
				t.Error(err)
			}
			if rep.Ran {
				mu.Lock()
				ran++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ran != 1 {
		t.Fatalf("%d of 8 racing calls ran a tick, want exactly 1", ran)
	}
	if rep, _ := w.Tick(ctx); rep.Ran {
		t.Error("a tick ran again within the minute")
	}
}

// TestTickTakesOverADeadTick: a tick whose process died holds the lock only
// until its lease runs out.
func TestTickTakesOverADeadTick(t *testing.T) {
	ctx := context.Background()
	w, s, _ := testWorker(t)
	past := time.Now().UTC().Add(-time.Hour)
	if _, err := s.Platform(store.ColTicks).InsertOne(ctx, models.Tick{
		Id: models.TickId, LeaseUntil: time.Now().UTC().Add(time.Minute), StartedAt: past,
	}); err != nil {
		t.Fatal(err)
	}
	if rep, _ := w.Tick(ctx); rep.Ran {
		t.Fatal("a tick ran while another held a live lease")
	}
	if _, err := s.Platform(store.ColTicks).UpdateByID(ctx, models.TickId,
		bson.M{"$set": bson.M{"lease_until": past}}); err != nil {
		t.Fatal(err)
	}
	if rep, err := w.Tick(ctx); err != nil || !rep.Ran {
		t.Fatalf("the expired lease was not taken over: %+v %v", rep, err)
	}
}
