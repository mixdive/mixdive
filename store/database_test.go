// Database-name tests: MONGODB_URI chooses the database, DefaultDatabase
// when it names none.
//
// The Mongo-backed tests run against throwaway databases on the test server
// (MIXDIVE_TEST_MONGODB_URI, default localhost:27017 — deliberately not
// MONGODB_URI) and skip when it is unreachable. They connect only to
// throwaway databases.
package store

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
)

func TestURIDatabase(t *testing.T) {
	cases := []struct{ uri, want string }{
		{"mongodb://localhost:27017", ""},
		{"mongodb://localhost:27017/", ""},
		{"mongodb://localhost:27017/?replicaSet=rs0", ""},
		{"mongodb://localhost:27017/acme-test", "acme-test"},
		{"mongodb://user:pw@h1:27017,h2:27017/acme?authSource=admin", "acme"},
		{"mongodb://localhost/mixdive", "mixdive"},
		// MongoDB's own databases never hold Mixdive's data; /admin is
		// usually there only as the default authSource.
		{"mongodb://root:pw@mongo:27017/admin", ""},
		{"mongodb://localhost/local", ""},
		{"mongodb://localhost/config", ""},
	}
	for _, c := range cases {
		got, err := uriDatabase(c.uri)
		if err != nil {
			t.Errorf("uriDatabase(%q): %v", c.uri, err)
			continue
		}
		if got != c.want {
			t.Errorf("uriDatabase(%q) = %q, want %q", c.uri, got, c.want)
		}
	}
	if _, err := uriDatabase("not a uri"); err == nil {
		t.Error("uriDatabase accepted a string that is not a connection string")
	}
}

// testClient connects to the test server and returns a fresh database name,
// dropped at cleanup.
func testClient(t *testing.T) (client *mongo.Client, uri, named string) {
	t.Helper()
	uri = os.Getenv("MIXDIVE_TEST_MONGODB_URI")
	if uri == "" {
		uri = "mongodb://localhost:27017"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err == nil {
		err = client.Ping(ctx, nil)
	}
	if err != nil {
		t.Skipf("MongoDB not reachable at %s (set MIXDIVE_TEST_MONGODB_URI): %v", uri, err)
	}
	stamp := time.Now().UnixNano()
	named = fmt.Sprintf("mixdive_test_%d_named", stamp)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Database(named).Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	return client, uri, named
}

// install writes the configuration document setup writes first — what
// makes a database hold an installation.
func install(t *testing.T, db *mongo.Database) {
	t.Helper()
	if _, err := db.Collection(ColConfig).InsertOne(context.Background(), models.Configuration{
		Id: models.ConfigurationId, Schema: models.PlatformSchema, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
}

// withDatabase puts db in the path of a mongodb:// URI, keeping its hosts
// and options.
func withDatabase(uri, db string) string {
	scheme, rest, _ := strings.Cut(uri, "://")
	query := ""
	if i := strings.Index(rest, "?"); i >= 0 {
		rest, query = rest[:i], rest[i:]
	}
	if i := strings.Index(rest, "/"); i >= 0 {
		rest = rest[:i]
	}
	return scheme + "://" + rest + "/" + db + query
}

// TestConnectUsesTheURIDatabase goes through Connect itself: the database
// the URI names is the one used.
func TestConnectUsesTheURIDatabase(t *testing.T) {
	client, uri, named := testClient(t)
	install(t, client.Database(named))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := Connect(ctx, withDatabase(uri, named))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = s.Client.Disconnect(context.Background()) }()
	if s.db.Name() != named {
		t.Fatalf("Connect used %q, want the URI's %q", s.db.Name(), named)
	}
	if ok, err := s.IsConfigured(ctx); err != nil || !ok {
		t.Errorf("IsConfigured on the URI's database = %v, %v; want true", ok, err)
	}
	var idx []bson.M
	cur, err := s.db.Collection(ColApps).Indexes().List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := cur.All(ctx, &idx); err != nil || len(idx) < 2 {
		t.Errorf("indexes not ensured on the URI's database: %v %v", idx, err)
	}
}
