package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// TimelineList answers the Timeline screen: the entries of the range
// (?days=, default 30, or ?from=&to= days), the daily series they are
// drawn over, and what is waiting for a member — detected versions to
// describe and the AI's proposals. Any member of the project.
func TimelineList(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		from, to, ok := timelineRange(c)
		if !ok {
			return
		}
		d := Data(c, s)
		entries, err := tools.TimelineBetween(ctx, d, from, to, "")
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		cur, err := d.C(store.ColTimeline).Find(ctx,
			bson.M{"status": bson.M{"$in": bson.A{models.EntryNeedsDescription, models.EntryProposed}}},
			options.Find().SetSort(bson.D{{Key: "at", Value: -1}}).SetLimit(20))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var waiting []models.TimelineEntry
		if err := cur.All(ctx, &waiting); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		series, metric, err := timelineSeries(c, s, from, to)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		apps, err := timelineApps(c, s)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"from": from.Format("2006-01-02"), "to": to.AddDate(0, 0, -1).Format("2006-01-02"),
			"entries": TimelineEntriesJSON(entries), "waiting": TimelineEntriesJSON(waiting),
			"series": series, "metric": metric, "apps": apps,
		})
	}
}

// timelineRange reads ?from=&to= (inclusive days) or ?days=, answering 400
// on a malformed one; to is the start of the day after the last day.
func timelineRange(c *gin.Context) (time.Time, time.Time, bool) {
	today := time.Now().UTC().Truncate(24 * time.Hour)
	if f, t := c.Query("from"), c.Query("to"); f != "" || t != "" {
		from, err1 := time.Parse("2006-01-02", f)
		to, err2 := time.Parse("2006-01-02", t)
		if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 730*24*time.Hour {
			c.JSON(http.StatusBadRequest, gin.H{"error": "from and to are days as YYYY-MM-DD, at most two years apart"})
			return time.Time{}, time.Time{}, false
		}
		return from, to.AddDate(0, 0, 1), true
	}
	days := ClampDays(c)
	return today.AddDate(0, 0, -(days - 1)), today.AddDate(0, 0, 1), true
}

// timelineSeries is the daily line the timeline's markers sit on: sign-ups
// when the project counted any in the range, else every event.
func timelineSeries(c *gin.Context, s *store.Store, from, to time.Time) ([]gin.H, string, error) {
	ctx := c.Request.Context()
	match := bson.M{"day": bson.M{"$gte": DayKey(from), "$lt": DayKey(to)}, "event_key": bson.M{"$ne": "session_end"}}
	n, err := Data(c, s).C(store.ColAggDaily).CountDocuments(ctx, bson.M{"day": match["day"], "event_key": "sign_up"})
	if err != nil {
		return nil, "", err
	}
	metric := "events"
	if n > 0 {
		match["event_key"] = "sign_up"
		metric = "sign_up"
	}
	cur, err := Data(c, s).C(store.ColAggDaily).Aggregate(ctx, bson.A{
		bson.M{"$match": match},
		bson.M{"$group": bson.M{"_id": "$day", "n": bson.M{"$sum": "$count"}}},
	})
	if err != nil {
		return nil, "", err
	}
	var rows []struct {
		Day string `bson:"_id"`
		N   int64  `bson:"n"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, "", err
	}
	byDay := map[string]int64{}
	for _, r := range rows {
		byDay[r.Day] = r.N
	}
	out := []gin.H{}
	for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
		k := DayKey(d)
		out = append(out, gin.H{"day": k, "count": byDay[k]})
	}
	return out, metric, nil
}

// TimelineEntryJSON is one entry as the console shows it, shared with the
// demo.
func TimelineEntryJSON(e *models.TimelineEntry) gin.H {
	var until any
	if e.Until != nil {
		until = e.Until.UTC().Format("2006-01-02")
	}
	apps := e.Apps
	if apps == nil {
		apps = []string{}
	}
	return gin.H{
		"id": e.Id, "kind": e.Kind, "title": e.Title, "changed": e.Changed,
		"at": e.At.UTC().Format(time.RFC3339), "day": e.At.UTC().Format("2006-01-02"), "until": until,
		"apps": apps, "app_version": e.AppVersion, "link": e.Link,
		"source": e.Source, "status": e.Status, "author_name": e.AuthorName,
		"created_at": e.CreatedAt,
	}
}

// TimelineEntriesJSON maps TimelineEntryJSON over a list.
func TimelineEntriesJSON(es []models.TimelineEntry) []gin.H {
	out := make([]gin.H, 0, len(es))
	for i := range es {
		out = append(out, TimelineEntryJSON(&es[i]))
	}
	return out
}

// timelineApps names the project's apps for the entries that touch them,
// and for the form's app picker: names and platforms, never a key.
func timelineApps(c *gin.Context, s *store.Store) ([]gin.H, error) {
	cur, err := Data(c, s).C(store.ColApps).Find(c.Request.Context(), bson.M{},
		options.Find().SetProjection(bson.M{"name": 1, "platform": 1}).SetSort(bson.D{{Key: "created_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var apps []models.App
	if err := cur.All(c.Request.Context(), &apps); err != nil {
		return nil, err
	}
	return TimelineAppsJSON(apps), nil
}

// TimelineAppsJSON is the apps list the timeline answers, shared with the
// demo.
func TimelineAppsJSON(apps []models.App) []gin.H {
	out := make([]gin.H, 0, len(apps))
	for _, a := range apps {
		out = append(out, gin.H{"id": a.Id, "name": a.Name, "platform": a.Platform})
	}
	return out
}
