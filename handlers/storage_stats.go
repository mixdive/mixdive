package handlers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/config"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// avgObjSize returns a collection's average document size in bytes, across
// every project, via $collStats. MongoDB keeps no per-project sizes, so a
// project's footprint is estimated as its document count times this.
// Errors degrade to zero — the Storage page must render even on restricted
// MongoDB users.
func avgObjSize(ctx context.Context, s *store.Store, name string) int64 {
	// The raw database: $collStats is a statistics stage the scoped
	// collections refuse, and it reads no documents.
	cur, err := s.Database().Collection(name).Aggregate(ctx, []bson.M{
		{"$collStats": bson.M{"storageStats": bson.M{}}},
	})
	if err != nil {
		return 0
	}
	var rows []struct {
		StorageStats struct {
			AvgObjSize float64 `bson:"avgObjSize"`
		} `bson:"storageStats"`
	}
	if err := cur.All(ctx, &rows); err != nil || len(rows) == 0 {
		return 0
	}
	return int64(rows[0].StorageStats.AvgObjSize)
}

// projectFootprint counts one project's documents in a collection and
// estimates their size.
func projectFootprint(c *gin.Context, s *store.Store, name string) (count, bytes int64) {
	ctx := c.Request.Context()
	n, err := Data(c, s).C(name).CountDocuments(ctx, bson.M{})
	if err != nil {
		return 0, 0
	}
	return n, n * avgObjSize(ctx, s, name)
}

// StorageStats backs a project's Settings → Storage: how much of this
// project's data is kept, per area, and its retention window. Sizes are
// estimates (see avgObjSize). The database's own footprint, the disk and
// the server's version are Settings → Server's (ServerGet).
func StorageStats(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		occCount, occBytes := projectFootprint(c, s, store.ColOccurrences)
		var aggBytes int64
		for _, col := range []string{store.ColAggDaily, store.ColAggUser, store.ColAggEntity,
			store.ColAggDeviceDays, store.ColAggVisitors, store.ColAggDims} {
			_, b := projectFootprint(c, s, col)
			aggBytes += b
		}
		entityCount, entityBytes := projectFootprint(c, s, store.ColEntities)
		sessCount, sessBytes := projectFootprint(c, s, store.ColVisitorSessions)
		deviceCount, deviceBytes := projectFootprint(c, s, store.ColDevices)
		_, queueBytes := projectFootprint(c, s, store.ColIncomingEvents)
		waiting, _ := Data(c, s).C(store.ColIncomingEvents).CountDocuments(c.Request.Context(),
			bson.M{"status": models.QueueWaiting})
		c.JSON(http.StatusOK, gin.H{
			"retention_days": CurrentProject(c).Retention(),
			"raw":            gin.H{"count": occCount, "bytes": occBytes},
			"aggregates":     gin.H{"bytes": aggBytes},
			// Entities are permanent records, not aggregates and not raw
			// data pruned by retention — their own line.
			"entities": gin.H{"count": entityCount, "bytes": entityBytes},
			// Visitor sessions are raw data, pruned by the same retention
			// window; devices are permanent.
			"sessions": gin.H{"count": sessCount, "bytes": sessBytes},
			"devices":  gin.H{"count": deviceCount, "bytes": deviceBytes},
			"queue":    gin.H{"waiting": waiting, "bytes": queueBytes},
		})
	}
}

// dbStats returns the database's on-disk footprint (data + indexes) and the
// used/total bytes of the filesystem holding MongoDB's data directory, via
// the dbStats command (fsUsedSize/fsTotalSize — MongoDB 3.6+). The numeric
// BSON types vary by server version, hence asInt64. Errors degrade to zeros.
func dbStats(ctx context.Context, s *store.Store) (dbBytes, fsUsed, fsTotal int64) {
	var out bson.M
	if err := s.Database().RunCommand(ctx, bson.D{{Key: "dbStats", Value: 1}}).Decode(&out); err != nil {
		return 0, 0, 0
	}
	return asInt64(out["storageSize"]) + asInt64(out["indexSize"]),
		asInt64(out["fsUsedSize"]), asInt64(out["fsTotalSize"])
}

// asInt64 reads a BSON number of any width as int64, zero for anything else.
func asInt64(v any) int64 {
	switch n := v.(type) {
	case int32:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	}
	return 0
}

// DeploymentJSON is Settings → Server's server block: the product version
// and the build it was cut from.
func DeploymentJSON(build config.Build) gin.H {
	return gin.H{
		"version":      build.Version,
		"build":        build.Ref(),
		"commit":       build.Commit,
		"committed_at": build.CommittedAt,
		"modified":     build.Modified,
	}
}

// UpdateJSON is Settings → Server's update block: whether the check is on,
// what the release feed last said and when, and whether that is newer than
// the version running here.
func UpdateJSON(enabled bool, st models.UpdateState, running string) gin.H {
	return gin.H{
		"enabled":    enabled,
		"checked_at": st.CheckedAt,
		"latest":     st.Latest,
		"released":   st.Released,
		"notes":      st.Notes,
		"available":  enabled && st.Available(running),
		"error":      st.Error,
	}
}
